# **capcom** - agent guide

Ask the user any question through your question tool (in Claude Code, `AskUserQuestion`), not as
plain text in the chat.

capcom is a git-native issue tracker and knowledge store for coding agents, written in Go. Issues
and knowledge notes are markdown files under `.capcom/`, versioned with the code; a disposable
SQLite index lives under the git directory and is never committed. The binary is built from
`cmd/capcom`; `store/` is the public Go package through which other programs use a store as their
datastore (experimental); everything else is in `internal/`, and `cli.Run` drives every command in
process.
`cmd/release` (the release tool), `cmd/gendocs` (generates the CLI reference) and `cmd/agenteval`
(the agent eval harness) are dev tools, never shipped.

## Session start

At the start of every new session, before any other work, read these Knowledge Notes:

- `capcom know tree baseline`: the baseline rules; read a child Note in full before you do what
  its title names.
- `capcom know show baseline-context`: spend your context sparingly, and give bulk work to
  sub-agents in small pieces.

Project knowledge lives in capcom's Knowledge tree (listed at the end of this file). Before
starting a task, run `capcom know tree --depth 2`, then `capcom know tree <id>` to open a branch,
and `capcom know show <id>` on every Note whose title matches the task. `--depth 2` prints the
top level and its direct children only.

## Closing issues

When you finish building an issue, or find that it is already built (check the code and its tests
first), close it yourself with `capcom finish <id> --reason <text>`. Do not wait for the user to
ask. Say in the reason what was verified and what was not. Then continue with `capcom next`.
Never close a standing issue.

## Before you change anything

Think before you build: when given a task, do not start by editing files. First work out what
needs to be done, what it touches and how you will know it is done. Then pick the way to work:

- Several items or steps that build on each other: write a plan with the `implement-plan` skill.
- One task where a mistake would be costly or hard to notice: run it through the `execute-task` skill.
- A question, or a small edit that is plainly correct and cheap to undo: do it directly, without either.

## Working rules

- Commit to `main`; no feature branches or pull requests unless asked.
- No AI attribution anywhere: no co-author trailers, no "generated with" footers, not in commits,
  pull requests, code or docs.
- Never tag, bump `VERSION` or edit a CHANGELOG release heading by hand (Note `release-process`).
- When a plan under `docs/plans/` is saved, link every issue it will close with
  `capcom update <id> --plan "<plan basename without .md>"`, so `capcom prime` lists it as planned.

## Tests on the Raspberry Pi 5 host

Memory is tight. Run single packages or single tests with `GOMEMLIMIT=2GiB`. Never run `./...`
with `-race`, and never run two test commands at once. CI runs `go vet ./...` and
`go test -count=1 ./...` on Linux, macOS and Windows, with `-race` on Linux and macOS; the Linux
job fails when total coverage drops below `COVERAGE_FLOOR` in `.github/workflows/ci.yml`. A lint
job runs staticcheck and govulncheck at pinned versions (`make lint` runs the same), and a cross
job builds the six release targets.

<!-- BEGIN CAPCOM -->
<!-- Managed by capcom: run "capcom agents" to refresh. Edits inside these markers are overwritten. -->
## Issues and knowledge: capcom

capcom is the issue register of record for this repository. Issues and Knowledge Notes are
markdown files under `.capcom/`, versioned with the code; track work there and nowhere else.

Without a `capcom` binary, install it from https://github.com/airiclenz/capcom#install.

- `capcom next`: the most urgent ready issue, in full
- `capcom ready`: the issues ready to work on, most urgent first
- `capcom show <id>`: one issue in full, with what blocks it; `capcom show <id> --section acceptance` reads one section
- `capcom context <id>`: the issue with its deps, plan and the Notes that apply; run it before you start
- `capcom start <id>`: claim it and take the Tree lock before you start
- `capcom log <id> <text>`: note progress as work lands
- `capcom close <id> --reason <text>`: close an issue; it names the issues this made ready
- `capcom finish <id> --reason <text>`: close it and free the Tree lock; it names the issue to work on next
- `capcom reopen <id> --reason <text>`: undo a close
- `capcom create --id <slug> --title <title> [--dep <id>]`: file a new issue
- `capcom apply <file>`: file a linked set of issues in one call, all or none
- `capcom dep add <id> <dep-id>`: make an issue wait for another; `capcom dep list <id>` shows both sides
- `capcom list <id>...`: the status of several issues in one call; `not found` means the id is free
- `capcom list --tree --depth 2`: the outline of the issues
- `capcom search <word>... --excerpt`: find issues by words in the id, title or body
- `capcom know tree`: the outline of the Knowledge tree; `capcom know show <id>...` reads one Note or several in one call
- `capcom know search <word>... --excerpt`: find Notes by words in the id, title or body

Each command's flags are in `capcom <cmd> --help`.

An issue's body says what is wrong or wanted, why, and how to tell it is done (`## Acceptance`),
readable on its own; a plan says how and in what order.

Where things are: an open issue is `.capcom/issues/<id>.md`, and its children sit in the
directory `.capcom/issues/<id>/` beside it; a closed one sits at the same path under
`.capcom/issues-closed/`, and close and reopen move it. Notes follow the same shape under
`.capcom/knowledge/`.
Prefer capcom commands: a capcom write is already validated, so `capcom check` is for after a
hand edit or a merge.

A standing issue (`standing: true` in its file) only groups its children: never claim or close it.

Tree lock: before a change that spans several files or commits, it is recommended to claim this
worktree with `capcom lock acquire --purpose <text>`. capcom keeps the Lock token for the session:
running the same acquire again resumes the lock after a restart or compaction and prints the token
again (or pass `--token <token>`).
`capcom start <id>` takes the lock for an issue, and running the same start again resumes it too.
Every capcom write you make under the lock renews it, so run `capcom lock touch` only when work
outlasts the lock's TTL (two hours by default) without one, and `capcom lock release` when done; in
the session that holds the lock neither needs a token. When `capcom lock check` exits 3, another
session holds this worktree: ask the user before editing it. The lock is signalled, not enforced: a
capcom write is never refused, and your own writes under your lock are silent. A write that warns,
naming the holder, means another session holds this worktree: ask the user before writing more.

Knowledge tree, top level:

- `agent-eval`: Before changing or running the agent eval harness: cmd/agenteval and docs/agent-eval.md
- `baseline`: Before your first change in a session: rules for every repository on secrets, destructive and outward actions, guards, untrusted text, dependencies, context and done
- `cli-test-harness`: CLI tests run through runCLI, hermetic and never parallel
- `coding-conventions`: Before writing code: house conventions, gofmt and capcom-specific rules
- `decisions`: Decision records: why capcom works the way it does, one Note per record with its sections as children
- `docs-layout`: Before reading or changing a design: where the glossary, ADRs, plans and handoffs live
- `glossary`: Domain glossary: the terms to use in code, docs and messages, one Note per term
- `issue-workflow`: Before filing, starting or closing an issue: its body, claiming it, dependencies
- `release-process`: Before cutting a release: use release-capcom, never tag or bump by hand
- `store-layout`: What capcom keeps where: files in .capcom, index and locks under the git dir
<!-- END CAPCOM -->
