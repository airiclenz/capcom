---
title: "FAQ"
description: "Short answers to the questions people ask about capcom: what it is, which agents it works with, how agents share a repository, and how it differs from other trackers."
sidebar: { order: 6 }
---

## What is capcom?

capcom is a command-line issue tracker and project knowledge base for AI coding agents and the
people working beside them. Issues and knowledge Notes are plain markdown files under `.capcom/`
in your git repository, versioned with the code. It is one binary for Linux, macOS and Windows,
written in Go, with a CLI for agents and a terminal UI for people.

## Is capcom related to Capcom, the video game company?

No. capcom is an open-source developer tool and is not affiliated with Capcom Co., Ltd. The name
comes from spaceflight, where CAPCOM is the one voice on the ground that talks to the crew.

## Which coding agents does capcom work with?

capcom works with any agent that can run a shell command: Claude Code, OpenAI Codex, Cursor,
Gemini CLI, Aider, GitHub Copilot, OMP, pi and others. `capcom agents` writes a short how-to block
into `AGENTS.md` and links it from `CLAUDE.md` and `GEMINI.md`, and `capcom init --claude-hooks`,
`--codex-hooks`, `--apogee-hooks`, `--copilot-hooks`, `--omp-hooks` or `--pi-hooks` runs the
session briefing when a session starts. In Claude Code, `/plugin install capcom --marketplace airiclenz/capcom` installs a capcom
plugin that does the same in every repository with a `.capcom/`. See [Agent setup](../agents/agent-setup.md).

## How does an agent know what to work on next?

`capcom next` prints the most urgent Ready Issue in full: open, with no open Dependency in its
way. `capcom ready` lists all of them, most urgent first, and `capcom prime` prints a briefing of
ready work, work in progress and Tree locks at the start of a session. See
[Dependencies](../concepts/dependencies.md) and [The session briefing](../agents/briefing.md).

## How do I give a coding agent project knowledge that lasts across sessions?

Write it as Knowledge Notes: small markdown files under `.capcom/knowledge/`, committed with the
code, that an agent opens one at a time with `capcom know tree` and `capcom know show <id>`
instead of reading one huge instructions file. Each Note names the files and symbols it talks
about, and `capcom know verify` flags a Note whose files or symbols are gone. An agent's own
memory stays private to one machine; Knowledge is shared by everyone who clones the repository.
`capcom know seed` gives you a starting set: rules that hold in any repository, on secrets,
destructive actions and what done means. See [Knowledge](../concepts/knowledge.md).

## Where do closed issues go?

Closing an Issue moves its file to the same path under `.capcom/issues-closed/`, and reopening it
moves the file back, so `.capcom/issues/` holds only the open work. This holds from store format
7 on, so in every store `capcom init` creates. An older store keeps closed Issues in `.capcom/issues/` until
`capcom upgrade` raises it to format 7, which moves them. See
[Closed](../concepts/issues.md#closed).

## Can two agents work in the same repository at once?

Yes. An agent claims the working tree with `capcom start <id>` while it works an Issue, or with
`capcom lock acquire` for other edits, and every other session sees who holds the Tree lock, why
and since when. The holder's own capcom writes keep the lock fresh; a write from another session
still lands but warns, so that agent knows to ask the user before writing more. Each git worktree
has its own lock, so agents can work side by side in separate worktrees. See
[Tree locks](../concepts/tree-locks.md).

## Does capcom need a server, an account or a database?

No. Issues and Notes are files in your repository. The SQLite index capcom queries is a local
cache under the git directory, rebuilt from the files and never committed. capcom never fetches,
pushes, merges or calls a service. Only two optional features use the network, between computers
you choose: a message [Board](../concepts/boards.md) and the
[browser UI](terminal-ui.md#in-a-browser), `capcom ui --web`. Each serves only while its command
runs, on your own computer unless you choose otherwise for a Board.

## What does capcom store about me?

Each Log entry records an author name (from `--author`, `GIT_AUTHOR_NAME`, `git config user.name`
or your user name, never an email) and a date. The search index under the git directory keeps a
full-text copy of every Issue and Note so searches are fast; delete it and capcom rebuilds it. A
[Tree lock](../concepts/tree-locks.md) record stores who holds the lock (`user@host` by default),
the host name, your user name and the holding process id; small empty guard files stay beside the
records after a lock is released. A Board or the browser UI keeps a small record with its address
and access token. Nothing leaves your computer unless you commit and push it, or use a Board or
the browser UI across computers. The
[privacy policy](https://github.com/airiclenz/capcom/blob/main/PRIVACY.md) has the full detail.

## How do a team and several agents share issues?

Through git: push, pull and merge. Each Issue is its own file, so edits to different Issues merge
cleanly, and `capcom init --merge-driver` merges two branches' log entries on the same Issue
without a conflict. Run `capcom check` after a merge. See
[Branches and merging](../concepts/branches-and-merging.md).

## Can CI check the issue files?

Yes. `capcom check` reports problems as `path:line: message`, `capcom fmt --check` reports
files out of canonical form, and `capcom agents --check` reports a stale capcom block in
`AGENTS.md`. Each exits non-zero on a problem. The two `--check` commands write nothing;
`capcom check` writes only to put an Issue file in the folder its status calls for, after a hand
edit or a merge left it in the wrong one, and prints a line for each.

## Will a capcom upgrade break my scripts or my store?

No. A newer capcom reads every store format an older one wrote, never raises your store's format
unless you run `capcom upgrade`, and keeps the `--json` and `--kv` fields, exit codes and error
codes stable: within `schema: 1` fields are only added. Plain-text output and `capcom ui` may
change in any release. The full promise, each part tied to the test that holds it, is in
[Compatibility](../reference/compatibility.md).

## How is capcom different from beads, GitHub Issues or Task Master?

capcom keeps only files in git, with no database to sync, no hosted service and no LLM calls of
its own. beads keeps a Dolt database and syncs it with `bd dolt push` and `pull`, on a ref of its
own; GitHub Issues lives on a server, apart from your branches; Task Master generates tasks with
an LLM. The full comparison is in [capcom compared](comparison.md), and a move off beads is in
[Migrating from beads](migrating-from-beads.md).

## Is capcom only for AI agents?

No. The files are readable markdown, `capcom ui` is a terminal UI made for people, and every
command prints plain text as well as `--json`.
