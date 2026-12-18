package websrv

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
)

// testMask is the masking key the test client frames carry: RFC 6455 section 5.7's.
var testMask = [maskKeyBytes]byte{0x37, 0xfa, 0x21, 0x3d}

// maskedFrame encodes a client frame with first as its first byte (FIN, reserved bits and
// opcode) and payload masked with testMask.
func maskedFrame(t *testing.T, first byte, payload []byte) []byte {
	t.Helper()
	encoded := []byte{first}
	length := len(payload)
	switch {
	case length < extendedLength16Marker:
		encoded = append(encoded, frameHeaderMaskBit|byte(length))
	case length <= math.MaxUint16:
		encoded = append(encoded, frameHeaderMaskBit|extendedLength16Marker)
		encoded = binary.BigEndian.AppendUint16(encoded, uint16(length))
	default:
		encoded = append(encoded, frameHeaderMaskBit|extendedLength64Marker)
		encoded = binary.BigEndian.AppendUint64(encoded, uint64(length))
	}
	encoded = append(encoded, testMask[:]...)
	for i, b := range payload {
		encoded = append(encoded, b^testMask[i%maskKeyBytes])
	}
	return encoded
}

func readFrom(raw []byte, maxPayload int) (frame, error) {
	return readFrame(bufio.NewReader(bytes.NewReader(raw)), maxPayload)
}

func TestAcceptKey_RFCSample(t *testing.T) {
	t.Parallel()

	got := acceptKey("dGhlIHNhbXBsZSBub25jZQ==")

	if got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Errorf("acceptKey = %q, want s3pPLMBiTxaQ9kYGzzhZRbK+xOo=", got)
	}
}

// upgradeHead returns a valid upgrade head with the given fields replaced; an empty value drops
// the field.
func upgradeHead(t *testing.T, replace map[string]string) requestHead {
	t.Helper()
	header := map[string]string{
		fieldHost:             "127.0.0.1:8080",
		fieldUpgrade:          "websocket",
		fieldConnection:       "Upgrade",
		fieldWebsocketVersion: "13",
		fieldWebsocketKey:     "dGhlIHNhbXBsZSBub25jZQ==",
	}
	for name, value := range replace {
		if value == "" {
			delete(header, name)
			continue
		}
		header[name] = value
	}
	return requestHead{method: "GET", path: "/ws", header: header}
}

func TestCheckUpgrade_Accepts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		replace map[string]string
	}{
		{name: "the RFC sample handshake", replace: nil},
		{name: "tokens in any case", replace: map[string]string{fieldUpgrade: "WebSocket", fieldConnection: "UPGRADE"}},
		{name: "Connection holding a list", replace: map[string]string{fieldConnection: "keep-alive, Upgrade"}},
		{name: "Upgrade holding a list", replace: map[string]string{fieldUpgrade: "h2c, websocket"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			accept, err := checkUpgrade(upgradeHead(t, tt.replace))

			if err != nil || accept != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
				t.Errorf("checkUpgrade = %q, %v; want the RFC accept key", accept, err)
			}
		})
	}
}

func TestCheckUpgrade_RefusesWith426(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		replace map[string]string
	}{
		{name: "no Upgrade", replace: map[string]string{fieldUpgrade: ""}},
		{name: "Upgrade naming another protocol", replace: map[string]string{fieldUpgrade: "h2c"}},
		{name: "no Connection", replace: map[string]string{fieldConnection: ""}},
		{name: "Connection without upgrade", replace: map[string]string{fieldConnection: "keep-alive"}},
		{name: "no version", replace: map[string]string{fieldWebsocketVersion: ""}},
		{name: "version 8", replace: map[string]string{fieldWebsocketVersion: "8"}},
		{name: "no key", replace: map[string]string{fieldWebsocketKey: ""}},
		{name: "a key that is not base64", replace: map[string]string{fieldWebsocketKey: "not base64!"}},
		{name: "a key of 15 bytes", replace: map[string]string{fieldWebsocketKey: "AAAAAAAAAAAAAAAAAAAA"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := checkUpgrade(upgradeHead(t, tt.replace))

			var refusal *statusError
			if !errors.As(err, &refusal) || refusal.status != statusUpgradeRequired {
				t.Errorf("checkUpgrade error = %v, want a 426 refusal", err)
			}
		})
	}
}

