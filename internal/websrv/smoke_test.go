package websrv_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/proc"
	"github.com/airiclenz/capcom/internal/websrv"
	"github.com/airiclenz/capcom/internal/websrv/websrvtest"
)

// anchorChildVariable, set to any value, makes the test binary run as the anchor child in place
// of the tests: it reads stdin until EOF and exits, so it lives until the test kills it.
const anchorChildVariable = "CAPCOM_WEBSRV_ANCHOR_CHILD"

// smokeWait bounds how long a smoke test waits for the server to reach a state, so a broken
// server fails the test instead of hanging it.
const smokeWait = 10 * time.Second

// smokeIdle is long enough that no smoke server ends idle while its test runs.
const smokeIdle = time.Hour

// The smoke server's routes and what its page answers.
const (
	pagePath = "/"
	echoPath = "/echo"
	pageBody = "the smoke page"
)

// TestMain runs the tests, or, re-executed by startAnchorChild with anchorChildVariable set, the
// anchor child.
func TestMain(m *testing.M) {
	if os.Getenv(anchorChildVariable) != "" {
		// Reading stdin to EOF keeps the child alive until the test kills it; the copy's error
		// only means stdin went away, which ends the child as EOF would.
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// smokeServer is one Serve on a real loopback port, run by the test that started it.
type smokeServer struct {
	instance   websrv.Instance
	recordPath string
	cancel     context.CancelFunc
	done       chan struct{}
	exit       websrv.Exit
	err        error
}

// startSmokeServer runs Serve with AuthCookie, a page at pagePath and an echo session at
// echoPath, anchored to anchor when it is not nil, and returns once it has announced. The test's
// cleanup stops it.
func startSmokeServer(t *testing.T, anchor *proc.Process) *smokeServer {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	server := &smokeServer{
		recordPath: filepath.Join(t.TempDir(), "ui-web.json"),
		cancel:     cancel,
		done:       make(chan struct{}),
	}
	announced := make(chan websrv.Instance, 1)
	config := websrv.Config{
		RecordPath:  server.recordPath,
		Auth:        websrv.AuthCookie,
		Idle:        smokeIdle,
		Anchor:      anchor,
		MaxSessions: 1,
		Routes: []websrv.Route{
			{Method: http.MethodGet, Path: pagePath, Handle: servePage},
			{Method: http.MethodGet, Path: echoPath, Session: echoSession},
		},
		Announce: func(instance websrv.Instance) { announced <- instance },
	}
	go func() {
		defer close(server.done)
		server.exit, server.err = websrv.Serve(ctx, config)
	}()
	t.Cleanup(func() {
		cancel()
		server.wait(t)
	})

	select {
	case server.instance = <-announced:
	case <-server.done:
		t.Fatalf("Serve ended before announcing: %+v, %v", server.exit, server.err)
	case <-time.After(smokeWait):
		t.Fatalf("Serve did not announce within %s", smokeWait)
	}
	return server
}

// servePage answers the page route.
func servePage(context.Context, *websrv.Request) websrv.Response {
	return websrv.Response{Status: http.StatusOK, ContentType: "text/plain", Body: []byte(pageBody)}
}

// echoSession sends each message back until the session ends.
func echoSession(_ context.Context, conn *websrv.Conn) {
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

// wait returns how Serve ended, failing the test when it has not ended within smokeWait.
func (s *smokeServer) wait(t *testing.T) (websrv.Exit, error) {
	t.Helper()
	select {
	case <-s.done:
		return s.exit, s.err
	case <-time.After(smokeWait):
		t.Fatalf("Serve did not return within %s", smokeWait)
		return websrv.Exit{}, nil
	}
}

// assertRunning fails the test when Serve has already returned.
func (s *smokeServer) assertRunning(t *testing.T) {
	t.Helper()
	select {
	case <-s.done:
		t.Fatalf("Serve returned early: %+v, %v", s.exit, s.err)
	default:
	}
}

// serverURL is the server's address with path and no token.
func (s *smokeServer) serverURL(path string) string {
	return "http://" + s.instance.Addr + path
}

func TestServe_RealPort_Smoke(t *testing.T) {
	server := startSmokeServer(t, nil)

	t.Run("token URL loads through net/http with a cookie jar", func(t *testing.T) {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatalf("cookie jar: %v", err)
		}
		var redirects []int
		client := &http.Client{Jar: jar, Timeout: smokeWait, CheckRedirect: func(request *http.Request, _ []*http.Request) error {
			redirects = append(redirects, request.Response.StatusCode)
			return nil
		}}

		response, err := client.Get(server.instance.URL())

		if err != nil {
			t.Fatalf("GET %s: %v", server.instance.URL(), err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close() // The body is read; closing it reports nothing to act on.
		if err != nil || len(redirects) != 1 || redirects[0] != http.StatusSeeOther ||
			response.StatusCode != http.StatusOK || string(body) != pageBody {
			t.Fatalf("redirects %v, then %d %q (%v); want [303], then 200 %q", redirects, response.StatusCode, body, err, pageBody)
		}
	})

	t.Run("record exists and Live is true", func(t *testing.T) {
		if _, err := os.Stat(server.recordPath); err != nil {
			t.Fatalf("record: %v", err)
		}

		instance, isLive, err := websrv.Live(server.recordPath)

		if err != nil || !isLive || instance != server.instance {
			t.Fatalf("Live = %+v, %v, %v; want %+v, true", instance, isLive, err, server.instance)
		}
	})

	t.Run("no token is 401", func(t *testing.T) {
		assertStatus(t, newRequest(t, server.serverURL(pagePath), ""), http.StatusUnauthorized)
	})

	t.Run("foreign Host is 403", func(t *testing.T) {
		assertStatus(t, newRequest(t, server.serverURL(pagePath), "example.com"), http.StatusForbidden)
	})

	t.Run("echo session", func(t *testing.T) {
		client, err := websrvtest.Dial(server.instance.URL(), echoPath)
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		t.Cleanup(func() {
			if err := client.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
		})

		assertEcho(t, client, []byte("hello"), true)
		assertEcho(t, client, []byte{0, 1, 2}, false)
	})

	t.Run("foreign Origin is 403", func(t *testing.T) {
		cookie := loadCookie(t, server)
		raw := "GET " + echoPath + " HTTP/1.1\r\nHost: " + server.instance.Addr + "\r\nCookie: " + cookie +
			"\r\nOrigin: http://evil.example\r\nUpgrade: websocket\r\nConnection: Upgrade" +
			"\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n"

		response, err := websrvtest.Send(server.instance.Addr, raw)

		if err != nil || response.Status != http.StatusForbidden {
			t.Fatalf("upgrade with a foreign Origin = %d, %v; want 403", response.Status, err)
		}
	})

	server.cancel()
	exit, err := server.wait(t)

	if err != nil || exit.Reason != websrv.Stopped {
		t.Fatalf("Serve = %+v, %v; want Stopped", exit, err)
	}
	if _, err := os.Stat(server.recordPath); !os.IsNotExist(err) {
		t.Errorf("record after the stop: %v; want it removed", err)
	}
	if conn, err := net.DialTimeout("tcp", server.instance.Addr, smokeWait); err == nil {
		_ = conn.Close() // The dial itself is the failure being reported.
		t.Errorf("dial %s after the stop succeeded; want the port closed", server.instance.Addr)
	}
}

func TestServe_RealPortAnchorKilled_AnchorGone(t *testing.T) {
	child := startAnchorChild(t)
	anchor, isFound := proc.Lookup(child.Process.Pid)
	if !isFound {
		t.Fatalf("the anchor child (PID %d) is not in the process table", child.Process.Pid)
	}
	server := startSmokeServer(t, &anchor)
	server.assertRunning(t)

	if err := child.Process.Kill(); err != nil {
		t.Fatalf("killing the anchor child: %v", err)
	}
	// The child was killed, so Wait reports that; reaping it is what matters here.
	_ = child.Wait()
	exit, err := server.wait(t)

	if err != nil || exit.Reason != websrv.AnchorGone {
		t.Fatalf("Serve = %+v, %v; want AnchorGone", exit, err)
	}
}

// startAnchorChild starts the test binary as the anchor child, blocked on a stdin the test
// holds open. The test's cleanup ends it if the test has not.
func startAnchorChild(t *testing.T) *exec.Cmd {
	t.Helper()
	child := exec.Command(os.Args[0], "-test.run=^$")
	child.Env = append(os.Environ(), anchorChildVariable+"=1")
	stdin, err := child.StdinPipe()
	if err != nil {
		t.Fatalf("anchor child stdin: %v", err)
	}
	if err := child.Start(); err != nil {
		t.Fatalf("starting the anchor child: %v", err)
	}
	t.Cleanup(func() {
		// The test normally killed and reaped the child already, so these report that; they only
		// matter when the test failed first.
		_ = stdin.Close()
		_ = child.Process.Kill()
		_ = child.Wait()
	})
	return child
}

// newRequest builds a GET of target without a cookie, sent under host when host is not "".
func newRequest(t *testing.T, target, host string) *http.Request {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		t.Fatalf("request %s: %v", target, err)
	}
	if host != "" {
		request.Host = host
	}
	return request
}

// assertStatus sends request without following redirects and fails the test unless the reply
// has status want.
func assertStatus(t *testing.T, request *http.Request, want int) {
	t.Helper()
	client := &http.Client{Timeout: smokeWait, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	response, err := client.Do(request)

	if err != nil {
		t.Fatalf("GET %s (Host %s): %v", request.URL, request.Host, err)
	}
	_ = response.Body.Close() // Only the status is asserted.
	if response.StatusCode != want {
		t.Fatalf("GET %s (Host %s) = %d; want %d", request.URL, request.Host, response.StatusCode, want)
	}
}

// assertEcho writes payload and fails the test unless the same message comes back.
func assertEcho(t *testing.T, client *websrvtest.Client, payload []byte, isText bool) {
	t.Helper()
	if err := client.Write(payload, isText); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got, gotIsText, err := client.Read()

	if err != nil || string(got) != string(payload) || gotIsText != isText {
		t.Fatalf("echo = %q, text %v, %v; want %q, text %v", got, gotIsText, err, payload, isText)
	}
}

// loadCookie loads the token URL and returns the cookie, name=value, its 303 sets.
func loadCookie(t *testing.T, server *smokeServer) string {
	t.Helper()
	raw := "GET /?t=" + server.instance.Token + " HTTP/1.1\r\nHost: " + server.instance.Addr + "\r\n\r\n"

	response, err := websrvtest.Send(server.instance.Addr, raw)

	if err != nil || response.Status != http.StatusSeeOther {
		t.Fatalf("token URL = %d, %v; want 303", response.Status, err)
	}
	cookie, _, _ := strings.Cut(response.Get("Set-Cookie"), ";")
	return cookie
}
