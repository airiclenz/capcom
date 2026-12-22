package boardlink

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/board"
	"github.com/airiclenz/capcom/internal/websrv"
	"github.com/airiclenz/capcom/internal/websrv/websrvtest"
)

// memoryAddress is the address a client wired to routes in memory carries; nothing listens there.
const memoryAddress = "http://127.0.0.1:9/?t=bWVtb3J5LXRva2Vu"

// testIdle is the quiet timeout the routes under test are built with.
const testIdle = time.Minute

// serveWait bounds how long a real server may take to announce or to stop.
const serveWait = 10 * time.Second

// fixedTime is the time a fakeClock reads.
var fixedTime = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

// fakeClock reads a fixed time and makes timers that fire at once, recording each duration.
type fakeClock struct {
	mu        sync.Mutex
	durations []time.Duration
}

func (c *fakeClock) Now() time.Time { return fixedTime }

func (c *fakeClock) NewTimer(d time.Duration) board.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.durations = append(c.durations, d)
	fired := make(chan time.Time, 1)
	fired <- fixedTime
	return firedTimer{fired}
}

// timerDurations is every duration a timer was made with, in order.
func (c *fakeClock) timerDurations() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration(nil), c.durations...)
}

type firedTimer struct{ fired chan time.Time }

func (t firedTimer) C() <-chan time.Time { return t.fired }

func (t firedTimer) Stop() bool { return false }

// memoryWire wires a Client to routes without a network: it dispatches on method and path, hands
// each handler serverCtx as its ctx, never enforces MaxBody and records the last status.
type memoryWire struct {
	routes    []websrv.Route
	serverCtx context.Context

	mu         sync.Mutex
	lastStatus int
}

