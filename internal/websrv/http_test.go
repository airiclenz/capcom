package websrv

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

// requestLineOfLength returns a GET request line of exactly length bytes, without its CRLF.
func requestLineOfLength(t *testing.T, length int) string {
	t.Helper()
	const frame = len("GET / HTTP/1.1")
	return "GET /" + strings.Repeat("a", length-frame) + " HTTP/1.1"
}

// headerBlockOfSize returns field lines, Host first, of exactly size bytes with their CRLFs.
func headerBlockOfSize(t *testing.T, size int) string {
	t.Helper()
	const host = "Host: x\r\n"
	const frame = len("X-Fill: \r\n")
	return host + "X-Fill: " + strings.Repeat("v", size-len(host)-frame) + "\r\n"
}

// headerBlockOfFields returns count field lines, Host first.
func headerBlockOfFields(t *testing.T, count int) string {
	t.Helper()
	var block strings.Builder
	block.WriteString("Host: x\r\n")
	for i := 1; i < count; i++ {
		fmt.Fprintf(&block, "X-F%d: v\r\n", i)
	}
	return block.String()
}

func parse(raw string) (requestHead, error) {
	return parseHead(bufio.NewReader(strings.NewReader(raw)))
}

func TestParseHead_Accepts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  string
		want requestHead
	}{
		{
			name: "a plain GET",
			raw:  "GET / HTTP/1.1\r\nHost: 127.0.0.1:8080\r\n\r\n",
			want: requestHead{method: "GET", path: "/", query: map[string][]string{},
				header: map[string]string{"host": "127.0.0.1:8080"}},
		},
		{
			name: "repeated query keys keep every value in order",
			raw:  "GET /s?a=1&b=2&a=3 HTTP/1.1\r\nHost: x\r\n\r\n",
			want: requestHead{method: "GET", path: "/s",
				query:  map[string][]string{"a": {"1", "3"}, "b": {"2"}},
				header: map[string]string{"host": "x"}},
		},
		{
			name: "percent-encoding is decoded in path and query",
			raw:  "GET /a%20b/%E2%9C%93?t=a%2Bb+c&k%3D=%26 HTTP/1.1\r\nHost: x\r\n\r\n",
			want: requestHead{method: "GET", path: "/a b/✓",
				query:  map[string][]string{"t": {"a+b c"}, "k=": {"&"}},
				header: map[string]string{"host": "x"}},
		},
		{
			name: "field names are lower-cased and values trimmed",
			raw:  "POST /x HTTP/1.1\r\nHOST:  x \r\nOrigin:\thttp://x\t\r\nContent-Length: 5\r\n\r\n",
			want: requestHead{method: "POST", path: "/x", query: map[string][]string{},
				header:        map[string]string{"host": "x", "origin": "http://x", "content-length": "5"},
				contentLength: 5},
		},
		{
			name: "repeated fields are joined, Cookie with a semicolon",
			raw: "GET / HTTP/1.1\r\nHost: x\r\nConnection: keep-alive\r\nConnection: Upgrade\r\n" +
				"Cookie: a=1\r\nCookie: b=2\r\n\r\n",
			want: requestHead{method: "GET", path: "/", query: map[string][]string{},
				header: map[string]string{"host": "x", "connection": "keep-alive, Upgrade", "cookie": "a=1; b=2"}},
		},
		{
			name: "an empty field value is kept",
			raw:  "GET / HTTP/1.1\r\nHost: x\r\nX-Empty:\r\n\r\n",
			want: requestHead{method: "GET", path: "/", query: map[string][]string{},
				header: map[string]string{"host": "x", "x-empty": ""}},
		},
		{
			name: "Content-Length 0 with leading zeros",
			raw:  "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 000\r\n\r\n",
			want: requestHead{method: "POST", path: "/", query: map[string][]string{},
				header: map[string]string{"host": "x", "content-length": "000"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parse(tt.raw)

			if err != nil {
				t.Fatalf("parseHead: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseHead =\n%#v\nwant\n%#v", got, tt.want)
			}
		})
	}
}

