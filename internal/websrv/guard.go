package websrv

import (
	"bufio"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// The statuses the guards answer with, beside the parser's own.
const (
	statusSeeOther            = 303
	statusUnauthorized        = 401
	statusForbidden           = 403
	statusNotFound            = 404
	statusMethodNotAllowed    = 405
	statusInternalServerError = 500
)

// fieldAuthorization is the header an AuthBearer client sends its token in, lower-cased as in
// requestHead.header.
const fieldAuthorization = "authorization"

// The names the token travels under.
const (
	// queryToken is the query parameter an AuthCookie browser brings the token in once.
	queryToken = "t"
	// cookiePrefix starts the cookie's name; the server's port follows, because browsers share
	// cookies across the ports of one host.
	cookiePrefix = "capcom_"
	// bearerScheme is the Authorization scheme of an AuthBearer client.
	bearerScheme = "Bearer"
)

// loopbackHosts are the Host names an AuthCookie server accepts, each with any port or none.
var loopbackHosts = []string{"127.0.0.1", "localhost", "[::1]"}

// guard answers one request in the fixed guard order: parse (400/431) -> Host (403) -> token
// (401) -> route (404/405) -> body cap (413) -> handler. A request that fails a guard never
// reaches a later one, so an unauthenticated probe learns no paths.
type guard struct {
	auth  Auth
	token string
	// cookieName is the AuthCookie cookie's name: cookiePrefix and the server's port.
	cookieName string
	routes     []Route
}

// newGuard returns the guard of a server configured by config, listening on address and
// authenticating with token. address is the listener's own host:port.
func newGuard(config Config, address string, token string) (guard, error) {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return guard{}, fmt.Errorf("websrv: listener address %s: %w", address, err)
	}
	return guard{auth: config.Auth, token: token, cookieName: cookiePrefix + port, routes: config.Routes}, nil
}

// answer reads one request from reader and returns the response to it, with the extra header
// fields it carries. False means the request needs no answer: the connection failed or timed
// out before a whole request arrived. A handler is called with ctx and only for a request that
// passed every guard.
func (g guard) answer(ctx context.Context, reader *bufio.Reader) (Response, []header, bool) {
	head, err := parseHead(reader)
	if err != nil {
		return refusalOf(err)
	}
	if g.auth == AuthCookie && !isLoopbackHost(head.header[fieldHost]) {
		return statusResponse(statusForbidden), nil, true
	}
	isTokenInQuery := g.auth == AuthCookie && head.method == methodGet && g.isToken(head.query.Get(queryToken))
	if isTokenInQuery {
		return g.redirectWithCookie(head)
	}
	if !g.isAuthenticated(head) {
		return statusResponse(statusUnauthorized), nil, true
	}

	route, allowed := g.route(head)
	if route == nil && len(allowed) == 0 {
		return statusResponse(statusNotFound), nil, true
	}
	if route == nil {
		return statusResponse(statusMethodNotAllowed), []header{{"Allow", strings.Join(allowed, ", ")}}, true
	}
	body, err := readBody(reader, head.contentLength, route.MaxBody)
	if err != nil {
		return refusalOf(err)
	}
	request := &Request{Method: head.method, Path: head.path, Query: head.query, Body: body}
	return route.Handle(ctx, request), nil, true
}

// isAuthenticated reports whether head carries the token where the server's Auth looks for it:
// the Authorization header for AuthBearer, the cookie for AuthCookie.
func (g guard) isAuthenticated(head requestHead) bool {
	if g.auth == AuthBearer {
		scheme, credentials, _ := strings.Cut(head.header[fieldAuthorization], " ")
		return strings.EqualFold(scheme, bearerScheme) && g.isToken(strings.TrimSpace(credentials))
	}
	for _, pair := range strings.Split(head.header[fieldCookie], ";") {
		name, value, _ := strings.Cut(strings.TrimSpace(pair), "=")
		if name == g.cookieName && g.isToken(value) {
			return true
		}
	}
	return false
}

// isToken reports whether candidate is the server's token, compared in constant time.
func (g guard) isToken(candidate string) bool {
	return candidate != "" && subtle.ConstantTimeCompare([]byte(candidate), []byte(g.token)) == 1
}

// redirectWithCookie answers a GET that brought the token in the query: 303 to the same path
// without the token, setting the cookie that authenticates every later request.
func (g guard) redirectWithCookie(head requestHead) (Response, []header, bool) {
	cookie := g.cookieName + "=" + g.token + "; Path=/; HttpOnly; SameSite=Strict"
	extra := []header{
		{"Location", locationWithoutToken(head.path, head.query)},
		{"Set-Cookie", cookie},
	}
	return statusResponse(statusSeeOther), extra, true
}

// locationWithoutToken renders path and query, without the token parameter, as a Location on
// the same server. Leading slashes collapse to one and the path is percent-encoded, backslash
// included, so a request for "//other.host" or "/\other.host" can never redirect to another
// host.
func locationWithoutToken(path string, query url.Values) string {
	rest := make(url.Values, len(query))
	for name, values := range query {
		if name != queryToken {
			rest[name] = values
		}
	}
	location := (&url.URL{Path: "/" + strings.TrimLeft(path, "/")}).EscapedPath()
	if len(rest) > 0 {
		location += "?" + rest.Encode()
	}
	return location
}

// route returns the route of head's method and path. With none, it returns the methods the path
// has routes for, in route order: empty means the path is unknown (404), any means the method
// is wrong (405).
func (g guard) route(head requestHead) (*Route, []string) {
	var allowed []string
	for i := range g.routes {
		route := &g.routes[i]
		if route.Path != head.path {
			continue
		}
		if route.Method == head.method {
			return route, nil
		}
		allowed = append(allowed, route.Method)
	}
	return nil, allowed
}

// isLoopbackHost reports whether a Host header value names a loopback host, with any port or
// none, so a tunnel to another local port still passes.
func isLoopbackHost(value string) bool {
	for _, name := range loopbackHosts {
		if len(value) < len(name) || !strings.EqualFold(value[:len(name)], name) {
			continue
		}
		port, hasPort := strings.CutPrefix(value[len(name):], ":")
		if !hasPort {
			return len(value) == len(name)
		}
		return port != "" && strings.Trim(port, "0123456789") == ""
	}
	return false
}

// refusalOf answers a request the parser or the body reader refused with that refusal's status.
// Any other error is the connection's own and needs no answer.
func refusalOf(err error) (Response, []header, bool) {
	var refusal *statusError
	if !errors.As(err, &refusal) {
		return Response{}, nil, false
	}
	return statusResponse(refusal.status), nil, true
}

// statusResponse is a plain-text response naming status and its reason phrase.
func statusResponse(status int) Response {
	return Response{
		Status:      status,
		ContentType: "text/plain; charset=utf-8",
		Body:        fmt.Appendf(nil, "%d %s\n", status, statusText[status]),
	}
}