func (w *memoryWire) call(_ context.Context, _ string, request websrv.Request) (websrv.Response, error) {
	response := websrv.Response{Status: 404}
	for _, route := range w.routes {
		if route.Method == request.Method && route.Path == request.Path {
			query, err := url.ParseQuery(request.Query.Encode())
			if err != nil {
				return websrv.Response{}, err
			}
			response = route.Handle(w.serverCtx, &websrv.Request{Method: request.Method, Path: request.Path, Query: query, Body: request.Body})
			break
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lastStatus = response.Status
	return response, nil
}

// status is the status of the last reply the wire carried.
func (w *memoryWire) status() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.lastStatus
}

// boardFixture is a board served by Routes in memory, with a client wired to it.
type boardFixture struct {
	board     *board.Board
	clock     *fakeClock
	wire      *memoryWire
	client    *Client
	stopCount int
}

// newFixture builds a board with limits and a fakeClock, serves it in memory and returns it with
// its client.
func newFixture(t *testing.T, limits board.Limits) *boardFixture {
	t.Helper()
	serverCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	fixture := &boardFixture{clock: &fakeClock{}}
	fixture.board = board.New(limits, fixture.clock)
	fixture.wire = &memoryWire{serverCtx: serverCtx, routes: Routes(fixture.board, testIdle, func() { fixture.stopCount++ })}
	fixture.client = &Client{Address: memoryAddress, call: fixture.wire.call}
	return fixture
}

func TestClient_EveryOperationRoundTrips(t *testing.T) {
	fixture := newFixture(t, board.DefaultLimits)
	client, ctx := fixture.client, context.Background()

	joined, err := client.Join(ctx, "alice", "", 0)
	if err != nil || strings.Join(joined.Participants, ",") != "alice" || joined.Unread != 0 {
		t.Fatalf("Join(alice) = %+v, %v; want [alice], 0 unread", joined, err)
	}
	posted, err := client.Post(ctx, "bob", "hello", 0)
	if err != nil || posted.Seq != 1 || posted.Unread != 0 {
		t.Fatalf("Post(bob) = %+v, %v; want seq 1, 0 unread", posted, err)
	}
	read, err := client.Read(ctx, "alice", 0)
	want := Message{Seq: 1, From: "bob", At: fixedTime, Text: "hello"}
	if err != nil || len(read.Messages) != 1 || read.Messages[0] != want || read.Unread != 0 {
		t.Fatalf("Read(alice, 0) = %+v, %v; want [%+v]", read, err, want)
	}
	if _, err := client.Post(ctx, "bob", "again", 0); err != nil {
		t.Fatalf("second Post(bob): %v", err)
	}
	waited, err := client.Wait(ctx, "alice", 1, time.Second)
	if err != nil || len(waited.Messages) != 1 || waited.Messages[0].Seq != 2 || waited.Messages[0].Text != "again" {
		t.Fatalf("Wait(alice, 1) = %+v, %v; want message 2 \"again\"", waited, err)
	}
	late, err := client.Join(ctx, "carol", "", 0)
	if err != nil || strings.Join(late.Participants, ",") != "alice,bob,carol" || late.Unread != 2 {
		t.Fatalf("Join(carol) = %+v, %v; want [alice bob carol], 2 unread", late, err)
	}
	if err := client.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestClient_WaitTimedOut_ReturnsNoMessages(t *testing.T) {
	fixture := newFixture(t, board.DefaultLimits)

	waited, err := fixture.client.Wait(context.Background(), "alice", 0, time.Second)

	if err != nil || len(waited.Messages) != 0 || waited.Unread != 0 {
		t.Fatalf("Wait on an empty board = %+v, %v; want no messages and no error", waited, err)
	}
}

func TestClient_BoardRefusals_MapToCodeAndTypedError(t *testing.T) {
	tests := []struct {
		name       string
		limits     board.Limits
		act        func(ctx context.Context, client *Client) error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "bad name is invalid",
			limits:     board.DefaultLimits,
			act:        func(ctx context.Context, c *Client) error { _, err := c.Join(ctx, "no spaces", "", 0); return err },
			wantStatus: 400, wantCode: CodeInvalid,
		},
		{
			name:       "empty text is invalid",
			limits:     board.DefaultLimits,
			act:        func(ctx context.Context, c *Client) error { _, err := c.Post(ctx, "alice", "", 0); return err },
			wantStatus: 400, wantCode: CodeInvalid,
		},
		{
			name:       "text over the message cap is too_large",
			limits:     board.Limits{MaxMessageBytes: 4, MaxMessages: 10, MaxParticipants: 4},
			act:        func(ctx context.Context, c *Client) error { _, err := c.Post(ctx, "alice", "12345", 0); return err },
			wantStatus: 413, wantCode: CodeTooLarge,
		},
		{
			name:   "post past the message cap is full",
			limits: board.Limits{MaxMessageBytes: 64, MaxMessages: 1, MaxParticipants: 4},
			act: func(ctx context.Context, c *Client) error {
				if _, err := c.Post(ctx, "alice", "one", 0); err != nil {
					return fmt.Errorf("first post: %w", err)
				}
				_, err := c.Post(ctx, "alice", "two", 0)
				return err
			},
			wantStatus: 409, wantCode: CodeFull,
		},
		{
			name:   "name past the participant cap is participants",
			limits: board.Limits{MaxMessageBytes: 64, MaxMessages: 10, MaxParticipants: 1},
			act: func(ctx context.Context, c *Client) error {
				if _, err := c.Join(ctx, "alice", "", 0); err != nil {
					return fmt.Errorf("first join: %w", err)
				}
				_, err := c.Read(ctx, "bob", 0)
				return err
			},
			wantStatus: 409, wantCode: CodeParticipants,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newFixture(t, tt.limits)

			err := tt.act(context.Background(), fixture.client)

			var refusal *RefusalError
			if !errors.As(err, &refusal) || refusal.Code != tt.wantCode || fixture.wire.status() != tt.wantStatus {
				t.Fatalf("err = %v (status %d); want a %q refusal with status %d", err, fixture.wire.status(), tt.wantCode, tt.wantStatus)
			}
			if !strings.Contains(err.Error(), "127.0.0.1:9") {
				t.Errorf("err %q does not name the host and port", err)
			}
		})
	}
}

