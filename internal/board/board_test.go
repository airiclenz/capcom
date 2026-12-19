package board

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock is a Clock whose time stands still and whose timers fire only when a test fires
// them. Every timer it makes is sent on created, which tells a test that a Wait is about to
// block.
type fakeClock struct {
	now     time.Time
	created chan *fakeTimer
}

func newFakeClock() *fakeClock {
	return &fakeClock{
		now:     time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC),
		created: make(chan *fakeTimer, 8),
	}
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) NewTimer(d time.Duration) Timer {
	t := &fakeTimer{duration: d, fired: make(chan time.Time, 1)}
	c.created <- t
	return t
}

type fakeTimer struct {
	duration time.Duration
	fired    chan time.Time
	stopped  atomic.Bool
}

func (t *fakeTimer) C() <-chan time.Time { return t.fired }

func (t *fakeTimer) Stop() bool { return !t.stopped.Swap(true) }

func (t *fakeTimer) fire() { t.fired <- time.Time{} }

// newBoard returns a Board with the default caps on a fake clock.
func newBoard(t *testing.T) (*Board, *fakeClock) {
	t.Helper()
	clock := newFakeClock()
	return New(DefaultLimits, clock), clock
}

// post posts text as name with ack 0 and fails the test on an error.
func post(t *testing.T, b *Board, name, text string) uint64 {
	t.Helper()
	seq, _, err := b.Post(name, text, 0)
	if err != nil {
		t.Fatalf("Post(%q, %q): %v", name, text, err)
	}
	return seq
}

// unreadSeqs returns the sequence numbers Unread gives name for ack, failing on an error.
func unreadSeqs(t *testing.T, b *Board, name string, ack uint64) []uint64 {
	t.Helper()
	unread, err := b.Unread(name, ack)
	if err != nil {
		t.Fatalf("Unread(%q, %d): %v", name, ack, err)
	}
	return seqsOf(unread)
}

func seqsOf(messages []Message) []uint64 {
	var seqs []uint64
	for _, m := range messages {
		seqs = append(seqs, m.Seq)
	}
	return seqs
}

// startWait runs Wait in a goroutine and returns its result channel once Wait has made its
// timer, so it is blocked, or would be, before the test acts.
func startWait(t *testing.T, ctx context.Context, b *Board, clock *fakeClock, name string) (*fakeTimer, <-chan waitResult) {
	t.Helper()
	result := make(chan waitResult, 1)
	go func() {
		messages, err := b.Wait(ctx, name, 0, time.Minute)
		result <- waitResult{messages, err}
	}()
	return <-clock.created, result
}

type waitResult struct {
	messages []Message
	err      error
}

func TestPost_SequenceNumbers(t *testing.T) {
	b, clock := newBoard(t)

	seqs := []uint64{post(t, b, "a", "one"), post(t, b, "b", "two"), post(t, b, "a", "three")}

	if !slices.Equal(seqs, []uint64{1, 2, 3}) {
		t.Fatalf("sequence numbers = %v, want [1 2 3]", seqs)
	}
	unread, err := b.Unread("c", 0)
	if err != nil {
		t.Fatal(err)
	}
	want := Message{Seq: 2, From: "b", At: clock.now, Text: "two"}
	if len(unread) != 3 || unread[1] != want {
		t.Fatalf("Unread = %+v, want three messages with %+v second", unread, want)
	}
}

func TestPost_ReturnsPostersUnreadCount(t *testing.T) {
	b, _ := newBoard(t)
	post(t, b, "a", "one")
	post(t, b, "a", "two")

	_, count, err := b.Post("b", "reply", 1)

	if err != nil || count != 1 {
		t.Fatalf("Post = count %d, err %v; want 1, nil", count, err)
	}
}

