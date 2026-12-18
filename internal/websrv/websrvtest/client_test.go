package websrvtest

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
)

// The minimal peer's fixed values.
const (
	peerToken  = "secret"
	peerCookie = "peer_cookie=" + peerToken
	// byeMessage makes the peer close the session with peerCloseCode and peerCloseReason.
	byeMessage      = "bye"
	peerCloseCode   = 1013
	peerCloseReason = "full"
)

// testPeer is a minimal server on a loopback port that speaks just enough HTTP and websocket to
// drive the client: the token URL, an echo session at /ws and a plain page at /plain.
type testPeer struct {
	listener net.Listener
	address  string
	wait     sync.WaitGroup
}

// startPeer serves a testPeer until the test ends.
func startPeer(t *testing.T) *testPeer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	peer := &testPeer{listener: listener, address: listener.Addr().String()}
	peer.wait.Add(1)
	go peer.accept(t)
	t.Cleanup(func() {
		_ = listener.Close() // Ends accept; a close error leaves nothing to act on in a test.
		peer.wait.Wait()
	})
	return peer
}

// accept serves each connection until the listener closes.
func (p *testPeer) accept(t *testing.T) {
	defer p.wait.Done()
	for {
		conn, err := p.listener.Accept()
		if err != nil {
			return
		}
		p.wait.Add(1)
		go func() {
			defer p.wait.Done()
			defer func() { _ = conn.Close() }() // The exchange is over either way.
			p.serve(t, conn)
		}()
	}
}

// serve answers one request on conn.
func (p *testPeer) serve(t *testing.T, conn net.Conn) {
	reader := bufio.NewReader(conn)
	target, header, err := readPeerRequest(reader)
	if err != nil {
		return
	}
	switch {
	case target == "/?t="+peerToken:
		_, _ = io.WriteString(conn, "HTTP/1.1 303 See Other\r\nLocation: /\r\nSet-Cookie: "+peerCookie+
			"; Path=/; HttpOnly\r\nContent-Length: 0\r\n\r\n")
	case target == "/plain":
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nX-Twice: a\r\nX-Twice: b\r\nContent-Length: 5\r\n\r\nhello")
	case target == "/ws" && header["cookie"] == peerCookie && header["origin"] == "http://"+p.address:
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
			"Sec-WebSocket-Accept: "+acceptKey(header["sec-websocket-key"])+"\r\n\r\n")
		echo(t, conn, reader)
	default:
		_, _ = io.WriteString(conn, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n")
	}
}

// readPeerRequest reads a request's target and its header fields under lower-cased names.
func readPeerRequest(reader *bufio.Reader) (string, map[string]string, error) {
	requestLine, err := reader.ReadString('\n')
	if err != nil {
		return "", nil, err
	}
	fields := strings.Fields(requestLine)
	if len(fields) != 3 {
		return "", nil, errors.New("bad request line")
	}
	header := map[string]string{}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			return fields[1], header, nil
		}
		name, value, _ := strings.Cut(line, ":")
		header[strings.ToLower(name)] = strings.TrimSpace(value)
	}
}

// echo pings the client once, then sends each message back split in two fragments, until the
// client closes (answered with its own code) or sends byeMessage (closed with peerCloseCode).
func echo(t *testing.T, conn net.Conn, reader *bufio.Reader) {
	writePeerFrame(conn, opPing, false, []byte("ping"))
	for {
		opcode, payload, err := readPeerFrame(reader)
		if err != nil {
			return
		}
		switch {
		case opcode == opClose:
			writePeerFrame(conn, opClose, true, payload)
			return
		case opcode == opPong:
			if string(payload) != "ping" {
				t.Errorf("pong payload = %q, want %q", payload, "ping")
			}
		case string(payload) == byeMessage:
			closePayload := binary.BigEndian.AppendUint16(nil, peerCloseCode)
			writePeerFrame(conn, opClose, true, append(closePayload, peerCloseReason...))
		default:
			half := len(payload) / 2
			writePeerFrame(conn, opcode, false, payload[:half])
			writePeerFrame(conn, opContinuation, true, payload[half:])
		}
	}
}

