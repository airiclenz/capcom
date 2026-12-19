package websrv_test

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/websrv"
)

// callEchoPath is the echo route of the Call tests; its space checks that the path is escaped
// on the way out and decoded on the way in.
const callEchoPath = "/echo/a b"

// blockPath is the route whose handler blocks until its ctx ends.
const blockPath = "/block"

// callWait bounds how long a Call test waits for a call that should end on its own.
const callWait = 300 * time.Millisecond

// wrongToken is a well-formed token no test server holds.
const wrongToken = "d3JvbmctdG9rZW4"

// callToken is the token the addresses of raw servers and parse tests carry.
const callToken = "Y2FsbC10ZXN0LXRva2Vu"

// startBearerServer runs Serve with AuthBearer on a free loopback port with routes, and returns
// its instance once it has announced. The test's cleanup stops it.
func startBearerServer(t *testing.T, routes ...websrv.Route) websrv.Instance {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	announced := make(chan websrv.Instance, 1)
	config := websrv.Config{
		RecordPath: filepath.Join(t.TempDir(), "board.json"),
		Auth:       websrv.AuthBearer,
		Idle:       smokeIdle,
		Routes:     routes,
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
		case <-time.After(smokeWait):
			t.Errorf("Serve did not return within %s", smokeWait)
		}
	})

	select {
	case instance := <-announced:
		return instance
	case err := <-done:
		t.Fatalf("Serve ended before announcing: %v", err)
	case <-time.After(smokeWait):
		t.Fatalf("Serve did not announce within %s", smokeWait)
	}
	return websrv.Instance{}
}

// echoRequest answers with the request it got, one part per line: method, path, encoded query
// and body.
func echoRequest(_ context.Context, request *websrv.Request) websrv.Response {
	echo := strings.Join([]string{request.Method, request.Path, request.Query.Encode(), string(request.Body)}, "\n")
	return websrv.Response{Status: http.StatusOK, ContentType: "text/plain", Body: []byte(echo)}
}

// blockUntilDone answers only once its ctx ends.
func blockUntilDone(ctx context.Context, _ *websrv.Request) websrv.Response {
	<-ctx.Done()
	return websrv.Response{Status: http.StatusOK}
}

// echoRoutes are the GET and POST echo routes and the blocking route.
func echoRoutes() []websrv.Route {
	return []websrv.Route{
		{Method: http.MethodGet, Path: callEchoPath, Handle: echoRequest},
		{Method: http.MethodPost, Path: callEchoPath, MaxBody: 1024, Handle: echoRequest},
		{Method: http.MethodGet, Path: blockPath, Handle: blockUntilDone},
	}
}

// assertNoToken fails the test when err's text holds token.
func assertNoToken(t *testing.T, err error, token string) {
	t.Helper()
	if err != nil && strings.Contains(err.Error(), token) {
		t.Fatalf("error %q holds the token", err)
	}
}

// freeAddress returns a loopback host:port nothing listens on: one a listener held and closed.
func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}
	return address
}

// startRawServer listens on a free loopback port and answers every connection with
// handle, then closes it. It returns the address of the listener, which the test's cleanup
// closes.
func startRawServer(t *testing.T, handle func(net.Conn)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() }) // ends the accept loop; its error is moot
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			handle(conn)
			_ = conn.Close() // the handler is done with it; a close error is moot
		}
	}()
	return listener.Addr().String()
}

// replyWith returns a raw handler that reads a request head and writes raw as the reply.
func replyWith(raw string) func(net.Conn) {
	return func(conn net.Conn) {
		reader := bufio.NewReader(conn)
		for {
			line, err := reader.ReadString('\n')
			if err != nil || line == "\r\n" {
				break
			}
		}
		_, _ = conn.Write([]byte(raw)) // a failed write shows as the test's failed Call
	}
}

// addressOf is the printed address of a server at hostPort holding token.
func addressOf(hostPort, token string) string {
	return websrv.Instance{Addr: hostPort, Token: token}.URL()
}