func TestUnread_AckRule(t *testing.T) {
	tests := []struct {
		name string
		acks []uint64 // earlier Unread calls by "b"
		ack  uint64
		want []uint64
	}{
		{name: "no ack gives everything", ack: 0, want: []uint64{1, 2, 3}},
		{name: "ack moves the position", ack: 2, want: []uint64{3}},
		{name: "the same ack twice gives the same messages", acks: []uint64{1}, ack: 1, want: []uint64{2, 3}},
		{name: "an ack never moves backwards", acks: []uint64{3}, ack: 1, want: nil},
		{name: "an ack past the last sequence acks everything", ack: 99, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := newBoard(t)
			for _, text := range []string{"one", "two", "three"} {
				post(t, b, "a", text)
			}
			for _, ack := range tt.acks {
				unreadSeqs(t, b, "b", ack)
			}

			got := unreadSeqs(t, b, "b", tt.ack)

			if !slices.Equal(got, tt.want) {
				t.Fatalf("Unread = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestUnread_AckPastLastIsClamped(t *testing.T) {
	b, _ := newBoard(t)
	post(t, b, "a", "one")
	unreadSeqs(t, b, "b", 99)

	post(t, b, "a", "two")

	if got := unreadSeqs(t, b, "b", 0); !slices.Equal(got, []uint64{2}) {
		t.Fatalf("Unread after a clamped ack = %v, want [2]", got)
	}
}

func TestUnread_OwnPostsNeverUnread(t *testing.T) {
	b, _ := newBoard(t)
	post(t, b, "a", "mine")
	post(t, b, "b", "theirs")
	post(t, b, "a", "mine again")

	if got := unreadSeqs(t, b, "a", 0); !slices.Equal(got, []uint64{2}) {
		t.Fatalf("Unread for the poster = %v, want [2]", got)
	}
}

func TestJoin_ResumedNameKeepsPosition(t *testing.T) {
	b, _ := newBoard(t)
	if _, err := b.Join("b", ""); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"one", "two", "three"} {
		post(t, b, "a", text)
	}
	unreadSeqs(t, b, "b", 2)

	names, err := b.Join("b", "")

	if err != nil || !slices.Equal(names, []string{"b", "a"}) {
		t.Fatalf("Join again = %v, %v; want [b a], nil", names, err)
	}
	if got := unreadSeqs(t, b, "b", 0); !slices.Equal(got, []uint64{3}) {
		t.Fatalf("Unread after the resume = %v, want [3]", got)
	}
}

func TestJoin_UnjoinedNameIsJoined(t *testing.T) {
	tests := []struct {
		name string
		call func(b *Board) error
	}{
		{name: "post", call: func(b *Board) error { _, _, err := b.Post("c", "hi", 0); return err }},
		{name: "unread", call: func(b *Board) error { _, err := b.Unread("c", 0); return err }},
		{name: "wait", call: func(b *Board) error { _, err := b.Wait(context.Background(), "c", 0, 0); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := newBoard(t)
			if _, err := b.Join("a", ""); err != nil {
				t.Fatal(err)
			}

			if err := tt.call(b); err != nil {
				t.Fatal(err)
			}

			names, err := b.Join("x", "")
			if err != nil || !slices.Equal(names, []string{"a", "c", "x"}) {
				t.Fatalf("names = %v, %v; want [a c x], nil", names, err)
			}
		})
	}
}

func TestJoin_SessionKey(t *testing.T) {
	tests := []struct {
		name string
		// setup puts "b" on the Board; three messages from "a" follow, two of them acked by "b".
		setup   func(t *testing.T, b *Board)
		key     string
		want    error
		wantKey string
	}{
		{
			name:    "same key resumes",
			setup:   func(t *testing.T, b *Board) { join(t, b, "b", "k1") },
			key:     "k1",
			wantKey: "k1",
		},
		{
			name:    "different key is refused",
			setup:   func(t *testing.T, b *Board) { join(t, b, "b", "k1") },
			key:     "k2",
			want:    ErrNameTaken,
			wantKey: "k1",
		},
		{
			name:    "empty given key resumes",
			setup:   func(t *testing.T, b *Board) { join(t, b, "b", "k1") },
			key:     "",
			wantKey: "k1",
		},
		{
			name:    "empty stored key resumes and adopts",
			setup:   func(t *testing.T, b *Board) { join(t, b, "b", "") },
			key:     "k2",
			wantKey: "k2",
		},
		{
			name: "implicit post join then keyed join adopts",
			setup: func(t *testing.T, b *Board) {
				if _, _, err := b.Post("b", "mine", 0); err != nil {
					t.Fatal(err)
				}
			},
			key:     "k2",
			wantKey: "k2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := newBoard(t)
			tt.setup(t, b)
			for _, text := range []string{"one", "two", "three"} {
				post(t, b, "a", text)
			}
			unreadSeqs(t, b, "b", 2)
			before, _ := b.Join("b", "")
			unreadBefore := unreadSeqs(t, b, "b", 0)

			names, err := b.Join("b", tt.key)

			if !errors.Is(err, tt.want) {
				t.Fatalf("Join(b, %q) = %v, want %v", tt.key, err, tt.want)
			}
			if err == nil && !slices.Equal(names, before) {
				t.Fatalf("names = %v, want %v", names, before)
			}
			if after, _ := b.Join("b", ""); !slices.Equal(after, before) {
				t.Fatalf("names after = %v, want %v unchanged", after, before)
			}
			if got := unreadSeqs(t, b, "b", 0); len(got) == 0 || !slices.Equal(got, unreadBefore) {
				t.Fatalf("b's unread = %v, want %v: the join moved b's position", got, unreadBefore)
			}
			if got := b.keys["b"]; got != tt.wantKey {
				t.Fatalf("stored key = %q, want %q", got, tt.wantKey)
			}
		})
	}
}

func TestJoin_NewNameStoresKey(t *testing.T) {
	b, _ := newBoard(t)

	names, err := b.Join("n", "k1")

	if err != nil || !slices.Equal(names, []string{"n"}) {
		t.Fatalf("Join(n, k1) = %v, %v; want [n], nil", names, err)
	}
	if _, err := b.Join("n", "k2"); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("Join(n, k2) = %v, want ErrNameTaken", err)
	}
	join(t, b, "n", "k1")
}

func TestJoin_NameTakenNamesTheName(t *testing.T) {
	b, _ := newBoard(t)
	join(t, b, "b", "k1")

	_, err := b.Join("b", "k2")

	if err == nil || !strings.Contains(err.Error(), `"b"`) || !strings.Contains(err.Error(), "another session") {
		t.Fatalf("err = %v, want it to name \"b\" and another session", err)
	}
}

// join joins name under key and fails the test on an error.
func join(t *testing.T, b *Board, name, key string) {
	t.Helper()
	if _, err := b.Join(name, key); err != nil {
		t.Fatalf("Join(%s, %q): %v", name, key, err)
	}
}

func TestBoard_CapsRefuseAndChangeNothing(t *testing.T) {
	limits := Limits{MaxMessageBytes: 8, MaxMessages: 3, MaxParticipants: 3}
	tests := []struct {
		name   string
		setup  func(t *testing.T, b *Board)
		refuse func(b *Board) error
		want   error
	}{
		{
			name:   "message over the byte cap",
			setup:  func(t *testing.T, b *Board) { post(t, b, "a", strings.Repeat("x", 8)) },
			refuse: func(b *Board) error { _, _, err := b.Post("b", strings.Repeat("x", 9), 1); return err },
			want:   ErrTooLarge,
		},
		{
			name: "message past the message cap",
			setup: func(t *testing.T, b *Board) {
				post(t, b, "a", "one")
				post(t, b, "a", "two")
				post(t, b, "a", "three")
			},
			refuse: func(b *Board) error { _, _, err := b.Post("b", "four", 3); return err },
			want:   ErrFull,
		},
		{
			name: "join past the participant cap",
			setup: func(t *testing.T, b *Board) {
				post(t, b, "a", "one")
				if _, err := b.Join("c", ""); err != nil {
					t.Fatal(err)
				}
			},
			refuse: func(b *Board) error { _, err := b.Join("d", ""); return err },
			want:   ErrTooManyParticipants,
		},
		{
			name: "post past the participant cap",
			setup: func(t *testing.T, b *Board) {
				post(t, b, "a", "one")
				if _, err := b.Join("c", ""); err != nil {
					t.Fatal(err)
				}
			},
			refuse: func(b *Board) error { _, _, err := b.Post("d", "hi", 0); return err },
			want:   ErrTooManyParticipants,
		},
		{
			name: "unread past the participant cap",
			setup: func(t *testing.T, b *Board) {
				post(t, b, "a", "one")
				if _, err := b.Join("c", ""); err != nil {
					t.Fatal(err)
				}
			},
			refuse: func(b *Board) error { _, err := b.Unread("d", 0); return err },
			want:   ErrTooManyParticipants,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := New(limits, newFakeClock())
			if _, err := b.Join("b", ""); err != nil {
				t.Fatal(err)
			}
			tt.setup(t, b)
			namesBefore, _ := b.Join("b", "")

			err := tt.refuse(b)

			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if names, _ := b.Join("b", ""); !slices.Equal(names, namesBefore) {
				t.Fatalf("names = %v, want %v unchanged", names, namesBefore)
			}
			if got := unreadSeqs(t, b, "b", 0); len(got) == 0 || got[len(got)-1] != uint64(len(got)) {
				t.Fatalf("b's unread = %v: the refused call moved b's position or added a message", got)
			}
		})
	}
}