func TestWriteUpgrade_WritesThe101(t *testing.T) {
	t.Parallel()
	var written strings.Builder

	err := writeUpgrade(&written, "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=")

	want := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: s3pPLMBiTxaQ9kYGzzhZRbK+xOo=\r\n\r\n"
	if err != nil || written.String() != want {
		t.Errorf("writeUpgrade wrote %q, %v; want %q", written.String(), err, want)
	}
}

func TestReadFrame_Accepts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  []byte
		want frame
	}{
		{
			name: "the RFC masked Hello",
			raw:  []byte{0x81, 0x85, 0x37, 0xfa, 0x21, 0x3d, 0x7f, 0x9f, 0x4d, 0x51, 0x58},
			want: frame{isFinal: true, opcode: opText, payload: []byte("Hello")},
		},
		{
			name: "the first fragment of the RFC fragmented text",
			raw:  maskedFrame(t, opText, []byte("Hel")),
			want: frame{isFinal: false, opcode: opText, payload: []byte("Hel")},
		},
		{
			name: "the last fragment of the RFC fragmented text",
			raw:  maskedFrame(t, frameHeaderFinalBit|opContinuation, []byte("lo")),
			want: frame{isFinal: true, opcode: opContinuation, payload: []byte("lo")},
		},
		{
			name: "a 126-byte payload under a 16-bit length",
			raw:  maskedFrame(t, frameHeaderFinalBit|opBinary, bytes.Repeat([]byte{7}, 126)),
			want: frame{isFinal: true, opcode: opBinary, payload: bytes.Repeat([]byte{7}, 126)},
		},
		{
			name: "a 65536-byte payload under a 64-bit length",
			raw:  maskedFrame(t, frameHeaderFinalBit|opBinary, bytes.Repeat([]byte{9}, 65536)),
			want: frame{isFinal: true, opcode: opBinary, payload: bytes.Repeat([]byte{9}, 65536)},
		},
		{
			name: "a ping of 125 bytes",
			raw:  maskedFrame(t, frameHeaderFinalBit|opPing, bytes.Repeat([]byte{1}, 125)),
			want: frame{isFinal: true, opcode: opPing, payload: bytes.Repeat([]byte{1}, 125)},
		},
		{
			name: "a control frame is not held to a smaller data cap",
			raw:  maskedFrame(t, frameHeaderFinalBit|opPong, []byte("pong")),
			want: frame{isFinal: true, opcode: opPong, payload: []byte("pong")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := readFrom(tt.raw, 65536)

			if err != nil || got.isFinal != tt.want.isFinal || got.opcode != tt.want.opcode ||
				!bytes.Equal(got.payload, tt.want.payload) {
				t.Errorf("readFrame = {%v %#x %d bytes}, %v; want {%v %#x %d bytes}", got.isFinal,
					got.opcode, len(got.payload), err, tt.want.isFinal, tt.want.opcode, len(tt.want.payload))
			}
		})
	}
}

func TestReadFrame_Refuses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		raw        []byte
		maxPayload int
		wantCode   int
	}{
		{
			name:       "the RFC unmasked Hello",
			raw:        []byte{0x81, 0x05, 'H', 'e', 'l', 'l', 'o'},
			maxPayload: maxMessage, wantCode: closeProtocolError,
		},
		{
			name:       "a reserved bit",
			raw:        maskedFrame(t, frameHeaderFinalBit|0x40|opText, []byte("x")),
			maxPayload: maxMessage, wantCode: closeProtocolError,
		},
		{
			name:       "an unknown opcode",
			raw:        maskedFrame(t, frameHeaderFinalBit|0x3, []byte("x")),
			maxPayload: maxMessage, wantCode: closeProtocolError,
		},
		{
			name:       "a fragmented ping",
			raw:        maskedFrame(t, opPing, []byte("x")),
			maxPayload: maxMessage, wantCode: closeProtocolError,
		},
		{
			name:       "a ping of 126 bytes",
			raw:        maskedFrame(t, frameHeaderFinalBit|opPing, bytes.Repeat([]byte{1}, 126)),
			maxPayload: maxMessage, wantCode: closeProtocolError,
		},
		{
			name:       "a data frame over the cap",
			raw:        maskedFrame(t, frameHeaderFinalBit|opBinary, bytes.Repeat([]byte{1}, 11)),
			maxPayload: 10, wantCode: closeMessageTooBig,
		},
		{
			name: "a length of 2^63-1 over an empty reader, refused before any payload read",
			raw: binary.BigEndian.AppendUint64(
				[]byte{frameHeaderFinalBit | opBinary, frameHeaderMaskBit | extendedLength64Marker},
				math.MaxInt64),
			maxPayload: maxMessage, wantCode: closeMessageTooBig,
		},
		{
			name: "a length with its top bit set",
			raw: binary.BigEndian.AppendUint64(
				[]byte{frameHeaderFinalBit | opBinary, frameHeaderMaskBit | extendedLength64Marker},
				math.MaxUint64),
			maxPayload: maxMessage, wantCode: closeMessageTooBig,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := readFrom(tt.raw, tt.maxPayload)

			var refusal *closeError
			if !errors.As(err, &refusal) || refusal.code != tt.wantCode {
				t.Errorf("readFrame error = %v, want a %d refusal", err, tt.wantCode)
			}
		})
	}
}

