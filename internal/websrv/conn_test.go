package websrv

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// testTimeout bounds every wait on a session in these tests; reaching it is a failure.
const testTimeout = 10 * time.Second

// quietInterval is a keepalive interval long enough that no ping lands inside a test.
const quietInterval = time.Hour

// readResult is what one Conn.Read returned.
type readResult struct {
	payload []byte
	isText  bool
	err     error
}

// testSession returns a session over one end of a net.Pipe, the peer's end and a reader on it.
func testSession(t *testing.T, interval, grace time.Duration) (*Conn, net.Conn, *bufio.Reader) {
	t.Helper()
	server, peer := net.Pipe()
	session := newConn(server, bufio.NewReader(server), interval, grace)
	t.Cleanup(func() {
		session.end()
		if err := peer.Close(); err != nil {
			t.Errorf("close the test peer: %v", err)
		}
	})
	return session, peer, bufio.NewReader(peer)
}

// readAsync runs one Read in a goroutine and delivers its result.
func readAsync(session *Conn) <-chan readResult {
	results := make(chan readResult, 1)
	go func() {
		payload, isText, err := session.Read()
		results <- readResult{payload, isText, err}
	}()
	return results
}

// writeAsync writes raw to conn in a goroutine, since a net.Pipe write waits for its reader, and
// delivers the write's error.
func writeAsync(conn net.Conn, raw []byte) <-chan error {
	results := make(chan error, 1)
	go func() {
		_, err := conn.Write(raw)
		results <- err
	}()
	return results
}

// await returns the next value from results, failing the test after testTimeout.
func await[T any](t *testing.T, results <-chan T, what string) T {
	t.Helper()
	select {
	case result := <-results:
		return result
	case <-time.After(testTimeout):
		t.Fatalf("%s did not return within %v", what, testTimeout)
		var zero T
		return zero
	}
}

// readServerFrame reads one unmasked server frame from reader.
func readServerFrame(reader *bufio.Reader) (frame, error) {
	var header [2]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return frame{}, err
	}
	if header[1]&frameHeaderMaskBit != 0 {
		return frame{}, errors.New("server frame is masked")
	}
	length, err := readPayloadLength(reader, header[1]&frameHeaderLengthBits)
	if err != nil {
		return frame{}, err
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return frame{}, err
	}
	return frame{isFinal: header[0]&frameHeaderFinalBit != 0, opcode: header[0] & frameHeaderOpcodeBits, payload: payload}, nil
}

// mustReadServerFrame reads one server frame, failing the test on an error.
func mustReadServerFrame(t *testing.T, reader *bufio.Reader) frame {
	t.Helper()
	received, err := readServerFrame(reader)
	if err != nil {
		t.Fatalf("read a server frame: %v", err)
	}
	return received
}

// closePayload encodes a close payload with code and reason.
func closePayload(code int, reason string) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(code)), reason...)
}

// closeCodeOf returns the code a close frame carries, failing the test on any other frame.
func closeCodeOf(t *testing.T, received frame) int {
	t.Helper()
	if received.opcode != opClose || len(received.payload) < closeCodeBytes {
		t.Fatalf("server frame = {%#x % x}, want a close frame with a code", received.opcode, received.payload)
	}
	return int(binary.BigEndian.Uint16(received.payload))
}