func TestRoutes_MalformedParameters_AreInvalid(t *testing.T) {
	tests := []struct {
		name    string
		request websrv.Request
	}{
		{"ack that is not a number", websrv.Request{Method: "GET", Path: pathMessages, Query: url.Values{paramName: {"alice"}, paramAck: {"x"}}}},
		{"post with a negative ack", websrv.Request{Method: "POST", Path: pathMessages, Query: url.Values{paramName: {"alice"}, paramAck: {"-1"}}, Body: []byte("hi")}},
		{"wait without a timeout", websrv.Request{Method: "GET", Path: pathWait, Query: url.Values{paramName: {"alice"}}}},
		{"wait with a negative timeout", websrv.Request{Method: "GET", Path: pathWait, Query: url.Values{paramName: {"alice"}, paramTimeout: {"-1s"}}}},
		{"history with an after that is not a number", websrv.Request{Method: "GET", Path: pathHistory, Query: url.Values{paramAfter: {"x"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newFixture(t, board.DefaultLimits)
			var reply struct{}

			err := fixture.client.do(context.Background(), tt.request, &reply)

			var refusal *RefusalError
			if !errors.As(err, &refusal) || refusal.Code != CodeInvalid || fixture.wire.status() != 400 {
				t.Fatalf("err = %v (status %d); want an invalid refusal with status 400", err, fixture.wire.status())
			}
		})
	}
}

func TestClient_ClosedBoard_IsGone(t *testing.T) {
	fixture := newFixture(t, board.DefaultLimits)
	fixture.board.Close()

	_, err := fixture.client.Read(context.Background(), "alice", 0)

	if !errors.Is(err, ErrGone) || fixture.wire.status() != 410 {
		t.Fatalf("Read on a closed board = %v (status %d); want ErrGone with status 410", err, fixture.wire.status())
	}
}

func TestClient_HistoryClosedBoard_IsGone(t *testing.T) {
	fixture := newFixture(t, board.DefaultLimits)
	fixture.board.Close()

	_, err := fixture.client.History(context.Background(), 0)

	if !errors.Is(err, ErrGone) || fixture.wire.status() != 410 {
		t.Fatalf("History on a closed board = %v (status %d); want ErrGone with status 410", err, fixture.wire.status())
	}
}

func TestClient_History_EverySenderAndNoPositionMoved(t *testing.T) {
	fixture := newFixture(t, board.DefaultLimits)
	client, ctx := fixture.client, context.Background()
	for _, post := range []struct{ name, text string }{{"alice", "one"}, {"bob", "two"}, {"alice", "three"}} {
		if _, err := client.Post(ctx, post.name, post.text, 0); err != nil {
			t.Fatalf("Post(%s): %v", post.name, err)
		}
	}

	all, err := client.History(ctx, 0)
	if err != nil || len(all.Messages) != 3 || all.Unread != 0 || all.Messages[0].From != "alice" || all.Messages[1].Text != "two" {
		t.Fatalf("History(0) = %+v, %v; want messages 1 to 3 from both senders, 0 left out", all, err)
	}
	paged, err := client.History(ctx, 2)
	if err != nil || len(paged.Messages) != 1 || paged.Messages[0].Seq != 3 {
		t.Fatalf("History(2) = %+v, %v; want message 3 alone", paged, err)
	}

	read, err := client.Read(ctx, "alice", 0)
	if err != nil || len(read.Messages) != 1 || read.Messages[0].Seq != 2 {
		t.Errorf("Read(alice, 0) after History = %+v, %v; want bob's message 2 still unread", read, err)
	}
	late, err := client.Join(ctx, "carol", "", 0)
	if err != nil || strings.Join(late.Participants, ",") != "alice,bob,carol" || late.Unread != 3 {
		t.Errorf("Join(carol) after History = %+v, %v; want [alice bob carol], History joining nobody", late, err)
	}
}

func TestRoutes_OnlyHistoryIsQuiet(t *testing.T) {
	for _, route := range Routes(board.New(board.DefaultLimits, &fakeClock{}), testIdle, func() {}) {
		if isHistory := route.Path == pathHistory; route.IsQuiet != isHistory {
			t.Errorf("%s %s IsQuiet = %v, want %v", route.Method, route.Path, route.IsQuiet, isHistory)
		}
	}
}

func TestHistory_ThreeLargeMessages_ArriveOverTwoReplies(t *testing.T) {
	const messageBytes = 400 << 10
	limits := board.DefaultLimits
	limits.MaxMessageBytes = messageBytes
	fixture := newFixture(t, limits)
	client, ctx := fixture.client, context.Background()
	for i := range 3 {
		if _, err := client.Post(ctx, "bob", strings.Repeat("x", messageBytes), 0); err != nil {
			t.Fatalf("Post %d: %v", i+1, err)
		}
	}

	first, err := client.History(ctx, 0)
	if err != nil || len(first.Messages) != 2 || first.Unread != 1 {
		t.Fatalf("first History = %d messages, %d left out, %v; want 2 and 1", len(first.Messages), first.Unread, err)
	}
	second, err := client.History(ctx, first.Messages[1].Seq)

	if err != nil || len(second.Messages) != 1 || second.Messages[0].Seq != 3 || second.Unread != 0 {
		t.Fatalf("second History = %d messages, %d left out, %v; want message 3 and 0", len(second.Messages), second.Unread, err)
	}
}

func TestRead_ThreeLargeMessages_ArriveOverTwoReplies(t *testing.T) {
	const messageBytes = 400 << 10
	limits := board.DefaultLimits
	limits.MaxMessageBytes = messageBytes
	fixture := newFixture(t, limits)
	client, ctx := fixture.client, context.Background()
	for i := range 3 {
		text := strings.Repeat(string(rune('a'+i)), messageBytes)
		if _, err := client.Post(ctx, "bob", text, 0); err != nil {
			t.Fatalf("Post %d: %v", i+1, err)
		}
	}

	first, err := client.Read(ctx, "alice", 0)
	if err != nil || len(first.Messages) != 2 || first.Unread != 1 {
		t.Fatalf("first Read = %d messages, %d unread, %v; want 2 and 1", len(first.Messages), first.Unread, err)
	}
	second, err := client.Read(ctx, "alice", first.Messages[1].Seq)

	if err != nil || len(second.Messages) != 1 || second.Unread != 0 {
		t.Fatalf("second Read = %d messages, %d unread, %v; want 1 and 0", len(second.Messages), second.Unread, err)
	}
	got := []Message{first.Messages[0], first.Messages[1], second.Messages[0]}
	for i, message := range got {
		if message.Seq != uint64(i+1) || len(message.Text) != messageBytes || message.Text[0] != byte('a'+i) {
			t.Errorf("message %d = seq %d, %d bytes of %q; want seq %d, %d bytes of %q",
				i, message.Seq, len(message.Text), message.Text[:1], i+1, messageBytes, string(rune('a'+i)))
		}
	}
}

func TestWait_TimeoutAboveIdle_IsClamped(t *testing.T) {
	fixture := newFixture(t, board.DefaultLimits)

	if _, err := fixture.client.Wait(context.Background(), "alice", 0, 3*testIdle); err != nil {
		t.Fatalf("Wait: %v", err)
	}

	if got := fixture.clock.timerDurations(); len(got) != 1 || got[0] != testIdle {
		t.Fatalf("wait timers = %v; want one of %s", got, testIdle)
	}
}

func TestClose_Answers200AndStops_LaterCallIsGone(t *testing.T) {
	fixture := newFixture(t, board.DefaultLimits)
	ctx := context.Background()

	if err := fixture.client.Close(ctx); err != nil || fixture.wire.status() != 200 || fixture.stopCount != 1 {
		t.Fatalf("Close = %v (status %d, stop called %d times); want nil, 200, once", err, fixture.wire.status(), fixture.stopCount)
	}
	if err := fixture.client.Close(ctx); err != nil || fixture.wire.status() != 200 {
		t.Fatalf("second Close = %v (status %d); want nil, 200", err, fixture.wire.status())
	}
	_, err := fixture.client.Join(ctx, "alice", "", 0)

	if !errors.Is(err, ErrGone) {
		t.Fatalf("Join after Close = %v; want ErrGone", err)
	}
}

func TestWait_ServerStopping_IsGone(t *testing.T) {
	fixture := newFixture(t, board.DefaultLimits)
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	fixture.wire.serverCtx = stopped
	fixture.board = board.New(board.DefaultLimits, board.SystemClock)
	fixture.wire.routes = Routes(fixture.board, testIdle, func() {})

	_, err := fixture.client.Wait(context.Background(), "alice", 0, time.Second)

	if !errors.Is(err, ErrGone) || fixture.wire.status() != 410 {
		t.Fatalf("Wait on a stopping server = %v (status %d); want ErrGone with status 410", err, fixture.wire.status())
	}
}

func TestClient_NoReplyInTime_IsUnreachable(t *testing.T) {
	const timeout = time.Minute
	ctx := context.Background()
	cases := []struct {
		name  string
		limit time.Duration
		call  func(client *Client) error
	}{
		{"wait", timeout + waitGrace, func(c *Client) error { _, err := c.Wait(ctx, "alice", 0, timeout); return err }},
		{"join", callTimeout, func(c *Client) error { _, err := c.Join(ctx, "alice", "", 0); return err }},
		{"post", callTimeout, func(c *Client) error { _, err := c.Post(ctx, "alice", "hi", 0); return err }},
		{"read", callTimeout, func(c *Client) error { _, err := c.Read(ctx, "alice", 0); return err }},
		{"history", callTimeout, func(c *Client) error { _, err := c.History(ctx, 0); return err }},
		{"close", callTimeout, func(c *Client) error { return c.Close(ctx) }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var deadlineIn time.Duration
			client := &Client{Address: memoryAddress, call: func(ctx context.Context, _ string, _ websrv.Request) (websrv.Response, error) {
				deadline, _ := ctx.Deadline()
				deadlineIn = time.Until(deadline)
				return websrv.Response{}, fmt.Errorf("websrv: call 127.0.0.1:9: %w", context.DeadlineExceeded)
			}}

			err := testCase.call(client)

			if !errors.Is(err, ErrUnreachable) || errors.Is(err, ErrGone) {
				t.Fatalf("no reply in time = %v; want ErrUnreachable alone", err)
			}
			if deadlineIn <= testCase.limit-time.Second || deadlineIn > testCase.limit {
				t.Errorf("call deadline in %s; want just under %s", deadlineIn, testCase.limit)
			}
		})
	}
}

func TestClient_TransportAnswers_MapByStatus(t *testing.T) {
	plain := func(status int) websrv.Response {
		return websrv.Response{Status: status, ContentType: "text/plain; charset=utf-8", Body: fmt.Appendf(nil, "%d\n", status)}
	}
	tests := []struct {
		name     string
		response websrv.Response
		err      error
		check    func(err error) bool
	}{
		{"websrv's 401 is ErrToken", plain(401), nil, func(err error) bool { return errors.Is(err, ErrToken) }},
		{"websrv's 413 is a too_large refusal", plain(413), nil, func(err error) bool {
			var refusal *RefusalError
			return errors.As(err, &refusal) && refusal.Code == CodeTooLarge
		}},
		{"a bare 410 is ErrGone", plain(410), nil, func(err error) bool { return errors.Is(err, ErrGone) }},
		{"nothing answering is ErrUnreachable, not ErrGone", websrv.Response{}, fmt.Errorf("websrv: call 127.0.0.1:9: %w", websrv.ErrGone), func(err error) bool {
			return errors.Is(err, ErrUnreachable) && errors.Is(err, websrv.ErrGone) && !errors.Is(err, ErrGone)
		}},
		{"an unexpected status is neither gone nor refused", plain(404), nil, func(err error) bool {
			var refusal *RefusalError
			return err != nil && !errors.Is(err, ErrGone) && !errors.As(err, &refusal)
		}},
		{"a malformed 200 is an error", plain(200), nil, func(err error) bool { return err != nil && !errors.Is(err, ErrGone) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &Client{Address: memoryAddress, call: func(context.Context, string, websrv.Request) (websrv.Response, error) {
				return tt.response, tt.err
			}}

			_, err := client.Join(context.Background(), "alice", "", 0)

			if !tt.check(err) {
				t.Fatalf("Join = %v", err)
			}
		})
	}
}

// serveBoard runs a board's routes through websrv.Serve with AuthBearer on a free loopback port
// and returns the announced instance; the test's cleanup stops the server.
func serveBoard(t *testing.T) websrv.Instance {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	announced := make(chan websrv.Instance, 1)
	config := websrv.Config{
		RecordPath: filepath.Join(t.TempDir(), "board.json"),
		Auth:       websrv.AuthBearer,
		Idle:       testIdle,
		Routes:     Routes(board.New(board.DefaultLimits, board.SystemClock), testIdle, cancel),
		Announce:   func(instance websrv.Instance) { announced <- instance },
	}
	go func() {
		_, err := websrv.Serve(ctx, config)
		done <- err
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(serveWait):
			t.Errorf("Serve did not return within %s", serveWait)
		}
	})

	select {
	case instance := <-announced:
		return instance
	case err := <-done:
		t.Fatalf("Serve ended before announcing: %v", err)
	case <-time.After(serveWait):
		t.Fatalf("Serve did not announce within %s", serveWait)
	}
	return websrv.Instance{}
}

