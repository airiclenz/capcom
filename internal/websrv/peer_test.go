package websrv

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/proc"
)

// testPort is the port of the pipe listener's fixed address.
const testPort = 53817

// testHost is the Host a test request sends by default: the server's own address.
var testHost = "127.0.0.1:" + strconv.Itoa(testPort)

// testWait bounds how long a test waits for the server to reach a state, so a broken server
// fails the test instead of hanging it. Nothing ever sleeps for it.
const testWait = 10 * time.Second

// tokenSource is the random source of every test server, so its token is known.
var tokenSource = bytes.Repeat([]byte{0x2a}, tokenBytes)

// testToken is the token a test server draws from tokenSource.
var testToken = base64.RawURLEncoding.EncodeToString(tokenSource)

// selfProcess is this test process as the test process table holds it.
var selfProcess = proc.Process{PID: os.Getpid(), Started: "self-stamp"}

// otherProcess is another live process in the test process table: the server of a live record.
var otherProcess = proc.Process{PID: 4242, Started: "other-stamp"}

// pipeListener is a net.Listener over net.Pipe with a fixed address: dial hands Accept the
// server's end of a fresh pipe. No port is ever bound.
type pipeListener struct {
	accepted  chan net.Conn
	closed    chan struct{}
	closeOnce sync.Once
}

// newPipeListener returns an open pipe listener.
func newPipeListener() *pipeListener {
	return &pipeListener{accepted: make(chan net.Conn), closed: make(chan struct{})}
}

// Accept returns the server's end of the next dialled pipe, or net.ErrClosed once closed.
func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case server := <-l.accepted:
		return server, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

// Close closes the listener; a second close is no error.
func (l *pipeListener) Close() error {
	l.closeOnce.Do(func() { close(l.closed) })
	return nil
}

// Addr is the fixed address 127.0.0.1:testPort.
func (l *pipeListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: testPort}
}

// isClosed reports whether the listener was closed.
func (l *pipeListener) isClosed() bool {
	select {
	case <-l.closed:
		return true
	default:
		return false
	}
}

// dial connects a client to the listener and returns the client's end.
func (l *pipeListener) dial(t *testing.T) net.Conn {
	t.Helper()
	server, client := net.Pipe()
	select {
	case l.accepted <- server:
		return client
	case <-l.closed:
		t.Fatal("dial: the listener is closed")
	case <-time.After(testWait):
		t.Fatal("dial: the server accepts nothing")
	}
	return nil
}

// fakeClock stands in for time.After over a virtual time that starts at 0: a channel it hands
// out delivers only when the test fires its duration, or advances the time to its deadline.
type fakeClock struct {
	mu sync.Mutex
	// now is the virtual time, moved only by advance.
	now     time.Duration
	pending []fakeTimer
	// armed holds, per duration, the deadline of every channel handed out for it, in order.
	armed map[time.Duration][]time.Duration
	// requested receives each duration asked for, without blocking the asker.
	requested chan time.Duration
}

// fakeTimer is one channel the clock handed out and has not yet delivered.
type fakeTimer struct {
	duration, deadline time.Duration
	fired              chan time.Time
}

// newFakeClock returns a clock at time 0 with nothing pending.
func newFakeClock() *fakeClock {
	return &fakeClock{armed: make(map[time.Duration][]time.Duration), requested: make(chan time.Duration, 64)}
}

// after returns a channel that delivers when the test fires duration, or advances the time by
// duration from now.
func (c *fakeClock) after(duration time.Duration) <-chan time.Time {
	fired := make(chan time.Time, 1)
	c.mu.Lock()
	deadline := c.now + duration
	c.pending = append(c.pending, fakeTimer{duration: duration, deadline: deadline, fired: fired})
	c.armed[duration] = append(c.armed[duration], deadline)
	c.mu.Unlock()
	select {
	case c.requested <- duration:
	default:
	}
	return fired
}

// deliver delivers and drops every pending channel that matches, and returns how many it
// delivered.
func (c *fakeClock) deliver(matches func(fakeTimer) bool) int {
	c.mu.Lock()
	var due []fakeTimer
	kept := c.pending[:0]
	for _, timer := range c.pending {
		if matches(timer) {
			due = append(due, timer)
		} else {
			kept = append(kept, timer)
		}
	}
	c.pending = kept
	c.mu.Unlock()
	for _, timer := range due {
		timer.fired <- time.Time{}
	}
	return len(due)
}

// fire delivers every channel handed out for duration, waiting for one to be asked for first.
// It leaves the virtual time where it is.
func (c *fakeClock) fire(t *testing.T, duration time.Duration) {
	t.Helper()
	deadline := time.After(testWait)
	for c.deliver(func(timer fakeTimer) bool { return timer.duration == duration }) == 0 {
		select {
		case <-c.requested:
		case <-deadline:
			t.Fatalf("fire: nothing waits for %s", duration)
		}
	}
}

