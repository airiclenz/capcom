package websrv

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
)

// guardRoutes are the routes of the guard tests: a GET page and a POST with a 16-byte cap,
// whose calls count into called.
func guardRoutes(called *atomic.Int32) []Route {
	return []Route{
		okRoute(methodGet, "/page", "page"),
		{Method: methodPost, Path: "/submit", MaxBody: 16, Handle: func(context.Context, *Request) Response {
			called.Add(1)
			return Response{Status: 200}
		}},
	}
}

func TestServe_GuardOrder_EarlierGuardWins(t *testing.T) {
	foreign := "evil.example"
	bigBody := "Content-Length: 1000"
	cases := []struct {
		name       string
		raw        string
		wantStatus int
	}{
		{"parse before Host", request(methodGet, "/page", foreign, "Transfer-Encoding: chunked"), 400},
		{"Host before token", request(methodGet, "/page", foreign), 403},
		{"token before route: unknown path", request(methodGet, "/nowhere", testHost), 401},
		{"token before route: known path", request(methodGet, "/page", testHost), 401},
		{"token before route: wrong method", request(methodPost, "/page", testHost), 401},
		{"route before body cap: unknown path", request(methodPost, "/nowhere", testHost, cookieField(), bigBody), 404},
		{"route before body cap: wrong method", request(methodPost, "/page", testHost, cookieField(), bigBody), 405},
		{"body cap before handler", request(methodPost, "/submit", testHost, cookieField(), "Content-Length: 17"), 413},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var called atomic.Int32
			s := startServer(t, Config{Auth: AuthCookie, Routes: guardRoutes(&called)})

			got := s.send(tc.raw)

			if got.status != tc.wantStatus {
				t.Errorf("status = %d, want %d (body %q)", got.status, tc.wantStatus, got.body)
			}
			if called.Load() != 0 {
				t.Errorf("handler called %d times, want 0", called.Load())
			}
		})
	}
}

func TestServe_WrongMethod_405CarriesAllow(t *testing.T) {
	s := startServer(t, Config{Auth: AuthCookie, Routes: []Route{
		okRoute(methodGet, "/both", "get"),
		okRoute(methodPost, "/both", "post"),
		okRoute(methodGet, "/page", "page"),
	}})

	got := s.send(request(methodPost, "/page", testHost, cookieField()))

	if got.status != 405 || got.header["Allow"] != "GET" {
		t.Errorf("reply = %d with Allow %q, want 405 with Allow \"GET\"", got.status, got.header["Allow"])
	}
}

func TestServe_BodyWithinCap_HandlerGetsRequest(t *testing.T) {
	var received *Request
	s := startServer(t, Config{Auth: AuthBearer, Routes: []Route{
		{Method: methodPost, Path: "/submit", MaxBody: 5, Handle: func(_ context.Context, request *Request) Response {
			received = request
			return Response{Status: 200}
		}},
	}})

	got := s.send(request(methodPost, "/submit?x=1", "any.host", "Authorization: Bearer "+testToken, "Content-Length: 5") + "hello")

	if got.status != 200 {
		t.Fatalf("status = %d, want 200", got.status)
	}
	if received.Method != methodPost || received.Path != "/submit" || received.Query.Get("x") != "1" || string(received.Body) != "hello" {
		t.Errorf("handler got %+v", received)
	}
}

func TestServe_AuthCookie_TokenInQueryRedirectsWithCookie(t *testing.T) {
	s := startServer(t, Config{Auth: AuthCookie, Routes: []Route{okRoute(methodGet, "/", "page")}})

	got := s.send(request(methodGet, "/?t="+testToken, testHost))

	wantCookie := "capcom_" + strconv.Itoa(testPort) + "=" + testToken + "; Path=/; HttpOnly; SameSite=Strict"
	if got.status != 303 || got.header["Location"] != "/" || got.header["Set-Cookie"] != wantCookie {
		t.Errorf("reply = %d, Location %q, Set-Cookie %q; want 303, \"/\", %q",
			got.status, got.header["Location"], got.header["Set-Cookie"], wantCookie)
	}
}

