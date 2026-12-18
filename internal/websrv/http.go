package websrv

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
)

// The parser's bounds. A request over any of them is refused with 431.
const (
	// maxRequestLine bounds the request line, without its CRLF.
	maxRequestLine = 4096
	// maxHeaderBytes bounds the header block: every field line with its CRLF, without the
	// request line and the empty line that ends the block.
	maxHeaderBytes = 8192
	// maxHeaderFields bounds the number of field lines.
	maxHeaderFields = 64
)

// The statuses the parser and the body reader refuse with.
const (
	statusBadRequest      = 400
	statusContentTooLarge = 413
	statusHeaderTooLarge  = 431
)

// httpVersion is the one protocol version the parser accepts and the writer speaks.
const httpVersion = "HTTP/1.1"

// The header fields the parser treats specially, lower-cased as in requestHead.header.
const (
	fieldContentLength    = "content-length"
	fieldCookie           = "cookie"
	fieldHost             = "host"
	fieldTransferEncoding = "transfer-encoding"
)

// statusText holds the reason phrase of each status capcom's web layer answers with. A status
// missing here is written with an empty reason phrase, which HTTP/1.1 allows.
var statusText = map[int]string{
	200: "OK",
	303: "See Other",
	400: "Bad Request",
	401: "Unauthorized",
	403: "Forbidden",
	404: "Not Found",
	405: "Method Not Allowed",
	408: "Request Timeout",
	413: "Content Too Large",
	426: "Upgrade Required",
	431: "Request Header Fields Too Large",
	500: "Internal Server Error",
	503: "Service Unavailable",
}

// Request is one HTTP request as a route's handler sees it: the method, the percent-decoded
// path (always starting with "/"), the decoded query and the body (nil when there is none).
type Request struct {
	Method, Path string
	Query        url.Values
	Body         []byte
}

// Response is a handler's answer. The writer adds Content-Length, Content-Type when ContentType
// is set, "Content-Encoding: gzip" when IsGzip (Body is then already gzip-compressed) and the
// fixed headers every response carries.
type Response struct {
	Status      int
	ContentType string
	IsGzip      bool
	Body        []byte
}

// requestHead is a parsed request line and header block.
type requestHead struct {
	method string
	// path is percent-decoded, starts with "/" and holds no control byte.
	path  string
	query url.Values
	// header maps lower-cased field names to their values; a repeated field's values are joined
	// with ", " ("; " for Cookie).
	header map[string]string
	// contentLength is the declared body length, 0 when the request declares none.
	contentLength int
}

// statusError is a request the parser or the body reader refuses, with the status that answers
// it: 400, 413 or 431.
type statusError struct {
	status int
	reason string
}

// Error renders the refusal with its status.
func (e *statusError) Error() string {
	return fmt.Sprintf("websrv: request refused with %d %s: %s", e.status, statusText[e.status], e.reason)
}

// refuse returns a statusError for status with a formatted reason.
func refuse(status int, format string, args ...any) error {
	return &statusError{status: status, reason: fmt.Sprintf(format, args...)}
}

// header is one response field a caller adds, written in the caller's order.
type header struct {
	name, value string
}

// parseHead reads one request line and header block from reader and returns the parsed head.
// A request it refuses is a *statusError carrying 400 or 431; it then stops reading at the
// first byte past a bound, so a hostile peer cannot make it buffer more than the bounds allow.
// Any other error is the reader's own (a closed connection, a deadline) and needs no answer.
//
// It accepts HTTP/1.1 only, an origin-form target only, and requires a non-empty Host. It
// refuses with 400: Transfer-Encoding, a folded field line, a bare LF or CR, a repeated Host or
// Content-Length and a Content-Length that is not a decimal number; with 431: a request line
// over maxRequestLine bytes, a header block over maxHeaderBytes and more than maxHeaderFields
// fields.
func parseHead(reader *bufio.Reader) (requestHead, error) {
	line, err := readLine(reader, maxRequestLine, "request line")
	if err != nil {
		return requestHead{}, err
	}
	head, err := parseRequestLine(line)
	if err != nil {
		return requestHead{}, err
	}
	head.header, err = readHeaderBlock(reader)
	if err != nil {
		return requestHead{}, err
	}
	if head.header[fieldHost] == "" {
		return requestHead{}, refuse(statusBadRequest, "no Host header")
	}
	head.contentLength, err = parseContentLength(head.header)
	if err != nil {
		return requestHead{}, err
	}
	return head, nil
}

