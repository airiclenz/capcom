package boardlink

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/board"
	"github.com/airiclenz/capcom/internal/proc"
	"github.com/airiclenz/capcom/internal/websrv"
)

// otherAddress is a second board's address; the in-memory wire ignores it.
const otherAddress = "http://127.0.0.1:10/?t=b3RoZXItdG9rZW4"

// seenTime is the time a session's fixed clock reads.
var seenTime = fixedTime.Add(time.Hour)

// errLost is a reply lost on its way back to the session.
var errLost = errors.New("reply lost")

// sessionFixture is a board served in memory with a Session over a join record in a temp dir.
type sessionFixture struct {
	*boardFixture
	session *Session

	mu       sync.Mutex
	calls    int
	isLosing bool
}

// newSessionFixture builds a board with limits and a Session whose clock reads seenTime and
// whose calls reach the board in memory, counted, and lost while isLosing is set.
func newSessionFixture(t *testing.T, limits board.Limits) *sessionFixture {
	t.Helper()
	fixture := &sessionFixture{boardFixture: newFixture(t, limits)}
	fixture.session = &Session{
		RecordPath: JoinRecordPath(filepath.Join(t.TempDir(), "capcom")),
		now:        func() time.Time { return seenTime },
		call:       fixture.call,
	}
	return fixture
}

func (f *sessionFixture) call(ctx context.Context, address string, request websrv.Request) (websrv.Response, error) {
	f.mu.Lock()
	f.calls++
	isLosing := f.isLosing
	f.mu.Unlock()
	response, err := f.wire.call(ctx, address, request)
	if isLosing {
		return websrv.Response{}, errLost
	}
	return response, err
}

// callCount is the number of requests the session sent.
func (f *sessionFixture) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// setLosing makes every later reply get lost after the board handled its request, or not.
func (f *sessionFixture) setLosing(isLosing bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.isLosing = isLosing
}

// post posts text from bob straight through the board's client, outside the session.
func (f *sessionFixture) post(t *testing.T, text string) {
	t.Helper()
	if _, err := f.client.Post(context.Background(), "bob", text, 0); err != nil {
		t.Fatalf("Post(bob, %q): %v", text, err)
	}
}

// record reads the session's join record and fails the test when there is none.
func (f *sessionFixture) record(t *testing.T) Record {
	t.Helper()
	record, found, err := ReadRecord(f.session.RecordPath)
	if err != nil || !found {
		t.Fatalf("ReadRecord = found %v, %v; want a record", found, err)
	}
	return record
}

// join joins name on the board through the session at memoryAddress.
func (f *sessionFixture) join(t *testing.T, name string) {
	t.Helper()
	if _, err := f.session.Join(context.Background(), memoryAddress, name, ""); err != nil {
		t.Fatalf("Join(%s): %v", name, err)
	}
}

func TestSessionRecord_RoundTripsWithMode0600AndNoCall(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)

	err := fixture.session.Record(memoryAddress, "alice")

	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	want := Record{Address: memoryAddress, Name: "alice", Names: map[string]NameState{"alice": {Seen: seenTime}}, Server: thisServer()}
	if got := fixture.record(t); !reflect.DeepEqual(got, want) {
		t.Errorf("record = %+v; want %+v", got, want)
	}
	if fixture.callCount() != 0 {
		t.Errorf("Record made %d calls; want none", fixture.callCount())
	}
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(fixture.session.RecordPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("record mode = %v, %v; want 0600", info.Mode().Perm(), err)
	}
}

func TestSessionRecord_WithoutAddressOrName_IsRefused(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)

	err := fixture.session.Record(memoryAddress, "")

	if err == nil || !strings.Contains(err.Error(), fixture.session.RecordPath) {
		t.Fatalf("Record without a name = %v; want an error naming the record", err)
	}
}