func TestServe_AuthCookie_RedirectStaysOnThisServer(t *testing.T) {
	cases := []struct {
		name, target, wantLocation string
	}{
		{"other parameters kept", "/board?tab=ready&t=" + testToken, "/board?tab=ready"},
		{"two leading slashes", "//evil.example/x?t=" + testToken, "/evil.example/x"},
		{"encoded leading slashes", "/%2F%2Fevil.example?t=" + testToken, "/evil.example"},
		{"slash and backslash", "/\\evil.example?t=" + testToken, "/%5Cevil.example"},
		{"encoded backslashes", "/%5C%5Cevil.example?t=" + testToken, "/%5C%5Cevil.example"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := startServer(t, Config{Auth: AuthCookie})

			got := s.send(request(methodGet, tc.target, testHost))

			if got.status != 303 || got.header["Location"] != tc.wantLocation {
				t.Errorf("reply = %d with Location %q, want 303 with %q", got.status, got.header["Location"], tc.wantLocation)
			}
		})
	}
}

func TestServe_AuthCookie_Requests(t *testing.T) {
	wrongToken := "Cookie: capcom_" + strconv.Itoa(testPort) + "=wrong"
	cases := []struct {
		name       string
		raw        string
		wantStatus int
	}{
		{"cookie accepted", request(methodGet, "/page", testHost, cookieField()), 200},
		{"cookie among others accepted", request(methodGet, "/page", testHost, "Cookie: a=b; "+cookieField()[len("Cookie: "):]+"; c=d"), 200},
		{"loopback name on another port accepted", request(methodGet, "/page", "localhost:9999", cookieField()), 200},
		{"IPv6 loopback accepted", request(methodGet, "/page", "[::1]:1", cookieField()), 200},
		{"wrong cookie token refused", request(methodGet, "/page", testHost, wrongToken), 401},
		{"cookie of another port refused", request(methodGet, "/page", testHost, "Cookie: capcom_1234="+testToken), 401},
		{"wrong query token refused", request(methodGet, "/page?t=wrong", testHost), 401},
		{"query token on a POST refused", request(methodPost, "/page?t="+testToken, testHost), 401},
		{"bearer header refused", request(methodGet, "/page", testHost, "Authorization: Bearer "+testToken), 401},
		{"foreign Host refused with the cookie", request(methodGet, "/page", "evil.example:"+strconv.Itoa(testPort), cookieField()), 403},
		{"foreign Host refused with the query token", request(methodGet, "/page?t="+testToken, "evil.example"), 403},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := startServer(t, Config{Auth: AuthCookie, Routes: []Route{okRoute(methodGet, "/page", "page")}})

			got := s.send(tc.raw)

			if got.status != tc.wantStatus {
				t.Errorf("status = %d, want %d", got.status, tc.wantStatus)
			}
		})
	}
}

func TestServe_AuthBearer_Requests(t *testing.T) {
	cases := []struct {
		name       string
		raw        string
		wantStatus int
	}{
		{"header accepted", request(methodGet, "/page", testHost, "Authorization: Bearer "+testToken), 200},
		{"scheme in any case accepted", request(methodGet, "/page", testHost, "Authorization: bearer "+testToken), 200},
		{"foreign Host accepted", request(methodGet, "/page", "board.example:80", "Authorization: Bearer "+testToken), 200},
		{"wrong token refused", request(methodGet, "/page", testHost, "Authorization: Bearer wrong"), 401},
		{"another scheme refused", request(methodGet, "/page", testHost, "Authorization: Basic "+testToken), 401},
		{"cookie refused", request(methodGet, "/page", testHost, cookieField()), 401},
		{"query token refused", request(methodGet, "/page?t="+testToken, testHost), 401},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := startServer(t, Config{Auth: AuthBearer, Routes: []Route{okRoute(methodGet, "/page", "page")}})

			got := s.send(tc.raw)

			if got.status != tc.wantStatus {
				t.Errorf("status = %d, want %d", got.status, tc.wantStatus)
			}
		})
	}
}

func TestIsLoopbackHost(t *testing.T) {
	cases := []struct {
		value  string
		isWant bool
	}{
		{"127.0.0.1", true},
		{"127.0.0.1:53817", true},
		{"LocalHost:80", true},
		{"[::1]", true},
		{"[::1]:8080", true},
		{"localhost:", false},
		{"localhost:8o", false},
		{"localhostx", false},
		{"localhost.evil.example", false},
		{"127.0.0.1.evil.example", false},
		{"127.0.0.2", false},
		{"[::2]:80", false},
		{"evil.example", false},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			if got := isLoopbackHost(tc.value); got != tc.isWant {
				t.Errorf("isLoopbackHost(%q) = %v, want %v", tc.value, got, tc.isWant)
			}
		})
	}
}
