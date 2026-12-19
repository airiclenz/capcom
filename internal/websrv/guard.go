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

// The request fields the guards read, lower-cased as in requestHead.header.
const (
	// fieldAuthorization is the header an AuthBearer client sends its token in.
	fieldAuthorization = "authorization"
	// fieldOrigin is the origin of the page that opens a websocket.
	fieldOrigin = "origin"
)

// originScheme starts the Origin an AuthCookie upgrade must carry: the page is served over plain
// HTTP, so its origin is this scheme and the request's own Host.
const originScheme = "http://"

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
// (401) -> route (404/405) -> Origin on Session routes (403) -> body cap (413) -> handler or
// upgrade (426). A request that fails a guard never reaches a later one, so an unauthenticated
// probe learns no paths.
type guard struct {
	auth  Auth
	token string
	// cookieName is the AuthCookie cookie's name: cookiePrefix and the server's port.
	cookieName string
	routes     []Route
	// sessions holds one token per websocket session running; its capacity is
	// Config.MaxSessions.
	sessions chan struct{}
	// work counts the authenticated requests and sessions in flight, for the idle rule, except
	// those of a route with IsQuiet; nil counts nothing.
	work *inFlight
}

// reply is the guard's answer to one request: a response to write, or a websocket session to
// start.
type reply struct {
	response Response
	// extra are the header fields the response carries beside writeResponse's own.
	extra []header
	// session is the Session route that takes the connection after the 101; nil for a response.
	session *Route
	// accept is the Sec-WebSocket-Accept value of the 101, set with session.
	accept string
	// finish ends the request's count in flight; set for a request that passed the token guard,
	// unless its route has IsQuiet, and called once its response is flushed or its session's
	// handler returned.
	finish func()
}

// plainReply is a reply that writes response with the extra fields.
func plainReply(response Response, extra ...header) reply {
	return reply{response: response, extra: extra}
}

// newGuard returns the guard of a server configured by config, listening on address and
// authenticating with token. address is the listener's own host:port.
func newGuard(config Config, address string, token string) (guard, error) {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return guard{}, fmt.Errorf("websrv: listener address %s: %w", address, err)
	}
	return guard{
		auth:       config.Auth,
		token:      token,
		cookieName: cookiePrefix + port,
		routes:     config.Routes,
		sessions:   make(chan struct{}, config.MaxSessions),
	}, nil
}

// answer reads one request from reader and returns the reply to it. False means the request
// needs no answer: the connection failed or timed out before a whole request arrived. A handler
// is called with ctx and only for a request that passed every guard; a Session route's request
// that passed them is returned as a session to start, and its handler is not called here. A
// request that passed the token guard is counted in flight from there, and the reply's finish,
// set whether or not it is answered, ends that count; a request refused at or before the token
// guard is never counted, and neither is one for a route with IsQuiet, whose reply has no
// finish.
func (g guard) answer(ctx context.Context, reader *bufio.Reader) (reply, bool) {
	head, err := parseHead(reader)
	if err != nil {
		return refusalOf(err)
	}
	if g.auth == AuthCookie && !isLoopbackHost(head.header[fieldHost]) {
		return plainReply(statusResponse(statusForbidden)), true
	}
	isTokenInQuery := g.auth == AuthCookie && head.method == methodGet && g.isToken(head.query.Get(queryToken))
	if isTokenInQuery {
		finish := g.work.begin()
		answered, isAnswered := g.redirectWithCookie(head)
		answered.finish = finish
		return answered, isAnswered
	}
	if !g.isAuthenticated(head) {
		return plainReply(statusResponse(statusUnauthorized)), true
	}
	route, allowed := g.route(head)
	var finish func()
	if route == nil || !route.IsQuiet {
		finish = g.work.begin()
	}
	answered, isAnswered := g.answerAuthenticated(ctx, reader, head, route, allowed)
	answered.finish = finish
	return answered, isAnswered
}

// answerAuthenticated answers a request whose head passed the token guard, through the guards
// after it: route, Origin on Session routes and body cap, then the handler or the upgrade.
// route and allowed are what g.route returned for head.
func (g guard) answerAuthenticated(ctx context.Context, reader *bufio.Reader, head requestHead, route *Route, allowed []string) (reply, bool) {
	if route == nil && len(allowed) == 0 {
		return plainReply(statusResponse(statusNotFound)), true
	}
	if route == nil {
		return plainReply(statusResponse(statusMethodNotAllowed), header{"Allow", strings.Join(allowed, ", ")}), true
	}
	if route.Session != nil && g.auth == AuthCookie && !isSameOrigin(head) {
		return plainReply(statusResponse(statusForbidden)), true
	}
	body, err := readBody(reader, head.contentLength, route.MaxBody)
	if err != nil {
		return refusalOf(err)
	}
	if route.Session != nil {
		return upgradeReply(head, route)
	}
	request := &Request{Method: head.method, Path: head.path, Query: head.query, Body: body}
	return plainReply(route.Handle(ctx, request)), true
}

// upgradeReply answers a request for route, a Session route, that passed every guard: a session
// to start when head is a websocket upgrade this server speaks, else 426 naming the protocol.
func upgradeReply(head requestHead, route *Route) (reply, bool) {
	accept, err := checkUpgrade(head)
	if err != nil {
		refused, isAnswered := refusalOf(err)
		refused.extra = []header{{"Upgrade", upgradeTokenWebsocket}, {"Sec-WebSocket-Version", websocketVersion}}
		return refused, isAnswered
	}
	return reply{session: route, accept: accept}, true
}

// isSameOrigin reports whether head's Origin is the page this server serves under the Host the
// request names: originScheme and the Host value. A missing Origin is not.
func isSameOrigin(head requestHead) bool {
	origin := head.header[fieldOrigin]
	return origin != "" && strings.EqualFold(origin, originScheme+head.header[fieldHost])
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
func (g guard) redirectWithCookie(head requestHead) (reply, bool) {
	cookie := g.cookieName + "=" + g.token + "; Path=/; HttpOnly; SameSite=Strict"
	return plainReply(statusResponse(statusSeeOther),
		header{"Location", locationWithoutToken(head.path, head.query)},
		header{"Set-Cookie", cookie},
	), true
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
func refusalOf(err error) (reply, bool) {
	var refusal *statusError
	if !errors.As(err, &refusal) {
		return reply{}, false
	}
	return plainReply(statusResponse(refusal.status)), true
}

// statusResponse is a plain-text response naming status and its reason phrase.
func statusResponse(status int) Response {
	return Response{
		Status:      status,
		ContentType: "text/plain; charset=utf-8",
		Body:        fmt.Appendf(nil, "%d %s\n", status, statusText[status]),
	}
}
