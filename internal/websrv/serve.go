package websrv

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"sync"
	"time"

	"github.com/airiclenz/capcom/internal/proc"
)

// The server's bounds and timings.
const (
	// defaultListen is the address bound when Config.Listen is empty: loopback, a free port.
	defaultListen = "127.0.0.1:0"
	// tokenBytes is the token's length before base64url encoding.
	tokenBytes = 32
	// maxConnections bounds the connections served at once; more wait in the listen backlog.
	maxConnections = 64
	// requestReadTimeout bounds reading one request, head and body.
	requestReadTimeout = 10 * time.Second
	// responseWriteTimeout bounds writing one response.
	responseWriteTimeout = 10 * time.Second
	// drainTimeout bounds how long a stopping server waits for responses in flight.
	drainTimeout = 5 * time.Second
	// acceptRetryDelay is the pause after an accept that failed while the listener still stands.
	acceptRetryDelay = 100 * time.Millisecond
	// claimAttempts bounds the claims of the record: a stale record that appeared between the
	// sweep and the first claim is swept once more.
	claimAttempts = 2
)

// longAgo is a deadline already past, which makes a pending read on a connection fail at once.
var longAgo = time.Unix(1, 0)

// deps are what Serve takes from the world, so a test can stand in a clock, a listener, a
// process table and a random source.
type deps struct {
	// after delivers once after the given duration, as time.After does.
	after func(time.Duration) <-chan time.Time
	// listen binds a listener, as net.Listen does.
	listen func(network, address string) (net.Listener, error)
	// lookup reads one process, as proc.Lookup does.
	lookup lookupFunc
	// random is the token's source.
	random io.Reader
}

// Serve runs the one server of config.RecordPath in the foreground until ctx is cancelled.
//
// Order: validate config -> sweep a stale record -> bind -> take the server lock -> claim the record (exclusive create,
// mode 0600) -> Announce the record once -> accept. Each connection carries one request,
// answered in the guard order parse (400/431) -> Host (403, AuthCookie only) -> token (401) ->
// route (404/405) -> Origin on Session routes (403, AuthCookie only) -> body cap (413) ->
// handler, or for a Session route the websocket upgrade (426 without one). At most
// Config.MaxSessions sessions run at once; one more is upgraded and closed at once with 1013.
//
// It stops when ctx is cancelled (Exit{Reason: Stopped}), when Config.Idle passes with no
// authenticated request or session in flight (Idle), and when Config.Anchor, looked up every 2
// seconds, is gone or its PID carries another start stamp (AnchorGone). The idle clock starts at
// Announce, stands still while a request that passed the token guard or a session is in flight
// and starts afresh when the last one ends; a request refused at or before the token guard never
// touches it, and neither does a request or session on a route with IsQuiet. On any stop it accepts nothing more, cancels the handlers' ctx, closes each session
// with 1001, flushes the responses in flight and waits for the session handlers for up to 5
// seconds, and removes its lock file, and the record while it is still its own; it then returns the Exit naming why.
//
// When a live server already owns RecordPath, Announce is not called, nothing stays bound, and
// Serve returns Exit{Reason: AlreadyLive, Instance: <the live one>} with no error. Errors come
// only from an invalid config (naming the field), a record or lock file that cannot be read or written, this
// process missing from the process table (naming the path), a bind failure or a listener that
// dies (naming the address). No request can fail Serve.
func Serve(ctx context.Context, config Config) (Exit, error) {
	return serve(ctx, config, deps{
		after:  time.After,
		listen: net.Listen,
		lookup: proc.Lookup,
		random: rand.Reader,
	})
}