func TestSessionRead_LostReply_LeavesCursorAndRedelivers(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)
	ctx := context.Background()
	fixture.join(t, "alice")
	fixture.post(t, "one")
	fixture.post(t, "two")
	fixture.setLosing(true)

	_, lostErr := fixture.session.Read(ctx, "")
	fixture.setLosing(false)
	again, err := fixture.session.Read(ctx, "")

	if !errors.Is(lostErr, errLost) {
		t.Fatalf("Read with a lost reply = %v; want errLost", lostErr)
	}
	if err != nil || len(again.Messages) != 2 || again.Messages[0].Text != "one" {
		t.Fatalf("Read after the loss = %+v, %v; want messages one and two again", again, err)
	}
	if cursor := fixture.record(t).Names["alice"].Cursor; cursor != 2 {
		t.Errorf("alice's cursor = %d; want 2", cursor)
	}
}

func TestSessionRead_SecondName_KeepsItsOwnCursor(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)
	ctx := context.Background()
	fixture.join(t, "alice")
	fixture.post(t, "one")
	if _, err := fixture.session.Read(ctx, "alice"); err != nil {
		t.Fatalf("Read(alice): %v", err)
	}
	fixture.post(t, "two")

	carol, carolErr := fixture.session.Read(ctx, "carol")
	alice, aliceErr := fixture.session.Read(ctx, "alice")

	if carolErr != nil || len(carol.Messages) != 2 {
		t.Errorf("Read(carol) = %+v, %v; want both messages", carol, carolErr)
	}
	if aliceErr != nil || len(alice.Messages) != 1 || alice.Messages[0].Text != "two" {
		t.Errorf("Read(alice) = %+v, %v; want message two only", alice, aliceErr)
	}
	record := fixture.record(t)
	if record.Name != "alice" || record.Names["alice"].Cursor != 2 || record.Names["carol"].Cursor != 2 {
		t.Errorf("record = %+v; want default alice, both cursors at 2", record)
	}
}

func TestSession_EveryCall_StoresUnreadAndSeen(t *testing.T) {
	const messageBytes = 400 << 10
	limits := board.DefaultLimits
	limits.MaxMessageBytes = messageBytes
	fixture := newSessionFixture(t, limits)
	ctx := context.Background()
	for range 3 {
		fixture.post(t, strings.Repeat("x", messageBytes))
	}
	now := seenTime
	fixture.session.now = func() time.Time { return now }

	steps := []struct {
		name string
		run  func() (int, error)
	}{
		{"join", func() (int, error) {
			reply, err := fixture.session.Join(ctx, memoryAddress, "alice", "")
			return reply.Unread, err
		}},
		{"read", func() (int, error) {
			reply, err := fixture.session.Read(ctx, "")
			return reply.Unread, err
		}},
		{"post", func() (int, error) {
			reply, err := fixture.session.Post(ctx, "", "hi")
			return reply.Unread, err
		}},
		{"wait", func() (int, error) {
			reply, err := fixture.session.Wait(ctx, "", time.Second)
			return reply.Unread, err
		}},
	}
	for _, step := range steps {
		now = now.Add(time.Minute)

		unread, err := step.run()

		if err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		state := fixture.record(t).Names["alice"]
		if state.Unread != unread || !state.Seen.Equal(now) {
			t.Errorf("after %s: stored unread %d, seen %v; want %d, %v", step.name, state.Unread, state.Seen, unread, now)
		}
	}
}

func TestSessionRead_OverOneMiBUnread_ReturnsOneReplyAndTheCountLeft(t *testing.T) {
	const messageBytes = 400 << 10
	limits := board.DefaultLimits
	limits.MaxMessageBytes = messageBytes
	fixture := newSessionFixture(t, limits)
	fixture.join(t, "alice")
	for range 3 {
		fixture.post(t, strings.Repeat("x", messageBytes))
	}
	callsBefore := fixture.callCount()

	reply, err := fixture.session.Read(context.Background(), "alice")

	if err != nil || len(reply.Messages) != 2 || reply.Unread != 1 {
		t.Fatalf("Read = %d messages, %d unread, %v; want 2 and 1", len(reply.Messages), reply.Unread, err)
	}
	if calls := fixture.callCount() - callsBefore; calls != 1 {
		t.Errorf("Read sent %d requests; want 1", calls)
	}
	if state := fixture.record(t).Names["alice"]; state.Cursor != 2 || state.Unread != 1 {
		t.Errorf("alice's state = %+v; want cursor 2, unread 1", state)
	}
}

