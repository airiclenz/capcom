package websrv

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/proc"
)

// testIdle is the idle time of the lifecycle tests' servers.
const testIdle = time.Minute

// anchorProcess is the anchor of the anchor tests, as Config.Anchor holds it.
var anchorProcess = proc.Process{PID: 5151, Started: "anchor-stamp", Name: "claude"}

// processMap is a process table a test changes while the server runs.
type processMap struct {
	mu        sync.Mutex
	processes map[int]proc.Process
}

// newProcessMap returns a table holding processes.
func newProcessMap(processes ...proc.Process) *processMap {
	m := &processMap{processes: make(map[int]proc.Process, len(processes))}
	for _, process := range processes {
		m.set(process)
	}
	return m
}

// lookup stands in for proc.Lookup over the table.
func (m *processMap) lookup(pid int) (proc.Process, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	process, isFound := m.processes[pid]
	return process, isFound
}

// set puts process in the table under its PID, replacing any process there.
func (m *processMap) set(process proc.Process) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.processes[process.PID] = process
}

// remove takes the process with pid out of the table.
func (m *processMap) remove(pid int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.processes, pid)
}

// assertRunning fails the test when serve has already returned.
func assertRunning(t *testing.T, s *testServer) {
	t.Helper()
	select {
	case result := <-s.done:
		s.done <- result
		t.Fatalf("serve returned %+v, %v; want it still running", result.exit, result.err)
	default:
	}
}

// assertAdvance advances the clock by delta and fails the test unless it delivered want channels.
func assertAdvance(t *testing.T, s *testServer, delta time.Duration, want int) {
	t.Helper()
	if got := s.clock.advance(delta); got != want {
		t.Fatalf("advance(%s) delivered %d channels, want %d", delta, got, want)
	}
}

// assertExit waits for serve to return and fails the test unless it returned reason with the
// server's own record and no error, and the record is gone.
func assertExit(t *testing.T, s *testServer, reason Reason) {
	t.Helper()
	result := s.wait()
	if result.err != nil || result.exit.Reason != reason || result.exit.Instance != s.instance {
		t.Errorf("serve = %+v, %v; want reason %d with the server's own record and no error", result.exit, result.err, reason)
	}
	assertNoRecord(t, s.config.RecordPath)
}

func TestServe_NoTraffic_IdleAtExactlyConfigIdle(t *testing.T) {
	s := startServer(t, Config{Auth: AuthCookie, Idle: testIdle})

	if armed := s.clock.waitArmed(t, testIdle, 1); len(armed) != 1 || armed[0] != testIdle {
		t.Fatalf("idle deadlines = %v, want [%s]", armed, testIdle)
	}
	assertAdvance(t, s, testIdle-time.Nanosecond, 0)
	assertRunning(t, s)
	assertAdvance(t, s, time.Nanosecond, 1)

	assertExit(t, s, Idle)
}

func TestServe_NilAnchor_NeverPolledOnlyIdleEnds(t *testing.T) {
	s := startServer(t, Config{Auth: AuthCookie, Idle: testIdle})

	for elapsed := time.Duration(0); elapsed < testIdle-anchorPollInterval; elapsed += anchorPollInterval {
		assertAdvance(t, s, anchorPollInterval, 0)
	}
	if polls := s.clock.waitArmed(t, anchorPollInterval, 0); len(polls) != 0 {
		t.Fatalf("anchor polls armed at %v, want none without an anchor", polls)
	}
	assertAdvance(t, s, anchorPollInterval, 1)

	assertExit(t, s, Idle)
}

func TestServe_BlockedHandler_HoldsTheClockThenFullIdleAgain(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	s := startServer(t, Config{Auth: AuthCookie, Idle: testIdle, Routes: []Route{
		{Method: methodGet, Path: "/poll", Handle: func(context.Context, *Request) Response {
			close(entered)
			<-release
			return Response{Status: 200, ContentType: "text/plain", Body: []byte("done")}
		}},
	}})
	replied := make(chan testResponse, 1)
	go func() { replied <- s.send(request(methodGet, "/poll", testHost, cookieField())) }()
	<-entered

	assertAdvance(t, s, testIdle, 1)
	assertRunning(t, s)
	close(release)
	if got := <-replied; got.status != 200 {
		t.Fatalf("reply status = %d, want 200", got.status)
	}
	armed := s.clock.waitArmed(t, testIdle, 2)

	if len(armed) != 2 || armed[1] != 2*testIdle {
		t.Fatalf("idle deadlines = %v, want a second one at %s", armed, 2*testIdle)
	}
	assertAdvance(t, s, testIdle-time.Nanosecond, 0)
	assertRunning(t, s)
	assertAdvance(t, s, time.Nanosecond, 1)
	assertExit(t, s, Idle)
}