func TestCall_EchoRoute_RoundTripsTheRequest(t *testing.T) {
	instance := startBearerServer(t, echoRoutes()...)

	for _, tc := range []struct {
		name    string
		request websrv.Request
	}{
		{"a GET with a query", websrv.Request{
			Method: http.MethodGet, Path: callEchoPath,
			Query: url.Values{"after": {"7"}, "as": {"agent one"}},
		}},
		{"a POST with a body", websrv.Request{
			Method: http.MethodPost, Path: callEchoPath,
			Body: []byte("hello\r\nboard"),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response, err := websrv.Call(context.Background(), instance.URL(), tc.request)

			if err != nil {
				t.Fatalf("Call: %v", err)
			}
			want := strings.Join([]string{tc.request.Method, tc.request.Path, tc.request.Query.Encode(), string(tc.request.Body)}, "\n")
			if response.Status != http.StatusOK || response.ContentType != "text/plain" || string(response.Body) != want {
				t.Fatalf("Call = %d %q %q; want 200 text/plain %q", response.Status, response.ContentType, response.Body, want)
			}
		})
	}
}

func TestCall_WrongToken_Answers401(t *testing.T) {
	instance := startBearerServer(t, echoRoutes()...)

	response, err := websrv.Call(context.Background(), addressOf(instance.Addr, wrongToken), websrv.Request{Method: http.MethodGet, Path: callEchoPath})

	if err != nil {
		t.Fatalf("Call: %v; want a 401 reply", err)
	}
	if response.Status != http.StatusUnauthorized {
		t.Fatalf("Call status = %d; want 401", response.Status)
	}
}

func TestCall_HandlerBlockedPastContext_ReturnsContextError(t *testing.T) {
	instance := startBearerServer(t, echoRoutes()...)
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()

	_, err := websrv.Call(ctx, instance.URL(), websrv.Request{Method: http.MethodGet, Path: blockPath})

	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, websrv.ErrGone) {
		t.Fatalf("Call = %v; want the ctx deadline, not ErrGone", err)
	}
	assertNoToken(t, err, instance.Token)
	if !strings.Contains(err.Error(), instance.Addr) {
		t.Fatalf("error %q does not name %s", err, instance.Addr)
	}
}

func TestCall_NothingAnswers_ErrGone(t *testing.T) {
	for _, tc := range []struct {
		name     string
		hostPort func(t *testing.T) string
	}{
		{"no listener", freeAddress},
		{"a listener that closes without replying", func(t *testing.T) string {
			return startRawServer(t, func(net.Conn) {})
		}},
		{"a reply cut short in its status line", func(t *testing.T) string {
			return startRawServer(t, replyWith("HTTP/1.1 200"))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hostPort := tc.hostPort(t)
			ctx, cancel := context.WithTimeout(context.Background(), smokeWait)
			defer cancel()

			_, err := websrv.Call(ctx, addressOf(hostPort, callToken), websrv.Request{Method: http.MethodGet, Path: "/"})

			if !errors.Is(err, websrv.ErrGone) {
				t.Fatalf("Call = %v; want ErrGone", err)
			}
			assertNoToken(t, err, callToken)
		})
	}
}

func TestCall_BadReply_IsAnErrorButNotErrGone(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reply string
	}{
		{"a declared body over the cap", "HTTP/1.1 200 OK\r\nContent-Length: 4194305\r\n\r\n"},
		{"a status line of another protocol", "SSH-2.0-OpenSSH\r\n\r\n"},
		{"a status without three digits", "HTTP/1.1 20 OK\r\n\r\n"},
		{"a reply cut short in its header block", "HTTP/1.1 200 OK\r\nContent-Le"},
		{"a body shorter than declared", "HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\nshort"},
		{"chunked encoding", "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hostPort := startRawServer(t, replyWith(tc.reply))
			ctx, cancel := context.WithTimeout(context.Background(), smokeWait)
			defer cancel()

			_, err := websrv.Call(ctx, addressOf(hostPort, callToken), websrv.Request{Method: http.MethodGet, Path: "/"})

			if err == nil || errors.Is(err, websrv.ErrGone) {
				t.Fatalf("Call = %v; want an error that is not ErrGone", err)
			}
			assertNoToken(t, err, callToken)
		})
	}
}