func TestSession_BoardGone_RemovesTheRecord(t *testing.T) {
	ctx := context.Background()
	calls := map[string]func(*Session) error{
		"join":    func(s *Session) error { _, err := s.Join(ctx, memoryAddress, "alice", ""); return err },
		"post":    func(s *Session) error { _, err := s.Post(ctx, "", "hi"); return err },
		"read":    func(s *Session) error { _, err := s.Read(ctx, ""); return err },
		"wait":    func(s *Session) error { _, err := s.Wait(ctx, "", time.Second); return err },
		"history": func(s *Session) error { _, err := s.History(ctx, 0); return err },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			fixture := newSessionFixture(t, board.DefaultLimits)
			fixture.join(t, "alice")
			fixture.board.Close()

			err := call(fixture.session)

			if !errors.Is(err, ErrGone) {
				t.Fatalf("%s on a closed board = %v; want ErrGone", name, err)
			}
			if _, found, _ := ReadRecord(fixture.session.RecordPath); found {
				t.Errorf("%s on a closed board left the join record", name)
			}
		})
	}
}

func TestSession_NoAnswer_KeepsTheRecordUnlessItsServerHasEnded(t *testing.T) {
	otherMachine := func(server Server) Server { server.Machine = "0123456789abcdef"; return server }
	cases := []struct {
		name     string
		server   func(Server) Server
		hasEnded bool
		wantGone bool
	}{
		{name: "its process may still run"},
		{name: "its process has ended", hasEnded: true, wantGone: true},
		{name: "it runs on another machine", server: otherMachine, hasEnded: true},
		{name: "it is unknown", server: func(Server) Server { return Server{} }, hasEnded: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSessionFixture(t, board.DefaultLimits)
			fixture.join(t, "alice")
			record := fixture.record(t)
			if testCase.server != nil {
				record.Server = testCase.server(record.Server)
				if err := writeRecord(fixture.session.RecordPath, record); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(SwapProcessHasEnded(func(process proc.Process) bool {
				if process.PID != record.Server.PID || process.Started != record.Server.Started {
					t.Errorf("checked process %+v; want the recorded %+v", process, record.Server)
				}
				return testCase.hasEnded
			}))
			fixture.session.call = func(context.Context, string, websrv.Request) (websrv.Response, error) {
				return websrv.Response{}, fmt.Errorf("websrv: call 127.0.0.1:9: %w", websrv.ErrGone)
			}

			_, err := fixture.session.Read(context.Background(), "")

			if errors.Is(err, ErrGone) != testCase.wantGone || errors.Is(err, ErrUnreachable) == testCase.wantGone {
				t.Errorf("Read = %v; want gone %v, else unreachable", err, testCase.wantGone)
			}
			if _, found, _ := ReadRecord(fixture.session.RecordPath); found == testCase.wantGone {
				t.Errorf("join record found = %v; want %v", found, !testCase.wantGone)
			}
		})
	}
}

// A sandbox with a process table of its own keeps the hostname but sees none of the machine's other
// processes, so a live board's process looks gone from inside it.
func TestServerHasEnded_FromAnotherProcessTable_IsFalse(t *testing.T) {
	server := thisServer()
	t.Cleanup(SwapProcessHasEnded(func(proc.Process) bool { return true }))
	if !server.HasEnded() {
		t.Fatal("HasEnded in the server's own process table = false; want true once its process is gone")
	}
	saved := processTable
	t.Cleanup(func() { processTable = saved })
	processTable = func() (string, bool) { return "pid:[1]", true }

	if server.HasEnded() {
		t.Error("HasEnded from another process table = true; want false, as the process cannot be seen")
	}
}