func TestServe_OpenSession_HoldsTheClockThenFullIdleAgain(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	s := startServer(t, Config{Auth: AuthCookie, Idle: testIdle, MaxSessions: 1, Routes: []Route{
		{Method: methodGet, Path: sessionPath, Session: countingSession(&calls, started, nil)},
	}})
	peer := s.openSession(sessionPath, cookieField(), originField())
	awaitStarts(t, started, 1)

	assertAdvance(t, s, testIdle, 1)
	assertRunning(t, s)
	peer.send(frameHeaderFinalBit|opText, []byte(endMessage))
	armed := s.clock.waitArmed(t, testIdle, 2)
	if code, _ := peer.readClose(); code != closeNormal {
		t.Fatalf("session close code = %d, want %d", code, closeNormal)
	}
	peer.answerClose(closeNormal)

	if len(armed) != 2 || armed[1] != 2*testIdle {
		t.Fatalf("idle deadlines = %v, want a second one at %s", armed, 2*testIdle)
	}
	assertAdvance(t, s, testIdle-time.Nanosecond, 0)
	assertRunning(t, s)
	assertAdvance(t, s, time.Nanosecond, 1)
	assertExit(t, s, Idle)
}

func TestServe_RefusedAtOrBeforeTheTokenGuard_LeavesTheClock(t *testing.T) {
	s := startServer(t, Config{Auth: AuthCookie, Idle: testIdle, Routes: []Route{okRoute(methodGet, "/", "page")}})
	assertAdvance(t, s, testIdle-time.Second, 0)

	if got := s.send(request(methodGet, "/", testHost)); got.status != statusUnauthorized {
		t.Fatalf("request without the cookie answered %d, want %d", got.status, statusUnauthorized)
	}
	if got := s.send(request(methodGet, "/", "evil.example", cookieField())); got.status != statusForbidden {
		t.Fatalf("request with a foreign Host answered %d, want %d", got.status, statusForbidden)
	}

	if armed := s.clock.waitArmed(t, testIdle, 1); len(armed) != 1 {
		t.Fatalf("idle deadlines = %v, want only the one armed at Announce", armed)
	}
	assertAdvance(t, s, time.Second, 1)
	assertExit(t, s, Idle)
}

func TestServe_AuthenticatedRequest_RestartsTheClock(t *testing.T) {
	upgrade := func(origin string) string {
		return request(methodGet, sessionPath, testHost, append(upgradeFields(), cookieField(), origin)...)
	}
	cases := []struct {
		name       string
		raw        string
		wantStatus int
	}{
		{"page load", request(methodGet, "/", testHost, cookieField()), 200},
		{"token in the query", request(methodGet, "/?t="+testToken, testHost), statusSeeOther},
		{"foreign Origin after the token", upgrade("Origin: http://evil.example"), statusForbidden},
		{"unknown path", request(methodGet, "/missing", testHost, cookieField()), statusNotFound},
		{"wrong method", request(methodPost, "/", testHost, cookieField()), statusMethodNotAllowed},
		{"wrong method on a quiet path", request(methodPost, quietPath, testHost, cookieField()), statusMethodNotAllowed},
		{"token in the query on a quiet path", request(methodGet, quietPath+"?t="+testToken, testHost), statusSeeOther},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := startServer(t, Config{Auth: AuthCookie, Idle: testIdle, MaxSessions: 1, Routes: []Route{
				okRoute(methodGet, "/", "page"),
				{Method: methodGet, Path: sessionPath, Session: echoSession},
				quietRoute(okRoute(methodGet, quietPath, "history")),
			}})
			assertAdvance(t, s, testIdle-time.Second, 0)

			if got := s.send(tc.raw); got.status != tc.wantStatus {
				t.Fatalf("reply status = %d, want %d", got.status, tc.wantStatus)
			}
			armed := s.clock.waitArmed(t, testIdle, 2)

			if want := 2*testIdle - time.Second; len(armed) != 2 || armed[1] != want {
				t.Fatalf("idle deadlines = %v, want a second one at %s", armed, want)
			}
			assertAdvance(t, s, time.Second, 1)
			assertRunning(t, s)
			assertAdvance(t, s, testIdle-time.Second-time.Nanosecond, 0)
			assertAdvance(t, s, time.Nanosecond, 1)
			assertExit(t, s, Idle)
		})
	}
}