func TestServe_RequestWithoutToken_Is401(t *testing.T) {
	instance := serveBoard(t)
	raw := fmt.Sprintf("POST /join?name=alice HTTP/1.1\r\nHost: %s\r\nContent-Length: 0\r\nConnection: close\r\n\r\n", instance.Addr)

	response, err := websrvtest.Send(instance.Addr, raw)

	if err != nil || response.Status != 401 {
		t.Fatalf("request without a token = %d, %v; want 401", response.Status, err)
	}
}

func TestServe_GarbledToken_IsErrTokenWithoutTheToken(t *testing.T) {
	instance := serveBoard(t)
	const garbled = "Z2FyYmxlZC10b2tlbg"
	client := &Client{Address: "http://" + instance.Addr + "/?t=" + garbled}

	_, err := client.Join(context.Background(), "alice", "", 0)

	if !errors.Is(err, ErrToken) || strings.Contains(err.Error(), garbled) || !strings.Contains(err.Error(), instance.Addr) {
		t.Fatalf("Join with a garbled token = %v; want ErrToken naming %s, not the token", err, instance.Addr)
	}
}

func TestServe_ClientRoundTripsAndCloseStopsTheServer(t *testing.T) {
	instance := serveBoard(t)
	client := &Client{Address: instance.URL()}
	ctx := context.Background()

	if _, err := client.Post(ctx, "bob", "over the wire", 0); err != nil {
		t.Fatalf("Post: %v", err)
	}
	read, err := client.Read(ctx, "alice", 0)
	if err != nil || len(read.Messages) != 1 || read.Messages[0].Text != "over the wire" {
		t.Fatalf("Read = %+v, %v; want the one message", read, err)
	}
	if err := client.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	_, err = client.Read(ctx, "alice", 1)

	// The server answers 410 while it stops, and nothing answers once it has.
	if !errors.Is(err, ErrGone) && !errors.Is(err, ErrUnreachable) {
		t.Fatalf("Read after Close = %v; want ErrGone or ErrUnreachable", err)
	}
}

func TestServe_JoinUnderAnotherKey_IsNameTakenAndTheSameKeyResumes(t *testing.T) {
	instance := serveBoard(t)
	client := &Client{Address: instance.URL()}
	ctx := context.Background()
	if _, err := client.Join(ctx, "alice", "key-one", 0); err != nil {
		t.Fatalf("first Join: %v", err)
	}
	if _, err := client.Post(ctx, "bob", "hello", 0); err != nil {
		t.Fatalf("Post: %v", err)
	}

	_, err := client.Join(ctx, "alice", "key-two", 1)

	var refusal *RefusalError
	if !errors.As(err, &refusal) || refusal.Code != CodeNameTaken {
		t.Fatalf("Join under another key = %v; want a %q refusal", err, CodeNameTaken)
	}
	resumed, err := client.Join(ctx, "alice", "key-one", 0)
	if err != nil || strings.Join(resumed.Participants, ",") != "alice,bob" || resumed.Unread != 1 {
		t.Errorf("Join under the same key = %+v, %v; want [alice bob] and the refused ack unapplied, 1 unread", resumed, err)
	}
}