func TestReadFrame_TruncatedIsTheReadersError(t *testing.T) {
	t.Parallel()
	whole := maskedFrame(t, frameHeaderFinalBit|opText, []byte("Hello"))

	for cut := range len(whole) {
		_, err := readFrom(whole[:cut], maxMessage)

		var refusal *closeError
		if err == nil || errors.As(err, &refusal) {
			t.Errorf("readFrame over %d of %d bytes = %v, want the reader's error", cut, len(whole), err)
		}
	}
}

func TestWriteFrame_EncodesUnmasked(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		outgoing   frame
		wantHeader []byte
	}{
		{
			name:       "the RFC unmasked Hello",
			outgoing:   frame{isFinal: true, opcode: opText, payload: []byte("Hello")},
			wantHeader: []byte{0x81, 0x05},
		},
		{
			name:       "a fragment without FIN",
			outgoing:   frame{isFinal: false, opcode: opText, payload: []byte("Hel")},
			wantHeader: []byte{0x01, 0x03},
		},
		{
			name:       "a 126-byte payload under a 16-bit length",
			outgoing:   frame{isFinal: true, opcode: opBinary, payload: make([]byte, 126)},
			wantHeader: []byte{0x82, 0x7e, 0x00, 0x7e},
		},
		{
			name:       "the RFC 256-byte binary",
			outgoing:   frame{isFinal: true, opcode: opBinary, payload: make([]byte, 256)},
			wantHeader: []byte{0x82, 0x7e, 0x01, 0x00},
		},
		{
			name:       "the RFC 64 KiB binary under a 64-bit length",
			outgoing:   frame{isFinal: true, opcode: opBinary, payload: make([]byte, 65536)},
			wantHeader: []byte{0x82, 0x7f, 0, 0, 0, 0, 0, 0x01, 0x00, 0x00},
		},
		{
			name:       "an empty ping",
			outgoing:   frame{isFinal: true, opcode: opPing},
			wantHeader: []byte{0x89, 0x00},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var written bytes.Buffer

			err := writeFrame(&written, tt.outgoing)

			want := append(append([]byte{}, tt.wantHeader...), tt.outgoing.payload...)
			if err != nil || !bytes.Equal(written.Bytes(), want) {
				t.Errorf("writeFrame wrote % x..., %v; want % x...", firstBytes(written.Bytes()), err, firstBytes(want))
			}
		})
	}
}

// firstBytes returns at most the first 12 bytes of encoded, for a readable failure.
func firstBytes(encoded []byte) []byte {
	return encoded[:min(len(encoded), 12)]
}

func FuzzReadFrame(f *testing.F) {
	f.Add([]byte{0x81, 0x85, 0x37, 0xfa, 0x21, 0x3d, 0x7f, 0x9f, 0x4d, 0x51, 0x58})
	f.Add([]byte{0x81, 0x05, 'H', 'e', 'l', 'l', 'o'})
	f.Add([]byte{0x89, 0x80, 1, 2, 3, 4})
	f.Add([]byte{0x82, 0xfe, 0x00, 0x7e, 1, 2, 3, 4})
	f.Add(binary.BigEndian.AppendUint64([]byte{0x82, 0xff}, math.MaxInt64))
	f.Fuzz(func(t *testing.T, raw []byte) {
		got, err := readFrom(raw, maxMessage)

		if err == nil && len(got.payload) > maxMessage {
			t.Errorf("readFrame returned %d bytes, over the %d-byte cap", len(got.payload), maxMessage)
		}
		if err == nil && isControl(got.opcode) && len(got.payload) > maxControlPayload {
			t.Errorf("readFrame returned a control frame of %d bytes", len(got.payload))
		}
	})
}