func TestCall_ReplyWithoutLength_ReadsToEOF(t *testing.T) {
	hostPort := startRawServer(t, replyWith("HTTP/1.1 404 \r\nContent-Encoding: gzip\r\n\r\nto the end"))

	response, err := websrv.Call(context.Background(), addressOf(hostPort, callToken), websrv.Request{Method: http.MethodGet, Path: "/"})

	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if response.Status != http.StatusNotFound || !response.IsGzip || string(response.Body) != "to the end" {
		t.Fatalf("Call = %+v; want 404, gzip, body %q", response, "to the end")
	}
}

func TestParseAddress_ReadsThePrintedAddress(t *testing.T) {
	for _, tc := range []struct {
		name         string
		address      string
		wantHostPort string
	}{
		{"an IPv4 address", addressOf("127.0.0.1:4000", callToken), "127.0.0.1:4000"},
		{"an IPv6 address", addressOf("[::1]:4000", callToken), "[::1]:4000"},
		{"no path", "http://localhost:4000?t=" + callToken, "localhost:4000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hostPort, token, err := websrv.ParseAddress(tc.address)

			if err != nil || hostPort != tc.wantHostPort || token != callToken {
				t.Fatalf("ParseAddress = %q, %q, %v; want %q and the token", hostPort, token, err, tc.wantHostPort)
			}
		})
	}
}

func TestParseAddress_RefusesWithoutNamingTheToken(t *testing.T) {
	for _, tc := range []struct {
		name    string
		address string
	}{
		{"no token", "http://127.0.0.1:4000/"},
		{"an empty token", "http://127.0.0.1:4000/?t="},
		{"no port", "http://127.0.0.1/?t=" + callToken},
		{"no host", "http://:4000/?t=" + callToken},
		{"a bad scheme", "https://127.0.0.1:4000/?t=" + callToken},
		{"user info", "http://" + callToken + "@127.0.0.1:4000/?t=" + callToken},
		{"another path", "http://127.0.0.1:4000/" + callToken + "?t=" + callToken},
		{"a token with a line break", "http://127.0.0.1:4000/?t=" + callToken + "%0D%0AX:%20y"},
		{"no URL", "http://[::1/?t=" + callToken},
		{"a malformed query", "http://127.0.0.1:4000/?t=" + callToken + "%zz"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := websrv.ParseAddress(tc.address)

			if err == nil {
				t.Fatalf("ParseAddress(%q) = nil error; want a refusal", tc.address)
			}
			assertNoToken(t, err, callToken)
		})
	}
}

func TestSwapDial_ReplacesAndCountsEveryDial(t *testing.T) {
	instance := startBearerServer(t, echoRoutes()...)
	request := websrv.Request{Method: http.MethodGet, Path: callEchoPath}
	dials := 0
	restore := websrv.SwapDial(func(ctx context.Context, network, address string) (net.Conn, error) {
		dials++
		return (&net.Dialer{}).DialContext(ctx, network, address)
	})

	_, err := websrv.Call(context.Background(), instance.URL(), request)
	_, badErr := websrv.Call(context.Background(), instance.URL(), websrv.Request{Method: "NO GOOD", Path: callEchoPath})
	restore()
	_, restoredErr := websrv.Call(context.Background(), instance.URL(), request)

	if err != nil || restoredErr != nil {
		t.Fatalf("Call = %v, then %v after restore; want nil both times", err, restoredErr)
	}
	if badErr == nil {
		t.Fatal("Call with a bad method = nil error; want a refusal")
	}
	if dials != 1 {
		t.Fatalf("swapped dial ran %d times; want 1 (none for a bad request, none after restore)", dials)
	}
}

func TestSwapDial_FailingDial_ErrGone(t *testing.T) {
	refused := errors.New("refused by the test")
	restore := websrv.SwapDial(func(context.Context, string, string) (net.Conn, error) {
		return nil, refused
	})
	defer restore()

	_, err := websrv.Call(context.Background(), addressOf("127.0.0.1:4000", callToken), websrv.Request{Method: http.MethodGet, Path: "/"})

	if !errors.Is(err, websrv.ErrGone) || !errors.Is(err, refused) {
		t.Fatalf("Call = %v; want ErrGone wrapping the dial's error", err)
	}
}