// readPeerFrame reads one masked client frame and returns its opcode and unmasked payload.
func readPeerFrame(reader *bufio.Reader) (byte, []byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(reader, head[:]); err != nil {
		return 0, nil, err
	}
	if head[1]&maskBit == 0 {
		return 0, nil, errors.New("unmasked client frame")
	}
	length := uint64(head[1] & lengthBits)
	switch length {
	case length16Marker:
		var extended [2]byte
		if _, err := io.ReadFull(reader, extended[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(extended[:]))
	case length64Marker:
		var extended [8]byte
		if _, err := io.ReadFull(reader, extended[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(extended[:])
	}
	var maskKey [maskKeyBytes]byte
	if _, err := io.ReadFull(reader, maskKey[:]); err != nil {
		return 0, nil, err
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return 0, nil, err
	}
	for i := range payload {
		payload[i] ^= maskKey[i%maskKeyBytes]
	}
	return head[0] & opcodeBits, payload, nil
}

// writePeerFrame sends one unmasked frame, as a server does.
func writePeerFrame(conn net.Conn, opcode byte, isFinal bool, payload []byte) {
	first := opcode
	if isFinal {
		first |= finalBit
	}
	frame := []byte{first}
	switch length := len(payload); {
	case length <= maxShortLength:
		frame = append(frame, byte(length))
	case length <= maxLength16Value:
		frame = binary.BigEndian.AppendUint16(append(frame, length16Marker), uint16(length))
	default:
		frame = binary.BigEndian.AppendUint64(append(frame, length64Marker), uint64(length))
	}
	_, _ = conn.Write(append(frame, payload...)) // A client gone mid-test fails that test's own reads.
}

func TestDial_EchoesTextAndBinaryAndAnswersPing(t *testing.T) {
	peer := startPeer(t)
	client, err := Dial("http://"+peer.address+"/?t="+peerToken, "/ws")
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	for _, tc := range []struct {
		name    string
		payload []byte
		isText  bool
	}{
		{"text", []byte("hello"), true},
		{"binary", []byte{0, 1, 2, 3}, false},
		{"16-bit length", []byte(strings.Repeat("x", 200)), true},
		{"64-bit length", []byte(strings.Repeat("y", 70000)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := client.Write(tc.payload, tc.isText); err != nil {
				t.Fatalf("Write: %v", err)
			}

			got, isText, err := client.Read()

			if err != nil || string(got) != string(tc.payload) || isText != tc.isText {
				t.Fatalf("Read = %d bytes, %v, %v; want %d bytes, %v", len(got), isText, err, len(tc.payload), tc.isText)
			}
		})
	}
}

func TestClient_Read_ServerCloseIsCloseErrorAndEOF(t *testing.T) {
	peer := startPeer(t)
	client, err := Dial("http://"+peer.address+"/?t="+peerToken, "/ws")
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	if err := client.Write([]byte(byeMessage), true); err != nil {
		t.Fatalf("Write: %v", err)
	}

	_, _, err = client.Read()

	var closed *CloseError
	if !errors.As(err, &closed) || closed.Code != peerCloseCode || closed.Reason != peerCloseReason || !errors.Is(err, io.EOF) {
		t.Fatalf("Read error = %v, want CloseError %d %q that is io.EOF", err, peerCloseCode, peerCloseReason)
	}
}

func TestClient_Close_PeerAnswersClose(t *testing.T) {
	peer := startPeer(t)
	client, err := Dial("http://"+peer.address+"/?t="+peerToken, "/ws")
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}

	err = client.Close()

	if err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestDial_Refused_ErrorNamesAddressAndStatus(t *testing.T) {
	peer := startPeer(t)
	for _, tc := range []struct {
		name, url, path, want string
	}{
		{"wrong token", "http://" + peer.address + "/?t=wrong", "/ws", "403, not 303"},
		{"upgrade refused", "http://" + peer.address + "/?t=" + peerToken, "/nowhere", "answered the upgrade with 403"},
		{"bad url", "http://%zz", "/ws", "parsing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Dial(tc.url, tc.path)

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Dial error = %v, want one containing %q", err, tc.want)
			}
		})
	}
}

func TestSend_StatusHeaderAndBody(t *testing.T) {
	peer := startPeer(t)

	response, err := Send(peer.address, "GET /plain HTTP/1.1\r\nHost: "+peer.address+"\r\n\r\n")

	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if response.Status != 200 || response.Get("CONTENT-TYPE") != "text/plain" || string(response.Body) != "hello" {
		t.Errorf("Send = %d, %q, %q; want 200, text/plain, hello", response.Status, response.Get("content-type"), response.Body)
	}
	if got := response.Header["x-twice"]; len(got) != 2 || response.Get("x-missing") != "" {
		t.Errorf("x-twice = %q, x-missing = %q; want both values and none", got, response.Get("x-missing"))
	}
}

func TestSend_NothingListening_ErrorNamesAddress(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}

	_, err = Send(address, "GET / HTTP/1.1\r\n\r\n")

	if err == nil || !strings.Contains(err.Error(), address) {
		t.Fatalf("Send error = %v, want one naming %s", err, address)
	}
}

func TestSend_MalformedReply_Error(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
	}{
		{"short status line", "HTTP/1.1\r\n\r\n"},
		{"status not a number", "HTTP/1.1 abc OK\r\n\r\n"},
		{"header line without colon", "HTTP/1.1 200 OK\r\nbroken\r\n\r\n"},
		{"bad content length", "HTTP/1.1 200 OK\r\nContent-Length: -1\r\n\r\n"},
		{"body cut short", "HTTP/1.1 200 OK\r\nContent-Length: 9\r\n\r\nabc"},
		{"no blank line", "HTTP/1.1 200 OK\r\nA: b\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			address := replyOnce(t, tc.reply)

			_, err := Send(address, "GET / HTTP/1.1\r\n\r\n")

			if err == nil || !strings.Contains(err.Error(), address) {
				t.Fatalf("Send error = %v, want one naming %s", err, address)
			}
		})
	}
}

// replyOnce listens on a loopback port, answers one connection with reply after reading its
// request, closes it and returns the address.
func replyOnce(t *testing.T, reply string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }() // The reply is sent; nothing more to act on.
		_, _, _ = readPeerRequest(bufio.NewReader(conn))
		_, _ = io.WriteString(conn, reply)
	}()
	t.Cleanup(func() {
		_ = listener.Close() // Ends Accept if Send never dialled.
		<-done
	})
	return listener.Addr().String()
}
