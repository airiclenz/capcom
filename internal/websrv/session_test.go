package websrv

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// sessionPath is the path of the test servers' Session route.
const sessionPath = "/session"

// endMessage is the text message that makes a test session's handler return.
const endMessage = "end"

// echoSession is a Session handler that sends each message back as it came, until the session
// ends.
func echoSession(_ context.Context, conn *Conn) {
	for {
		payload, isText, err := conn.Read()
		if err != nil {
			return
		}
		if err := conn.Write(payload, isText); err != nil {
			return
		}
	}
}

// countingSession returns a Session handler that counts its calls into calls, reports each start
// on started and returns on endMessage or the session's end. Its ctx's error on return goes to
// ended when ended is not nil.
func countingSession(calls *atomic.Int32, started chan<- struct{}, ended chan<- error) func(context.Context, *Conn) {
	return func(ctx context.Context, conn *Conn) {
		calls.Add(1)
		started <- struct{}{}
		for {
			payload, _, err := conn.Read()
			if err != nil || string(payload) == endMessage {
				break
			}
		}
		if ended != nil {
			ended <- ctx.Err()
		}
	}
}

// awaitStarts waits for count handler starts on started.
func awaitStarts(t *testing.T, started <-chan struct{}, count int) {
	t.Helper()
	for range count {
		select {
		case <-started:
		case <-time.After(testWait):
			t.Fatal("a session handler never started")
		}
	}
}

func TestServe_Session_EchoesMessagesThenClosesWith1000(t *testing.T) {
	s := startServer(t, Config{Auth: AuthCookie, MaxSessions: 1, Routes: []Route{
		{Method: methodGet, Path: sessionPath, Session: echoSession},
	}})
	peer := s.openSession(sessionPath, cookieField(), originField())

	peer.send(frameHeaderFinalBit|opText, []byte("hello"))
	if got := peer.readFrame(); got.opcode != opText || string(got.payload) != "hello" {
		t.Errorf("echo = {%#x %q}, want the text hello", got.opcode, got.payload)
	}
	peer.send(frameHeaderFinalBit|opBinary, []byte{0, 1, 2})
	if got := peer.readFrame(); got.opcode != opBinary || string(got.payload) != "\x00\x01\x02" {
		t.Errorf("echo = {%#x % x}, want the binary 00 01 02", got.opcode, got.payload)
	}
	peer.send(frameHeaderFinalBit|opClose, closePayload(closeNormal, ""))
	if code, _ := peer.readClose(); code != closeNormal {
		t.Errorf("close echo code = %d, want %d", code, closeNormal)
	}
}

func TestServe_Session_HandlerReturns_ClosedWith1000(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	s := startServer(t, Config{Auth: AuthCookie, MaxSessions: 1, Routes: []Route{
		{Method: methodGet, Path: sessionPath, Session: countingSession(&calls, started, nil)},
	}})
	peer := s.openSession(sessionPath, cookieField(), originField())
	awaitStarts(t, started, 1)

	peer.send(frameHeaderFinalBit|opText, []byte(endMessage))

	if code, reason := peer.readClose(); code != closeNormal || reason != "" {
		t.Errorf("close = %d %q, want %d with no reason", code, reason, closeNormal)
	}
	peer.answerClose(closeNormal)
}

func TestServe_Session_RefusedBeforeTheUpgrade(t *testing.T) {
	foreignOrigin := "Origin: http://evil.example"
	otherPortOrigin := "Origin: http://127.0.0.1:1"
	cases := []struct {
		name       string
		fields     []string
		body       string
		wantStatus int
	}{
		{"no cookie", append(upgradeFields(), originField()), "", statusUnauthorized},
		{"foreign origin", append(upgradeFields(), cookieField(), foreignOrigin), "", statusForbidden},
		{"origin on another port", append(upgradeFields(), cookieField(), otherPortOrigin), "", statusForbidden},
		{"https origin", append(upgradeFields(), cookieField(), "Origin: https://"+testHost), "", statusForbidden},
		{"no origin", append(upgradeFields(), cookieField()), "", statusForbidden},
		{"body on the upgrade", append(upgradeFields(), cookieField(), originField(), "Content-Length: 1"), "x", statusContentTooLarge},
		{"no upgrade fields", []string{cookieField(), originField()}, "", statusUpgradeRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			started := make(chan struct{}, 1)
			s := startServer(t, Config{Auth: AuthCookie, MaxSessions: 1, Routes: []Route{
				{Method: methodGet, Path: sessionPath, Session: countingSession(&calls, started, nil)},
			}})

			got := s.send(request(methodGet, sessionPath, testHost, tc.fields...) + tc.body)

			if got.status != tc.wantStatus {
				t.Errorf("status = %d, want %d", got.status, tc.wantStatus)
			}
			if tc.wantStatus == statusUpgradeRequired && got.header["Upgrade"] != "websocket" {
				t.Errorf("426 Upgrade field = %q, want websocket", got.header["Upgrade"])
			}
			if calls.Load() != 0 {
				t.Errorf("the session handler ran %d times, want never", calls.Load())
			}
		})
	}
}