func TestParseHead_Bounds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		raw        string
		wantStatus int // 0: accepted
	}{
		{"request line at the limit", requestLineOfLength(t, maxRequestLine) + "\r\nHost: x\r\n\r\n", 0},
		{"request line one over", requestLineOfLength(t, maxRequestLine+1) + "\r\nHost: x\r\n\r\n", 431},
		{"request line far over", requestLineOfLength(t, 3*maxRequestLine) + "\r\nHost: x\r\n\r\n", 431},
		{"header block at the limit", "GET / HTTP/1.1\r\n" + headerBlockOfSize(t, maxHeaderBytes) + "\r\n", 0},
		{"header block one over", "GET / HTTP/1.1\r\n" + headerBlockOfSize(t, maxHeaderBytes+1) + "\r\n", 431},
		{"header block over by a last line", "GET / HTTP/1.1\r\n" + headerBlockOfSize(t, maxHeaderBytes) + "A: b\r\n\r\n", 431},
		{"field count at the limit", "GET / HTTP/1.1\r\n" + headerBlockOfFields(t, maxHeaderFields) + "\r\n", 0},
		{"field count one over", "GET / HTTP/1.1\r\n" + headerBlockOfFields(t, maxHeaderFields+1) + "\r\n", 431},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse(tt.raw)

			assertStatus(t, err, tt.wantStatus)
		})
	}
}

func TestParseHead_Refuses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  string
	}{
		{"HTTP/1.0", "GET / HTTP/1.0\r\nHost: x\r\n\r\n"},
		{"HTTP/2.0", "GET / HTTP/2.0\r\nHost: x\r\n\r\n"},
		{"no version", "GET /\r\nHost: x\r\n\r\n"},
		{"a double space in the request line", "GET  / HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"a method that is no token", "G(T / HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"an absolute-form target", "GET http://x/ HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"an asterisk target", "OPTIONS * HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"an authority-form target", "CONNECT x:443 HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"a fragment in the target", "GET /a#b HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"a raw non-ASCII byte in the target", "GET /\xc3\xa9 HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"a bad percent escape in the path", "GET /%zz HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"a path decoding to CRLF", "GET /a%0D%0ASet-Cookie:x HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"a path decoding to NUL", "GET /a%00 HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"a bad percent escape in the query", "GET /?a=%zz HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"a semicolon in the query", "GET /?a=1;b=2 HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"no Host", "GET / HTTP/1.1\r\nAccept: */*\r\n\r\n"},
		{"an empty Host", "GET / HTTP/1.1\r\nHost: \r\n\r\n"},
		{"a repeated Host", "GET / HTTP/1.1\r\nHost: x\r\nHost: y\r\n\r\n"},
		{"Transfer-Encoding", "POST / HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\n"},
		{"Transfer-Encoding in any case", "POST / HTTP/1.1\r\nHost: x\r\ntransfer-ENCODING: identity\r\n\r\n"},
		{"a header folded with a space", "GET / HTTP/1.1\r\nHost: x\r\nX-A: b\r\n c\r\n\r\n"},
		{"a header folded with a tab", "GET / HTTP/1.1\r\nHost: x\r\nX-A: b\r\n\tc\r\n\r\n"},
		{"a bare LF ending the request line", "GET / HTTP/1.1\nHost: x\r\n\r\n"},
		{"a bare LF ending a field line", "GET / HTTP/1.1\r\nHost: x\n\r\n"},
		{"a bare LF ending the block", "GET / HTTP/1.1\r\nHost: x\r\n\n"},
		{"a bare CR in a field line", "GET / HTTP/1.1\r\nHost: x\rX-A: b\r\n\r\n"},
		{"a repeated Content-Length", "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 1\r\nContent-Length: 1\r\n\r\n"},
		{"a non-numeric Content-Length", "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: abc\r\n\r\n"},
		{"a signed Content-Length", "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: +5\r\n\r\n"},
		{"a negative Content-Length", "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: -1\r\n\r\n"},
		{"an empty Content-Length", "POST / HTTP/1.1\r\nHost: x\r\nContent-Length:\r\n\r\n"},
		{"a Content-Length list", "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 5, 5\r\n\r\n"},
		{"an out-of-range Content-Length", "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 99999999999999999999999\r\n\r\n"},
		{"a space before the colon", "GET / HTTP/1.1\r\nHost : x\r\n\r\n"},
		{"a field line without a colon", "GET / HTTP/1.1\r\nHost: x\r\nX-A\r\n\r\n"},
		{"an empty field name", "GET / HTTP/1.1\r\nHost: x\r\n: b\r\n\r\n"},
		{"a control byte in a field value", "GET / HTTP/1.1\r\nHost: x\r\nX-A: b\x00c\r\n\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse(tt.raw)

			assertStatus(t, err, statusBadRequest)
		})
	}
}

