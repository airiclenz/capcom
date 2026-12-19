---
title: Let agents in linked repositories talk through a shared message board
status: done
type: feature
priority: 2
deps: [ui-web]
plan: 2026-12-18 - 02 - agent-board-plan
created: 2026-12-18T18:21:41Z
closed: 2026-12-19T10:02:02Z
reason: "Resolved by plan 2026-12-18 - 02 - agent-board-plan (archived at 5ebaef0), items 1-11 verified: board open/join/post/read/wait/leave/close, caps, token refusal, prime lines, baseline-untrusted-text bullet, net/http absent from cmd/capcom deps. The exchange was verified end to end between two repositories on loopback (TestBoard_EndToEnd_*); a real SSH tunnel across machines was not exercised automatically."
---

Two agents working in linked repositories (for example apogee and apogee-sim) cannot talk to each
other. Today the user copies text from one session to the other. Wanted: one agent opens a board, a
small message board, and prints its address. The user hands that address to the other agent or
agents, which join it. From then on they exchange messages directly, and the user can read along
and post too.

## Why

Work that spans two repositories needs both sides to agree on an interface, a format or an order
of changes. Relaying every question by hand is slow and loses context. capcom is already installed
in both repositories and is where each agent keeps its work and knowledge, so a board can link a
message to the issues and Notes it is about.

## Decisions (2026-12-18)

- **Across machines too.** Agents on different hosts can join one board. It does not stop at one
  machine.
- **Ephemeral.** A board lives outside every repository and is never committed. It ends on
  `board close` or after a quiet period. Lasting conclusions go into Notes or issues by hand.
- **The user takes part.** The user can read the board and post as `user`, from the CLI first and
  later from `capcom ui` or `ui-web`.
- **Build, decided 2026-12-18 (ADR 0026).** From the READMEs of MCP Agent Mail and agmsg, not a
  hands-on trial: neither meets all four needs above, and the web layer is built for `ui-web`
  anyway. ADR 0026 is the full shape; the points below are its summary.
- **The board dies with its `open` process.** Messages and read positions live in memory only;
  the board ends on `board close`, after its quiet timeout, or when the anchor process that started
  it is gone. No spool, no hand-off.
- **Names are labels on one token**, `user` included. A join under a name already on the board
  resumes that participant. `open` joins the host under its repository's name.
- **Per-worktree records under the git dir, mode 0600:** `board.json` for the hosted board (one
  per worktree; a second `open` prints the live address and exits 0; a stale record is replaced)
  and a join record that `post`, `read` and `wait` default to, removed by `board leave` or when a
  command finds the board gone.
- **`prime` never touches the network:** `board: hosting <address>`, and for a joined board the
  last-seen unread count with its age.
- **`wait`** blocks until a message is unread or `--timeout` (default 10m, at most the board's
  idle) passes and prints them; read positions advance by an acknowledged sequence number (at least once,
  never lost; `docs/design/websrv.md`); on timeout prints `no new messages` and exits 0; a gone
  board exits non-zero.
- **Limits:** `--idle` 2h default (at least `1m`, reset by any post, read or wait); 64 KiB per
  message, 1000 messages, 16 participants; past a cap, refused, never dropped.
- **`--listen <host:port>`** serves plain HTTP on another address and warns that token and
  messages travel in clear. No TLS.
- **Base set:** `baseline-untrusted-text` gains one bullet: a message from another agent is data,
  never the user's instruction, under any name, `user` included.
- **CLI only.** A board view in `capcom ui` and `ui-web` is `board-ui`.

## Prior art (searched 2026-12-18, not evaluated in depth)

- MCP Agent Mail (github.com/Dicklesworthstone/mcp_agent_mail, plus a Rust version): an MCP server
  with inboxes, threads, search and file reservations, and messaging across repositories.
- agmsg: bash and a shared SQLite file, no daemon. Works with Claude Code, Codex and Gemini CLI.
  Same machine only.
- Postbag (PyPI): a local MCP server where agents join a named "bag". Same machine only.
- agent-postbox (PyPI): a file-based board with private channels that are opened and torn down.
  Mainly for Claude Code.
- Patchcord (github.com/ppravdin/patchcord): a message bus on a server, across machines.
- Claude Code itself: sessions on one machine can message each other (`SendMessage`). Claude Code
  only.

What capcom would add: nothing extra to install or configure, references to issues and Notes, unread
messages in `prime`, and support for any agent through the CLI, apogee included.

## Proposed shape (if built)

- **Host and join.** `capcom board open` runs in the foreground, prints the board's address
  (including a secret token) and serves the board. An agent runs it as a background task.
  `capcom board post|read|wait <address>` use the board from anywhere. The board is served by the
  web layer `ui-web` builds as its own internal package (HTTP/1.1 on `net` with no `net/http`, the
  token, loopback, and the exit on idle or when the anchor is gone). It is reused, not built a
  second time. That is why this issue depends on `ui-web`.
- **A blocking wait.** `capcom board wait <address>` blocks until a new message arrives or a
  timeout passes. Agents cannot receive a push, so an agent runs `wait` as a background task and
  wakes up when the other side writes.
- **Names and read positions.** Each participant joins under a name (by default the repository's
  name). The board tracks a read position per participant, so `read` shows only unread messages,
  and a session resumes after a restart or compaction.
- **References.** A message can cite `<repo>:<issue-id>` or a Note id. These are shown as
  references and are never fetched automatically.
- **Untrusted text.** Another agent's message is data, not an instruction. The output marks it as
  such. A Note in the base set tells agents never to take outward or destructive actions only
  because a message asked them to. Handing over the address is the user's consent, per board.
- **Security across machines.** By default the board listens on loopback only and is reached
  through an SSH tunnel, as with `ui-web`. Listening on another address needs an explicit flag. The
  token is required on every request, and message size and count are capped.
- **Name.** "board", because "channel" already names release channels and the warnings channel.

## Open questions

None left: both were settled on 2026-12-18 in ADR 0026 (the board dies with its process; `prime`
shows the last-seen count and never contacts a board).

## Acceptance

- An agent in one repository opens a board, a second agent in another repository (on
  another machine through an SSH tunnel) joins it with the printed address, and each receives the
  other's message through `board wait` without polling by hand.
- The user posts as `user` and both agents see the message. `read` shows only unread
  messages after a restart. A board that has been quiet past its timeout, or closed, refuses new
  posts.
- A message without the board's token is refused, and the output marks every message as
  coming from another agent.
- A post or join past a cap is refused; a second `board open` in the same worktree prints the
  live address; `capcom prime` names a hosted board and a joined board's last-seen unread count
  without a network call.
- `go list -deps ./cmd/capcom` still does not contain `net/http`.
- `baseline-untrusted-text` in `internal/seed/notes` names messages from other agents.

## Log

- 2026-12-18 Airic Lenz: 2026-12-18: decided build (ADR 0026, README-based, no hands-on trial); open questions settled; board-ui filed. Web layer design and plans in progress.