// quietPath is the path of the quiet route the idle tests serve.
const quietPath = "/history"

// quietRoute returns route with IsQuiet set.
func quietRoute(route Route) Route {
	route.IsQuiet = true
	return route
}

func TestServe_OnlyQuietRequests_IdleAtExactlyConfigIdle(t *testing.T) {
	s := startServer(t, Config{Auth: AuthCookie, Idle: testIdle, Routes: []Route{
		quietRoute(okRoute(methodGet, quietPath, "history")),
	}})

	sendQuiet := func() {
		t.Helper()
		if got := s.send(request(methodGet, quietPath, testHost, cookieField())); got.status != 200 || got.body != "history" {
			t.Fatalf("quiet request answered %d %q, want 200 %q", got.status, got.body, "history")
		}
	}
	for range 3 {
		sendQuiet()
		assertAdvance(t, s, testIdle/4, 0)
	}
	sendQuiet()

	if armed := s.clock.waitArmed(t, testIdle, 1); len(armed) != 1 {
		t.Fatalf("idle deadlines = %v, want only the one armed at Announce", armed)
	}
	assertAdvance(t, s, testIdle/4-time.Nanosecond, 0)
	assertRunning(t, s)
	assertAdvance(t, s, time.Nanosecond, 1)
	assertExit(t, s, Idle)
}

func TestServe_BlockedQuietHandler_LeavesTheClock(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	s := startServer(t, Config{Auth: AuthCookie, Idle: testIdle, Routes: []Route{
		{Method: methodGet, Path: quietPath, IsQuiet: true, Handle: func(context.Context, *Request) Response {
			close(entered)
			<-release
			return Response{Status: 200, ContentType: "text/plain", Body: []byte("done")}
		}},
	}})
	replied := make(chan testResponse, 1)
	go func() { replied <- s.send(request(methodGet, quietPath, testHost, cookieField())) }()
	<-entered

	assertAdvance(t, s, testIdle, 1)
	close(release)

	assertExit(t, s, Idle)
	if got := <-replied; got.status != 200 {
		t.Fatalf("reply status = %d, want 200: a quiet request is still answered on a stop", got.status)
	}
}

func TestServe_AnchorGone_AnchorGoneAtTheNextPoll(t *testing.T) {
	cases := []struct {
		name   string
		change func(*processMap)
	}{
		{"removed from the process table", func(m *processMap) { m.remove(anchorProcess.PID) }},
		{"same PID with another stamp", func(m *processMap) {
			m.set(proc.Process{PID: anchorProcess.PID, Started: "later-stamp", Name: anchorProcess.Name})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The table names the anchor otherwise: only the PID and the stamp are compared.
			table := newProcessMap(selfProcess, proc.Process{PID: anchorProcess.PID, Started: anchorProcess.Started})
			anchor := anchorProcess
			s := startServerWithLookup(t, Config{Auth: AuthCookie, Idle: testIdle, Anchor: &anchor}, table.lookup)

			assertAdvance(t, s, anchorPollInterval, 1)
			polls := s.clock.waitArmed(t, anchorPollInterval, 2)
			if len(polls) != 2 || polls[1] != 2*anchorPollInterval {
				t.Fatalf("anchor polls = %v, want a second one at %s", polls, 2*anchorPollInterval)
			}
			assertRunning(t, s)
			tc.change(table)
			assertAdvance(t, s, anchorPollInterval, 1)

			assertExit(t, s, AnchorGone)
		})
	}
}