func TestSessionJoin_RecordsTheServerTheReplyNames(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)

	fixture.join(t, "alice")

	if got, want := fixture.record(t).Server, thisServer(); got != want || got.PID != os.Getpid() || got.Machine == "" {
		t.Errorf("recorded server = %+v; want this process, %+v", got, want)
	}
}

func TestSessionHistory_OverServe_LeavesTheRecordUnchanged(t *testing.T) {
	instance := serveBoard(t)
	ctx := context.Background()
	session := NewSession(JoinRecordPath(filepath.Join(t.TempDir(), "capcom")))
	if _, err := session.Join(ctx, instance.URL(), "alice", ""); err != nil {
		t.Fatalf("Join: %v", err)
	}
	bob := &Client{Address: instance.URL()}
	for _, text := range []string{"one", "two"} {
		if _, err := bob.Post(ctx, "bob", text, 0); err != nil {
			t.Fatalf("Post(bob, %q): %v", text, err)
		}
	}
	if _, err := session.Post(ctx, "", "mine"); err != nil {
		t.Fatalf("Post(alice): %v", err)
	}
	before, _, err := ReadRecord(session.RecordPath)
	if err != nil {
		t.Fatalf("ReadRecord before: %v", err)
	}

	history, err := session.History(ctx, 0)

	if err != nil || len(history.Messages) != 3 || history.Messages[2].From != "alice" {
		t.Fatalf("History(0) = %+v, %v; want all 3 messages, alice's own last", history, err)
	}
	after, _, err := ReadRecord(session.RecordPath)
	if err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("record after History = %+v, %v; want it unchanged from %+v", after, err, before)
	}
	read, err := session.Read(ctx, "")
	if err != nil || len(read.Messages) != 2 || read.Messages[0].Seq != 1 {
		t.Errorf("Read after History = %+v, %v; want bob's messages 1 and 2 still unread", read, err)
	}
}

func TestSessionJoin_SameAddress_KeepsTheCursors(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)
	fixture.join(t, "alice")
	fixture.post(t, "one")
	if _, err := fixture.session.Read(context.Background(), ""); err != nil {
		t.Fatalf("Read: %v", err)
	}

	fixture.join(t, "dave")

	record := fixture.record(t)
	if record.Name != "dave" || record.Names["alice"].Cursor != 1 {
		t.Errorf("record = %+v; want default dave and alice's cursor kept at 1", record)
	}
}

func TestSessionJoin_OtherAddress_ReplacesTheRecord(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)
	fixture.join(t, "alice")

	_, err := fixture.session.Join(context.Background(), otherAddress, "carol", "")

	if err != nil {
		t.Fatalf("Join(other): %v", err)
	}
	record := fixture.record(t)
	if _, hasAlice := record.Names["alice"]; record.Address != otherAddress || record.Name != "carol" || hasAlice {
		t.Errorf("record = %+v; want only carol on the other address", record)
	}
}

func TestSession_NoRecord_IsErrNotJoined(t *testing.T) {
	ctx := context.Background()
	calls := map[string]func(*Session) error{
		"post":    func(s *Session) error { _, err := s.Post(ctx, "alice", "hi"); return err },
		"read":    func(s *Session) error { _, err := s.Read(ctx, "alice"); return err },
		"wait":    func(s *Session) error { _, err := s.Wait(ctx, "alice", time.Second); return err },
		"history": func(s *Session) error { _, err := s.History(ctx, 0); return err },
		"leave":   func(s *Session) error { return s.Leave() },
		"close":   func(s *Session) error { return s.Close(ctx) },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			fixture := newSessionFixture(t, board.DefaultLimits)

			err := call(fixture.session)

			if !errors.Is(err, ErrNotJoined) || fixture.callCount() != 0 {
				t.Errorf("%s without a record = %v after %d calls; want ErrNotJoined and no call", name, err, fixture.callCount())
			}
		})
	}
}

