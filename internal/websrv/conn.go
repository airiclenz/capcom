package websrv

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
	"unicode/utf8"
)

// The websocket session's bounds.
const (
	// maxMessage bounds one reassembled message; a peer that sends more is closed with 1009.
	maxMessage = 1 << 20
	// keepaliveInterval is how often a session pings its peer.
	keepaliveInterval = 20 * time.Second
	// keepaliveGrace is how long past one interval a session waits for the next frame, and for a
	// frame write, before it counts the peer as gone.
	keepaliveGrace = 10 * time.Second
)

// errEnded is what a write to a session that has ended, or has sent its close frame, wraps.
var errEnded = errors.New("websocket session has ended")

// Conn is one websocket session over a connection whose upgrade succeeded. It carries whole
// messages: Read reassembles fragments and answers control frames, Write sends one unfragmented
// frame. A keepalive pings the peer every interval, and Read counts the peer as gone when no
// frame arrives for an interval plus the grace; every frame write carries a deadline of the
// same length, and a failed write ends the session. Read may run beside Write, Close and
// another Write. The session's owner must Close it, which also stops the keepalive.
type Conn struct {
	netConn net.Conn
	// reader is the buffered reader the upgrade's head was parsed from: frames the peer sent
	// right behind the head may already sit in its buffer.
	reader          *bufio.Reader
	interval, grace time.Duration
	// readMu serialises Read, and lets Close read the peer's closing answer itself when no Read
	// runs.
	readMu sync.Mutex
	// writeMu serialises frame writes and guards isCloseSent.
	writeMu     sync.Mutex
	isCloseSent bool
	// done is closed when the session ends; endOnce closes it and the connection once.
	done    chan struct{}
	endOnce sync.Once
}

// newConn starts a session over netConn, reading frames through reader, the buffered reader that
// parsed the upgrade's head, and starts its keepalive: a ping every interval, and a deadline of
// interval plus grace on every frame read and write. Serve passes keepaliveInterval and
// keepaliveGrace.
func newConn(netConn net.Conn, reader *bufio.Reader, interval, grace time.Duration) *Conn {
	c := &Conn{
		netConn:  netConn,
		reader:   reader,
		interval: interval,
		grace:    grace,
		done:     make(chan struct{}),
	}
	go c.keepalive()
	return c
}

// Read returns the next whole message and whether it is text. It answers a ping with a pong,
// echoes the peer's close frame and returns io.EOF. Every other end of the session also
// returns an error that errors.Is io.EOF: a stop, a peer silent for an interval plus the grace,
// a lost connection, and a frame the session refuses, which it first answers with a close
// frame: 1002 for a protocol error, 1007 for text that is not UTF-8, 1009 for a message over
// 1 MiB. After the session ends Read returns io.EOF at once.
func (c *Conn) Read() (payload []byte, isText bool, err error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()
	var assembling message
	for {
		if c.isEnded() {
			return nil, false, io.EOF
		}
		incoming, err := c.readNextFrame(maxMessage - len(assembling.payload))
		if err != nil {
			return nil, false, c.fail(err)
		}
		switch incoming.opcode {
		case opPing:
			// Once Close has sent its close frame no pong may follow; the ping goes unanswered.
			err := c.send(frame{isFinal: true, opcode: opPong, payload: incoming.payload})
			if err != nil && !errors.Is(err, errEnded) {
				return nil, false, c.fail(err)
			}
		case opPong:
		case opClose:
			return nil, false, c.answerClose(incoming.payload)
		default:
			isComplete, err := assembling.add(incoming)
			if err != nil {
				return nil, false, c.fail(err)
			}
			if isComplete {
				return assembling.payload, assembling.isText, nil
			}
		}
	}
}

// Write sends payload as one message, text when isText. Text that is not UTF-8 is an error and
// nothing is sent. After the session ends, or once Close has sent its close frame, Write
// returns an error wrapping errEnded; a failed write ends the session.
func (c *Conn) Write(payload []byte, isText bool) error {
	opcode := byte(opBinary)
	if isText {
		if !utf8.Valid(payload) {
			return fmt.Errorf("websrv: websocket to %s: text message is not UTF-8", c.netConn.RemoteAddr())
		}
		opcode = opText
	}
	return c.send(frame{isFinal: true, opcode: opcode, payload: payload})
}