// readBody reads a body of the declared length from reader. A length over maxBody is refused
// with a 413 *statusError before a byte is read, so the allocation never exceeds maxBody. A
// body that ends early is the reader's error.
func readBody(reader io.Reader, length, maxBody int) ([]byte, error) {
	if length > maxBody {
		return nil, refuse(statusContentTooLarge, "body of %d bytes is over the %d-byte cap", length, maxBody)
	}
	if length <= 0 {
		return nil, nil
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(reader, body); err != nil {
		return nil, fmt.Errorf("websrv: read request body: %w", err)
	}
	return body, nil
}

// writeResponse writes response to writer as one HTTP/1.1 message: the status line, the
// response's own fields, the caller's extra fields in order, then "Connection: close",
// "X-Content-Type-Options: nosniff", "Cache-Control: no-store" and
// "Referrer-Policy: no-referrer", and the body. A status outside 100..999, or a field name or
// value that would break the message (a control byte, an empty or non-token name), is an error
// and nothing is written.
func writeResponse(writer io.Writer, response Response, extra ...header) error {
	if response.Status < 100 || response.Status > 999 {
		return fmt.Errorf("websrv: write response: status %d is not an HTTP status", response.Status)
	}
	fields := make([]header, 0, len(extra)+7)
	if response.ContentType != "" {
		fields = append(fields, header{"Content-Type", response.ContentType})
	}
	fields = append(fields, header{"Content-Length", strconv.Itoa(len(response.Body))})
	if response.IsGzip {
		fields = append(fields, header{"Content-Encoding", "gzip"})
	}
	fields = append(fields, extra...)
	fields = append(fields,
		header{"Connection", "close"},
		header{"X-Content-Type-Options", "nosniff"},
		header{"Cache-Control", "no-store"},
		header{"Referrer-Policy", "no-referrer"},
	)

	var message strings.Builder
	fmt.Fprintf(&message, "%s %d %s\r\n", httpVersion, response.Status, statusText[response.Status])
	for _, field := range fields {
		if !isToken(field.name) || !isFieldValue(field.value) {
			return fmt.Errorf("websrv: write response: header %q has an invalid name or value", field.name)
		}
		fmt.Fprintf(&message, "%s: %s\r\n", field.name, field.value)
	}
	message.WriteString("\r\n")
	message.Write(response.Body)
	if _, err := io.WriteString(writer, message.String()); err != nil {
		return fmt.Errorf("websrv: write response: %w", err)
	}
	return nil
}

// readLine reads one CRLF-terminated line from reader and returns it without the CRLF. A line
// over limit bytes is refused with 431 once limit+2 bytes are read without its end; a line
// ending in a bare LF, or holding a bare CR, with 400. what names the line in a refusal.
func readLine(reader *bufio.Reader, limit int, what string) (string, error) {
	var line []byte
	for {
		chunk, err := reader.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > limit+2 {
			return "", refuse(statusHeaderTooLarge, "%s is over %d bytes", what, limit)
		}
		if err == nil {
			break
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return "", fmt.Errorf("websrv: read %s: %w", what, err)
		}
	}
	content, isCRLF := strings.CutSuffix(string(line), "\r\n")
	if !isCRLF {
		return "", refuse(statusBadRequest, "%s ends in a bare LF", what)
	}
	if strings.IndexByte(content, '\r') >= 0 {
		return "", refuse(statusBadRequest, "%s holds a bare CR", what)
	}
	return content, nil
}

// parseRequestLine parses "<method> <origin-form target> HTTP/1.1" into a head without fields.
func parseRequestLine(line string) (requestHead, error) {
	parts := strings.Split(line, " ")
	if len(parts) != 3 {
		return requestHead{}, refuse(statusBadRequest, "request line is not \"<method> <target> %s\"", httpVersion)
	}
	method, target, version := parts[0], parts[1], parts[2]
	if !isToken(method) {
		return requestHead{}, refuse(statusBadRequest, "method %q is not a token", method)
	}
	if version != httpVersion {
		return requestHead{}, refuse(statusBadRequest, "version %q is not %s", version, httpVersion)
	}
	path, query, err := parseTarget(target)
	if err != nil {
		return requestHead{}, err
	}
	return requestHead{method: method, path: path, query: query}, nil
}

// parseTarget splits an origin-form target into its percent-decoded path and its query. The
// decoded path may hold no control byte, so it can never smuggle a line break into a header
// built from it.
func parseTarget(target string) (string, url.Values, error) {
	if !strings.HasPrefix(target, "/") {
		return "", nil, refuse(statusBadRequest, "target %q is not in origin form", target)
	}
	for i := 0; i < len(target); i++ {
		if target[i] <= ' ' || target[i] >= 0x7f || target[i] == '#' {
			return "", nil, refuse(statusBadRequest, "target holds the byte %#x", target[i])
		}
	}
	rawPath, rawQuery, _ := strings.Cut(target, "?")
	path, err := url.PathUnescape(rawPath)
	if err != nil {
		return "", nil, refuse(statusBadRequest, "path %q: %v", rawPath, err)
	}
	if strings.ContainsFunc(path, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return "", nil, refuse(statusBadRequest, "path %q decodes to a control byte", rawPath)
	}
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return "", nil, refuse(statusBadRequest, "query %q: %v", rawQuery, err)
	}
	return path, query, nil
}

