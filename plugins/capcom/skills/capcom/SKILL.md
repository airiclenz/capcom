---
name: capcom
description: Track work and project knowledge with capcom, the git-native issue tracker whose issues and Notes are markdown files under .capcom/. Use when the repository has a .capcom/ directory, when the user mentions capcom, issues, tickets, the backlog or what to work on next, or asks to set up issue tracking or shared memory for coding agents in a git repository.
license: MIT
---

# capcom

capcom keeps Issues and Knowledge Notes as markdown files under `.capcom/`, versioned with the
code. A disposable SQLite index under the git directory is rebuilt as needed and never committed.
Manual: https://airiclenz.com/capcom/

## 1. Check the binary

Run `capcom version`. If the command is not found, install it, asking the user first:

- macOS or Linux: `brew install airiclenz/tap/capcom`
- Windows: `scoop bucket add airiclenz https://github.com/airiclenz/scoop-bucket` then
  `scoop install capcom`, or `winget install AiricLenz.Capcom`
- With Go: `go install github.com/airiclenz/capcom/cmd/capcom@latest`
- Otherwise a release archive: https://github.com/airiclenz/capcom/releases

## 2. Set up a repository

Only when the user asks for capcom in a repository that has no `.capcom/` yet. From the
repository root:

1. `capcom init` creates `.capcom/` with `issues/`, `knowledge/` and `config.yaml`.
2. `capcom agents` writes the capcom block into `AGENTS.md` and links it from `CLAUDE.md` and
   `GEMINI.md` when they exist, so every agent learns the commands.
3. Optional: `capcom init --claude-hooks` adds the `capcom prime` hooks to
   `.claude/settings.json`, so collaborators without this plugin get the Briefing too. This
   plugin's own hook then stands down, and the Briefing never prints twice.
4. Commit `.capcom/`, `AGENTS.md` and every file the commands changed.

## 3. Work loop

This plugin runs `capcom prime` at session start and before compaction in any repository with a
`.capcom/`: it lists the Ready Issues, the work in progress and who holds the Tree locks. Then:

- `capcom next`: the most urgent Ready Issue in full. `capcom ready` lists all of them.
- `capcom show <id>`: one Issue in full, with what blocks it.
- `capcom context <id>`: the Issue with its deps, plan and the Notes that apply. Run it before
  starting; when `capcom context --help` fails, the binary predates it: run `capcom show <id>` plus
  `capcom dep list <id>` instead.
- `capcom start <id>`: claim the Issue and take the Tree lock before starting. capcom keeps the
  Lock token for the session, so running `capcom start <id>` again resumes the lock after a restart.
- `capcom log <id> <text>`: note progress as work lands.
- `capcom finish <id> --reason <text>`: close it and free the Tree lock; the output
  names the Issues this made Ready and the one to work on next.
- `capcom create --id <slug> --title <title> [--dep <id>]`: file new work. The body says what is
  wrong or wanted, why, and how to tell it is done, under `## Acceptance`.
- `capcom apply <file>`: file a linked set of Issues in one call, all or none; `--dry-run` shows
  the outcome without writing it.
- `capcom know tree`, then `capcom know show <id>`: read project Knowledge before starting.
- `capcom know seed`: add the base set of Notes capcom ships, rules that hold in any repository;
  it never changes a Note that exists, and `--dry-run` shows the outcome without writing it.

When `capcom start --help` fails, the binary predates these two commands: claim with
`capcom update <id> --status active` plus `capcom lock acquire --purpose <id>`, and close with
`capcom close <id> --reason <text>` plus `capcom lock release --token <token>`.

A standing Issue only groups its children: never claim or close it. Every command except
`capcom ui` takes `--json`, and `capcom <cmd> --help` lists its flags. After editing a file under
`.capcom/` by hand, run `capcom check`. In a store at format 7 a Closed Issue sits at the path it
would have under `.capcom/issues/`, but under `.capcom/issues-closed/`: close and reopen move the
file, and `capcom check` moves one a hand edit of its status left in the wrong directory.

## 4. Tree lock

`capcom start` and `capcom finish` take and free the lock with an Issue. For a change that spans
several files or commits outside an Issue, claim the worktree with
`capcom lock acquire --purpose <text>`; running the same acquire again resumes the lock and
prints its token again. Every capcom write you make under the lock renews it, so run
`capcom lock touch` only when work outlasts the lock's TTL (two hours by default) without one, and
`capcom lock release` when done; in the session that holds the lock neither needs a token. When
`capcom lock check` exits 3, another session holds this worktree: ask the user before editing it.
The lock is signalled, not enforced: a capcom write is never refused, and your own writes under
your lock are silent. A write that warns, naming the holder, means another session holds this
worktree: ask the user before writing more.

The capcom block in `AGENTS.md` is the repository's own word on these commands; when it differs
from this skill, follow `AGENTS.md`.
