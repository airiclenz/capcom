---
title: "The Managed block"
description: "capcom agents writes and refreshes a marked section of AGENTS.md telling agents how to use capcom and listing the top of the Knowledge tree; the rest of the file stays yours."
sidebar: { order: 3 }
---

`AGENTS.md` at the root of a repository is the instructions file most coding agents read when a
session starts. capcom owns one marked section of it, the **Managed block**: a pointer to capcom,
the work loop as commands in the order an agent runs them (take the most urgent issue in full, or
find one and read it, read what it needs with `capcom context`, claim it and take the Tree lock with
`capcom start`, log progress, close it, or close it and free the lock with `capcom finish`, reopen
it), a few more core commands, `capcom search` and `capcom know search` among them, the reads
that answer in one call (`capcom show <id> --section` for one section of an issue, `capcom list
<id>...` for the status of several issues or whether an id is free, `capcom know show <id>...` for
several Notes), a
pointer to each command's `--help`, a map of the store with the word that a capcom write is already
validated and `capcom check` is for hand edits and merges, a warning never to claim or close a [Standing Parent](../concepts/issues.md#standing-parent), a
recommendation to take the [Tree lock](../concepts/tree-locks.md) before an extensive change, with
the word that the holder's own writes renew the lock and stay silent, that the holder touches and
releases it without a token, and that a capcom write under another session's lock warns and is
never refused, and the top level of the [Knowledge](../concepts/knowledge.md) Tree. Everything outside the markers is
your own hand-written guide, and capcom never touches it.

`AGENTS.md` is the block's home unless the `agents.file` key of `config.yaml` names another file
(see [Keeping the block in another file](#keeping-the-block-in-another-file)); what this page says
of the block in `AGENTS.md` then holds for that file. An agent that reads another guide, such as
Claude Code's `CLAUDE.md` or Gemini CLI's `GEMINI.md`, reaches the block through that guide, which
links to `AGENTS.md` or imports it with an `@AGENTS.md` line; no other file holds a copy of it (see
[Other agent guides](#other-agent-guides)).

## Writing it: `capcom agents`

```console
$ capcom agents
wrote the capcom block to AGENTS.md
```

`capcom agents` replaces the lines between the markers, appends the block to the end of the file
when it has none, and creates `AGENTS.md` when there is no such file. Every byte outside the
markers is kept, line endings included. On an `AGENTS.md` that held only a heading and one line of
its own, the result is:

```markdown
# My project

Hand-written guide.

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

Knowledge tree, top level: no Notes yet.
<!-- END CAPCOM -->
```

The claim line names `capcom start`, which claims the issue in the repository's own doing status,
the first status of the `doing` category in [`config.yaml`](../reference/file-format.md#config),
and takes the Tree lock in the same step. capcom keeps the Lock token for the session, so the
block never asks an agent to keep it: running the same `capcom lock acquire` or `capcom start`
again resumes the lock after a restart or compaction, and `capcom finish` frees it. A config that
declares no doing status leaves the claim line and the Tree lock paragraph's `capcom start`
sentence out; what the doing status is called does not change the block.

The map of the store follows the [store format](../reference/file-format.md#config). From format 7,
where closed issues live under `.capcom/issues-closed/`, it names both roots as above. A store at
format 6 or below keeps every issue under `.capcom/issues/`, and its map keeps the earlier wording,
so its block stays current until the store is raised:

```markdown
Where things are: an issue is `.capcom/issues/<id>.md`, and its children sit in the directory
`.capcom/issues/<id>/` beside it; Notes follow the same shape under `.capcom/knowledge/`.
```

`capcom upgrade` refreshes a block that was current before the raise and prints
`refreshed: AGENTS.md`; a block already out of date is left for `capcom agents` to rewrite.

Every capcom write the holder makes renews the lock, so the block asks for `capcom lock touch` only
when work outlasts the lock's TTL without one, and the session that holds the lock runs
`capcom lock touch` and `capcom lock release` without a token. The Tree lock paragraph ends on what
an agent meets when it writes anyway: the lock is signalled, not enforced, so the holder's own
writes stay silent, while a capcom write under another session's lock still runs and adds a warning
naming the holder; that warning means another session holds the worktree, and the agent asks the
user before it writes more (see [Tree locks](../concepts/tree-locks.md#tree-lock)).

Write anything you want agents to know outside the markers: edits inside them are overwritten on
the next refresh.

## The Knowledge tree in the block

The block ends with the top level of the Knowledge tree, one line per top-level Note in id order,
so an agent sees at a glance which branches exist and can open the one that matches its task:

```markdown
Knowledge tree, top level:

- `conventions`: House conventions: gofmt, error wrapping, naming
- `testing`: Tests run through runCLI and never in parallel
```

A [Retired](../concepts/knowledge.md#retired-notes-and-supersession) top-level Note is left out,
and so is a [Background](../concepts/knowledge.md#background-note) one. So is a top-level Note that
does not parse or validate (a blank title, a ref that names no path), or that shares its id or an
alias with another Note: `capcom know tree` hides it too, and `capcom check` reports it. The block
is rendered from the Note files, whether the config declares a doing status and the store format
alone, so the same Tree and config always produce the same block.

## Keeping it current

Once `AGENTS.md` holds the block, capcom keeps it current: a Note write that changes the top
level of the Knowledge tree refreshes it in the same command, and says so:

```console
$ capcom know add --id conventions --title "House conventions: gofmt, error wrapping, naming"
id: conventions
path: .capcom/knowledge/conventions.md
etag: 091cdfcb692d501e
refreshed: AGENTS.md
```

That covers adding, renaming, moving, retiring and removing a top-level Note, and changing its
title or its `background` label. A write below the top level changes nothing, since the block
lists only the top level. A Note write never adds a block to a file that has none: the block is
opt-in, through `capcom agents`.

A hand edit of a Note refreshes nothing, and neither does adding or removing the doing status in
`config.yaml`. `capcom check` then reports the block as out of date, at
the line of its begin marker, and `capcom agents --check` fails the same way:

```console
$ capcom agents --check
capcom: AGENTS.md:5: the capcom block is out of date
hint: capcom agents
```

Run `capcom agents` to rewrite it. In CI, `capcom agents --check` (or `capcom check`) catches a
block that has drifted, and an agent guide that does not reach it (see
[Other agent guides](#other-agent-guides)). A file without the block passes both: nothing is out of
date when there is nothing to keep current.

## Other agent guides

Some agents read their own guide instead of `AGENTS.md`: Claude Code reads `CLAUDE.md`, Gemini CLI
reads `GEMINI.md`. The block is never copied into them; each reaches the one in `AGENTS.md`, in one
of two ways:

- the guide is a symbolic link to `AGENTS.md` (`CLAUDE.md -> AGENTS.md`), or
- one of its lines, white space trimmed, is the import line `@AGENTS.md` (or `@./AGENTS.md`). A
  guide in a subdirectory imports the root file by its relative path, `@../AGENTS.md` and so on.

The `agents.guides` key of [`config.yaml`](../reference/file-format.md#config) names the guides
that must reach the block, as paths relative to the repository root. It defaults to
`[CLAUDE.md, GEMINI.md]`, and `guides: []` turns the rule off:

```yaml
format: 4
agents:
  guides: [CLAUDE.md, GEMINI.md, docs/CLAUDE.md]
```

`capcom agents` appends the import line, after a blank line, to every listed guide that exists but
does not reach the block, and names each one:

```console
$ capcom agents
wrote the capcom block to AGENTS.md
added @AGENTS.md to CLAUDE.md
```

On a `CLAUDE.md` that held a heading and one line of its own, the result is:

```markdown
# Claude

House rules.

@AGENTS.md
```

A guide that does not exist is never created, and one that links outside the working tree is left
alone (`skipped CLAUDE.md: links outside the working tree`). Commit the guides it changed together
with `AGENTS.md`.

While `AGENTS.md` carries the block, `capcom check` reports each listed guide that exists but does
not reach it, as an `agents-guide` problem, and `capcom agents --check` fails on the first one:

```console
$ capcom agents --check
capcom: CLAUDE.md: does not reach the capcom block in AGENTS.md; it needs the line @AGENTS.md
hint: capcom agents
```

An `AGENTS.md` without the block reports no guide: there is nothing yet to reach.

## Keeping the block in another file

Some workspaces cannot let capcom write to `AGENTS.md`: the file is read-only, generated by
another tool, or owned by someone else. The `agents.file` key of
[`config.yaml`](../reference/file-format.md#config) names the file that holds the block instead;
without the key it is `AGENTS.md`. The key needs store format 6, and a store declaring an older
format fails at the key's line, naming `format: 6` as the fix:

```yaml
format: 6
agents:
  file: docs/capcom.md
```

The value is a path inside the repository, relative to its root, in slash form, and never one of
the `agents.guides` entries. `capcom agents` writes the block into that file, creating it and its
directory when they are missing, and appends an import line to `AGENTS.md`, after a blank line,
when `AGENTS.md` does not reach the block file yet:

```console
$ capcom agents
wrote the capcom block to docs/capcom.md
added @docs/capcom.md to AGENTS.md
added @AGENTS.md to CLAUDE.md
```

`AGENTS.md` reaches the block file the way a guide reaches `AGENTS.md`: it is a symbolic link to
it, or one of its lines, white space trimmed, is `@<path>` or `@./<path>`, `<path>` being the block
file relative to the directory of the file `AGENTS.md` resolves to. The other guides keep reaching
`AGENTS.md`, never the block file, so an agent reading `CLAUDE.md` follows `@AGENTS.md` and then
`@docs/capcom.md`. A missing `AGENTS.md` is never created while the block lives elsewhere, since
the key exists for workspaces that may not write it; `capcom agents` warns instead, because no
guide then reaches the block:

```console
$ capcom agents
warning: AGENTS.md: is missing, so no agent guide reaches the capcom block in docs/capcom.md; create AGENTS.md holding the line @docs/capcom.md
wrote the capcom block to docs/capcom.md
```

For an `AGENTS.md` that capcom must not write, add the import line to it once, by hand or through
whoever owns the file:

```markdown
# My project

Hand-written guide.

@docs/capcom.md
```

From then on `capcom agents` finds `AGENTS.md` reaching the block and leaves it untouched, a Note
write that changes the top level of the Knowledge tree refreshes the block file alone
(`refreshed: docs/capcom.md`), and `capcom check` passes.

While the block file carries the block, `capcom check` reports an `AGENTS.md` that does not reach
it as an `agents-guide` problem, and `capcom agents --check` fails on it once the block is current:

```console
$ capcom agents --check
capcom: AGENTS.md: does not reach the capcom block in docs/capcom.md; it needs the line @docs/capcom.md
hint: capcom agents
```

A missing `AGENTS.md` counts as not reaching it: `capcom check` reports it as an `agents-guide`
problem, and `capcom agents --check` fails on it, hinting the file to create:

```console
$ capcom agents --check
capcom: AGENTS.md: is missing, so no agent guide reaches the capcom block in docs/capcom.md
hint: create AGENTS.md holding the line @docs/capcom.md
```

Moving the block out of `AGENTS.md` does not remove the old one: `capcom check` and
`capcom agents --check` report an `AGENTS.md` that still holds capcom markers
(`AGENTS.md: holds capcom markers, but the capcom block lives in docs/capcom.md`). capcom never
deletes them; remove the markers and what lies between them from `AGENTS.md` by hand.

## AGENTS.md as a link

When `AGENTS.md` is a symbolic link to another file inside the working tree
(`AGENTS.md -> CLAUDE.md`), capcom writes the block into the file it points to and keeps the link.
That file then reaches the block as it is, with no import line.
A link that points outside the working tree is neither read nor written. The full rules, including
what counts as a broken marker, are in
[The Managed block in AGENTS.md](../reference/file-format.md#the-managed-block-in-agentsmd).

## Next

- [Agent setup](agent-setup.md): the Managed block together with the session hooks.
- [Knowledge](../concepts/knowledge.md): the Notes the block lists.