func TestBoard_AtTheCapsAccepts(t *testing.T) {
	b := New(Limits{MaxMessageBytes: 8, MaxMessages: 2, MaxParticipants: 2}, newFakeClock())

	post(t, b, "a", strings.Repeat("x", 8))
	post(t, b, "b", "two")

	if names, err := b.Join("b", ""); err != nil || len(names) != 2 {
		t.Fatalf("Join = %v, %v; want two names", names, err)
	}
}

func TestBoard_InvalidNames(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		isValid bool
	}{
		{name: "empty", in: ""},
		{name: "65 bytes", in: strings.Repeat("a", 65)},
		{name: "space", in: "a b"},
		{name: "slash", in: "a/b"},
		{name: "non-ASCII", in: "ü"},
		{name: "64 bytes", in: strings.Repeat("a", 64), isValid: true},
		{name: "every allowed class", in: "Agent-1.sim_B", isValid: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := newBoard(t)

			_, err := b.Join(tt.in, "")

			if isValid := err == nil; isValid != tt.isValid {
				t.Fatalf("Join(%q) = %v, want valid %v", tt.in, err, tt.isValid)
			}
			if err != nil && !errors.Is(err, ErrInvalid) {
				t.Fatalf("Join(%q) = %v, want ErrInvalid", tt.in, err)
			}
		})
	}
}

