# internal/websrv: the web layer for ui-web and boards

Status: design agreed 2026-12-18; built. Callers: `ui-web` (built first) and `agent-board`
(ADR 0026). Three alternative interfaces were drafted (minimal, ports and adapters, common caller);
this is the hybrid the owner ratified.

## Constraints

- No `net/http` anywhere in `./cmd/capcom` (`go list -deps ./cmd/capcom` must not list it); a
  release-flag build grows by at most 1 MB with ui-web. Only `net`, `net/url`, `bufio`,
  `crypto/rand`, `crypto/sha1`, `crypto/subtle`, `encoding/base64`, `encoding/json` and the like.
- Imports nothing from `internal/ui` or the board's package. It may import `internal/proc` and
  `internal/nodefile`.
- Linux, macOS and Windows alike. No PTY.

## Interface

One deep entry point, one record reader, and (built with agent-board) one client call.

```go
// Serve runs the one server of config.RecordPath in the foreground.
// Order: sweep a stale record -> bind -> take the server lock -> claim the record (exclusive create, 0600) ->
// Announce(instance) once -> accept -> on exit: stop accepting, cancel handler contexts,
// close sessions with 1001, drain briefly, remove the record if it is still ours.
// A live server already owns RecordPath: Announce is not called; returns
// Exit{Reason: AlreadyLive, Instance: <the live one>}, nil, and nothing stays bound.
// Errors only for invalid config, bind failure or an unwritable record; each names the
// path or address. No request can fail Serve.
func Serve(ctx context.Context, config Config) (Exit, error)

type Config struct {
    RecordPath string         // required; one server per path
    Listen     string         // "" = 127.0.0.1 on a free port; else host:port (plain HTTP)
    Auth       Auth           // AuthCookie (browser) | AuthBearer (CLI)
    Idle       time.Duration  // > 0; flag bounds (e.g. at least 1m) are the caller's
    Anchor     *proc.Process  // nil = no anchor exit
    MaxSessions int           // websocket sessions at once; 0 = no websocket routes allowed
    Routes     []Route        // any other method or path: 404/405
    Announce   func(Instance) // once, before the first accept
}

type Route struct {
    Method, Path string                                 // GET or POST, exact path
    MaxBody      int                                    // POST only; over it: 413, handler not called
    Handle       func(context.Context, *Request) Response // exactly one of Handle / Session
    Session      func(context.Context, *Conn)            // GET + websocket upgrade
    IsQuiet      bool                                    // its requests/sessions never touch the idle clock
}
type Request  struct{ Method, Path string; Query url.Values; Body []byte }
type Response struct{ Status int; ContentType string; IsGzip bool; Body []byte }

// Conn is one websocket session, whole messages.
func (c *Conn) Read() (payload []byte, isText bool, err error) // io.EOF on close, peer loss or stop
func (c *Conn) Write(payload []byte, isText bool) error        // safe alongside Read
func (c *Conn) Close(code int, reason string) error

type Instance struct{ PID int; Started, Addr, Token, Lock string } // the record; URL() renders the address
type Exit     struct{ Reason Reason; Instance Instance }      // AlreadyLive | Idle | AnchorGone | Stopped

// Live reads a record without the network. False, and the file removed, when nothing holds the
// lock file it names or the record is corrupt. A record that names none (older capcom) goes by
// its PID and start stamp.
func Live(recordPath string) (Instance, bool, error)

// Call (agent-board plan) sends one request with Authorization: Bearer to an AuthBearer server's
// printed address. ctx bounds dial and reply; any HTTP status is a Response;
// errors.Is(err, ErrGone) means nothing answered. Reply size is capped.
func Call(ctx context.Context, address string, request Request) (Response, error)

// ParseAddress (agent-board plan) splits a printed address, http://host:port/?t=<token>, into
// host:port and token; Call's only reader of it. No error names the token.
func ParseAddress(address string) (hostPort, token string, err error)

// SwapDial (agent-board plan) is a test hook: it swaps the one dial the package makes and
// returns the function that restores it.
func SwapDial(fn func(ctx context.Context, network, address string) (net.Conn, error)) (restore func())
```

## Invariants

- **Guard order, before routing:** parse (400/431) -> Host (403) -> token (401) -> route
  (404/405) -> Origin on Session routes (403) -> body cap (413) -> handler. An unauthenticated
  probe learns no paths.