// Close sends one close frame with code and reason, waits up to the grace for the peer's
// answer, then ends the session; a Read running beside it returns io.EOF. A reason over 123
// bytes is cut at a character boundary to fit. Close on a session that already sent its close
// frame or ended does nothing and returns nil. A code that may not be sent (outside 1000..4999,
// or 1004, 1005, 1006, 1015) is an error, and the session ends without a close frame.
func (c *Conn) Close(code int, reason string) error {
	if !isSendableCloseCode(code) {
		c.end()
		return fmt.Errorf("websrv: websocket to %s: close code %d may not be sent", c.netConn.RemoteAddr(), code)
	}
	err := c.send(closeFrame(code, reason))
	if errors.Is(err, errEnded) {
		return nil
	}
	if err != nil {
		return err
	}
	c.awaitPeerClose()
	return nil
}

// message is a data message Read is assembling from its fragments.
type message struct {
	payload            []byte
	isText, hasStarted bool
}

// add folds a data frame into the message and reports whether the message is complete. A
// continuation with no message to continue, or a new message inside a fragmented one, is a
// 1002 *closeError; a complete text message that is not UTF-8, 1007.
func (m *message) add(incoming frame) (bool, error) {
	isContinuation := incoming.opcode == opContinuation
	switch {
	case isContinuation && !m.hasStarted:
		return false, failWith(closeProtocolError, "continuation frame with no message to continue")
	case !isContinuation && m.hasStarted:
		return false, failWith(closeProtocolError, "new data frame inside a fragmented message")
	case !isContinuation:
		m.hasStarted, m.isText = true, incoming.opcode == opText
	}
	m.payload = append(m.payload, incoming.payload...)
	if !incoming.isFinal {
		return false, nil
	}
	if m.isText && !utf8.Valid(m.payload) {
		return false, failWith(closeInvalidPayload, "text message is not UTF-8")
	}
	if m.payload == nil {
		m.payload = []byte{}
	}
	return true, nil
}

// readNextFrame reads one frame under a fresh read deadline of interval plus grace, so any frame
// from the peer renews it. maxPayload bounds a data frame's payload.
func (c *Conn) readNextFrame(maxPayload int) (frame, error) {
	if err := c.netConn.SetReadDeadline(time.Now().Add(c.interval + c.grace)); err != nil {
		return frame{}, fmt.Errorf("websrv: set websocket read deadline: %w", err)
	}
	return readFrame(c.reader, maxPayload)
}

// answerClose handles the peer's close frame: it checks the payload, echoes the peer's code
// unless the session already sent its own close frame, ends the session and returns io.EOF. A
// one-byte payload or a code that may not be sent is refused with 1002, a reason that is not
// UTF-8 with 1007.
func (c *Conn) answerClose(payload []byte) error {
	var echo []byte
	switch {
	case len(payload) == 1:
		return c.fail(failWith(closeProtocolError, "close frame of one byte"))
	case len(payload) >= closeCodeBytes:
		code := int(binary.BigEndian.Uint16(payload))
		if !isSendableCloseCode(code) {
			return c.fail(failWith(closeProtocolError, "close code %d may not be sent", code))
		}
		if !utf8.Valid(payload[closeCodeBytes:]) {
			return c.fail(failWith(closeInvalidPayload, "close reason is not UTF-8"))
		}
		echo = payload[:closeCodeBytes]
	}
	defer c.end()
	err := c.send(frame{isFinal: true, opcode: opClose, payload: echo})
	if err != nil && !errors.Is(err, errEnded) {
		return fmt.Errorf("websrv: websocket from %s: echo close: %w", c.netConn.RemoteAddr(), errors.Join(err, io.EOF))
	}
	return io.EOF
}

