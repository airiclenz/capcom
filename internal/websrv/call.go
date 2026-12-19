package websrv

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// maxReplyBody bounds the body of a reply Call reads; a longer one is an error.
const maxReplyBody = 4 << 20

// The parts of a printed address (Instance.URL) ParseAddress reads.
const (
	addressScheme     = "http"
	addressTokenParam = "t"
)

// The reply header fields Call reads, lower-cased as readHeaderBlock keys them.
const (
	fieldContentType     = "content-type"
	fieldContentEncoding = "content-encoding"
)

// gzipEncoding is the Content-Encoding that sets Response.IsGzip.
const gzipEncoding = "gzip"

// ErrGone is what Call's error wraps when nothing answered at the address: the dial failed
// (refused, unreachable, or ctx ended while dialling) or the connection closed before a full
// status line arrived.
var ErrGone = errors.New("nothing answered")

// errBadReply is what Call's error wraps when a reply arrived but cannot be used: it is
// malformed, cut short after its status line, or its body is over maxReplyBody.
var errBadReply = errors.New("bad reply")

// dial is the one dial the package makes, net.Dialer's DialContext unless a test swapped it
// through SwapDial.
var dial = (&net.Dialer{}).DialContext

// SwapDial replaces the dial Call connects through with fn and returns the function that puts
// the previous one back. It is a test hook for replacing or counting dials: it swaps a package
// variable, so a test that calls it never runs in parallel.
func SwapDial(fn func(ctx context.Context, network, address string) (net.Conn, error)) (restore func()) {
	saved := dial
	dial = fn
	return func() { dial = saved }
}

// ParseAddress splits an address printed as Instance.URL renders it, http://host:port/?t=<token>,
// into its host:port and its token. The scheme must be http, the host must carry a port, the
// path must be "/" or empty and the token must be non-empty base64url. No error names the
// token: an address that fails is described, never echoed.
func ParseAddress(address string) (hostPort, token string, err error) {
	parsed, err := url.Parse(address)
	if err != nil {
		// url's error quotes the whole address, token included, so it is described instead.
		return "", "", errors.New("websrv: address is not a URL of the form http://host:port/?t=<token>")
	}
	if parsed.Scheme != addressScheme || parsed.Opaque != "" || parsed.User != nil {
		return "", "", errors.New("websrv: address does not start with http://host:port/")
	}
	hostName, port, err := net.SplitHostPort(parsed.Host)
	if err != nil || hostName == "" || port == "" {
		return "", "", fmt.Errorf("websrv: address host %q is not host:port", parsed.Host)
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", "", fmt.Errorf("websrv: address for %s has a path other than /", parsed.Host)
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return "", "", fmt.Errorf("websrv: address for %s has a malformed query", parsed.Host)
	}
	token = query.Get(addressTokenParam)
	if token == "" {
		return "", "", fmt.Errorf("websrv: address for %s carries no token (?t=)", parsed.Host)
	}
	if !isBase64URL(token) {
		return "", "", fmt.Errorf("websrv: address for %s carries a token that is not base64url", parsed.Host)
	}
	return parsed.Host, token, nil
}

// Call sends request to the AuthBearer server at address (the text of Instance.URL) and
// returns its reply. The token travels in "Authorization: Bearer <token>", never in the request
// line; one request per connection, with Host from the address, "Connection: close" and
// Content-Length when there is a body. ctx bounds the dial and the reply.
//
// Any HTTP status is a Response with a nil error, a 401 for a wrong token included. A bad
// address or request is an error before any dial. errors.Is(err, ErrGone) holds when nothing
// answered (see ErrGone). ctx ending after the dial is ctx's error, wrapped. A malformed reply,
// one cut short after its status line and one with a body over 4 MiB are errors that are not
// ErrGone. Every error names the host and port, never the token.
func Call(ctx context.Context, address string, request Request) (Response, error) {
	hostPort, token, err := ParseAddress(address)
	if err != nil {
		return Response{}, err
	}
	message, err := formatRequest(hostPort, token, request)
	if err != nil {
		return Response{}, fmt.Errorf("websrv: call %s: %w", hostPort, err)
	}

	conn, err := dial(ctx, "tcp", hostPort)
	if err != nil {
		return Response{}, fmt.Errorf("websrv: call %s: %w: %w", hostPort, ErrGone, err)
	}
	// The reply is read, or the call has failed, by the time this runs: a close error is moot.
	defer func() { _ = conn.Close() }()
	// Closing the connection is what ends a blocked write or read when ctx ends; callError then
	// reports ctx's error, so the close's own error is moot.
	stopWatch := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopWatch()

	// A server may answer before reading the whole request (a refused body), so the reply is
	// read even when the write failed.
	_, writeErr := conn.Write(message)
	response, readErr := readReply(bufio.NewReader(conn))
	if readErr == nil {
		return response, nil
	}
	return Response{}, callError(ctx, hostPort, writeErr, readErr)
}

// callError names hostPort in the error of a call that dialled but got no usable reply: ctx's
// error when ctx ended, else the read's error, with the write's error in its place when the
// write failed and nothing answered.
func callError(ctx context.Context, hostPort string, writeErr, readErr error) error {
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("websrv: call %s: %w", hostPort, ctx.Err())
	case writeErr != nil && errors.Is(readErr, ErrGone):
		return fmt.Errorf("websrv: call %s: %w: send request: %w", hostPort, ErrGone, writeErr)
	default:
		return fmt.Errorf("websrv: call %s: %w", hostPort, readErr)
	}
}