func TestSession_CorruptRecord_IsAnErrorNamingThePath(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)
	path := fixture.session.RecordPath
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := fixture.session.Read(context.Background(), "alice")

	if err == nil || errors.Is(err, ErrNotJoined) || !strings.Contains(err.Error(), path) {
		t.Fatalf("Read over a corrupt record = %v; want an error naming %s", err, path)
	}
	fixture.join(t, "alice")
	if record := fixture.record(t); record.Name != "alice" {
		t.Errorf("record after Join = %+v; want the corrupt one replaced", record)
	}
}

func TestSessionLeave_RemovesTheRecordWithNoCall(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)
	if err := fixture.session.Record(memoryAddress, "alice"); err != nil {
		t.Fatalf("Record: %v", err)
	}

	err := fixture.session.Leave()

	if _, found, _ := ReadRecord(fixture.session.RecordPath); err != nil || found || fixture.callCount() != 0 {
		t.Errorf("Leave = %v, record left %v, %d calls; want nil, removed, none", err, found, fixture.callCount())
	}
}

func TestSessionClose_ClosesTheBoardAndRemovesTheRecord(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)
	fixture.join(t, "alice")

	err := fixture.session.Close(context.Background())

	if _, found, _ := ReadRecord(fixture.session.RecordPath); err != nil || found || fixture.stopCount != 1 {
		t.Errorf("Close = %v, record left %v, stops %d; want nil, removed, 1", err, found, fixture.stopCount)
	}
}

func TestSessionKey_OneRoot_IsStableAndTwoRootsWithOneBaseNameDiffer(t *testing.T) {
	parent := t.TempDir()
	first := filepath.Join(parent, "a", "proj")
	second := filepath.Join(parent, "b", "proj")

	key := SessionKey(first)

	if again := SessionKey(first); again != key || len(key) != sessionKeyDigits {
		t.Errorf("SessionKey(%s) = %q then %q; want one %d-digit key", first, key, again, sessionKeyDigits)
	}
	if other := SessionKey(second); other == key {
		t.Errorf("SessionKey(%s) = SessionKey(%s) = %q; want two keys", first, second, key)
	}
}

func TestSessionJoin_AfterAnUnackedRead_UnreadMatchesTheNextRead(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)
	ctx := context.Background()
	fixture.join(t, "alice")
	fixture.post(t, "one")
	fixture.post(t, "two")
	if _, err := fixture.session.Read(ctx, ""); err != nil {
		t.Fatalf("Read: %v", err)
	}

	joined, err := fixture.session.Join(ctx, memoryAddress, "alice", "")

	if err != nil {
		t.Fatalf("Join again: %v", err)
	}
	read, err := fixture.session.Read(ctx, "")
	if err != nil || joined.Unread != len(read.Messages)+read.Unread {
		t.Errorf("Join again unread = %d, next Read = %+v, %v; want the two to match", joined.Unread, read, err)
	}
}

func TestSessionJoin_OtherAddressAfterARead_SendsAck0(t *testing.T) {
	fixture := newSessionFixture(t, board.DefaultLimits)
	ctx := context.Background()
	fixture.join(t, "alice")
	fixture.post(t, "one")
	if _, err := fixture.session.Read(ctx, ""); err != nil {
		t.Fatalf("Read: %v", err)
	}
	var joinAcks []string
	fixture.session.call = func(ctx context.Context, address string, request websrv.Request) (websrv.Response, error) {
		if request.Path == pathJoin {
			joinAcks = append(joinAcks, request.Query.Get(paramAck))
		}
		return fixture.call(ctx, address, request)
	}

	_, err := fixture.session.Join(ctx, otherAddress, "alice", "")

	if err != nil || len(joinAcks) != 1 || joinAcks[0] != "0" {
		t.Errorf("Join(other) = %v, sent acks %q; want one join with ack 0", err, joinAcks)
	}
}