func TestParseHead_ReadError(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "GET / HTTP/1.1\r\nHost: x\r\n", "GET / HT"} {
		_, err := parse(raw)

		var refusal *statusError
		if !errors.Is(err, io.EOF) || errors.As(err, &refusal) {
			t.Errorf("parseHead(%q) = %v, want the reader's io.EOF and no refusal", raw, err)
		}
	}
}

func TestParseHead_LeavesTheBodyUnread(t *testing.T) {
	t.Parallel()
	reader := bufio.NewReader(strings.NewReader("POST /p HTTP/1.1\r\nHost: x\r\nContent-Length: 5\r\n\r\nhello"))

	head, err := parseHead(reader)
	if err != nil {
		t.Fatalf("parseHead: %v", err)
	}
	body, err := readBody(reader, head.contentLength, 5)

	if err != nil || string(body) != "hello" {
		t.Errorf("readBody = %q, %v; want \"hello\"", body, err)
	}
}

func TestReadBody(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name            string
		input           string
		length, maxBody int
		want            string
		wantStatus      int  // 413 for a refusal
		isReadError     bool // the reader's error
	}{
		{name: "at the cap", input: "abcd", length: 4, maxBody: 4, want: "abcd"},
		{name: "one over the cap", input: "abcde", length: 5, maxBody: 4, wantStatus: 413},
		{name: "no body", input: "", length: 0, maxBody: 0, want: ""},
		{name: "only the declared length", input: "abcdef", length: 3, maxBody: 10, want: "abc"},
		{name: "a body that ends early", input: "ab", length: 3, maxBody: 10, isReadError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := readBody(strings.NewReader(tt.input), tt.length, tt.maxBody)

			switch {
			case tt.wantStatus != 0:
				assertStatus(t, err, tt.wantStatus)
			case tt.isReadError:
				if !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Errorf("readBody error = %v, want io.ErrUnexpectedEOF", err)
				}
			case err != nil || string(got) != tt.want:
				t.Errorf("readBody = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

const fixedHeaders = "Connection: close\r\nX-Content-Type-Options: nosniff\r\n" +
	"Cache-Control: no-store\r\nReferrer-Policy: no-referrer\r\n"

func TestWriteResponse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		response Response
		extra    []header
		want     string
	}{
		{
			name:     "200 with a body",
			response: Response{Status: 200, ContentType: "text/html; charset=utf-8", Body: []byte("<p>hi</p>")},
			want: "HTTP/1.1 200 OK\r\nContent-Type: text/html; charset=utf-8\r\nContent-Length: 9\r\n" +
				fixedHeaders + "\r\n<p>hi</p>",
		},
		{
			name:     "303 with Location and a cookie",
			response: Response{Status: 303},
			extra: []header{{"Location", "/"},
				{"Set-Cookie", "capcom-8080=tok; Path=/; HttpOnly; SameSite=Strict"}},
			want: "HTTP/1.1 303 See Other\r\nContent-Length: 0\r\nLocation: /\r\n" +
				"Set-Cookie: capcom-8080=tok; Path=/; HttpOnly; SameSite=Strict\r\n" + fixedHeaders + "\r\n",
		},
		{
			name:     "401",
			response: Response{Status: 401, ContentType: "text/plain; charset=utf-8", Body: []byte("no\n")},
			want: "HTTP/1.1 401 Unauthorized\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: 3\r\n" +
				fixedHeaders + "\r\nno\n",
		},
		{
			name:     "a gzip body",
			response: Response{Status: 200, ContentType: "text/javascript", IsGzip: true, Body: []byte{0x1f, 0x8b, 0x08}},
			want: "HTTP/1.1 200 OK\r\nContent-Type: text/javascript\r\nContent-Length: 3\r\nContent-Encoding: gzip\r\n" +
				fixedHeaders + "\r\n\x1f\x8b\x08",
		},
		{
			name:     "a status without a reason phrase",
			response: Response{Status: 299},
			want:     "HTTP/1.1 299 \r\nContent-Length: 0\r\n" + fixedHeaders + "\r\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer

			err := writeResponse(&out, tt.response, tt.extra...)

			if err != nil {
				t.Fatalf("writeResponse: %v", err)
			}
			if out.String() != tt.want {
				t.Errorf("writeResponse wrote\n%q\nwant\n%q", out.String(), tt.want)
			}
		})
	}
}

