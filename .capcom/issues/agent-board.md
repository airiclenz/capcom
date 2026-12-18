---
title: Let agents in linked repositories talk through a shared message board
status: open
type: feature
priority: 2
deps: [ui-web]
created: 2026-12-18T18:21:41Z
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
- **Build or integrate is decided first.** See Prior art: if an existing tool covers the need well
  enough, capcom integrates with it or documents it, and does not build its own.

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

- What happens when the host agent's session ends? The board dies with its `open` process, or it
  hands off to another participant, or it keeps a spool so it can be reopened.
- Is `prime` allowed to show unread messages from a board that is no longer reachable?

## Acceptance

- A short decision record states build, integrate or document, with the reason, after at least
  MCP Agent Mail and agmsg have been tried with two agents in two repositories.
- If built: an agent in one repository opens a board, a second agent in another repository (on
  another machine through an SSH tunnel) joins it with the printed address, and each receives the
  other's message through `board wait` without polling by hand.
- If built: the user posts as `user` and both agents see the message. `read` shows only unread
  messages after a restart. A board that has been quiet past its timeout, or closed, refuses new
  posts.
- If built: a message without the board's token is refused, and the output marks every message as
  coming from another agent.
- If integrated or documented: the agent guide or a Note names the tool and how two capcom
  repositories use it together.