// fail ends the session after an error from a frame read or write and returns an error that
// errors.Is io.EOF. A *closeError is first answered with a close frame carrying its code. When
// the session had already ended, the error was only its consequence: fail returns io.EOF.
func (c *Conn) fail(cause error) error {
	if c.isEnded() {
		return io.EOF
	}
	var refusal *closeError
	if errors.As(cause, &refusal) {
		err := c.send(closeFrame(refusal.code, refusal.reason))
		if err != nil && !errors.Is(err, errEnded) {
			cause = errors.Join(cause, err)
		}
	}
	c.end()
	return fmt.Errorf("websrv: websocket from %s: %w", c.netConn.RemoteAddr(), errors.Join(cause, io.EOF))
}

// send writes one frame under writeMu with a write deadline of interval plus grace. A close
// frame marks the session as closing, after which only Close's own frame was ever sent. A
// session that ended or sent its close frame refuses with an error wrapping errEnded; a failed
// write ends the session.
func (c *Conn) send(outgoing frame) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.isCloseSent || c.isEnded() {
		return fmt.Errorf("websrv: websocket to %s: %w", c.netConn.RemoteAddr(), errEnded)
	}
	if outgoing.opcode == opClose {
		c.isCloseSent = true
	}
	err := c.netConn.SetWriteDeadline(time.Now().Add(c.interval + c.grace))
	if err == nil {
		err = writeFrame(c.netConn, outgoing)
	}
	if err != nil {
		c.end()
		return fmt.Errorf("websrv: websocket to %s: %w", c.netConn.RemoteAddr(), err)
	}
	return nil
}

// awaitPeerClose waits up to the grace for the peer to answer the close frame, then ends the
// session. With a Read running, Read takes the answer and ends the session; otherwise
// awaitPeerClose reads and drops frames itself until the answer comes. Waiting keeps the
// connection open long enough for the peer to read the close frame before it is torn down.
func (c *Conn) awaitPeerClose() {
	defer c.end()
	if c.readMu.TryLock() {
		defer c.readMu.Unlock()
		c.drainUntilClose()
		return
	}
	timer := time.NewTimer(c.grace)
	defer timer.Stop()
	select {
	case <-c.done:
	case <-timer.C:
	}
}

// drainUntilClose reads and drops frames until the peer's close frame, an error or the grace
// runs out.
func (c *Conn) drainUntilClose() {
	if err := c.netConn.SetReadDeadline(time.Now().Add(c.grace)); err != nil {
		return
	}
	for {
		incoming, err := readFrame(c.reader, maxMessage)
		if err != nil || incoming.opcode == opClose {
			return
		}
	}
}

// keepalive pings the peer every interval until the session ends or a ping cannot be sent.
func (c *Conn) keepalive() {
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			if err := c.send(frame{isFinal: true, opcode: opPing}); err != nil {
				return
			}
		}
	}
}

// end ends the session once: it marks it done and closes the connection, which wakes a Read or
// a write blocked on it.
func (c *Conn) end() {
	c.endOnce.Do(func() {
		close(c.done)
		// The session is over either way; a failed close leaves nothing to undo and no one to
		// tell, so its error is dropped here on purpose.
		_ = c.netConn.Close()
	})
}

// isEnded reports whether the session has ended.
func (c *Conn) isEnded() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// closeFrame returns a close frame carrying code and reason, the reason cut at a character
// boundary to fit a control frame.
func closeFrame(code int, reason string) frame {
	for len(reason) > maxCloseReasonBytes {
		_, size := utf8.DecodeLastRuneInString(reason)
		reason = reason[:len(reason)-size]
	}
	payload := binary.BigEndian.AppendUint16(make([]byte, 0, closeCodeBytes+len(reason)), uint16(code))
	return frame{isFinal: true, opcode: opClose, payload: append(payload, reason...)}
}

// isSendableCloseCode reports whether code may stand in a close frame on the wire (RFC 6455
// section 7.4): 1000..4999 without the reserved 1004 and the never-sent 1005, 1006 and 1015.
func isSendableCloseCode(code int) bool {
	switch code {
	case 1004, 1005, 1006, 1015:
		return false
	}
	return code >= 1000 && code <= 4999
}
