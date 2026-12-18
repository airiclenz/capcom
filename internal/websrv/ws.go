package websrv

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"strings"
)

// statusUpgradeRequired answers a request to a Session route that is not a valid websocket
// upgrade.
const statusUpgradeRequired = 426

// The handshake's fixed values (RFC 6455 section 4).
const (
	// websocketGUID is appended to the client's key before hashing it into the accept key.
	websocketGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	// websocketVersion is the one protocol version the handshake accepts.
	websocketVersion = "13"
	// websocketKeyBytes is the decoded length of a valid Sec-WebSocket-Key.
	websocketKeyBytes = 16
)

// The upgrade request's header fields, lower-cased as in requestHead.header, and the tokens the
// handshake looks for in them.
const (
	fieldConnection        = "connection"
	fieldUpgrade           = "upgrade"
	fieldWebsocketKey      = "sec-websocket-key"
	fieldWebsocketVersion  = "sec-websocket-version"
	upgradeTokenWebsocket  = "websocket"
	connectionTokenUpgrade = "upgrade"
)

// The frame layout (RFC 6455 section 5.2).
const (
	frameHeaderFinalBit     = 0x80
	frameHeaderReservedBits = 0x70
	frameHeaderOpcodeBits   = 0x0f
	frameHeaderMaskBit      = 0x80
	frameHeaderLengthBits   = 0x7f
	// extendedLength16Marker in the length field says a 16-bit length follows.
	extendedLength16Marker = 126
	// extendedLength64Marker in the length field says a 64-bit length follows.
	extendedLength64Marker = 127
	// maxFrameHeaderBytes is a server frame's longest header: two bytes and a 64-bit length.
	maxFrameHeaderBytes = 2 + 8
	maskKeyBytes        = 4
	// controlOpcodeThreshold is the lowest control opcode; every control opcode is at or above it.
	controlOpcodeThreshold = 0x8
	// maxControlPayload bounds a control frame's payload.
	maxControlPayload = 125
	// closeCodeBytes is the length of the code that starts a close payload.
	closeCodeBytes = 2
	// maxCloseReasonBytes bounds the reason that follows the code in a close payload.
	maxCloseReasonBytes = maxControlPayload - closeCodeBytes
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

// The close codes the session sends on its own account (RFC 6455 section 7.4.1).
const (
	closeProtocolError  = 1002
	closeInvalidPayload = 1007
	closeMessageTooBig  = 1009
)

// frame is one websocket frame with its payload unmasked.
type frame struct {
	isFinal bool
	opcode  byte
	payload []byte
}

// closeError is a frame or message the session refuses, with the close code that answers it:
// 1002, 1007 or 1009.
type closeError struct {
	code   int
	reason string
}

// Error renders the refusal with its close code.
func (e *closeError) Error() string {
	return fmt.Sprintf("websrv: websocket closed with %d: %s", e.code, e.reason)
}

// failWith returns a closeError for code with a formatted reason.
func failWith(code int, format string, args ...any) error {
	return &closeError{code: code, reason: fmt.Sprintf(format, args...)}
}

// checkUpgrade checks that head asks for a websocket upgrade this server speaks and returns the
// Sec-WebSocket-Accept value that answers it. It requires an Upgrade field holding the token
// "websocket", a Connection field holding "upgrade" (both case-insensitive), version 13 and a
// key that is 16 bytes in base64; it ignores extensions and subprotocols, so the answer offers
// neither. A head it refuses is a *statusError carrying 426.
func checkUpgrade(head requestHead) (string, error) {
	if !hasToken(head.header[fieldUpgrade], upgradeTokenWebsocket) {
		return "", refuse(statusUpgradeRequired, "Upgrade does not name websocket")
	}
	if !hasToken(head.header[fieldConnection], connectionTokenUpgrade) {
		return "", refuse(statusUpgradeRequired, "Connection does not hold upgrade")
	}
	if version := head.header[fieldWebsocketVersion]; version != websocketVersion {
		return "", refuse(statusUpgradeRequired, "Sec-WebSocket-Version %q is not %s", version, websocketVersion)
	}
	key := head.header[fieldWebsocketKey]
	decoded, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(decoded) != websocketKeyBytes {
		return "", refuse(statusUpgradeRequired, "Sec-WebSocket-Key %q is not %d bytes in base64", key, websocketKeyBytes)
	}
	return acceptKey(key), nil
}

// acceptKey derives the Sec-WebSocket-Accept value from a client's Sec-WebSocket-Key.
func acceptKey(key string) string {
	sum := sha1.Sum([]byte(key + websocketGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// writeUpgrade writes the 101 answer that completes a handshake checkUpgrade accepted, with the
// accept key it returned. The connection then carries websocket frames, so the answer has none of
// writeResponse's fixed fields.
func writeUpgrade(writer io.Writer, accept string) error {
	answer := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := io.WriteString(writer, answer); err != nil {
		return fmt.Errorf("websrv: write websocket upgrade: %w", err)
	}
	return nil
}

// hasToken reports whether the comma-separated list holds token, case-insensitively.
func hasToken(list, token string) bool {
	for item := range strings.SplitSeq(list, ",") {
		if strings.EqualFold(strings.TrimSpace(item), token) {
			return true
		}
	}
	return false
}

// readFrame reads one client frame from reader and returns it unmasked. A frame it refuses is a
// *closeError carrying 1002: a reserved bit, an unknown opcode, an unmasked frame, a fragmented
// control frame or a control payload over 125 bytes; or 1009: a data payload over maxPayload
// bytes. It refuses on the header alone, before it reads or allocates the payload, so a
// declared length can never make it buffer more than maxPayload (125 for a control frame). It
// checks neither the opcode's place in a message nor a text payload's encoding: Conn does. Any
// other error is the reader's own.
func readFrame(reader *bufio.Reader, maxPayload int) (frame, error) {
	var header [2]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return frame{}, fmt.Errorf("websrv: read websocket frame: %w", err)
	}
	parsed := frame{isFinal: header[0]&frameHeaderFinalBit != 0, opcode: header[0] & frameHeaderOpcodeBits}
	if err := checkFrameHeader(parsed, header); err != nil {
		return frame{}, err
	}
	length, err := readPayloadLength(reader, header[1]&frameHeaderLengthBits)
	if err != nil {
		return frame{}, err
	}
	if isControl(parsed.opcode) && length > maxControlPayload {
		return frame{}, failWith(closeProtocolError, "control frame of %d bytes is over %d", length, maxControlPayload)
	}
	if !isControl(parsed.opcode) && length > uint64(max(maxPayload, 0)) {
		return frame{}, failWith(closeMessageTooBig, "message is over the %d-byte cap", maxPayload)
	}

	var mask [maskKeyBytes]byte
	if _, err := io.ReadFull(reader, mask[:]); err != nil {
		return frame{}, fmt.Errorf("websrv: read websocket frame mask: %w", err)
	}
	parsed.payload = make([]byte, length)
	if _, err := io.ReadFull(reader, parsed.payload); err != nil {
		return frame{}, fmt.Errorf("websrv: read websocket frame payload: %w", err)
	}
	for i := range parsed.payload {
		parsed.payload[i] ^= mask[i%maskKeyBytes]
	}
	return parsed, nil
}

// checkFrameHeader refuses a frame whose first two bytes break RFC 6455 for a client frame.
func checkFrameHeader(parsed frame, header [2]byte) error {
	switch {
	case header[0]&frameHeaderReservedBits != 0:
		return failWith(closeProtocolError, "frame sets a reserved bit")
	case !isKnownOpcode(parsed.opcode):
		return failWith(closeProtocolError, "frame has the unknown opcode %#x", parsed.opcode)
	case header[1]&frameHeaderMaskBit == 0:
		return failWith(closeProtocolError, "client frame is not masked")
	case isControl(parsed.opcode) && !parsed.isFinal:
		return failWith(closeProtocolError, "control frame %#x is fragmented", parsed.opcode)
	}
	return nil
}

// readPayloadLength returns the payload length the header's 7-bit length field declares,
// reading the 16- or 64-bit extended length that follows it when the field says so.
func readPayloadLength(reader *bufio.Reader, field byte) (uint64, error) {
	var extended [8]byte
	var size int
	switch field {
	case extendedLength16Marker:
		size = 2
	case extendedLength64Marker:
		size = 8
	default:
		return uint64(field), nil
	}
	if _, err := io.ReadFull(reader, extended[:size]); err != nil {
		return 0, fmt.Errorf("websrv: read websocket frame length: %w", err)
	}
	if size == 2 {
		return uint64(binary.BigEndian.Uint16(extended[:size])), nil
	}
	return binary.BigEndian.Uint64(extended[:size]), nil
}

// writeFrame writes one server frame, unmasked as RFC 6455 requires, in a single Write call.
func writeFrame(writer io.Writer, outgoing frame) error {
	message := make([]byte, 0, maxFrameHeaderBytes+len(outgoing.payload))
	first := outgoing.opcode & frameHeaderOpcodeBits
	if outgoing.isFinal {
		first |= frameHeaderFinalBit
	}
	message = append(message, first)
	length := len(outgoing.payload)
	switch {
	case length < extendedLength16Marker:
		message = append(message, byte(length))
	case length <= math.MaxUint16:
		message = append(message, extendedLength16Marker)
		message = binary.BigEndian.AppendUint16(message, uint16(length))
	default:
		message = append(message, extendedLength64Marker)
		message = binary.BigEndian.AppendUint64(message, uint64(length))
	}
	message = append(message, outgoing.payload...)
	if _, err := writer.Write(message); err != nil {
		return fmt.Errorf("websrv: write websocket frame: %w", err)
	}
	return nil
}

// isControl reports whether opcode names a control frame: close, ping or pong.
func isControl(opcode byte) bool {
	return opcode >= controlOpcodeThreshold
}

// isKnownOpcode reports whether opcode is one RFC 6455 defines.
func isKnownOpcode(opcode byte) bool {
	switch opcode {
	case opContinuation, opText, opBinary, opClose, opPing, opPong:
		return true
	}
	return false
}