func TestConnRead_ReturnsWholeMessages(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		raw        [][]byte
		want       string
		wantIsText bool
	}{
		{
			name:       "the RFC masked Hello",
			raw:        [][]byte{{0x81, 0x85, 0x37, 0xfa, 0x21, 0x3d, 0x7f, 0x9f, 0x4d, 0x51, 0x58}},
			want:       "Hello",
			wantIsText: true,
		},
		{
			name:       "the RFC fragmented text, reassembled",
			raw:        [][]byte{maskedFrame(t, opText, []byte("Hel")), maskedFrame(t, frameHeaderFinalBit|opContinuation, []byte("lo"))},
			want:       "Hello",
			wantIsText: true,
		},
		{
			name: "a binary message in three fragments",
			raw: [][]byte{maskedFrame(t, opBinary, []byte("a")), maskedFrame(t, opContinuation, []byte("b")),
				maskedFrame(t, frameHeaderFinalBit|opContinuation, []byte("c"))},
			want: "abc",
		},
		{
			name: "an empty text message",
			raw:  [][]byte{maskedFrame(t, frameHeaderFinalBit|opText, nil)},
			want: "", wantIsText: true,
		},
		{
			name: "a 65536-byte binary message",
			raw:  [][]byte{maskedFrame(t, frameHeaderFinalBit|opBinary, bytes.Repeat([]byte("z"), 65536))},
			want: strings.Repeat("z", 65536),
		},
		{
			name: "a pong inside a fragmented message is skipped",
			raw: [][]byte{maskedFrame(t, opText, []byte("Hel")), maskedFrame(t, frameHeaderFinalBit|opPong, nil),
				maskedFrame(t, frameHeaderFinalBit|opContinuation, []byte("lo"))},
			want: "Hello", wantIsText: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			session, peer, _ := testSession(t, quietInterval, time.Minute)
			written := writeAsync(peer, bytes.Join(tt.raw, nil))

			got := await(t, readAsync(session), "Read")

			if err := await(t, written, "the peer's write"); err != nil {
				t.Fatalf("peer write: %v", err)
			}
			if got.err != nil || string(got.payload) != tt.want || got.isText != tt.wantIsText {
				t.Errorf("Read = %d bytes, isText %v, %v; want %d bytes, isText %v",
					len(got.payload), got.isText, got.err, len(tt.want), tt.wantIsText)
			}
		})
	}
}

func TestConnRead_AnswersPingWithPong(t *testing.T) {
	t.Parallel()
	session, peer, reader := testSession(t, quietInterval, time.Minute)
	raw := bytes.Join([][]byte{
		maskedFrame(t, opText, []byte("Hel")),
		maskedFrame(t, frameHeaderFinalBit|opPing, []byte("are you there")),
		maskedFrame(t, frameHeaderFinalBit|opContinuation, []byte("lo")),
	}, nil)
	written := writeAsync(peer, raw)
	results := readAsync(session)

	pong := mustReadServerFrame(t, reader)
	got := await(t, results, "Read")

	if pong.opcode != opPong || !pong.isFinal || string(pong.payload) != "are you there" {
		t.Errorf("answer to the ping = {%v %#x %q}, want a final pong echoing the payload", pong.isFinal, pong.opcode, pong.payload)
	}
	if got.err != nil || string(got.payload) != "Hello" {
		t.Errorf("Read = %q, %v; want Hello", got.payload, got.err)
	}
	if err := await(t, written, "the peer's write"); err != nil {
		t.Errorf("peer write: %v", err)
	}
}

func TestConnRead_EchoesCloseThenEOF(t *testing.T) {
	t.Parallel()
	session, peer, reader := testSession(t, quietInterval, time.Minute)
	written := writeAsync(peer, maskedFrame(t, frameHeaderFinalBit|opClose, closePayload(1000, "bye")))
	results := readAsync(session)

	echo := mustReadServerFrame(t, reader)
	got := await(t, results, "Read")
	_, _, again := session.Read()

	if code := closeCodeOf(t, echo); code != 1000 || len(echo.payload) != closeCodeBytes {
		t.Errorf("echo = %d with payload % x, want 1000 alone", code, echo.payload)
	}
	if got.err != io.EOF {
		t.Errorf("Read error = %v, want io.EOF", got.err)
	}
	if again != io.EOF {
		t.Errorf("Read after the close = %v, want io.EOF", again)
	}
	if err := await(t, written, "the peer's write"); err != nil {
		t.Errorf("peer write: %v", err)
	}
}

func TestConnRead_EchoesEmptyClose(t *testing.T) {
	t.Parallel()
	session, peer, reader := testSession(t, quietInterval, time.Minute)
	written := writeAsync(peer, maskedFrame(t, frameHeaderFinalBit|opClose, nil))
	results := readAsync(session)

	echo := mustReadServerFrame(t, reader)
	got := await(t, results, "Read")

	if echo.opcode != opClose || len(echo.payload) != 0 {
		t.Errorf("echo = {%#x % x}, want an empty close frame", echo.opcode, echo.payload)
	}
	if got.err != io.EOF {
		t.Errorf("Read error = %v, want io.EOF", got.err)
	}
	if err := await(t, written, "the peer's write"); err != nil {
		t.Errorf("peer write: %v", err)
	}
}

