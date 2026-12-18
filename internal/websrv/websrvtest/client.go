// Package websrvtest is a browser-like peer for tests of a websrv server on a real port. Dial
// loads the server's token URL, keeps the cookie the 303 sets and opens a websocket session as a
// page on that server would, with a matching Origin; Send writes one raw request and reads the
// status and header fields of the reply.
//
// It uses net only, never net/http, and frame code of its own: it shares nothing with websrv's
// codec, so a bug there cannot hide behind the same bug here. Only test files import it.
package websrvtest

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Timeout bounds every dial, read and write, so a broken server fails a test instead of hanging
// it.
const Timeout = 10 * time.Second

// The status codes the handshake expects.
const (
	statusSwitchingProtocols = 101
	statusSeeOther           = 303
)

// The handshake's fixed values (RFC 6455 section 4).
const (
	websocketGUID     = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	websocketKeyBytes = 16
)

// The frame layout (RFC 6455 section 5.2).
const (
	finalBit         = 0x80
	opcodeBits       = 0x0f
	maskBit          = 0x80
	lengthBits       = 0x7f
	length16Marker   = 126
	length64Marker   = 127
	maskKeyBytes     = 4
	closeCodeBytes   = 2
	maxShortLength   = 125
	maxLength16Value = 0xffff
)

// The opcodes a frame may carry (RFC 6455 section 5.2).
const (
	opContinuation = 0x0
	opText         = 0x1
	opBinary       = 0x2
	opClose        = 0x8
	opPing         = 0x9
	opPong         = 0xa
)

// closeNormal is the close code Close sends.
const closeNormal = 1000

// maxMessageBytes bounds one message the client reassembles, so a broken server cannot exhaust
// the test's memory.
const maxMessageBytes = 16 << 20

// maxHeadBytes bounds a reply's status line and header fields.
const maxHeadBytes = 64 << 10

// CloseError is what Read returns once the server closes the session: the code and reason of its
// close frame. errors.Is(err, io.EOF) holds for it.
type CloseError struct {
	Code   int
	Reason string
}

// Error renders the close code and reason.
func (e *CloseError) Error() string {
	return fmt.Sprintf("websrvtest: the server closed the session with %d: %q", e.Code, e.Reason)
}

// Unwrap makes a close read as io.EOF, as websrv's own Conn.Read reports one.
func (e *CloseError) Unwrap() error {
	return io.EOF
}

// Response is the head of one reply: its status, its header fields under lower-cased names, and
// the body when the reply declared a Content-Length.
type Response struct {
	Status int
	Header map[string][]string
	Body   []byte
}