// advance moves the virtual time on by delta and delivers every channel whose deadline it
// reached; it returns how many it delivered.
func (c *fakeClock) advance(delta time.Duration) int {
	c.mu.Lock()
	c.now += delta
	now := c.now
	c.mu.Unlock()
	return c.deliver(func(timer fakeTimer) bool { return timer.deadline <= now })
}

// waitArmed waits until at least count channels were handed out for duration and returns their
// deadlines, in the order they were handed out.
func (c *fakeClock) waitArmed(t *testing.T, duration time.Duration, count int) []time.Duration {
	t.Helper()
	deadline := time.After(testWait)
	for {
		c.mu.Lock()
		armed := append([]time.Duration(nil), c.armed[duration]...)
		c.mu.Unlock()
		if len(armed) >= count {
			return armed
		}
		select {
		case <-c.requested:
		case <-deadline:
			t.Fatalf("waitArmed: %d channels handed out for %s, want %d", len(armed), duration, count)
		}
	}
}

// newTestDeps returns deps over listener and clock: this process and otherProcess in the
// process table, tokenSource as the random source.
func newTestDeps(listener *pipeListener, clock *fakeClock) deps {
	return deps{
		after:  clock.after,
		listen: func(string, string) (net.Listener, error) { return listener, nil },
		lookup: processTable(selfProcess, otherProcess),
		random: bytes.NewReader(tokenSource),
	}
}

// serveResult is what serve returned.
type serveResult struct {
	exit Exit
	err  error
}

// testServer is a server running in the background over a pipe listener.
type testServer struct {
	t        *testing.T
	listener *pipeListener
	clock    *fakeClock
	instance Instance
	config   Config
	cancel   context.CancelFunc
	done     chan serveResult
	stopOnce sync.Once
	result   serveResult
}

// startServer runs serve with config over a pipe listener and returns once it announced. An
// empty RecordPath becomes a fresh temp file, a zero Idle a minute. The server is stopped when
// the test ends.
func startServer(t *testing.T, config Config) *testServer {
	t.Helper()
	return startServerWithLookup(t, config, nil)
}

// startServerWithLookup is startServer with lookup as the process table; nil is newTestDeps'
// own.
func startServerWithLookup(t *testing.T, config Config, lookup lookupFunc) *testServer {
	t.Helper()
	if config.RecordPath == "" {
		config.RecordPath = filepath.Join(t.TempDir(), "ui-web.json")
	}
	if config.Idle == 0 {
		config.Idle = time.Minute
	}
	announced := make(chan Instance, 1)
	config.Announce = func(instance Instance) { announced <- instance }
	ctx, cancel := context.WithCancel(context.Background())
	s := &testServer{t: t, listener: newPipeListener(), clock: newFakeClock(), config: config, cancel: cancel, done: make(chan serveResult, 1)}
	d := newTestDeps(s.listener, s.clock)
	if lookup != nil {
		d.lookup = lookup
	}
	go func() {
		exit, err := serve(ctx, config, d)
		s.done <- serveResult{exit, err}
	}()
	t.Cleanup(func() { s.stop() })

	select {
	case s.instance = <-announced:
	case result := <-s.done:
		t.Fatalf("serve returned before it announced: %+v, %v", result.exit, result.err)
	case <-time.After(testWait):
		t.Fatal("serve never announced")
	}
	return s
}

// stop cancels the server's ctx and returns what serve returned.
func (s *testServer) stop() serveResult {
	s.cancel()
	return s.wait()
}

// wait returns what serve returned, without cancelling it.
func (s *testServer) wait() serveResult {
	s.stopOnce.Do(func() {
		select {
		case s.result = <-s.done:
		case <-time.After(testWait):
			s.t.Fatal("serve never returned")
		}
	})
	return s.result
}

// send writes raw on a new connection and returns everything the server answered before it
// closed the connection.
func (s *testServer) send(raw string) testResponse {
	s.t.Helper()
	client := s.listener.dial(s.t)
	defer client.Close()
	// The server may stop reading early (a refused request); the write then fails, which is fine.
	go func() { _, _ = io.WriteString(client, raw) }()
	if err := client.SetReadDeadline(time.Now().Add(testWait)); err != nil {
		s.t.Fatalf("SetReadDeadline: %v", err)
	}
	reply, err := io.ReadAll(client)
	if err != nil {
		s.t.Fatalf("reading the reply to %q: %v", raw, err)
	}
	return parseTestResponse(s.t, string(reply))
}

// request renders a request with the given Host and extra field lines ("Name: value") and no
// body.
func request(method, target, host string, fields ...string) string {
	var raw strings.Builder
	raw.WriteString(method + " " + target + " HTTP/1.1\r\nHost: " + host + "\r\n")
	for _, field := range fields {
		raw.WriteString(field + "\r\n")
	}
	raw.WriteString("\r\n")
	return raw.String()
}

