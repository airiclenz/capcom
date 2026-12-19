---
title: Serve capcom ui to a browser
status: done
type: feature
priority: 2
labels: [ui]
plan: 2026-12-18 - 01 - ui-web-plan
created: 2026-12-18T08:03:59Z
closed: 2026-12-19T02:56:40Z
reason: "Resolved by plan 2026-12-18 - 01 - ui-web-plan (archived in 998e63e): items 1-18 built and verified, capcom ui --web over internal/websrv with tests per package; binary growth +1125649 B, 77073 B over the 1 MB budget, accepted by the user (see log). Known gap: in a terminal session, an e edit after y to the lock question gets no foreign-write suffix (e is never offered on the web). Full CI matrix not run on this host."
---

`capcom ui` shows issues and Notes only in a terminal. A human whose agent works in a terminal
they do not watch, or who wants the board in a browser tab next to their editor, cannot see it
without opening a terminal of their own. Wanted: `capcom ui --web` serves the same terminal UI to
a browser, so an agent can start it and hand the user a URL.

## Decisions (2026-12-18)

- **Same UI, not a second one.** The browser shows the existing bubbletea UI via xterm.js over a
  websocket. Every browser connection runs its own UI program in process, through the `In`/`Out`
  of `ui.Options` (`internal/ui/ui.go`). No PTY, so it works the same on Windows. There is no HTML
  rendering of issue bodies.
- **Foreground, no detaching.** `capcom ui --web` runs in the foreground and prints its URL; an
  agent runs it as a background task. It also exits on its own when no browser has been connected
  for an idle timeout, and when the agent process that started it is gone (the harness anchor
  from `internal/proc`, matched by start time so a reused PID never counts).
- **Read-only by default.** Web sessions can view but not change anything unless started with an
  explicit flag (working name `--allow-writes`). Editing in `$EDITOR` is never offered in a web
  session: it would open on the host, not in the browser.
- **Loopback only.** It binds `127.0.0.1` on a free port. When capcom runs on a remote host the
  user reaches it through an SSH tunnel; the output names the `ssh -L` form.
- **Lean binary.** No `net/http`: a probe on 2026-12-18 measured `net/http` plus the embedded JS
  at +5.8 MB (21.7 -> 27.5 MB, release flags), while a minimal HTTP/1.1 + websocket layer on
  `net` (already linked) with gzipped xterm.js measured +0.8 MB. Startup time did not change in
  either probe (`capcom ready` 16.9 vs 17.0 ms).
- **A web layer of its own (2026-12-18).** The HTTP/1.1 and websocket code, the token check, the
  loopback binding on a free port, and the exit on idle or when the anchor process is gone go into
  their own internal package (working name `internal/websrv`). That package knows nothing of the
  UI. `agent-board` reuses it to serve its message board, so the layer is built once.

## Security

- A random token in the URL, exchanged for an HttpOnly cookie on first load; every request and
  the websocket upgrade without a valid token are refused. Any local user or process can reach a
  loopback port.
- The `Host` header must name a loopback host (`127.0.0.1`, `localhost`, `[::1]`), any port, so
  a tunnel to another local port works (DNS rebinding; changed from "address and port" on
  2026-12-18, `docs/design/websrv.md`); the websocket `Origin` must match Host (another web page
  must not drive the UI).
- The hand-written HTTP layer accepts only `GET` of the page, its assets and the upgrade for ui-web, with
  bounded request line, header size and count, and read deadlines.
- Body text reaches xterm.js through the same terminal sanitising as in a real terminal.

## Further decisions (2026-12-18)

- **Idle timeout: 30 minutes**, set with `--idle <duration>` (at least `1m`). There is no value
  that turns it off: a human who wants it open for a day passes `--idle 24h`. The clock starts at
  launch and starts again each time the last browser disconnects.
- **One web UI per worktree, listed in `capcom prime`.** While it runs, a record
  `<git-dir>/capcom/ui-web.json` (mode 0600, beside `ui-state.yaml`) holds its PID, process start
  time, port and token, and is removed on exit. A record whose PID is gone or whose start time
  differs is stale: it is ignored and removed. Running `capcom ui --web` again while one is live
  for this worktree prints that URL and exits 0, so agents never pile up servers. `capcom prime`
  prints `web ui: <url>` while one is live.
- **At most 4 browser sessions at once.** A fifth websocket is refused with a message naming the
  cap. Each session is a full UI program polling the index every second, and small hosts such as
  a Raspberry Pi are short of memory.
- **A web write is never the lock holder's write.** The server is usually started by an agent,
  so its harness anchor is that agent, and capcom would otherwise treat a browser write as the
  agent's own: silent, and renewing its heartbeat. With `--allow-writes`, a web session asks the
  Tree lock question before writing while any lock is held (as `capcom ui` does), and the write
  goes through as a foreign session's write: it warns and never renews the holder's heartbeat.

## Why

Agents do the work in capcom repositories while the human reviews it; the terminal UI is the
best review surface capcom has, and a URL is the easiest thing an agent can hand a human.

## Acceptance

- `capcom ui --web` prints a loopback URL carrying a token; opening it in a browser shows the
  same tabs, lists and detail views as `capcom ui`, with live refresh.
- `--json` prints the URL, port and PID in the versioned envelope.
- Without the token, with a foreign `Host` or a foreign websocket `Origin`, the server refuses.
- Without `--allow-writes`, no key or mouse action in a web session changes a file under
  `.capcom/`; `$EDITOR` editing is never offered on the web.
- The process exits when its anchor process exits; tested.
- `go list -deps ./cmd/capcom` does not contain `net/http`, and a release-flag build of
  `./cmd/capcom` grows by at most 1 MB against the commit before the change.
- With no browser connected the process exits after the `--idle` duration (default 30 minutes);
  `--idle` below `1m` is refused.
- A second `capcom ui --web` in the same worktree prints the live URL and exits 0; a stale
  `ui-web.json` is replaced; `capcom prime` names the live URL.
- A fifth concurrent browser session is refused.
- With `--allow-writes` and a Tree lock held by the agent that started the server, a web write
  asks first, warns as a foreign write and leaves the lock's heartbeat unchanged.
- The store-layout Note and `docs/site/reference/file-format.md` name `ui-web.json`.
- The HTTP, websocket, token and lifecycle code lives in an internal package that imports
  nothing from `internal/ui`, with its own tests.
- Tested on the CI matrix (Linux, macOS, Windows); the coverage floor holds.

## Log

- 2026-12-18 Airic Lenz: 2026-12-18: web layer (internal/websrv) being designed for both ui-web and agent-board (ADR 0026); plan to follow.
- 2026-12-19 Airic Lenz: Binary size (item 18): release build CGO_ENABLED=0 -trimpath, go1.26.12 linux/arm64: 21708478 B at 2839937 -> 22834127 B at 9e71030, +1125649 B, 77073 B over the 1 MB budget (about 852 kB stripped). Overrun accepted by the user.