- **Parsing:** HTTP/1.1, one request per connection, `Connection: close` on every response, no
  keep-alive, chunking or pipelining, bodies need Content-Length. Bounded request line, header
  bytes and count, read deadlines, a connection cap. Fixed headers: `nosniff`, `no-store`,
  `Referrer-Policy: no-referrer`.
- **AuthCookie:** a GET carrying `?t=<token>` answers 303 to the bare path with an HttpOnly,
  SameSite=Strict cookie whose name carries the server port (browsers share cookies across
  loopback ports); every other request and the upgrade need the cookie. **Host** must be a
  loopback name (`127.0.0.1`, `localhost`, `[::1]`) with any port, so a tunnel to another local
  port works. The upgrade's **Origin** must be a loopback origin with the same host:port as Host.
- **AuthBearer:** `Authorization: Bearer <token>` on every request, never a cookie or query token.
  No Host check (a `--listen` address is reached under names the server cannot know; a rebinding
  page holds no token).
- **Token:** 32 bytes from `crypto/rand`, base64url, compared in constant time. The record holds
  it in clear (mode 0600), because a second launch must print the URL.
- **One idle rule:** the clock runs only while no authenticated request or session is in flight;
  it starts at Announce and restarts from zero when the last one finishes. A blocked long-poll is
  in flight. Unauthenticated traffic never touches it. (ui-web: a page load counts too; ratified.)
  **Quiet routes** are the one exception: a request or session on a route with `IsQuiet` is
  answered as any other but is never counted, so it neither holds off nor restarts the clock, and
  a server whose only traffic is quiet still ends `Idle` on time (for a read that must not keep
  the server alive, such as a viewer following a board's history). A 404, a 405 and the `?t=` redirect are never
  quiet.
- **Sessions:** past MaxSessions the upgrade is accepted and then closed with code 1013 and a
  reason naming the cap, because a browser cannot read a refused handshake.
- **Anchor:** polled with `proc.Lookup`; gone, or same PID with another start stamp, ends Serve.
  Windows polls no faster than every 2s.
- **Stop:** cancelling ctx is the only stop; in-flight responses are flushed first, so a board
  `close` handler can cancel and still answer.
- **Websocket:** RFC 6455; client frames must be masked; fragments reassembled up to a message
  cap; ping/pong; a keepalive ping with a read deadline so a half-open tunnel ends its session.

## Seams (internal only)

`Serve` calls an unexported `serve(ctx, config, deps)`; `deps` holds the clock (now + timers),
`listen`, `lookup` (process), and `rand`. Tests use a fake clock, a `net.Pipe` listener with a
fixed address and a process map: no sleeps, no ports. One real-port smoke test per OS. The parser
and frame codec are pure functions over `bufio.Reader` / `io.Writer` with table tests and fuzz
targets. Once `Call` exists it is the server tests' peer.

## Outside websrv

- `internal/proc` gains `Lookup(pid) (Process, bool)`: a zombie (Linux state `Z`) counts as gone;
  on Windows it reads one process, not a whole snapshot, where it can.
- `ui.Options` gains an initial size, a resize feed (sends `tea.WindowSizeMsg`), a forced colour
  profile (bubbletea detects none on a non-TTY writer), and read-only / no-editor switches.
  **Resize (ratified):** xterm.js sends a text frame `{"cols":N,"rows":M}` on open and on every
  resize; binary frames carry key input and output. ui-web's own adapter, not websrv, maps them.
- `internal/cli` wraps `Serve` in a package variable so CLI tests need not wait out `--idle`.
- Left to callers: flags, printing, the `--json` envelope, the `ssh -L` hint, the `--listen`
  plaintext warning, read-only and Tree-lock policy, board state, caps and the join record.

## Board specifics (agent-board plan)

- Routes: `POST /messages` (MaxBody 64 KiB), `GET /messages`, `GET /wait` (handler blocks on the
  board's notify, its timer and ctx), `POST /join`, `POST /close` (cancels ctx),
  `GET /history?after=` (as `GET /messages`, every sender's messages above `after`; joins
  nobody, moves no position, a quiet route that is not activity). All AuthBearer.
- **Read cursor (ratified):** every message has a sequence number; `read` and `wait` send the last
  sequence the participant received (kept in the join record), and the server advances that
  participant's position only to it. A lost reply is delivered again: at least once, never lost.