func TestConnRead_RefusesWithCloseCode(t *testing.T) {
	t.Parallel()
	overHalf := bytes.Repeat([]byte{1}, maxMessage/2+1)
	tests := []struct {
		name     string
		raw      [][]byte
		wantCode int
	}{
		{name: "an unmasked frame", raw: [][]byte{{0x81, 0x05, 'H', 'e', 'l', 'l', 'o'}}, wantCode: closeProtocolError},
		{name: "a reserved bit", raw: [][]byte{maskedFrame(t, frameHeaderFinalBit|0x20|opText, []byte("x"))}, wantCode: closeProtocolError},
		{name: "an unknown opcode", raw: [][]byte{maskedFrame(t, frameHeaderFinalBit|0xb, nil)}, wantCode: closeProtocolError},
		{name: "a fragmented ping", raw: [][]byte{maskedFrame(t, opPing, nil)}, wantCode: closeProtocolError},
		{name: "a ping over 125 bytes", raw: [][]byte{maskedFrame(t, frameHeaderFinalBit|opPing, make([]byte, 126))}, wantCode: closeProtocolError},
		{name: "a continuation with no message", raw: [][]byte{maskedFrame(t, frameHeaderFinalBit|opContinuation, []byte("x"))}, wantCode: closeProtocolError},
		{
			name:     "a new message inside a fragmented one",
			raw:      [][]byte{maskedFrame(t, opText, []byte("a")), maskedFrame(t, frameHeaderFinalBit|opText, []byte("b"))},
			wantCode: closeProtocolError,
		},
		{name: "a close frame of one byte", raw: [][]byte{maskedFrame(t, frameHeaderFinalBit|opClose, []byte{3})}, wantCode: closeProtocolError},
		{name: "a close code that may not be sent", raw: [][]byte{maskedFrame(t, frameHeaderFinalBit|opClose, closePayload(1005, ""))}, wantCode: closeProtocolError},
		{name: "a close reason that is not UTF-8", raw: [][]byte{maskedFrame(t, frameHeaderFinalBit|opClose, closePayload(1000, "\xff"))}, wantCode: closeInvalidPayload},
		{name: "text that is not UTF-8", raw: [][]byte{maskedFrame(t, frameHeaderFinalBit|opText, []byte{'o', 0xff})}, wantCode: closeInvalidPayload},
		{
			name:     "a fragmented text that is not UTF-8 once whole",
			raw:      [][]byte{maskedFrame(t, opText, []byte{0xe2, 0x82}), maskedFrame(t, frameHeaderFinalBit|opContinuation, []byte("x"))},
			wantCode: closeInvalidPayload,
		},
		{
			name:     "a message over 1 MiB in two fragments",
			raw:      [][]byte{maskedFrame(t, opBinary, overHalf), maskedFrame(t, frameHeaderFinalBit|opContinuation, overHalf)},
			wantCode: closeMessageTooBig,
		},
		{
			name:     "a single frame over 1 MiB",
			raw:      [][]byte{maskedFrame(t, frameHeaderFinalBit|opBinary, make([]byte, maxMessage+1))},
			wantCode: closeMessageTooBig,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			session, peer, reader := testSession(t, quietInterval, time.Minute)
			writeAsync(peer, bytes.Join(tt.raw, nil))
			results := readAsync(session)

			refusal := mustReadServerFrame(t, reader)
			got := await(t, results, "Read")

			if code := closeCodeOf(t, refusal); code != tt.wantCode {
				t.Errorf("close code = %d, want %d", code, tt.wantCode)
			}
			if !errors.Is(got.err, io.EOF) {
				t.Errorf("Read error = %v, want one that is io.EOF", got.err)
			}
		})
	}
}