func TestServe_Session_AuthBearerChecksNoOrigin(t *testing.T) {
	s := startServer(t, Config{Auth: AuthBearer, MaxSessions: 1, Routes: []Route{
		{Method: methodGet, Path: sessionPath, Session: echoSession},
	}})
	peer := s.openSession(sessionPath, "Authorization: Bearer "+testToken, "Origin: http://evil.example")

	peer.send(frameHeaderFinalBit|opText, []byte("hi"))

	if got := peer.readFrame(); string(got.payload) != "hi" {
		t.Errorf("echo = %q, want hi", got.payload)
	}
}

func TestServe_Session_PastTheCap_ClosedWith1013AndHandlerNeverRuns(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{}, 4)
	s := startServer(t, Config{Auth: AuthCookie, MaxSessions: 2, Routes: []Route{
		{Method: methodGet, Path: sessionPath, Session: countingSession(&calls, started, nil)},
	}})
	first := s.openSession(sessionPath, cookieField(), originField())
	s.openSession(sessionPath, cookieField(), originField())
	awaitStarts(t, started, 2)

	extra := s.openSession(sessionPath, cookieField(), originField())
	code, reason := extra.readClose()
	extra.answerClose(code)

	if code != closeTryAgainLater || reason != "at most 2 sessions at once" {
		t.Errorf("close = %d %q, want %d %q", code, reason, closeTryAgainLater, "at most 2 sessions at once")
	}
	if calls.Load() != 2 {
		t.Errorf("the session handler ran %d times, want 2", calls.Load())
	}

	first.send(frameHeaderFinalBit|opText, []byte(endMessage))
	if code, _ := first.readClose(); code != closeNormal {
		t.Fatalf("first session close code = %d, want %d", code, closeNormal)
	}
	first.answerClose(closeNormal)
	s.openSession(sessionPath, cookieField(), originField())
	awaitStarts(t, started, 1)
	if calls.Load() != 3 {
		t.Errorf("the session handler ran %d times, want 3 after one session ended", calls.Load())
	}
}

func TestServe_Session_Stop_EachClosedWith1001AndServeStopped(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{}, 2)
	ended := make(chan error, 2)
	s := startServer(t, Config{Auth: AuthCookie, MaxSessions: 2, Routes: []Route{
		{Method: methodGet, Path: sessionPath, Session: countingSession(&calls, started, ended)},
	}})
	peers := []*testPeer{
		s.openSession(sessionPath, cookieField(), originField()),
		s.openSession(sessionPath, cookieField(), originField()),
	}
	awaitStarts(t, started, 2)

	s.cancel()
	for i, peer := range peers {
		code, reason := peer.readClose()
		if code != closeGoingAway || reason != stoppingReason {
			t.Errorf("session %d close = %d %q, want %d %q", i, code, reason, closeGoingAway, stoppingReason)
		}
		peer.answerClose(code)
	}
	result := s.wait()

	if result.err != nil || result.exit.Reason != Stopped {
		t.Errorf("serve = %+v, %v; want Stopped and no error", result.exit, result.err)
	}
	for range peers {
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Errorf("handler ctx error = %v, want context.Canceled", err)
		}
	}
}

func TestServe_InvalidSessionConfig_ErrorNamesField(t *testing.T) {
	valid := Config{RecordPath: "/tmp/r.json", Auth: AuthCookie, Idle: time.Minute, MaxSessions: 1}
	handle := func(context.Context, *Request) Response { return Response{Status: 200} }
	cases := []struct {
		name      string
		change    func(*Config)
		wantField string
	}{
		{"negative max sessions", func(c *Config) { c.MaxSessions = -1 }, "Config.MaxSessions"},
		{"session without max sessions", func(c *Config) {
			c.MaxSessions = 0
			c.Routes = []Route{{Method: methodGet, Path: sessionPath, Session: echoSession}}
		}, "Config.MaxSessions is 0"},
		{"session on a POST", func(c *Config) {
			c.Routes = []Route{{Method: methodPost, Path: sessionPath, Session: echoSession}}
		}, "Config.Routes[0].Session"},
		{"both handle and session", func(c *Config) {
			c.Routes = []Route{{Method: methodGet, Path: sessionPath, Handle: handle, Session: echoSession}}
		}, "Config.Routes[0].Handle and .Session are both set"},
		{"neither handle nor session", func(c *Config) {
			c.Routes = []Route{{Method: methodGet, Path: sessionPath}}
		}, "Config.Routes[0].Handle and .Session are both nil"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := valid
			tc.change(&config)
			d := newTestDeps(newPipeListener(), newFakeClock())
			isListenCalled := false
			d.listen = func(string, string) (net.Listener, error) {
				isListenCalled = true
				return nil, errors.New("listen must not be called")
			}

			_, err := serve(context.Background(), config, d)

			if err == nil || !strings.Contains(err.Error(), tc.wantField) {
				t.Errorf("error = %v, want one naming %s", err, tc.wantField)
			}
			if isListenCalled {
				t.Error("listen was called for an invalid config")
			}
		})
	}
}