func TestPost_InvalidTexts(t *testing.T) {
	for name, text := range map[string]string{"empty": "", "not UTF-8": "a\xffb"} {
		t.Run(name, func(t *testing.T) {
			b, _ := newBoard(t)

			_, _, err := b.Post("a", text, 0)

			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("Post(%q) = %v, want ErrInvalid", text, err)
			}
			if names, _ := b.Join("x", ""); !slices.Equal(names, []string{"x"}) {
				t.Fatalf("names = %v: the refused post joined its poster", names)
			}
		})
	}
}

func TestWait_ReturnsAtOnceWhenUnread(t *testing.T) {
	b, clock := newBoard(t)
	post(t, b, "a", "one")

	got, err := b.Wait(context.Background(), "b", 0, time.Minute)

	if err != nil || !slices.Equal(seqsOf(got), []uint64{1}) {
		t.Fatalf("Wait = %v, %v; want [1], nil", seqsOf(got), err)
	}
	if len(clock.created) != 0 {
		t.Fatal("Wait made a timer although a message was unread")
	}
}

func TestWait_ReturnsOnAPost(t *testing.T) {
	b, clock := newBoard(t)
	timer, result := startWait(t, context.Background(), b, clock, "b")

	post(t, b, "a", "hello")

	r := <-result
	if r.err != nil || !slices.Equal(seqsOf(r.messages), []uint64{1}) {
		t.Fatalf("Wait = %v, %v; want [1], nil", seqsOf(r.messages), r.err)
	}
	if timer.duration != time.Minute || !timer.stopped.Load() {
		t.Fatalf("timer duration %v, stopped %v; want 1m, stopped", timer.duration, timer.stopped.Load())
	}
}

func TestWait_OwnPostDoesNotEndIt(t *testing.T) {
	b, clock := newBoard(t)
	timer, result := startWait(t, context.Background(), b, clock, "b")

	post(t, b, "b", "talking to myself")
	timer.fire()

	if r := <-result; r.err != nil || r.messages != nil {
		t.Fatalf("Wait = %v, %v; want no messages, nil", r.messages, r.err)
	}
}

func TestWait_EndsWithoutAPost(t *testing.T) {
	tests := []struct {
		name string
		end  func(b *Board, timer *fakeTimer, cancel context.CancelFunc)
		want error
	}{
		{name: "timeout", end: func(_ *Board, timer *fakeTimer, _ context.CancelFunc) { timer.fire() }},
		{name: "ctx cancel", end: func(_ *Board, _ *fakeTimer, cancel context.CancelFunc) { cancel() }, want: context.Canceled},
		{name: "close", end: func(b *Board, _ *fakeTimer, _ context.CancelFunc) { b.Close() }, want: ErrClosed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, clock := newBoard(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			timer, result := startWait(t, ctx, b, clock, "b")

			tt.end(b, timer, cancel)

			r := <-result
			if r.messages != nil || !errors.Is(r.err, tt.want) {
				t.Fatalf("Wait = %v, %v; want no messages, %v", r.messages, r.err, tt.want)
			}
		})
	}
}