func TestConnWrite_ConcurrentWritesBesideRead(t *testing.T) {
	t.Parallel()
	const writers, messagesEach = 6, 15
	session, peer, reader := testSession(t, quietInterval, time.Minute)
	results := readAsync(session)
	var group sync.WaitGroup
	writeErrors := make(chan error, writers*messagesEach)
	for writer := range writers {
		group.Go(func() {
			payload := bytes.Repeat([]byte{byte('a' + writer)}, 200+writer*100)
			for range messagesEach {
				writeErrors <- session.Write(payload, writer%2 == 0)
			}
		})
	}

	for range writers * messagesEach {
		received := mustReadServerFrame(t, reader)
		writer := int(received.payload[0] - 'a')
		wantOpcode := byte(opBinary)
		if writer%2 == 0 {
			wantOpcode = opText
		}
		if !received.isFinal || received.opcode != wantOpcode || len(received.payload) != 200+writer*100 ||
			bytes.Count(received.payload, received.payload[:1]) != len(received.payload) {
			t.Fatalf("frame {%v %#x %d bytes} is not one writer's whole message", received.isFinal, received.opcode, len(received.payload))
		}
	}
	group.Wait()
	close(writeErrors)
	for err := range writeErrors {
		if err != nil {
			t.Errorf("Write: %v", err)
		}
	}
	writeAsync(peer, maskedFrame(t, frameHeaderFinalBit|opClose, closePayload(1000, "")))
	closeCodeOf(t, mustReadServerFrame(t, reader))
	if got := await(t, results, "Read"); got.err != io.EOF {
		t.Errorf("Read error = %v, want io.EOF", got.err)
	}
}

func TestConnRead_SilentPeerEndsAfterTheDeadline(t *testing.T) {
	t.Parallel()
	session, _, _ := testSession(t, 5*time.Millisecond, 5*time.Millisecond)

	got := await(t, readAsync(session), "Read")

	if !errors.Is(got.err, io.EOF) {
		t.Errorf("Read error = %v, want one that is io.EOF", got.err)
	}
}

func TestConnRead_AnsweredPingsKeepTheSessionAlive(t *testing.T) {
	t.Parallel()
	const interval, grace, alive = 20 * time.Millisecond, 80 * time.Millisecond, 400 * time.Millisecond
	session, peer, reader := testSession(t, interval, grace)
	results := readAsync(session)
	pings := make(chan int, 1)
	go func() {
		count := 0
		defer func() { pings <- count }()
		for {
			received, err := readServerFrame(reader)
			if err != nil || received.opcode != opPing {
				return
			}
			count++
			if _, err := peer.Write(maskedFrame(t, frameHeaderFinalBit|opPong, nil)); err != nil {
				return
			}
		}
	}()

	time.Sleep(alive)
	written := writeAsync(peer, maskedFrame(t, frameHeaderFinalBit|opText, []byte("still here")))
	got := await(t, results, "Read")

	if got.err != nil || string(got.payload) != "still here" {
		t.Errorf("Read after %v of pongs = %q, %v; want still here", alive, got.payload, got.err)
	}
	if err := await(t, written, "the peer's write"); err != nil {
		t.Errorf("peer write: %v", err)
	}
	session.end()
	if count := await(t, pings, "the pong loop"); count < 2 {
		t.Errorf("the peer saw %d pings in %v, want at least 2", count, alive)
	}
}

func TestConnClose_PeerThatNeverReads(t *testing.T) {
	t.Parallel()
	session, _, _ := testSession(t, 5*time.Millisecond, 5*time.Millisecond)
	results := readAsync(session)
	closed := make(chan error, 1)

	go func() { closed <- session.Close(1000, "bye") }()

	// Close returns the failed write's error, or nil when a blocked keepalive ping ended the
	// session first; either way it must return.
	await(t, closed, "Close")
	if got := await(t, results, "Read"); !errors.Is(got.err, io.EOF) {
		t.Errorf("Read error = %v, want one that is io.EOF", got.err)
	}
}