// serve is Serve with what it takes from the world given.
func serve(ctx context.Context, config Config, d deps) (Exit, error) {
	if err := config.validate(); err != nil {
		return Exit{}, err
	}
	holder, isLive, err := live(config.RecordPath, d.lookup)
	if err != nil {
		return Exit{}, fmt.Errorf("websrv: reading the server record: %w", err)
	}
	if isLive {
		return Exit{Reason: AlreadyLive, Instance: holder}, nil
	}
	self, isFound := d.lookup(os.Getpid())
	if !isFound {
		return Exit{}, fmt.Errorf("websrv: %s: this process (PID %d) is not in the process table, so the record would read as stale", config.RecordPath, os.Getpid())
	}
	token, err := newToken(d.random, config.RecordPath)
	if err != nil {
		return Exit{}, err
	}

	address := config.Listen
	if address == "" {
		address = defaultListen
	}
	listener, err := d.listen("tcp", address)
	if err != nil {
		return Exit{}, fmt.Errorf("websrv: listen on %s: %w", address, err)
	}
	lock, err := takeServerLock(config.RecordPath)
	if err != nil {
		_ = listener.Close() // nobody used it; the lock's failure is what to report
		return Exit{}, fmt.Errorf("websrv: locking the server record: %w", err)
	}
	instance := Instance{PID: self.PID, Started: self.Started, Addr: listener.Addr().String(), Token: token, Lock: lock.name()}
	exit, g, err := claimRecord(config, instance, d.lookup)
	if err != nil || exit.Reason == AlreadyLive {
		// The claim's outcome is what to report; closing a listener nobody used leaves nothing
		// to act on.
		_ = listener.Close()
		return exit, errors.Join(err, lock.release())
	}

	g.work = newInFlight()
	watch := newLifecycle(config, g.work, d)
	if config.Announce != nil {
		config.Announce(instance)
	}
	reason, acceptErr := runUntilStopped(ctx, listener, g, watch, d)
	// The lock file goes first: a record left without one still reads as stale.
	releaseErr := errors.Join(lock.release(), release(config.RecordPath, token))
	return Exit{Reason: reason, Instance: instance}, errors.Join(acceptErr, releaseErr)
}

// runUntilStopped serves listener through g until ctx is cancelled or watch ends the server of
// its own accord, and returns why it stopped: Stopped, Idle or AnchorGone. Either way the stop
// runs acceptUntilStopped's sequence. The error is acceptUntilStopped's.
func runUntilStopped(ctx context.Context, listener net.Listener, g guard, watch *lifecycle, d deps) (Reason, error) {
	serveCtx, stopServing := context.WithCancel(ctx)
	defer stopServing()
	watched := make(chan Reason, 1)
	go func() {
		reason := watch.run(serveCtx)
		stopServing()
		watched <- reason
	}()
	acceptErr := acceptUntilStopped(serveCtx, listener, g, d)
	stopServing()
	return <-watched, acceptErr
}

// claimRecord claims config.RecordPath for instance and returns the guard of the server it
// makes. When another record holds the path it reads that record again: a live one is returned
// as an AlreadyLive exit, a stale one is swept and the claim tried once more.
func claimRecord(config Config, instance Instance, lookup lookupFunc) (Exit, guard, error) {
	g, err := newGuard(config, instance.Addr, instance.Token)
	if err != nil {
		return Exit{}, guard{}, err
	}
	for attempt := 1; ; attempt++ {
		err := claim(config.RecordPath, instance)
		if err == nil {
			return Exit{}, g, nil
		}
		if !errors.Is(err, fs.ErrExist) || attempt == claimAttempts {
			return Exit{}, guard{}, fmt.Errorf("websrv: claiming the server record: %w", err)
		}
		holder, isLive, err := live(config.RecordPath, lookup)
		if err != nil {
			return Exit{}, guard{}, fmt.Errorf("websrv: reading the server record: %w", err)
		}
		if isLive {
			return Exit{Reason: AlreadyLive, Instance: holder}, guard{}, nil
		}
	}
}