// readHeaderBlock reads field lines up to the empty line that ends the block and returns them
// by lower-cased name.
func readHeaderBlock(reader *bufio.Reader) (map[string]string, error) {
	fields := make(map[string]string)
	used, count := 0, 0
	for {
		line, err := readLine(reader, max(maxHeaderBytes-used-2, 0), "header block")
		if err != nil {
			return nil, err
		}
		if line == "" {
			return fields, nil
		}
		count++
		if count > maxHeaderFields {
			return nil, refuse(statusHeaderTooLarge, "header block has over %d fields", maxHeaderFields)
		}
		used += len(line) + 2
		if err := addField(fields, line); err != nil {
			return nil, err
		}
	}
}

// addField parses one field line into fields, refusing what parseHead's contract refuses.
func addField(fields map[string]string, line string) error {
	if line[0] == ' ' || line[0] == '\t' {
		return refuse(statusBadRequest, "folded header line %q", line)
	}
	name, value, hasColon := strings.Cut(line, ":")
	if !hasColon || !isToken(name) {
		return refuse(statusBadRequest, "header line %q is not \"<name>: <value>\"", line)
	}
	value = strings.Trim(value, " \t")
	if !isFieldValue(value) {
		return refuse(statusBadRequest, "header %q holds a control byte", name)
	}
	name = strings.ToLower(name)
	previous, isRepeated := fields[name]
	switch {
	case name == fieldTransferEncoding:
		return refuse(statusBadRequest, "Transfer-Encoding is not supported")
	case isRepeated && (name == fieldHost || name == fieldContentLength):
		return refuse(statusBadRequest, "header %q is repeated", name)
	case isRepeated && name == fieldCookie:
		value = previous + "; " + value
	case isRepeated:
		value = previous + ", " + value
	}
	fields[name] = value
	return nil
}

// parseContentLength returns the declared body length, 0 when the header is absent.
func parseContentLength(fields map[string]string) (int, error) {
	value, isPresent := fields[fieldContentLength]
	if !isPresent {
		return 0, nil
	}
	if value == "" || strings.Trim(value, "0123456789") != "" {
		return 0, refuse(statusBadRequest, "Content-Length %q is not a decimal number", value)
	}
	length, err := strconv.Atoi(value)
	if err != nil {
		return 0, refuse(statusBadRequest, "Content-Length %q is out of range", value)
	}
	return length, nil
}

// isToken reports whether s is a non-empty HTTP token (RFC 9110 section 5.6.2), as a method or
// a field name must be.
func isToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlphanumeric := c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !isAlphanumeric && !strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c)) {
			return false
		}
	}
	return true
}

// isFieldValue reports whether s may stand as a field value: no control byte but HTAB.
func isFieldValue(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' && s[i] != '\t' || s[i] == 0x7f {
			return false
		}
	}
	return true
}