// cookieField is the Cookie field line carrying the test server's cookie.
func cookieField() string {
	return "Cookie: capcom_" + strconv.Itoa(testPort) + "=" + testToken
}

// testResponse is a parsed reply; empty when the server answered nothing.
type testResponse struct {
	status int
	header map[string]string
	body   string
}

// parseTestResponse parses one HTTP/1.1 response as the server writes it; "" is the empty
// response.
func parseTestResponse(t *testing.T, raw string) testResponse {
	t.Helper()
	if raw == "" {
		return testResponse{}
	}
	head, body, isComplete := strings.Cut(raw, "\r\n\r\n")
	if !isComplete {
		t.Fatalf("reply %q has no end of header", raw)
	}
	lines := strings.Split(head, "\r\n")
	statusFields := strings.SplitN(lines[0], " ", 3)
	if len(statusFields) < 2 || statusFields[0] != httpVersion {
		t.Fatalf("reply status line %q", lines[0])
	}
	status, err := strconv.Atoi(statusFields[1])
	if err != nil {
		t.Fatalf("reply status line %q: %v", lines[0], err)
	}
	response := testResponse{status: status, header: make(map[string]string), body: body}
	for _, line := range lines[1:] {
		name, value, _ := strings.Cut(line, ": ")
		response.header[name] = value
	}
	return response
}

// okRoute is a route whose handler answers 200 with body.
func okRoute(method, path, body string) Route {
	return Route{Method: method, Path: path, Handle: func(context.Context, *Request) Response {
		return Response{Status: 200, ContentType: "text/plain", Body: []byte(body)}
	}}
}

// testWebsocketKey is the Sec-WebSocket-Key every test upgrade sends: RFC 6455 section 1.3's.
const testWebsocketKey = "dGhlIHNhbXBsZSBub25jZQ=="

// originField is the Origin field line of a page served by the test server under testHost.
func originField() string {
	return "Origin: http://" + testHost
}

// upgradeFields are the field lines of a websocket upgrade, without authentication or Origin.
func upgradeFields() []string {
	return []string{
		"Upgrade: websocket",
		"Connection: Upgrade",
		"Sec-WebSocket-Version: 13",
		"Sec-WebSocket-Key: " + testWebsocketKey,
	}
}

// testPeer is the client end of a websocket session with the test server.
type testPeer struct {
	t      *testing.T
	conn   net.Conn
	reader *bufio.Reader
}

// openSession sends an upgrade for path with the given authentication and Origin field lines,
// reads the server's 101 and returns the session's client end. It fails the test on any other
// answer. The connection is closed when the test ends.
func (s *testServer) openSession(path string, fields ...string) *testPeer {
	s.t.Helper()
	client := s.listener.dial(s.t)
	s.t.Cleanup(func() { _ = client.Close() }) // the server may have closed it already
	if err := client.SetDeadline(time.Now().Add(testWait)); err != nil {
		s.t.Fatalf("SetDeadline: %v", err)
	}
	raw := request(methodGet, path, testHost, append(upgradeFields(), fields...)...)
	// A net.Pipe write waits for the server to read; the server reads the whole head at once.
	go func() { _, _ = io.WriteString(client, raw) }()

	reader := bufio.NewReader(client)
	var head strings.Builder
	for !strings.HasSuffix(head.String(), "\r\n\r\n") {
		line, err := reader.ReadString('\n')
		if err != nil {
			s.t.Fatalf("reading the answer to the upgrade of %s: %v (so far %q)", path, err, head.String())
		}
		head.WriteString(line)
	}
	if !strings.HasPrefix(head.String(), "HTTP/1.1 101 ") {
		s.t.Fatalf("upgrade of %s answered %q, want 101", path, head.String())
	}
	if want := "Sec-WebSocket-Accept: " + acceptKey(testWebsocketKey) + "\r\n"; !strings.Contains(head.String(), want) {
		s.t.Fatalf("upgrade answer %q lacks %q", head.String(), want)
	}
	return &testPeer{t: s.t, conn: client, reader: reader}
}

// send writes one masked client frame with first as its first byte and payload.
func (p *testPeer) send(first byte, payload []byte) {
	p.t.Helper()
	if _, err := p.conn.Write(maskedFrame(p.t, first, payload)); err != nil {
		p.t.Fatalf("send a client frame: %v", err)
	}
}

// readFrame reads one server frame, failing the test on an error.
func (p *testPeer) readFrame() frame {
	p.t.Helper()
	return mustReadServerFrame(p.t, p.reader)
}

// readClose reads one server frame, which must be a close frame, and returns its code and
// reason.
func (p *testPeer) readClose() (int, string) {
	p.t.Helper()
	received := p.readFrame()
	return closeCodeOf(p.t, received), string(received.payload[closeCodeBytes:])
}

// answerClose sends the client's close frame that answers the server's, echoing code.
func (p *testPeer) answerClose(code int) {
	p.t.Helper()
	p.send(frameHeaderFinalBit|opClose, closePayload(code, ""))
}