// Get returns the first value of the header field name, matched without regard to case, and ""
// when the reply carried none.
func (r Response) Get(name string) string {
	values := r.Header[strings.ToLower(name)]
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// Client is one websocket session to a websrv server, opened by Dial. Write is safe alongside
// Read; Read is for one goroutine at a time.
type Client struct {
	conn    net.Conn
	reader  *bufio.Reader
	writeMu sync.Mutex
}

// Dial opens a websocket session at path as a browser would: it loads tokenURL (the server's
// announced http://host:port/?t=<token>), expects a 303 that sets a cookie, then upgrades at path
// on the same host with that cookie and Origin http://host:port. Any other reply is an error
// naming the address and the status.
func Dial(tokenURL, path string) (*Client, error) {
	parsed, err := url.Parse(tokenURL)
	if err != nil {
		return nil, fmt.Errorf("websrvtest: parsing %q: %w", tokenURL, err)
	}
	address := parsed.Host

	cookie, err := loadCookie(address, parsed.RequestURI())
	if err != nil {
		return nil, err
	}
	return upgrade(address, path, cookie)
}

// Send dials address, writes raw as one request and returns the reply's head, and its body when
// it declared a Content-Length. It reads no further, so a 101 reply returns at once.
func Send(address, raw string) (Response, error) {
	conn, err := net.DialTimeout("tcp", address, Timeout)
	if err != nil {
		return Response{}, fmt.Errorf("websrvtest: dial %s: %w", address, err)
	}
	defer func() { _ = conn.Close() }() // The reply is read; closing a spent connection reports nothing to act on.
	if err := conn.SetDeadline(time.Now().Add(Timeout)); err != nil {
		return Response{}, fmt.Errorf("websrvtest: %s: %w", address, err)
	}
	if _, err := io.WriteString(conn, raw); err != nil {
		return Response{}, fmt.Errorf("websrvtest: writing to %s: %w", address, err)
	}
	return readResponse(bufio.NewReader(conn), address)
}

// loadCookie requests target from address with the token in its query and returns the cookie,
// name=value, that the 303 reply sets.
func loadCookie(address, target string) (string, error) {
	response, err := Send(address, "GET "+target+" HTTP/1.1\r\nHost: "+address+"\r\n\r\n")
	if err != nil {
		return "", err
	}
	if response.Status != statusSeeOther {
		return "", fmt.Errorf("websrvtest: %s%s answered %d, not %d", address, target, response.Status, statusSeeOther)
	}
	cookie, _, _ := strings.Cut(response.Get("Set-Cookie"), ";")
	if !strings.Contains(cookie, "=") {
		return "", fmt.Errorf("websrvtest: %s%s set no cookie", address, target)
	}
	return cookie, nil
}

// upgrade opens a websocket session at path on address with cookie, checking the accept key of
// the 101 reply.
func upgrade(address, path, cookie string) (*Client, error) {
	key, err := newKey()
	if err != nil {
		return nil, err
	}
	conn, err := net.DialTimeout("tcp", address, Timeout)
	if err != nil {
		return nil, fmt.Errorf("websrvtest: dial %s: %w", address, err)
	}
	client := &Client{conn: conn, reader: bufio.NewReader(conn)}

	raw := "GET " + path + " HTTP/1.1\r\nHost: " + address + "\r\nOrigin: http://" + address +
		"\r\nCookie: " + cookie + "\r\nUpgrade: websocket\r\nConnection: Upgrade" +
		"\r\nSec-WebSocket-Key: " + key + "\r\nSec-WebSocket-Version: 13\r\n\r\n"
	if err := client.handshake(address, path, raw, key); err != nil {
		_ = conn.Close() // The handshake failed; that error is the one to report.
		return nil, err
	}
	return client, nil
}

// handshake writes the upgrade request raw and checks that the reply is a 101 carrying the accept
// key of key.
func (c *Client) handshake(address, path, raw, key string) error {
	if err := c.conn.SetDeadline(time.Now().Add(Timeout)); err != nil {
		return fmt.Errorf("websrvtest: %s: %w", address, err)
	}
	if _, err := io.WriteString(c.conn, raw); err != nil {
		return fmt.Errorf("websrvtest: writing to %s: %w", address, err)
	}
	response, err := readResponse(c.reader, address)
	if err != nil {
		return err
	}
	if response.Status != statusSwitchingProtocols {
		return fmt.Errorf("websrvtest: %s%s answered the upgrade with %d", address, path, response.Status)
	}
	if got, want := response.Get("Sec-WebSocket-Accept"), acceptKey(key); got != want {
		return fmt.Errorf("websrvtest: %s%s sent accept key %q, want %q", address, path, got, want)
	}
	return c.conn.SetDeadline(time.Time{})
}

// newKey returns a fresh Sec-WebSocket-Key.
func newKey() (string, error) {
	key := make([]byte, websocketKeyBytes)
	if _, err := rand.Read(key); err != nil {
		return "", fmt.Errorf("websrvtest: drawing a websocket key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(key), nil
}

// acceptKey is the Sec-WebSocket-Accept a server must answer key with.
func acceptKey(key string) string {
	sum := sha1.Sum([]byte(key + websocketGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// readResponse reads one reply's status line and header fields from reader, and its body when
// it declared a Content-Length.
func readResponse(reader *bufio.Reader, address string) (Response, error) {
	statusLine, err := reader.ReadString('\n')
	if err != nil {
		return Response{}, fmt.Errorf("websrvtest: reading the status line from %s: %w", address, err)
	}
	fields := strings.Fields(statusLine)
	if len(fields) < 2 {
		return Response{}, fmt.Errorf("websrvtest: %s sent status line %q", address, statusLine)
	}
	status, err := strconv.Atoi(fields[1])
	if err != nil {
		return Response{}, fmt.Errorf("websrvtest: %s sent status line %q: %w", address, statusLine, err)
	}
	header, err := readHeader(reader, address)
	if err != nil {
		return Response{}, err
	}
	response := Response{Status: status, Header: header}
	return response, readBody(reader, &response, address)
}

// readHeader reads header fields up to the blank line that ends them, under lower-cased names,
// at most maxHeadBytes of them.
func readHeader(reader *bufio.Reader, address string) (map[string][]string, error) {
	header := map[string][]string{}
	total := 0
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("websrvtest: reading the header from %s: %w", address, err)
		}
		total += len(line)
		if total > maxHeadBytes {
			return nil, fmt.Errorf("websrvtest: %s sent a header over %d bytes", address, maxHeadBytes)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			return header, nil
		}
		name, value, isField := strings.Cut(line, ":")
		if !isField {
			return nil, fmt.Errorf("websrvtest: %s sent header line %q", address, line)
		}
		key := strings.ToLower(strings.TrimSpace(name))
		header[key] = append(header[key], strings.TrimSpace(value))
	}
}

// readBody reads the Content-Length bytes response declares, if any, into its Body.
func readBody(reader *bufio.Reader, response *Response, address string) error {
	declared := response.Get("Content-Length")
	if declared == "" {
		return nil
	}
	length, err := strconv.Atoi(declared)
	if err != nil || length < 0 || length > maxMessageBytes {
		return fmt.Errorf("websrvtest: %s declared Content-Length %q", address, declared)
	}
	response.Body = make([]byte, length)
	if _, err := io.ReadFull(reader, response.Body); err != nil {
		return fmt.Errorf("websrvtest: reading the body from %s: %w", address, err)
	}
	return nil
}

// Write sends payload as one masked message: a text frame when isText, else a binary one.
func (c *Client) Write(payload []byte, isText bool) error {
	opcode := byte(opBinary)
	if isText {
		opcode = opText
	}
	return c.writeFrame(opcode, payload)
}

// Read returns the next whole message from the server, answering pings and reassembling
// fragments on the way. Once the server closes the session it answers the close and returns a
// *CloseError; a lost connection is the read's error.
func (c *Client) Read() (payload []byte, isText bool, err error) {
	var message []byte
	var messageOpcode byte
	for {
		isFinal, opcode, framePayload, err := c.readFrame()
		if err != nil {
			return nil, false, err
		}
		switch opcode {
		case opPing:
			if err := c.writeFrame(opPong, framePayload); err != nil {
				return nil, false, err
			}
			continue
		case opPong:
			continue
		case opClose:
			return nil, false, c.answerClose(framePayload)
		case opText, opBinary:
			messageOpcode = opcode
			message = nil
		case opContinuation:
		default:
			return nil, false, fmt.Errorf("websrvtest: %s sent opcode %#x", c.conn.RemoteAddr(), opcode)
		}
		message = append(message, framePayload...)
		if len(message) > maxMessageBytes {
			return nil, false, fmt.Errorf("websrvtest: %s sent a message over %d bytes", c.conn.RemoteAddr(), maxMessageBytes)
		}
		if isFinal {
			return message, messageOpcode == opText, nil
		}
	}
}

// Close sends a 1000 close, waits up to Timeout for the server's close, and closes the
// connection.
func (c *Client) Close() error {
	closePayload := binary.BigEndian.AppendUint16(nil, closeNormal)
	writeErr := c.writeFrame(opClose, closePayload)
	if writeErr == nil {
		writeErr = c.awaitClose()
	}
	closeErr := c.conn.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return fmt.Errorf("websrvtest: closing %s: %w", c.conn.RemoteAddr(), closeErr)
	}
	return nil
}

// awaitClose reads frames until the server's close arrives or the server drops the connection;
// only a read that times out is an error.
func (c *Client) awaitClose() error {
	for {
		_, opcode, _, err := c.readFrame()
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return err
		}
		if err != nil || opcode == opClose {
			return nil
		}
	}
}

// answerClose echoes the server's close code, as RFC 6455 asks, and returns the CloseError the
// close payload names.
func (c *Client) answerClose(closePayload []byte) error {
	closed := &CloseError{}
	if len(closePayload) >= closeCodeBytes {
		closed.Code = int(binary.BigEndian.Uint16(closePayload))
		closed.Reason = string(closePayload[closeCodeBytes:])
	}
	echo := closePayload
	if len(echo) > closeCodeBytes {
		echo = echo[:closeCodeBytes]
	}
	// The server may already have dropped the connection after its close; the close itself is
	// what Read reports.
	_ = c.writeFrame(opClose, echo)
	return closed
}

// readFrame reads one frame from the server, which must be unmasked.
func (c *Client) readFrame() (isFinal bool, opcode byte, payload []byte, err error) {
	if err := c.conn.SetReadDeadline(time.Now().Add(Timeout)); err != nil {
		return false, 0, nil, fmt.Errorf("websrvtest: %s: %w", c.conn.RemoteAddr(), err)
	}
	var head [2]byte
	if _, err := io.ReadFull(c.reader, head[:]); err != nil {
		return false, 0, nil, fmt.Errorf("websrvtest: reading a frame from %s: %w", c.conn.RemoteAddr(), err)
	}
	if head[1]&maskBit != 0 {
		return false, 0, nil, fmt.Errorf("websrvtest: %s sent a masked frame", c.conn.RemoteAddr())
	}
	length, err := c.readLength(head[1] & lengthBits)
	if err != nil {
		return false, 0, nil, err
	}
	if length > maxMessageBytes {
		return false, 0, nil, fmt.Errorf("websrvtest: %s sent a frame of %d bytes", c.conn.RemoteAddr(), length)
	}
	payload = make([]byte, length)
	if _, err := io.ReadFull(c.reader, payload); err != nil {
		return false, 0, nil, fmt.Errorf("websrvtest: reading a frame from %s: %w", c.conn.RemoteAddr(), err)
	}
	return head[0]&finalBit != 0, head[0] & opcodeBits, payload, nil
}

// readLength reads the extended payload length that marker announces, or returns marker itself.
func (c *Client) readLength(marker byte) (uint64, error) {
	var extended []byte
	switch marker {
	case length16Marker:
		extended = make([]byte, 2)
	case length64Marker:
		extended = make([]byte, 8)
	default:
		return uint64(marker), nil
	}
	if _, err := io.ReadFull(c.reader, extended); err != nil {
		return 0, fmt.Errorf("websrvtest: reading a frame length from %s: %w", c.conn.RemoteAddr(), err)
	}
	if marker == length16Marker {
		return uint64(binary.BigEndian.Uint16(extended)), nil
	}
	return binary.BigEndian.Uint64(extended), nil
}

// writeFrame sends one final, masked frame with opcode and payload.
func (c *Client) writeFrame(opcode byte, payload []byte) error {
	frame := []byte{finalBit | opcode}
	switch length := len(payload); {
	case length <= maxShortLength:
		frame = append(frame, maskBit|byte(length))
	case length <= maxLength16Value:
		frame = append(frame, maskBit|length16Marker)
		frame = binary.BigEndian.AppendUint16(frame, uint16(length))
	default:
		frame = append(frame, maskBit|length64Marker)
		frame = binary.BigEndian.AppendUint64(frame, uint64(length))
	}
	var maskKey [maskKeyBytes]byte
	if _, err := rand.Read(maskKey[:]); err != nil {
		return fmt.Errorf("websrvtest: drawing a mask key: %w", err)
	}
	frame = append(frame, maskKey[:]...)
	for i, b := range payload {
		frame = append(frame, b^maskKey[i%maskKeyBytes])
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := c.conn.SetWriteDeadline(time.Now().Add(Timeout)); err != nil {
		return fmt.Errorf("websrvtest: %s: %w", c.conn.RemoteAddr(), err)
	}
	if _, err := c.conn.Write(frame); err != nil {
		return fmt.Errorf("websrvtest: writing a frame to %s: %w", c.conn.RemoteAddr(), err)
	}
	return nil
}
