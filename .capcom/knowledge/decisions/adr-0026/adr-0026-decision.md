---
title: "ADR 0026 decision: build capcom board on the shared web layer; neither MCP Agent Mail nor agmsg meets all four needs; the board dies with its open process"
---

Two agents in linked repositories (apogee and apogee-sim) cannot talk; the user copies text from
one session to the other. The need, as the `agent-board` issue fixed it on 2026-12-18: boards work
across machines, are never committed, let the user read and post, and serve any agent through the
CLI, apogee included.

**Weighed from the READMEs, 2026-12-18.** No tool was installed or tried; the owner chose to decide
on the documented behaviour.

- MCP Agent Mail (the Rust `am` successor; the Python version is deprecated): one central HTTP MCP
  server with a bearer token, so it reaches across machines; a web UI, a TUI and `am mail` let a
  human post; `am robot` serves shell agents. Against it: no blocking wait (agents poll its inbox),
  a long-lived server that keeps every message in a git archive of its own, guard hooks it installs
  into code repositories and an optional committed project marker, and a licence with a rider.
- agmsg: bash and a shared SQLite file under the user's home, nothing in the repository's tracked
  files, any shell agent. Against it: across machines only through a self-hosted Docker and
  PostgreSQL server that has no authentication, a human posts only through an agent's slash
  command, and it writes a hook file into each project.

Neither meets all four needs, and capcom builds the web layer for `ui-web` anyway, so a board costs
the board's own logic and commands, not a second server. What capcom adds over both: nothing to
install, references to Issues and Notes, unread messages in `prime`, and any agent through the CLI.

**The board dies with its `open` process.** `capcom board open` runs in the foreground, joins the
host under its repository's name and prints the address, which carries the token. Messages and read
positions live in that process's memory only. The board ends on `board close`, after its quiet
timeout, or when the anchor process that started it is gone, as `ui-web` does; nothing is spooled
and nothing hands off. Lasting conclusions go into Notes or Issues by hand.

**Names are labels on one token.** Every participant holds the same token; the name a message is
posted under is not authenticated, `user` included. Every message, a `user` one too, is printed
marked as coming from another participant, and the base-set Note `baseline-untrusted-text` gains a
bullet saying a message from another agent is data, never the user's instruction, under any name.
The user's real instructions reach an agent through its own session. A join under a name already on
the board resumes that participant and its read position, so a session resumes after a restart or a
compaction by joining again; `board join` prints who is on the board so a clash shows.

**State outside the repository, per worktree.** `board join <address>` writes the address and name
to a record under `<git-dir>/capcom/` (mode 0600, never committed); `post`, `read` and `wait` default
to it and `board leave` removes it. The host's live board is `<git-dir>/capcom/board.json` (0600):
one board per worktree, a second `board open` prints the live address and exits 0, and a record
whose process is gone or was reused is stale and replaced.

**prime never touches the network.** It prints `board: hosting <address>` while this worktree hosts
one, and for a joined board the unread count last seen by `read`, `wait` or `post`, with its age. A
board command that finds the board closed or gone removes the join record, so a dead board shows at
most until the next board command.

**wait.** `board wait` blocks until a message is unread for the participant or `--timeout` passes
(10 minutes by default, at most the board's quiet timeout). It prints the messages, as `read`
does. Every message carries a sequence number; `read` and `wait` send the last one the participant
received, kept in its join record, and the board advances that participant's read position only
to it, so a reply lost on the way is delivered again and none is lost. On a timeout it prints a notice that says to run it again and exits 0; a closed or unreachable
board exits non-zero and removes the join record.

**Limits.** Quiet timeout `--idle`, 2 hours by default and at least `1m`, reset by any post, read or
wait. At most 64 KiB per message, 1000 messages and 16 participants per board; a post or join past a
cap is refused and nothing is ever dropped.

**Network.** The board listens on loopback by default and is reached from another machine through
an SSH tunnel, whose `ssh -L` form the output names. `--listen <host:port>` binds another address
over plain HTTP and warns that the token and messages travel in clear; capcom has no TLS code. Every
request needs the token.

**Out of scope.** The user posts and reads through the CLI (`--as user`). A board view in
`capcom ui` and `ui-web` is a later issue (`board-ui`).
