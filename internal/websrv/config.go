package websrv

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/airiclenz/capcom/internal/proc"
)

// The methods a route may carry.
const (
	methodGet  = "GET"
	methodPost = "POST"
)

// Auth is how a server's clients authenticate.
type Auth int

const (
	// AuthCookie is for a browser on the same machine: a GET carrying ?t=<token> answers 303
	// with a cookie, every other request needs that cookie, and the Host header must be a
	// loopback name.
	AuthCookie Auth = iota + 1
	// AuthBearer is for a CLI peer: every request carries "Authorization: Bearer <token>"; a
	// cookie or a query token never counts, and Host is not checked.
	AuthBearer
)

// Reason is why Serve returned.
type Reason int

const (
	// Stopped is a server whose ctx was cancelled.
	Stopped Reason = iota + 1
	// AlreadyLive is a server that never started, because a live server already owns the
	// record path; Exit.Instance is that server.
	AlreadyLive
)

// Exit is how Serve ended: the reason and the record of the server it concerns, its own or,
// for AlreadyLive, the live one.
type Exit struct {
	Reason   Reason
	Instance Instance
}

// Config is what Serve runs: the record path that makes it the one server of that path, where
// it listens, how clients authenticate and the routes it answers.
type Config struct {
	// RecordPath is the server record's path; required. At most one live server owns it.
	RecordPath string
	// Listen is the address to bind, host:port; empty binds 127.0.0.1 on a free port.
	Listen string
	// Auth is AuthCookie or AuthBearer.
	Auth Auth
	// Idle is how long the server may sit without authenticated work; above 0. A flag's own
	// bounds (at least a minute) are the caller's.
	Idle time.Duration
	// Anchor is a process whose end ends the server; nil for none. Its PID is above 0.
	Anchor *proc.Process
	// Routes are the requests the server answers; any other method or path gets 404 or 405.
	Routes []Route
	// Announce, when set, receives the server's record once, after the record is claimed and
	// before the first request is accepted.
	Announce func(Instance)
}

// Route is one method and exact path the server answers, with the handler that answers it.
type Route struct {
	// Method is GET or POST.
	Method string
	// Path is the exact, percent-decoded path; it starts with "/".
	Path string
	// MaxBody caps a POST's body in bytes; a declared length over it is answered with 413 and
	// the handler is not called. A GET route leaves it 0, so a GET with a body gets 413.
	MaxBody int
	// Handle answers the request. Its ctx is cancelled when the server stops; the response it
	// returns is still delivered.
	Handle func(context.Context, *Request) Response
}

// validate checks config and returns an error naming the first field that is invalid.
func (config Config) validate() error {
	if config.RecordPath == "" {
		return errors.New("websrv: Config.RecordPath is empty")
	}
	if config.Listen != "" {
		if _, _, err := net.SplitHostPort(config.Listen); err != nil {
			return fmt.Errorf("websrv: Config.Listen %q is not host:port: %w", config.Listen, err)
		}
	}
	if config.Auth != AuthCookie && config.Auth != AuthBearer {
		return fmt.Errorf("websrv: Config.Auth %d is neither AuthCookie nor AuthBearer", config.Auth)
	}
	if config.Idle <= 0 {
		return fmt.Errorf("websrv: Config.Idle %s is not above 0", config.Idle)
	}
	if config.Anchor != nil && config.Anchor.PID <= 0 {
		return fmt.Errorf("websrv: Config.Anchor.PID %d is not above 0", config.Anchor.PID)
	}
	return validateRoutes(config.Routes)
}

// validateRoutes checks each route and refuses a method and path that appear twice; the error
// names the route by its index.
func validateRoutes(routes []Route) error {
	seen := make(map[string]bool, len(routes))
	for i, route := range routes {
		field := fmt.Sprintf("Config.Routes[%d]", i)
		switch {
		case route.Method != methodGet && route.Method != methodPost:
			return fmt.Errorf("websrv: %s.Method %q is neither GET nor POST", field, route.Method)
		case !strings.HasPrefix(route.Path, "/"):
			return fmt.Errorf("websrv: %s.Path %q does not start with \"/\"", field, route.Path)
		case route.MaxBody < 0:
			return fmt.Errorf("websrv: %s.MaxBody %d is below 0", field, route.MaxBody)
		case route.MaxBody > 0 && route.Method != methodPost:
			return fmt.Errorf("websrv: %s.MaxBody is set on a %s route; only POST takes a body", field, route.Method)
		case route.Handle == nil:
			return fmt.Errorf("websrv: %s.Handle is nil", field)
		}
		key := route.Method + " " + route.Path
		if seen[key] {
			return fmt.Errorf("websrv: %s repeats %s", field, key)
		}
		seen[key] = true
	}
	return nil
}
