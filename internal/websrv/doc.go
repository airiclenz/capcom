// Package websrv is capcom's web layer: a hand-written HTTP/1.1 and websocket server for a
// loopback browser page or a CLI peer, one request per connection, knowing nothing of what it
// serves. Its callers hand it routes; the terminal UI on the web (internal/uiweb) and the agent
// board are two such callers.
//
// Layering: websrv imports only internal/proc, internal/nodefile and the standard library, and
// never net/http, so the capcom binary stays free of it. It never imports internal/ui,
// internal/uiweb or the board's package: they import websrv, not the other way round.
//
// The request parser and the response writer (http.go) are pure functions over a bufio.Reader
// and an io.Writer, bounded by named limits. The websocket handshake check and frame codec
// (ws.go) are pure functions too; Conn (conn.go) carries one websocket session's whole messages
// over them, with a keepalive.
//
// The server record (record.go) is the 0600 file naming the one live server of a path: Instance,
// its exclusive claim and release, and Live, which tells a live record from a stale one and sweeps
// the stale one. The server lock (serverlock.go) is how it tells: a file beside the record that
// the server keeps locked while it runs. Only a record without one goes by proc.Lookup.
//
// Serve (serve.go) binds, claims the record, announces it and serves one request per
// connection until its ctx is cancelled; Config, Route, Auth and Exit (config.go) are what it
// runs and how it ended. Every request passes the guards (guard.go) in a fixed order: parse,
// Host, token, route, Origin on Session routes, body cap, then the handler or the websocket
// upgrade. A Session route's upgrade runs as a session (session.go): at most
// Config.MaxSessions at once, one more closed with 1013, each closed with 1001 on a stop. The
// lifecycle (lifecycle.go) ends a server of its own accord: Idle once Config.Idle passes with no
// authenticated request or session in flight (a Route with IsQuiet never counts), AnchorGone
// once Config.Anchor is gone.
//
// Call (call.go) is the client of an AuthBearer server: ParseAddress reads the printed address
// (Instance.URL), Call sends one request with the token in the Authorization header and reads
// the reply with the server parser's bounds. ErrGone marks a server that did not answer;
// SwapDial lets a test replace or count the package's one dial.
package websrv