func TestConnClose_SendsOneCloseFrame(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		isReadAlive bool
	}{
		{name: "with no Read running", isReadAlive: false},
		{name: "beside a running Read", isReadAlive: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			session, peer, reader := testSession(t, quietInterval, time.Minute)
			var results <-chan readResult
			if tt.isReadAlive {
				results = readAsync(session)
			}
			closed := make(chan error, 1)

			go func() { closed <- session.Close(1013, "at most 4 sessions") }()
			sent := mustReadServerFrame(t, reader)
			writeAsync(peer, maskedFrame(t, frameHeaderFinalBit|opClose, closePayload(1013, "")))
			closeErr := await(t, closed, "Close")
			_, afterClose := readServerFrame(reader)

			if code := closeCodeOf(t, sent); code != 1013 || string(sent.payload[closeCodeBytes:]) != "at most 4 sessions" {
				t.Errorf("close frame = %d %q, want 1013 with the reason", code, sent.payload[closeCodeBytes:])
			}
			if closeErr != nil {
				t.Errorf("Close = %v, want nil", closeErr)
			}
			if afterClose == nil {
				t.Errorf("the peer read a second frame after the close frame")
			}
			if err := session.Close(1000, ""); err != nil {
				t.Errorf("a second Close = %v, want nil", err)
			}
			if err := session.Write([]byte("late"), true); !errors.Is(err, errEnded) {
				t.Errorf("Write after Close = %v, want errEnded", err)
			}
			if tt.isReadAlive {
				if got := await(t, results, "Read"); got.err != io.EOF {
					t.Errorf("Read error = %v, want io.EOF", got.err)
				}
			}
		})
	}
}

func TestConnClose_RefusesAnUnsendableCode(t *testing.T) {
	t.Parallel()
	session, _, _ := testSession(t, quietInterval, time.Minute)

	err := session.Close(1006, "")

	if err == nil {
		t.Errorf("Close(1006) = nil, want an error")
	}
	if _, _, readErr := session.Read(); readErr != io.EOF {
		t.Errorf("Read after the refused Close = %v, want io.EOF", readErr)
	}
}

func TestConnWrite_RefusesTextThatIsNotUTF8(t *testing.T) {
	t.Parallel()
	session, _, _ := testSession(t, quietInterval, time.Minute)

	err := session.Write([]byte{0xff}, true)

	if err == nil {
		t.Errorf("Write of invalid text = nil, want an error")
	}
}

func TestCloseFrame_CutsALongReasonAtACharacter(t *testing.T) {
	t.Parallel()

	got := closeFrame(1001, strings.Repeat("é", 100))

	reason := got.payload[closeCodeBytes:]
	if len(got.payload) > maxControlPayload || !utf8.Valid(reason) || len(reason) != 122 {
		t.Errorf("close payload of %d bytes, reason of %d bytes, valid %v; want 124 bytes of whole characters",
			len(got.payload), len(reason), utf8.Valid(reason))
	}
}

func TestConn_FrameBehindTheUpgradeHeadReachesRead(t *testing.T) {
	t.Parallel()
	server, peer := net.Pipe()
	t.Cleanup(func() {
		if err := errors.Join(server.Close(), peer.Close()); err != nil {
			t.Errorf("close the pipe: %v", err)
		}
	})
	head := "GET /ws HTTP/1.1\r\nHost: 127.0.0.1:8080\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n"
	answer := make(chan string, 1)
	go func() {
		if _, err := peer.Write(append([]byte(head), maskedFrame(t, frameHeaderFinalBit|opText, []byte("early"))...)); err != nil {
			answer <- fmt.Sprintf("peer write: %v", err)
			return
		}
		status, err := bufio.NewReader(peer).ReadString('\n')
		answer <- status + fmt.Sprint(err)
	}()

	reader := bufio.NewReader(server)
	parsed, err := parseHead(reader)
	if err != nil {
		t.Fatalf("parseHead: %v", err)
	}
	accept, err := checkUpgrade(parsed)
	if err != nil {
		t.Fatalf("checkUpgrade: %v", err)
	}
	if err := writeUpgrade(server, accept); err != nil {
		t.Fatalf("writeUpgrade: %v", err)
	}
	session := newConn(server, reader, keepaliveInterval, keepaliveGrace)
	t.Cleanup(session.end)
	got := await(t, readAsync(session), "Read")

	if status := await(t, answer, "the peer"); status != "HTTP/1.1 101 Switching Protocols\r\n<nil>" {
		t.Errorf("the peer read %q, want the 101 status line", status)
	}
	if got.err != nil || string(got.payload) != "early" || !got.isText {
		t.Errorf("Read = %q, %v, %v; want the text early", got.payload, got.isText, got.err)
	}
}