// formatRequest renders request as one HTTP/1.1 message to hostPort: the request line with the
// escaped path and encoded query, then Host, "Authorization: Bearer <token>",
// "Connection: close", Content-Length when the body is not empty, and the body. A method that
// is not a token or a path that does not start with "/" is an error naming neither host nor
// token; token must already be base64url, as ParseAddress guarantees.
func formatRequest(hostPort, token string, request Request) ([]byte, error) {
	if !isToken(request.Method) {
		return nil, fmt.Errorf("method %q is not a token", request.Method)
	}
	if !strings.HasPrefix(request.Path, "/") {
		return nil, fmt.Errorf("path %q does not start with /", request.Path)
	}
	target := (&url.URL{Path: request.Path}).EscapedPath()
	if len(request.Query) > 0 {
		target += "?" + request.Query.Encode()
	}

	var message bytes.Buffer
	fmt.Fprintf(&message, "%s %s %s\r\n", request.Method, target, httpVersion)
	fmt.Fprintf(&message, "Host: %s\r\n", hostPort)
	fmt.Fprintf(&message, "Authorization: %s %s\r\n", bearerScheme, token)
	message.WriteString("Connection: close\r\n")
	if len(request.Body) > 0 {
		fmt.Fprintf(&message, "Content-Length: %d\r\n", len(request.Body))
	}
	message.WriteString("\r\n")
	message.Write(request.Body)
	return message.Bytes(), nil
}

// readReply reads one reply from reader with the server parser's bounds: the status line, the
// header block and a body of the declared Content-Length, or up to EOF when none is declared.
// A connection that ends before a full status line is an error wrapping ErrGone; a malformed
// reply, one cut short later and one with a body over maxReplyBody wrap errBadReply. Any other
// error is the reader's own.
func readReply(reader *bufio.Reader) (Response, error) {
	line, err := readLine(reader, maxRequestLine, "status line")
	if err != nil {
		var refusal *statusError
		if errors.As(err, &refusal) {
			return Response{}, asBadReply(err)
		}
		return Response{}, fmt.Errorf("%w: %w", ErrGone, err)
	}
	status, err := parseStatusLine(line)
	if err != nil {
		return Response{}, err
	}
	fields, err := readHeaderBlock(reader)
	if err != nil {
		return Response{}, asBadReply(err)
	}
	body, err := readReplyBody(reader, fields)
	if err != nil {
		return Response{}, err
	}
	return Response{
		Status:      status,
		ContentType: fields[fieldContentType],
		IsGzip:      strings.EqualFold(fields[fieldContentEncoding], gzipEncoding),
		Body:        body,
	}, nil
}

// asBadReply wraps err, met while reading a reply, in errBadReply. A parser refusal, whose
// text speaks of a request, gives only its reason; any other error, such as the connection
// ending after the status line, is wrapped whole.
func asBadReply(err error) error {
	var refusal *statusError
	if errors.As(err, &refusal) {
		return fmt.Errorf("%w: %s", errBadReply, refusal.reason)
	}
	return fmt.Errorf("%w: %w", errBadReply, err)
}

// parseStatusLine reads the status code from "HTTP/1.1 <3 digits> <reason>"; the reason
// phrase may be empty or missing.
func parseStatusLine(line string) (int, error) {
	version, rest, _ := strings.Cut(line, " ")
	code, _, _ := strings.Cut(rest, " ")
	if version != httpVersion {
		return 0, fmt.Errorf("%w: status line %q is not %s", errBadReply, line, httpVersion)
	}
	status, err := strconv.Atoi(code)
	if err != nil || len(code) != 3 || status < 100 {
		return 0, fmt.Errorf("%w: status line %q has no three-digit status", errBadReply, line)
	}
	return status, nil
}

// readReplyBody reads the reply body: exactly the declared Content-Length, or everything up to
// EOF when none is declared. A declared length over maxReplyBody is refused before a byte is
// read; an undeclared body is read no further than one byte past the cap.
func readReplyBody(reader io.Reader, fields map[string]string) ([]byte, error) {
	limit := int64(maxReplyBody + 1)
	_, hasLength := fields[fieldContentLength]
	length := 0
	if hasLength {
		declared, err := parseContentLength(fields)
		if err != nil {
			return nil, asBadReply(err)
		}
		if declared > maxReplyBody {
			return nil, fmt.Errorf("%w: body of %d bytes is over the %d-byte cap", errBadReply, declared, maxReplyBody)
		}
		length, limit = declared, int64(declared)
	}

	body, err := io.ReadAll(io.LimitReader(reader, limit))
	switch {
	case err != nil:
		return nil, asBadReply(err)
	case hasLength && len(body) < length:
		return nil, fmt.Errorf("%w: body ends after %d of %d bytes", errBadReply, len(body), length)
	case len(body) > maxReplyBody:
		return nil, fmt.Errorf("%w: body runs past the %d-byte cap", errBadReply, maxReplyBody)
	}
	return body, nil
}

// isBase64URL reports whether s holds only the characters of unpadded base64url, the alphabet
// a server token is written in.
func isBase64URL(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlphanumeric := c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !isAlphanumeric && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