// newToken reads tokenBytes from random and encodes them base64url without padding, so the
// token stands as it is in a query, a cookie and a header. recordPath names the server in the
// error.
func newToken(random io.Reader, recordPath string) (string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := io.ReadFull(random, raw); err != nil {
		return "", fmt.Errorf("websrv: %s: generating the token: %w", recordPath, err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// acceptUntilStopped serves the connections listener accepts, at most maxConnections at once,
// each through g, until ctx is cancelled. Then it closes listener, cuts short every request
// still being read and waits up to drainTimeout for the responses in flight; a connection still
// open after that is closed. A handler that ignores its ctx keeps running past the return. The
// error is a listener that died while ctx was alive, naming its address.
func acceptUntilStopped(ctx context.Context, listener net.Listener, g guard, d deps) error {
	stopListening := context.AfterFunc(ctx, func() {
		_ = listener.Close() // closing is how a blocked Accept is ended; its error is moot
	})
	defer stopListening()
	hardStopCtx, hardStop := context.WithCancel(context.Background())
	defer hardStop()

	var acceptErr error
	var connections sync.WaitGroup
	slots := make(chan struct{}, maxConnections)
	for acceptErr == nil && ctx.Err() == nil {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			continue
		}
		netConn, err := listener.Accept()
		if err != nil {
			<-slots
			acceptErr = pauseAfterAcceptError(ctx, err, listener.Addr(), d)
			continue
		}
		connections.Go(func() {
			defer func() { <-slots }()
			serveConnection(ctx, hardStopCtx, netConn, g)
		})
	}
	_ = listener.Close() // already closed on a stop; a second close's error is moot

	drained := make(chan struct{})
	go func() {
		connections.Wait()
		close(drained)
	}()
	select {
	case <-drained:
	case <-d.after(drainTimeout):
	}
	return acceptErr
}

// pauseAfterAcceptError handles an Accept that failed. A stop, or a listener closed by one, is
// no error. A listener that closed while ctx is alive is an error naming address. Any other
// failure is a passing one (out of file descriptors, a connection reset in the backlog): it
// waits acceptRetryDelay, or less when ctx ends, and reports no error so accepting goes on.
func pauseAfterAcceptError(ctx context.Context, err error, address net.Addr, d deps) error {
	if ctx.Err() != nil {
		return nil
	}
	if errors.Is(err, net.ErrClosed) {
		return fmt.Errorf("websrv: accept on %s: %w", address, err)
	}
	select {
	case <-d.after(acceptRetryDelay):
	case <-ctx.Done():
	}
	return nil
}

// serveConnection answers the one request netConn carries, then closes it; a Session route's
// request instead becomes a websocket session that runs until its handler returns. Stopping ctx
// cuts short a request still being read but lets a handler that already runs deliver its
// response, and closes a session with 1001; cancelling hardStopCtx closes the connection
// whatever it is doing.
func serveConnection(ctx, hardStopCtx context.Context, netConn net.Conn, g guard) {
	// A connection's failures concern only its own peer, and there is nobody else to tell, so
	// its deadline, write and close errors end the connection and nothing more.
	defer func() { _ = netConn.Close() }()
	closeNow := context.AfterFunc(hardStopCtx, func() { _ = netConn.Close() })
	defer closeNow()
	if err := netConn.SetReadDeadline(time.Now().Add(requestReadTimeout)); err != nil {
		return
	}
	cutRead := context.AfterFunc(ctx, func() { _ = netConn.SetReadDeadline(longAgo) })
	defer cutRead()

	reader := bufio.NewReader(netConn)
	answered, isAnswered := g.answer(ctx, reader)
	if answered.finish != nil {
		// Deferred after the close above, so it runs first: the request leaves the count once its
		// response is flushed, before the connection closes.
		defer answered.finish()
	}
	if !isAnswered {
		return
	}
	if answered.session != nil {
		countUntilHandlerReturns(&answered)
		// A session's reads run under its own keepalive deadlines, and a stop closes it with
		// 1001 rather than cutting its reads short.
		cutRead()
		runSession(ctx, netConn, reader, answered, g.sessions)
		return
	}
	if err := netConn.SetWriteDeadline(time.Now().Add(responseWriteTimeout)); err != nil {
		return
	}
	if err := writeResponse(netConn, answered.response, answered.extra...); err != nil {
		// writeResponse writes nothing for a response it refuses (a handler's invalid status
		// or header), so the peer still gets an answer; after a failed write this one fails too.
		_ = writeResponse(netConn, statusResponse(statusInternalServerError))
	}
}

// countUntilHandlerReturns makes answered's session leave the count in flight as soon as its
// handler returns, rather than after the closing handshake. It wraps a copy of the route, so the
// guard's own routes stay as they are. Without a finish it changes nothing.
func countUntilHandlerReturns(answered *reply) {
	if answered.finish == nil {
		return
	}
	route := *answered.session
	handle, finish := route.Session, answered.finish
	route.Session = func(ctx context.Context, conn *Conn) {
		defer finish()
		handle(ctx, conn)
	}
	answered.session = &route
}