func TestWriteResponse_RefusesABrokenMessage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		response Response
		extra    []header
	}{
		{"status 0", Response{}, nil},
		{"status 1000", Response{Status: 1000}, nil},
		{"CRLF in an extra value", Response{Status: 303}, []header{{"Location", "/\r\nSet-Cookie: x"}}},
		{"a space in an extra name", Response{Status: 200}, []header{{"X A", "b"}}},
		{"an empty extra name", Response{Status: 200}, []header{{"", "b"}}},
		{"a line break in the content type", Response{Status: 200, ContentType: "text/plain\nX: y"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer

			err := writeResponse(&out, tt.response, tt.extra...)

			if err == nil || out.Len() != 0 {
				t.Errorf("writeResponse = %v and wrote %q; want an error and nothing written", err, out.String())
			}
		})
	}
}

func FuzzParseHead(f *testing.F) {
	for _, seed := range []string{
		"GET / HTTP/1.1\r\nHost: x\r\n\r\n",
		"GET /a%20b?t=1&t=2 HTTP/1.1\r\nHost: 127.0.0.1:1\r\nCookie: a=1\r\n\r\n",
		"POST /p HTTP/1.1\r\nHost: x\r\nContent-Length: 3\r\n\r\nabc",
		"GET / HTTP/1.1\r\nHost: x\r\n folded\r\n\r\n",
		"GET /%zz HTTP/1.1\nHost: x\n\n",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		head, err := parseHead(bufio.NewReader(bytes.NewReader(raw)))

		var refusal *statusError
		switch {
		case errors.As(err, &refusal):
			if refusal.status != statusBadRequest && refusal.status != statusHeaderTooLarge {
				t.Errorf("parseHead refused with %d, want 400 or 431", refusal.status)
			}
		case err != nil:
		case !strings.HasPrefix(head.path, "/"):
			t.Errorf("parseHead accepted path %q, which does not start with /", head.path)
		}
	})
}

// assertStatus checks that err is a *statusError with status, or nil when status is 0.
func assertStatus(t *testing.T, err error, status int) {
	t.Helper()
	if status == 0 {
		if err != nil {
			t.Errorf("error = %v, want none", err)
		}
		return
	}
	var refusal *statusError
	if !errors.As(err, &refusal) || refusal.status != status {
		t.Errorf("error = %v, want a refusal with %d", err, status)
	}
}
