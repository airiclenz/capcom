---
title: "Issues"
description: "What an Issue is in capcom: its file, its Id and Aliases, its place in the Tree, its Status, when it is Ready, how it is Closed and its Log."
sidebar: { order: 1 }
---

An **Issue** is one unit of tracked work or one known defect in the repository. Each Issue is a
markdown file under `.capcom/issues/`, or under `.capcom/issues-closed/` once it is
[Closed](#closed): a YAML header with its title, status, type, priority,
labels and dependencies, then a free markdown body. The file is the Issue; there is no database
behind it. capcom keeps a SQLite index under the git directory to answer queries quickly, but the
index is a cache it rebuilds from the files whenever they change.

This page explains the ideas. The exact keys, their order and the validation rules are in the
[file format reference](../reference/file-format.md#issue-files).

## The Tree

Issues are organised in a **Tree**: every Issue has at most one Parent and any number of
children, and the directory layout is the hierarchy. An Issue is the file `<id>.md`; its children
live in the directory `<id>/` beside it:

```text
.capcom/issues/
  db-schema.md
  login-flow.md
  login-flow/
    login-copy.md
    session-refresh.md
  write-docs.md
```

A Closed Issue sits at the same path under `.capcom/issues-closed/` instead (store format 7), so
the Tree is the union of the two directories: closing `login-copy` moves it to
`.capcom/issues-closed/login-flow/login-copy.md`, and it stays a child of `login-flow`. See
[Closed](#closed).

Create a child with `--parent`, and move an Issue anywhere in the Tree with `capcom mv`:

```console
$ capcom create --id login-copy --title "Reword the login errors" --parent login-flow --priority 1
warning: login-copy has no body: add what, why and acceptance with capcom update login-copy --body-append <text>; create takes --body, --why and --acceptance
id: login-copy
path: .capcom/issues/login-flow/login-copy.md
etag: ee3c737826bc9fb6
```

`capcom list --tree` shows the outline, with how many of each Parent's children are closed:

```console
$ capcom list --tree
db-schema  open  P2  Add the sessions table
login-flow  open  P2  Rework the login flow  (0/2 closed)
  login-copy  open  P1  Reword the login errors
  session-refresh  open  P2  Refresh the session token
write-docs  open  P2  Document the login flow
```

A row filter such as `--status`, `--priority` or `--label` narrows the outline to the Issues it
matches, keeping each match's ancestors so it still shows where it sits; an ancestor that does not
match itself ends `[context]`:

```console
$ capcom list --tree --priority 1
login-flow  open  P2  Rework the login flow  (0/2 closed)  [context]
  login-copy  open  P1  Reword the login errors
```

## Parent

The **Parent** of an Issue is the node directly above it in the Tree. Any Issue with children is a
Parent; there is no separate kind of Issue for grouping work, so a large piece of work is simply
an Issue whose children are its steps. A Parent is not Ready while any of its children is open,
so closing the children is what brings the Parent itself up in `capcom ready`.

### Standing Parent

Some Parents are never the work themselves: a bucket of feature requests, a list of known bugs.
Mark such an Issue a **Standing Parent** with `capcom create --standing` or
`capcom update <id> --standing`, which write `standing: true` into its file. A Standing Parent is
never Ready, even with every child closed, and while it is marked it is never claimed or closed:
a status in the `doing` category and `capcom close` are refused, naming the way out:

```console
$ capcom update feature-requests --status active
capcom: .capcom/issues/feature-requests.md: the issue is standing: it only groups its children and is never claimed or closed
hint: capcom update feature-requests --no-standing
```

`capcom update <id> --no-standing` clears the mark, and is applied before `--status`, so
`capcom update <id> --no-standing --status active` clears it and claims the Issue in one call. An
Issue that is Closed or in the `doing` category cannot be marked. `capcom show` prints a
`standing: true` line for a marked Issue, `capcom ready --all` lists it as held back by
`standing: holds children`, and `capcom check` reports a Standing Parent whose Status was moved
into the `doing` category or a closed one by hand. The `standing` key needs store format 5: in an
older store marking an Issue fails, writing nothing, and names `capcom upgrade --format 5` (see
[Fields](../reference/file-format.md#fields)).

## Id

Every Issue has an **Id**: a short, permanent, human-meaningful name that says in a few words what
the Issue is about. It is a kebab-case slug of one to four words (`login-timeout-race`), unique
across the whole Tree. You always choose it; capcom never generates one, and there is no project
prefix.

The Id is the file name without `.md`, and it is never written inside the file. Any command that
takes an Id also accepts an Alias or a prefix that matches exactly one Id, so `capcom show sess`
finds `session-refresh` when nothing else starts with `sess`.

An Id that breaks a rule is refused, and the message names the rule it broke:

```console
$ capcom create --id one-two-three-four-five --title "Too long"
capcom: invalid id "one-two-three-four-five": 5 words, at most 4
hint: capcom create --help
```

The other rules read `upper-case letter "X"; ids are lower-case`,
`character "_" not allowed; use a-z, 0-9 and hyphens`,
`empty word; join words with single hyphens` (a leading, trailing or doubled hyphen) and
`longer than 40 characters`. See [Ids](../reference/file-format.md#ids).

## Alias

An **Alias** is a former Id that still resolves to its Issue, kept so that old citations in
commits, plans and other Issues stay valid. Renaming an Issue with `capcom mv` records the old Id
as an Alias, and every `deps` and `related` entry naming the old Id is rewritten:

```console
$ capcom mv login-copy login-error-copy
id: login-error-copy
path: .capcom/issues/login-flow/login-error-copy.md
etag: 0448aa34315f4823
$ capcom show login-copy
id: login-error-copy
path: .capcom/issues/login-flow/login-error-copy.md
etag: 0448aa34315f4823
parent: login-flow
title: Reword the login errors
status: open
category: todo
ready: yes
type: task
priority: 1
aliases: [login-copy]
created: 2026-10-13T18:54:28Z
```

An Issue may have any number of Aliases, and no Id may reuse one. Imports use them too: an Issue
brought over from another tracker keeps its old identifier as an Alias (see
[Migrating from beads](../getting-started/migrating-from-beads.md)).

## Find and read an Issue

`capcom show <id>` prints an Issue in full: its fields, its body and its Log. Two flags print
less:

- `--brief` prints the fields only, without the body and the Log.
- `--section <heading>` prints the fields and only the body sections you name, so
  `capcom show login-copy --section acceptance` reads its `## Acceptance` section alone. The
  heading matches without regard to case or its `#` marks, and the flag repeats.

`capcom list <id>...` answers the status of several Ids in one call, one line each, closed Issues
included. An Id no Issue has prints `not found`, so the same call tells you whether an Id is still
free:

```console
$ capcom list login-copy rate-limit
login-copy  done  P2  Reword the login errors
rate-limit  not found
```

`capcom search <word>...` finds Issues by the words of their title and body, and by the words of
their Id, its parts between hyphens; a hit on the Id alone ranks last. See
[`capcom show`](../reference/cli/capcom_show.md), [`capcom list`](../reference/cli/capcom_list.md)
and [`capcom search`](../reference/cli/capcom_search.md).

## Status and Status category

An Issue's **Status** is its workflow state, named by the repository. Each Status belongs to
exactly one of five fixed **Status categories**, and capcom's behaviour depends only on the
category, never on the name:

| Category | Meaning | Default status |
| --- | --- | --- |
| `todo` | Not started. Only `todo` Issues can be Ready. | `open` |
| `doing` | Someone is working on it. | `active` |
| `waiting` | Parked: neither it nor any Issue below it is Ready. | `parked` |
| `done` | Closed, the work is complete. | `done` |
| `dropped` | Closed, the work will not be done. | `dropped` |

A repository declares its own statuses in `.capcom/config.yaml`, in order, each mapped to a
category: a `review` status in the `doing` category, say. When capcom moves an Issue into a
category (on `create`, `close` or `reopen`) it uses the first status listed for that category. See
[Config](../reference/file-format.md#config).

Claim an Issue by moving it into the `doing` category. `capcom start` does that and takes the
worktree's [Tree lock](tree-locks.md#start-and-finish-the-lock-with-an-issue) in one step, then
prints the Issue in full and the Lock token, which capcom keeps for the session:

```console
$ capcom start db-schema
id: db-schema
path: .capcom/issues/db-schema.md
etag: 31ea8488cc1aa362
title: Add the sessions table
status: active
category: doing
type: task
priority: 2
dependents: [session-refresh]
created: 2026-10-22T09:45:59Z

_main: acquired by claude@devbox since 2026-10-22T09:45:59Z (heartbeat 2026-10-22T09:45:59Z): db-schema
token 670fa2ee31064cc626fff5a087e22d95
```

It refuses, writing nothing, an Issue that is Closed, standing or not Ready, one that
[another worktree has taken](tree-locks.md#one-issue-one-worktree), and a lock another session holds. `capcom update db-schema --status active` moves the Issue alone and leaves the lock
untouched. Running `capcom start db-schema` again, after a restart or a compaction, resumes the
lock and prints the token again.

## Ready

An Issue is **Ready** when all of these hold:

- its Status is in the `todo` category;
- every Issue it depends on is Closed;
- none of its children is open;
- none of its ancestors is in the `waiting` or `dropped` category;
- it is not a [Standing Parent](#standing-parent).

`capcom ready` lists the Ready Issues, most urgent first; `capcom ready --all` adds the `todo`
Issues that are not Ready, each with what holds it back:

```console
$ capcom ready --all
login-copy  open  P1  Reword the login errors
db-schema  open  P2  Add the sessions table  -- unblocks 1
login-flow  open  P2  Rework the login flow  -- not ready: open children: login-copy, session-refresh
session-refresh  open  P2  Refresh the session token  -- not ready: blocked by db-schema (todo)
write-docs  open  P2  Document the login flow  -- not ready: blocked by login-flow (todo)
```

`capcom show` prints the same verdict on its `ready:` line for any `todo` Issue. How the list is
ordered, and what `-- unblocks 1` means, is covered in [Dependencies](dependencies.md).

## Closed

An Issue is **Closed** when its Status is in the `done` or `dropped` category. Closing always
records a reason, which is kept in the file beside the time it was closed:

```console
$ capcom close db-schema --reason "Added in the sessions migration."
db-schema  closed
now ready: session-refresh
```

The `now ready:` line names the Issues this close made Ready, so the next step is in front of you.
`capcom finish` closes the Issue and frees the Tree lock `capcom start` took, then names the Ready
Issue to work on next:

```console
$ capcom finish db-schema --reason "Added in the sessions migration."
db-schema  closed
now ready: session-refresh
_main: released
next: session-refresh  Refresh the session token
```

Close as dropped with `--status dropped`. `capcom reopen <id> --reason <text>` moves a Closed Issue
back to `todo` and appends the reason to its Log.

A Closed Issue's file lives in `.capcom/issues-closed/`, at the path it would have under
`.capcom/issues/`, so the open work is what you see in `.capcom/issues/`. Closing moves the file
there and reopening moves it back, each Issue alone: its children stay where they are, and the Note
refs that name its file are rewritten as `capcom mv` rewrites them. The `path` a close or a reopen
reports in `--json` names the file where it now is. A [Standing Parent](#standing-parent) is never
Closed, so it never moves. `capcom update --status` refuses a status across the closed boundary:
close and reopen are the commands that cross it.

After a hand edit of an Issue's status, `capcom check` moves the file to the directory it belongs in
and prints `moved: <id> -> <path>` for it; the move alone is no problem. An Issue whose id is in
both directories, which a merge can leave behind, is a `duplicate id` problem that check leaves for
you: keep one file, carry over what the other adds, and delete the other. The one exception is a
merge still in progress that git stopped on a Close on one branch and an edit on the other: there
check merges the two copies itself (see
[Check the store after a merge](branches-and-merging.md#check-the-store-after-a-merge)).

A move links the file into its new directory, then removes the old name. A command that reads the
store while another session closes, reopens or removes an Issue does not fail: a file that went
away while it read is read again once, or else left out. A move that stopped between its two
steps leaves one file under both names; `capcom check` reports it as `duplicate id "<id>": the same file as <other>, under a second name`,
moves neither, and asks you to remove the name that is not at the Issue's own path: the one in the
directory its status does not place it in, or, after a stopped `capcom mv`, the name it had before.
Until then, every command that reads the index warns about the pair once the file has not changed
for 5 seconds: `<path>: the same file as <other>, under a second name, as a move stopped after its
link leaves it; run capcom check`. `capcom rm` on such an Issue removes both names.

This holds from store format 7 on, so in every store `capcom init` creates. A store at
format 6 or below keeps every Issue under `.capcom/issues/`; `capcom upgrade` raises it to format 7
or above and moves every Closed Issue as it does. See
[Closed issues](../reference/file-format.md#closed-issues) in the file format reference.

## Log

The **Log** is the dated, append-only record of progress and remarks kept inside an Issue, under
the `## Log` heading of its body. `capcom log` appends one entry, with today's date and your git
author name:

```console
$ capcom log login-copy "draft wording agreed with design"
id: login-copy
path: .capcom/issues/login-flow/login-copy.md
etag: 8edd976cfe0d214a
$ capcom show login-copy
...
## Log

- 2026-10-13 you: draft wording agreed with design
```

Because the Log lives in the file, it branches and merges with the code. Two branches that both
log on the same Issue merge cleanly with capcom's merge driver; see
[Branches and merging](branches-and-merging.md).

## The body

Everything after the header is free markdown, kept byte for byte. By convention an Issue's body
says what is wrong or wanted and why, then holds an `## Acceptance` section saying how to tell it
is done, then the `## Log`.

`capcom create` takes the body inline: `--body <text>` (or `--body-file`, where `-` reads
standard input), then `--why <text>` for a `## Why` section and a repeatable `--acceptance <text>`
for each bullet of the `## Acceptance` section. `--body` and `--body-file` cannot be combined:

```console
$ capcom create --id login-copy --title "Reword the login errors" --body "The errors name no fix." \
    --why "Users retry blindly." --acceptance "Each error names its fix"
```

`capcom create` warns when a new Issue has no body; add one with
`capcom update <id> --body-append <text>`. `capcom check` warns about every open Issue that is not
a [Standing Parent](#standing-parent) and whose body has no Acceptance section, a heading of any
level named Acceptance, an empty body included; the warning changes no exit code. `capcom create`
with a body, and `capcom update` with a `--body-append`, `--body-append-file` or
`--body-replace-old` flag, warn the same way about the Issue they write, and so do the create and
update operations of `capcom apply`, judged on the Issue as the whole batch leaves it; an update
that leaves the body alone stays quiet.

A body that names another item by id should name it exactly. `capcom check` warns about a
backticked id-shaped word, such as `` `d2-desktop-frst` ``, in the body of an open Issue or of a
Note that names no Issue, Note or Alias but lies within two edits of one, and names the closest id;
the warning changes no exit code. Words inside a fenced code block, and an id that differs from an
existing one in its digits alone, get no warning.

## Next

- [Dependencies](dependencies.md): Dependencies, Related links and the order of `capcom ready`.
- [Branches and merging](branches-and-merging.md): Issues on other branches, and merging Logs.
- [File format](../reference/file-format.md): every key of an Issue file.