// historySeqs returns the sequence numbers History gives for after, failing on an error.
func historySeqs(t *testing.T, b *Board, after uint64) []uint64 {
	t.Helper()
	history, err := b.History(after)
	if err != nil {
		t.Fatalf("History(%d): %v", after, err)
	}
	return seqsOf(history)
}

func TestHistory_EverySenderOldestFirst(t *testing.T) {
	b, _ := newBoard(t)
	post(t, b, "a", "one")
	post(t, b, "b", "two")
	post(t, b, "a", "three")

	history, err := b.History(0)

	if err != nil || !slices.Equal(seqsOf(history), []uint64{1, 2, 3}) {
		t.Fatalf("History(0) = %v, %v; want [1 2 3], a's own posts included", seqsOf(history), err)
	}
	if history[1].From != "b" || history[1].Text != "two" {
		t.Errorf("History(0)[1] = %+v; want b's \"two\"", history[1])
	}
}

func TestHistory_PagesByAfter(t *testing.T) {
	b, _ := newBoard(t)
	for _, text := range []string{"one", "two", "three"} {
		post(t, b, "a", text)
	}

	tests := []struct {
		after uint64
		want  []uint64
	}{
		{after: 1, want: []uint64{2, 3}},
		{after: 2, want: []uint64{3}},
		{after: 3, want: nil},
		{after: 99, want: nil},
	}
	for _, tt := range tests {
		if got := historySeqs(t, b, tt.after); !slices.Equal(got, tt.want) {
			t.Errorf("History(%d) = %v, want %v", tt.after, got, tt.want)
		}
	}
}

func TestHistory_JoinsNobodyAndMovesNoPosition(t *testing.T) {
	b, _ := newBoard(t)
	join(t, b, "b", "")
	post(t, b, "a", "one")
	post(t, b, "a", "two")
	unreadSeqs(t, b, "b", 1)

	historySeqs(t, b, 0)

	if got := unreadSeqs(t, b, "b", 0); !slices.Equal(got, []uint64{2}) {
		t.Errorf("b's Unread after History = %v, want [2]", got)
	}
	if got := unreadSeqs(t, b, "c", 0); !slices.Equal(got, []uint64{1, 2}) {
		t.Errorf("c's Unread after History = %v, want [1 2]", got)
	}
	names, err := b.Join("d", "")
	if err != nil || !slices.Equal(names, []string{"b", "a", "c", "d"}) {
		t.Errorf("Join(d) after History = %v, %v; want [b a c d], History joining nobody", names, err)
	}
}

func TestBoard_EveryCallAfterCloseIsClosed(t *testing.T) {
	b, _ := newBoard(t)
	post(t, b, "a", "one")
	b.Close()
	b.Close()

	_, joinErr := b.Join("a", "")
	_, _, postErr := b.Post("a", "two", 0)
	_, unreadErr := b.Unread("b", 0)
	_, waitErr := b.Wait(context.Background(), "b", 0, time.Minute)
	_, historyErr := b.History(0)

	calls := map[string]error{"Join": joinErr, "Post": postErr, "Unread": unreadErr, "Wait": waitErr, "History": historyErr}
	for call, err := range calls {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("%s after Close = %v, want ErrClosed", call, err)
		}
	}
}

func TestPost_ConcurrentPostsGetConsecutiveSequences(t *testing.T) {
	const posters = 8
	const postsEach = 25
	b, _ := newBoard(t)
	seqs := make(chan uint64, posters*postsEach)

	var wg sync.WaitGroup
	for i := range posters {
		name := string(rune('a' + i))
		wg.Go(func() {
			for range postsEach {
				seq, _, err := b.Post(name, "hi", 0)
				if err != nil {
					t.Error(err)
					return
				}
				seqs <- seq
			}
		})
	}
	wg.Wait()
	close(seqs)

	got := make([]uint64, 0, posters*postsEach)
	for seq := range seqs {
		got = append(got, seq)
	}
	slices.Sort(got)
	for i, seq := range got {
		if seq != uint64(i+1) {
			t.Fatalf("sorted sequence numbers %v are not 1 to %d", got, posters*postsEach)
		}
	}
	if len(got) != posters*postsEach {
		t.Fatalf("got %d sequence numbers, want %d", len(got), posters*postsEach)
	}
}
