package websrv

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"time"
)

// The close codes the server ends a session with (RFC 6455 section 7.4.1).
const (
	// closeNormal ends a session whose handler returned.
	closeNormal = 1000
	// closeGoingAway ends a session because the server stops.
	closeGoingAway = 1001
	// closeTryAgainLater ends a session past Config.MaxSessions.
	closeTryAgainLater = 1013
)

// stoppingReason is the close reason of a session the server ends because it stops.
const stoppingReason = "the server is stopping"

// runSession completes the upgrade that answered carries over netConn, whose head reader read,
// and runs the session on answered.session's handler while a token fits in sessions. When none
// fits the session is closed at once with 1013 and a reason naming the cap, and the handler is
// not called: a browser cannot read a refused handshake, but it reads a close. The handler's ctx
// is cancelled when ctx ends or the handler returns; a stop also closes the session with 1001.
// A handler that returns frees its token, and the session is closed with 1000, or with 1001
// when the server is stopping.
func runSession(ctx context.Context, netConn net.Conn, reader *bufio.Reader, answered reply, sessions chan struct{}) {
	// A failed upgrade concerns only this peer, and there is nobody else to tell: the connection
	// ends and nothing more.
	if err := netConn.SetWriteDeadline(time.Now().Add(responseWriteTimeout)); err != nil {
		return
	}
	if err := writeUpgrade(netConn, answered.accept); err != nil {
		return
	}
	session := newConn(netConn, reader, keepaliveInterval, keepaliveGrace)
	select {
	case sessions <- struct{}{}:
	default:
		// The peer learns the cap from the close frame; a failed close only ends the session
		// sooner, which is the outcome anyway.
		_ = session.Close(closeTryAgainLater, fmt.Sprintf("at most %d sessions at once", cap(sessions)))
		return
	}

	closeOnStop := context.AfterFunc(ctx, func() {
		// A stop ends the session whatever the close returns; the handler sees io.EOF.
		_ = session.Close(closeGoingAway, stoppingReason)
	})
	sessionCtx, cancelSession := context.WithCancel(ctx)
	answered.session.Session(sessionCtx, session)
	cancelSession()
	closeOnStop()
	// The token is freed before the closing handshake, so a peer that reads the close frame can
	// open the next session at once.
	<-sessions

	code, reason := closeNormal, ""
	if ctx.Err() != nil {
		code, reason = closeGoingAway, stoppingReason
	}
	// Close does nothing on a session that already sent its close frame or ended; otherwise its
	// failure only means the peer is gone, and the session ends either way.
	_ = session.Close(code, reason)
}
