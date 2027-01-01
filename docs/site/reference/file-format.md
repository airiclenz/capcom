---
title: "File format"
description: "The files capcom keeps under .capcom/: issue files, Note files, the tree, config.yaml, the lock record, the Managed block, the two files capcom ui keeps outside the repository: its per-user config.yaml and its state.yaml, and its per-worktree ui-state.yaml and ui-web.json under the git directory, and the two board records board.json and board-join.json beside them."
sidebar: { order: 2 }
---

Everything capcom keeps for a repository lives in plain files under `.capcom/` at the root of the
working tree, versioned with the code (ADR 0004). The SQLite index and the lock records live under
the git directory instead; they are never committed, and deleting the index loses nothing. A
linked worktree also keeps its id in `<git-dir>/capcom/worktree-id` (see The lock record):
deleting it, or the whole `<git-dir>/capcom` directory, orphans a lock held in that worktree.
`ui-state.yaml` lives there too: in it `capcom ui` keeps the tab and the selections of one worktree
(see The worktree state file), and deleting it only forgets them. So does `ui-web.json`, the
record of the server `capcom ui --web` runs for one worktree, its token included (see The web UI
record), there only while that server runs. So do the two board records: `board.json`, the record
of the Board `capcom board open` serves, and `board-join.json`, the Board this worktree joined, its
token included (see The board records). Two files live outside the
repository altogether, both in your user config directory: the per-user config of `capcom ui`,
`config.yaml` (see The user config), and its state file, `state.yaml` (see The state file).

```text
.capcom/
  config.yaml        repository settings (optional keys, see Config)
  issues/            the Issue tree
  issues-closed/     the closed Issues, from store format 7 (see Closed issues)
  knowledge/         the Knowledge tree
```

## The tree

The directory tree is the hierarchy (ADR 0001). The same rules hold in `issues/` and
`knowledge/`, and in `issues-closed/`, which from store format 7 holds the Issue tree together with
`issues/` (see Closed issues):

- A node is the markdown file `<id>.md`. Its id is the file name without `.md`; the id is never
  written inside the file.
- A node's children live in the sibling directory `<id>/`, next to `<id>.md`. A directory without
  the node file of the same name is an error, unless the Issue tree keeps that node file at the
  mirrored path in its other root (see Closed issues).
- Names starting with a dot are ignored, and so are files that do not end in `.md`.
- An entry that is neither a regular file nor a directory (a symlink, a named pipe, a device) is
  never read: it is left out with a `not a regular file` warning, whatever its name. A node file
  larger than 1 MiB is left out with a `file is larger than 1 MiB` warning. Both are `not-regular`
  problems in `capcom check`, and a directory beside such a node file is left out with it.
- Every node file of an id two or more files share is left out, each with a `duplicate id` problem
  naming another file of the id: `duplicate id "<id>": also the id of <file>; both are left out`,
  or `also the id of <file> and <n> more; all are left out` for three or more. A file that does not
  parse counts as a file of its id too. A directory beside any of them is left out with its whole
  subtree, as a `directory left out: its node file <id>.md has a duplicate id` problem.

```text
.capcom/issues/
  login-flow.md
  login-flow/
    login-timeout-race.md
    session-refresh-bug.md
  release-checklist.md
```

This repository's own Knowledge tree goes one level deeper. The Note
`glossary/glossary-knowledge.md` has its children, one Note per term, in
`glossary/glossary-knowledge/` (`note.md`, `ref.md`, ...), and
`decisions/adr-0001/adr-0001-rejected.md` is a child of the Note `adr-0001`, which is itself a
child of `decisions`. A child id that repeats
its parent's id, as `adr-0001-rejected` does, is a naming habit, not a rule: it keeps ids unique
across the tree and tells a reader where the Note belongs, but capcom never requires it.

### Closed issues

From store format 7 the Issue tree is stored across two roots: `.capcom/issues/` holds every open
issue (Status category `todo`, `doing` or `waiting`) and every standing one, and
`.capcom/issues-closed/` holds every closed one (category `done` or `dropped`), each at the path it
would have under `.capcom/issues/`. The hierarchy is the union of the two roots: an issue's id and
Parent come from its path relative to its root, so a closed child sits in
`issues-closed/<parent>/` while its open Parent stays at `issues/<parent>.md`, and a children
directory needs its node file at the mirrored path in either root. Each issue moves alone; its
children stay where they are.

```text
.capcom/issues/
  login-flow.md
  login-flow/
    session-refresh-bug.md
.capcom/issues-closed/
  login-flow/
    login-timeout-race.md
  release-checklist.md
```

capcom moves the file when an issue crosses into or out of the closed categories: `capcom close`,
`capcom finish`, a `close` operation of `capcom apply` and a close in `capcom ui` move it to
`.capcom/issues-closed/`, and `capcom reopen` moves it back. Each move rewrites the Note refs that
name the issue's file, as `capcom mv` does, and the `path` the command reports names the new
location. `capcom update --status` still refuses a status across the closed boundary. A standing
issue, and one whose status `config.yaml` does not declare, stays where it is. The first move
creates `.capcom/issues-closed/`; `capcom init` never does, and a missing root reads as empty. A
directory a move leaves empty is removed, the root itself excepted. A Note whose refs the move could
not check is left as it is, with the warning `<note>: refs not checked for <id>: <reason>`, and an
emptied directory it could not remove is left in place, with the warning
`<dir>: emptied directory not removed: <error>`; the move itself has landed.

A hand edit of an issue's status leaves its file in the wrong root. `capcom check` moves every such
issue to the root it belongs in before it checks, rewriting the Note refs that name its file, and
prints `moved: <id> -> <path>` for each, the path being the file after the move. Moves alone exit 0;
in `--json` each move is one of the envelope's warnings, and `data` stays the list of problems. A
file whose root cannot be told stays where it is: one that does not parse, one whose status the
config does not declare, one below a directory without its node file, and one whose id another
file has. The same id in both roots, which a merge can leave behind, is a `duplicate id` problem
like any other, both files left out, and check never resolves it: keep one file, carry over what
the other adds, and delete the other.

A move links the file under its new name before it removes the old one, so for a moment one file
sits in both roots under two names. Commands read it as one issue, not as a duplicate id, and an
issue whose file another session moves or removes while a command reads the store is read again
once at its new place, or else left out with the issues below it. A move that stopped between its
link and its remove leaves both names behind: `capcom check` reports each name as a `duplicate id`
problem (`duplicate id "<id>": the same file as <other>, under a second name, ...`) and moves
neither. Remove the name that is not at the issue's own path: the one in the root its status does
not place it in, or, after a stopped `capcom mv`, the name it had before. Until then, every command
that reads the index warns about the pair once the file's change time is 5 seconds old (`<path>: the
same file as <other>, under a second name, as a move stopped after its link leaves it; run capcom
check`); a younger pair is taken for a move still under way.

One such case check does resolve, while the merge is still in progress. A close on one branch and an
edit of the same issue on the other leave it in both roots when git does not pair the close's move
as a rename: git stops on a modify/delete conflict and keeps the edited copy at the old path,
unmerged, with the moved copy in the other root. As long as git's index holds the old path
unmerged with its common ancestor and one side, and the moved copy is not itself unmerged, check
merges the ancestor and the two copies as the Log merge driver does (see The Log merge driver),
with the side git names as ours, writes the result over the moved copy, deletes the edited copy and
the directories that leaves empty below its root, and prints `merged: <id> -> <path>`, the path
being the moved copy. It then moves the result as any misplaced issue, should its merged status
call for the other root; a result with conflict markers stays where it is, and check reports the
markers. capcom stages nothing and runs no writing git command, so git still holds the old path
unmerged: once check reports no conflict, run `git add -A .capcom` and commit the merge. Text mode
says so on a `hint:` line after the `merged:` lines; in `--json` each `merged:` line and the hint
are envelope warnings.

A store at format 6 or below keeps every issue under `.capcom/issues/`, closed ones included, and
never reads `.capcom/issues-closed/`. `capcom upgrade` raising it to format 7 moves every closed
issue to `.capcom/issues-closed/`, rewriting the Note refs that name its file and printing a
`moved:` line for each, and adds the merge driver line for the new root to `.gitattributes` when
that file hands `.capcom/issues/` to the driver (see The Log merge driver). `capcom init` creates
stores at format 8.

### Ids

An id is a kebab-case slug of one to four words of `a-z` and `0-9`, joined by single hyphens, at
most 40 characters long (`login-timeout-race`). The author always chooses it; capcom never
generates one, and there is no project prefix (ADR 0002). An id is unique across the whole tree,
whatever directory it sits in.

### Aliases

An **Alias** is a former id that still resolves to its node, kept after a rename or an import so
old citations stay valid. A node has any number of them, listed in its `aliases:` field. An alias
uses only `a-z`, `0-9`, dots and hyphens, the wider set legacy ids need (`apogee-kk0.4`). No id and
no alias may appear twice anywhere in one tree, and a new id may not reuse an existing id or alias.
Renaming a node adds its old id to its aliases: `capcom mv` does so for an issue and
`capcom know mv` for a Note.

### Naming a node

A command argument resolves to a node by, in order: an exact id, an exact alias, then the one id
the argument is a prefix of. A prefix matching several ids is an error that lists them. Every
node file's id counts as a prefix candidate, that of a file with problems or of a file left out as
a duplicate included, and a prefix matching only such an id fails as that id does. A name
two files claim, an alias both list, an alias that is the other's id, or a node's name that a file
with problems or a file left out also claims, is an error naming both files, checked before any of
these; both nodes still resolve by their other names. An
argument that is exactly the id or an alias of a node left out as a duplicate, or of a node file
under the directory of a duplicate id, is an error naming the two files that clash, and one that is exactly a name claimed by a file with problems, a file
left out unread (not a regular file, or over 1 MiB) or a node file under a directory left out (its
id or an alias) is not found; neither is matched as a prefix. The exact id of a file whose
frontmatter does not parse is the one exception: `capcom rm` and `capcom know rm` still remove that
file. Before any of these, the argument is trimmed, lowercased and
each run of whitespace becomes one hyphen, so a citation spelling resolves as typed (`"ADR 0076"`
names `adr-0076`); dots and hyphens are kept, and errors quote the argument as typed.

## Issue files

An issue file is markdown with a YAML frontmatter between two `---` lines. The first line of the
file is `---`, and the frontmatter ends at the next line that is `---` with nothing else on it
but a line ending: a CRLF ending counts, and so does a lone carriage return after a closing `---`
that ends the file, while a space or any other text makes the line no fence. Everything after
that line is the body, kept byte for byte, so a body may hold `---` lines of its own (a thematic
break, a fenced YAML example).

```markdown
---
title: Session refresh races the login timeout
status: done
type: feature
priority: 1
labels: [owner-run, invariant]
deps: [token-store-rework, clock-skew-guard]
plan: 2026-10-11 - 00 - capcom-v1-issues-plan
aliases: [apogee-kk0.4]
created: 2026-10-11T09:30:00Z
closed: 2026-10-12T17:05:42Z
reason: "Fixed in 3f2a1c9: refresh now waits on the timeout lock."
---

The refresh path and the timeout path both clear the session.

## Acceptance

- Two concurrent refreshes never log the user out.

## Log

- 2026-10-11 airic: reproduced with two tabs.
```

### Fields

| Key        | Value                                                                       | Required                    |
|------------|-----------------------------------------------------------------------------|-----------------------------|
| `title`    | One line that reads on its own.                                             | yes                         |
| `status`   | A status declared in `config.yaml`.                                         | yes                         |
| `type`     | A type declared in `config.yaml` (`bug`, `feature`, `task`, `chore` by default). | yes                    |
| `priority` | A whole number from 0 (most urgent) to 4. A file without one reads as 2.    | always written              |
| `labels`   | A list of Labels: cross-cutting markers such as `owner-run`.                | no                          |
| `deps`     | A list of the ids of the issues this one depends on.                        | no                          |
| `related`  | A list of the ids of the issues this one is related to, without depending on them (format 2). | no      |
| `plan`     | The basename of a Plan document, resolved against the config's `plans` directories. An issue is Planned when its plan resolves to a file; a plan that names no file leaves it unplanned. | no |
| `standing` | `true` or `false`: whether the issue is a Standing Parent that only groups its children (format 5). | no |
| `aliases`  | A list of the issue's former ids.                                           | no                          |
| `created`  | When the issue was created: an RFC3339 timestamp.                           | yes                         |
| `closed`   | When the issue was last closed: an RFC3339 timestamp.                       | when Closed                 |
| `reason`   | Why the issue was closed.                                                   | when Closed                 |
| `ext`      | A map of string keys to string values that another program keeps on the issue, which capcom keeps but never interprets (format 8). | no |

An issue is **Closed** when its status is in the `done` or `dropped` category; a Closed issue
needs both `closed` and `reason`. Any other key is an error, including `id` (the id is the file
name) and `updated` (git and the index know when a file changed).

An issue with `standing: true` is a **Standing Parent**
([Issues](../concepts/issues.md#standing-parent)): it is never Ready, and while it carries the
mark a close and a move into the `doing` category are refused: `capcom close` and
`capcom update --status` fail with `the issue is standing: it only groups its children and is
never claimed or closed` and the hint `capcom update <id> --no-standing`, and `capcom ui` shows the
refusal with that command as a notice. `capcom create --standing` and `capcom update --standing` write the key
and refuse an issue that is Closed or in the `doing` category; `capcom update --no-standing`
removes it, before any `--status` of the same call. In a store below format 5, a write that would
leave a `standing` line in the issue file fails, writing nothing, and names
`capcom upgrade --format 5` (see Config). `capcom check` reports a standing issue whose status is in the
`doing` category or a closed one (`standing`), and a `standing` key in a store declaring a format
below 5 (`format-too-old`), at the `standing` line, whatever it holds: `standing: false` included.

The `ext` key holds the issue's **Ext map**
([ADR 0023](../../../.capcom/knowledge/decisions/adr-0023.md)): a flat map of string keys to
string values that a program built on capcom keeps on the issue, such as a due date, and that
capcom stores, validates and writes back but never interprets. A key matches
`[a-z0-9][a-z0-9_-]*`, a map holds at most 64 keys and a value at most 1 KiB; a nested value, a
list, a null and a repeated key are errors citing their line. A value such as `2026-12-24` or
`42` is read as its text, not as a date or a number, and an empty value is written `""`. Every
write that does not change the map keeps it as it is. `capcom create` and `capcom update` set a
key with `--ext key=value`, repeatable, and `capcom update --ext key=` removes one; an apply
file's `create` and `update` take an `ext` mapping (see [Apply file](apply-file.md)).
`capcom show` prints one `ext.<key>: <value>` line per key after the other fields, its `--json`
carries an `ext` object and its `--kv` one `ext.<key>=<value>` line per key (see
[JSON and KV output](json-output.md)), and `capcom ui` lists the keys on the issue; `capcom search`
ignores the map.

```yaml
ext:
  due: 2026-12-24
  tracker-ref: "#42"
```

In a store below format 8, a write that would leave an `ext` line in the issue file fails, writing
nothing, and names `capcom upgrade --format 8` (see Config); `capcom check` reports an `ext` key in
such a store (`format-too-old`) at the `ext` line.

The body is free markdown. By convention it holds an `## Acceptance` section and a `## Log`
section, the dated, append-only record of progress and remarks.

`capcom rm` deletes an issue file together with its aliases. It refuses, changing nothing, an
issue with children, an issue whose children directory still holds any file, and an issue other
issues depend on (their `deps` name its id or an alias), listing those issues; `--drop-deps`
removes their `deps` entries for it instead. A `deps` entry of the issue on itself does not count.
An issue file a stopped move left under two names is deleted under both. Like `update` and `mv`, it
takes `--if-match <etag>` and refuses with a conflict, changing nothing, when the file's etag
differs. `rm` and `mv` also refuse with a conflict, taking back what they changed, when an issue
file they rewrite changes while they run. Other issues' `related` entries naming the issue never
refuse it: they are always removed, and those issues are reported as `related_dropped`. capcom
deletes the file itself and never runs git.

### Related links

A **Related link** ties two issues together without either depending on the other: it never
affects `ready`, `dep` or blocking. `capcom related add <a> <b>` writes the canonical id of `b`
into the `related` list of `a`, and only there; the other issue's file is not touched. Linking an
issue to itself is refused, and a link already held by either issue changes nothing. In a store
below format 2, any write that would leave a `related` line in the issue file fails with code
`invalid`, writing nothing: the first link, and also an `update`, `close`, `reopen`, `log`, `dep`
or `related rm` of an issue that already holds one. The error names the file and the hint names
`capcom upgrade` (see Config):

```text
capcom: .capcom/issues/login-flow.md: related needs store format 2, but the store declares format 1
hint: ask the user before raising it for everyone: capcom upgrade --format 2
```

`capcom related rm <a> <b>` removes the link from whichever issue holds it: the entries of `a`
naming `b`, or failing that, the entries of `b` naming `a`. Two issues that are not linked are
`not_found`. A `b` that is not exactly an issue's id or Alias removes the entries of `a` that are
its text (as typed or as a citation spelling normalises it) when there are any, before it is
matched as a prefix, and a `b` that names no issue is matched only that way: a link to an issue
that no longer exists can still be removed, even when its text is a prefix of another issue's id.
Both commands take `--if-match <etag>`, checked against the file they write, and `--kv`.

`capcom show` lists an issue's links on both issues: a `related: [...]` line after the `deps:`,
`dependents:` and `children:` lines in the text (see Dependency output), and `"related": [...]` in
`--json`, always present. The list holds the issue's own `related`
entries in file order, then the ids of the issues whose links name it, in id order, each once. A
renaming `capcom mv` rewrites every `related` entry naming the old id or one of its aliases, as it
does `deps`. `capcom check` reports a `related` entry that names no issue (`missing-related`) or
names the issue itself (`field`), and a `related` key in a store declaring a format below 2
(`format-too-old`), at the `related` line, whatever it holds: `related: []` included.

### Dependency output

An issue **unblocks** exactly the todo issues that become Ready when it alone is closed. The
commands below report Dependency facts in the output agents already read; their `--json` data
only gains fields (the envelope's `schema` stays 1), and their `--kv` output is unchanged.

`capcom show` prints, after `category:` and only for an issue in the todo category, a `ready:`
line: `yes`, or `no (<reasons>)` worded as `ready --all` words them. After `deps:` come a
`dependents:` line, the ids of the issues that depend on this one in tree order, and a `children:`
line, `<closed>/<total> closed` for its direct children; each is left out when empty. The text
lines run in this order:

```text
id, path, etag, parent, title, status, category, ready, type, priority, labels, deps,
dependents, children, related, plan, aliases, created, closed, reason, ext.<key>
```

```text
category: todo
ready: no (blocked by db-schema (todo); open children: write-tests)
type: task
priority: 2
deps: [db-schema]
dependents: [write-docs]
children: 1/3 closed
```

In `--json`, `"ready"` is a boolean, present only for a todo issue; `"blocking"` lists the
unsatisfied dependencies of an issue that is not Ready, each as `{"dep": ..., "reason": ...}`, and
is left out otherwise; `"dependents"` is always present, `[]` when none; `"children"` is
`{"total": N, "closed": N}`, left out for an issue without children.

`capcom close` prints a `<id>  <outcome>` line per argument, then, when the closes made any todo
issue Ready, one last line naming them:

```text
db-schema  closed
login-flow  closed
now ready: build-pipeline, ship-it
```

Each `--json` item carries `"now_ready"`: the todo issues that became Ready once that argument
and the ones before it were closed, in tree order, each id reported once across the arguments. It
is always an array, `[]` when none. An issue that
`ready.hide` hides is never named.

`capcom ready` lists the Ready issues most urgent first (priority 0 first), then the one that
unblocks more issues first, then in tree order. A Ready issue that unblocks others ends its line
with `-- unblocks N`, the count of those issues; under `--all`, a todo issue that is not Ready ends
with `-- not ready: <reasons>`:

```text
session-refresh  open  P2  Session refresh  -- unblocks 1
```

In `--json`, `"unblocks"` lists the ids of the issues it unblocks, and is left out when there are
none.

`capcom dep graph [id] [--all]` prints the Dependency graph as a Mermaid flowchart: every issue
that is not Closed, or, with an id, that issue and its transitive deps and dependents; `--all` adds
Closed issues, and an issue named by id is always a node. `flowchart LR` comes first, then a node
`n<k>["<id> (<status>)"]` per issue in tree order, then an edge `n<a> --> n<b>` from each
dependency to its dependent, by dependent in tree order and then in its `deps` order. A dep naming
no issue, or an issue left out, has no edge:

```text
flowchart LR
    n1["build-pipeline (open)"]
    n2["db-schema (open)"]
    n3["login-flow (open)"]
    n2 --> n1
```

Its `--json` data holds `"nodes"` (`id`, `status`, `category`, `title`) in node order and `"edges"`
(`dependent`, `dependency`).

### Canonical form

capcom writes every issue file in one canonical form, and reading a canonical file and writing it
back yields the same bytes, so a write only changes what it means to change:

- the keys in the order of the table above;
- empty fields and a false `standing` left out, except `priority`, which is always written (0 is
  a value, not a gap);
- lists in flow style on one line: `labels: [a, b]`;
- the `ext` map in block style, one key per line indented by two spaces, sorted by key, each value
  unquoted wherever YAML reads it back as the same text (`due: 2026-12-24`) and in double quotes
  otherwise, a value YAML reads as null (empty, `~`, `null`) included; an empty map left out;
- timestamps in RFC3339, UTC, to the second: `2026-10-11T09:30:00Z`;
- text unquoted wherever YAML reads it back unchanged, and in double quotes otherwise (a value
  holding `: `, a leading `#`, a number such as `"123"`, a keyword such as `"true"`, a line break
  written as `\n`), always on one line;
- LF line endings; a file with CRLF line endings reads the same and is written back with LF, and
  so does one with a run of carriage returns before a line feed;
- the body byte for byte.

Hand-written files may use any valid YAML for these keys (block-style lists, quoted text, comments,
another time zone); capcom reads them and writes them back in the canonical form. The canonical
form keeps no comments: a command that edits a file whose frontmatter holds one (update, close,
log, reopen, dep, related, start, know update), and a move or removal that rewrites one's
references (mv, know mv, rm, know rm), drops it and warns
`<path>: frontmatter comments are not kept; capcom writes frontmatter in canonical form`.

`capcom fmt` rewrites every issue file and every Note file whose bytes differ from its canonical
form, lists each one relative to the working tree root, then prints `formatted <n> files`; a second
run changes nothing. A file that does not parse or validate, or that the tree cannot place, is left
untouched and reported as a `warning:` without failing the command; `capcom check` is the
validator. A file that changes between `capcom fmt`'s read and its rewrite fails the command with
a conflict and keeps its new bytes; the files rewritten before it stay rewritten. `capcom fmt --check` writes nothing, lists each file that would change, and exits 1, as
`capcom check` does on a problem, when any would. With `--json` the result is kind `fmt` with the
data `{"paths": [...]}`.

### Errors

Every problem with an issue file names the file, and the line when one is to blame, as
`path:line: message`, so an agent can fix files in a loop (ADR 0006). An unknown or repeated key
cites the key's line; a value of the wrong shape cites the value's line; a value the config does not
allow (an undeclared status or type, a priority out of range) cites its key's line; a missing
`closed` or `reason` on a Closed issue cites the `status` line.

A command does not fail on a bad issue file, except when it writes or moves an id the file may hold,
as below. The index (`<git-dir>/capcom/index.db`) leaves the file out and every command that reads
it reports the file as a warning until the file is fixed; the other issues stay usable. Plain text
prints each `warning:` line before the command's result; `--kv` output puts every `WARNING=` line
before its first record, so that `STATUS=` is always the last line. `create`, `mv` and `rm` fail on
a problem with the tree only
when it concerns the issue they write, move or remove, its new path or the parent they resolve; any
other is a warning. `know add`, `know mv` and `know rm` treat the Knowledge tree the same way for the Note
they write, move or remove. A new id is refused when a file anywhere under a directory without its
node file is named for that id or records it among its aliases, since that file is outside the tree
until the directory is fixed. A new id is refused the same way when a file of a repeated id is named
for it or records it among its aliases, with `id "<id>" is already taken by this file, left out for
the duplicate id "<dup>"` (`an alias of` in place of `taken by` for an alias). A new id is also refused when an issue file or Note that does not parse
records it among its aliases, as far as its `aliases:` line can still be read (either list form,
conflict markers passed over), with `id "<id>" may be an alias of issue <holder>, whose file does not
parse: fix it first` (`note` in place of `issue` for a Note); every other problem of that file stays
a warning. Two files that answer to the same
id or alias are both left out, each warning naming the other. The index refreshes itself on every command that reads it,
re-reading only the files whose size, modification time, change time or identity (device and
inode on Linux and macOS) changed, so an edit that keeps the size and restores the modification
time is still seen; `capcom reindex` rebuilds it from scratch.

### Merge conflicts in the Log

Two branches that each log on the same issue append to the same place in its `## Log`, so merging
them stops on a git conflict that leaves markers in the file. `capcom check` reports every git
conflict marker in an issue or Note file as a problem with the code `conflict`, at the marker's
line:

- every line that starts with `<<<<<<< `, `||||||| ` or `>>>>>>> `;
- a line that is exactly `=======`, but only between a `<<<<<<< ` line and its `>>>>>>> ` line,
  since a bare `=======` is a setext heading underline.

The frontmatter is always scanned. A marker there breaks the frontmatter, and every command that
reads the file warns with the first such marker's `conflict` message in place of the YAML error it
causes, so `capcom check` reports it once, as `conflict`, with no `frontmatter` problem beside it.
Body lines inside a fenced code block (opened by three backticks or three tildes) are not scanned,
so a Note may show a conflict as an example. A backtick line with another backtick after its opening
run, such as ```` ```inline``` quoted ````, is inline code and opens no block. CRLF files give the
same problems.

To resolve a Log conflict:

1. Keep both sides' entries, in date order.
2. Delete the marker lines.
3. Run `capcom check` to confirm no `conflict` problem is left, then finish the merge as usual.

#### The Log merge driver

capcom ships a git merge driver, `capcom merge-driver`, that merges an issue's Log by entry, so
two branches that each log on the same issue merge without a conflict. It keeps one side's
entries in their order and merges the other side's new entries in by date; an entry one side
deleted stays deleted. The rest of the file merges with `git merge-file`: when both sides change
the same lines outside the Log, the driver leaves conflict markers and git stops on the conflict
as usual. The markers carry git's branch labels, or `<path> (ours)`, `<path> (base)` and
`<path> (theirs)` from a git older than 2.44. A Log the driver cannot split into entries merges
as plain text. When both branches added the file, as two closes of the same issue that git pairs
as no rename do, git gives the driver an empty base: the merged Log then holds every entry of both
sides, and when the rest of the file conflicts it goes after the conflict hunk, outside every
hunk, so resolving the hunk to either side keeps it whole.

To turn the driver on:

1. Run `capcom init --merge-driver`. It adds these lines, one for each Issue root (see Closed
   issues), to the `.gitattributes` at the working tree root, creating the file when missing; an
   existing file keeps its bytes and its line endings, and a re-run adds only a line the file
   lacks:

   ```
   .capcom/issues/**/*.md merge=capcom-log
   .capcom/issues-closed/**/*.md merge=capcom-log
   ```

   `capcom upgrade` raising a store to format 7 adds the second line to a `.gitattributes` that
   holds the first.

2. Run the two commands it prints. capcom never writes `.git/config`, and git does not version its
   config, so every clone runs them once:

   ```sh
   git config merge.capcom-log.name "capcom Log merge"
   git config merge.capcom-log.driver "capcom merge-driver %O %A %B %P %S %X %Y"
   ```

Commit `.gitattributes`. A clone without the config ignores the `merge=capcom-log` attribute and
merges issue files with git's normal text merge, so a Log conflict there is resolved by hand as
above.

#### Checking the store after every merge

A merge without a conflict can still leave the store broken: one branch removes an issue that the
other branch made a dependency of, for example. git runs a `post-merge` hook after every merge
that completes, including a `git pull` that merges, and a hook that runs `capcom check` lists each
such problem as `path:line: message`:

```sh
#!/bin/sh
capcom check
```

Save it as `.git/hooks/post-merge`, or in the directory `core.hooksPath` names when that is set,
and make it executable. git does not version hooks, so every clone installs it once; capcom
installs no hooks itself. The hook cannot undo the merge: fix what it reports in a new commit.
git does not run it when the merge stops on a conflict, or for `git pull --rebase`; run
`capcom check` yourself then, as in step 3 above. From store format 7 the check also moves an issue
the merge left in the wrong root (see Closed issues): commit the moves it prints. On a merge that
stopped with an issue in both roots, the check run before you commit merges the two copies back
into one file (see Closed issues); stage the result with `git add -A .capcom` and commit.

## Note files

A **Note** is one fact about the repository that an agent pulls up on demand: a convention, a
gotcha, why something is the way it is. Notes live in the Knowledge tree under
`.capcom/knowledge/`, which follows the tree rules above: the id is the file name, a Note's
children sit in the sibling directory of the same name, and no id or alias may appear twice in the
Knowledge tree. The Knowledge tree and the Issue tree are checked apart from each other, so a Note
may share an id with an issue.

A Note file is markdown with a YAML frontmatter between two `---` lines, read the same way as an
issue file:

```markdown
---
title: CLI tests run through runCLI and never in parallel
labels: [testing]
refs: [internal/cli/testharness_test.go#func runCLI]
aliases: [cli-tests]
---

CLI tests drive every command in process through `runCLI`, in a real temp git repository.
```

| Key             | Value                                                                    | Required |
|-----------------|--------------------------------------------------------------------------|----------|
| `title`         | One line that reads on its own.                                          | yes      |
| `labels`        | A list of Labels.                                                        | no       |
| `refs`          | A list of the files, directories and symbols the Note depends on.        | no       |
| `retired`       | `true` or `false`: whether the Note no longer holds (see Supersession).  | no       |
| `superseded-by` | A list of the ids of the Notes that replace this one (see Supersession). | no       |
| `aliases`       | A list of the Note's former ids.                                         | no       |

Any other key is an error, the id included. `retired` and `superseded-by` need store format 3 (see
Config). capcom writes a Note with the keys in the order of the table, empty fields and a false
`retired` left out, lists in flow style on one line, text unquoted wherever YAML reads it back
unchanged and in double quotes otherwise, always on one line, and the body byte for byte. The body
is free markdown.

One Label means something to capcom: `background` marks a **Background** Note, one that still
holds but is rarely the answer, such as a decision record's rejected options. `capcom know tree`
leaves out a background Note and every Note below it unless `--background` is given, and starts
from a background Note named directly; `--background` and `--retired` are independent.
`capcom know show`, `capcom know show --with-children` and `capcom know search` treat it like any
other Note. The Managed block in AGENTS.md leaves out a background top-level Note.

Two more Labels mark a Note that `capcom know seed` added from the base set capcom ships (see
[The base set](../concepts/knowledge.md#the-base-set-know-seed)): `seed:<root id>`, the id of the
set's root Note, and `seed-text:<version>:<hash>`, the capcom version that wrote the Note and a
12-digit hash of its title and body. `capcom know seed` reads them to tell a Note still as it was
seeded from one that was edited, and `capcom check` warns of a Note still as it was seeded, with an
earlier text this capcom knows, that it now ships a newer text for. Every other Label is free-form
and has no effect on what capcom does.

Notes may be edited by hand, in any editor, or changed through capcom's write verbs (ADR 0010).
`capcom check` and `capcom fmt --check` are the validators of a hand edit: `check` reports a file
that does not parse or validate, or a link that names no Note, as `path:line: message`, and
`fmt --check` lists a file that is not in canonical form, which `capcom fmt` then rewrites. The
write verbs are the scripted path:

- `capcom know add` writes a new Note, at the top of the tree or below `--parent`.
- `capcom know update` changes a Note's title, labels, refs, retired flag, superseded-by list or
  body; only the flags given change anything. The body takes the same edit flags as
  `capcom update` for an issue, plus `--body-file` to replace the whole body.
- `capcom know mv` renames a Note, moves it below another (`--parent`, or `.` for the top of the
  tree), or both. A rename keeps the old id as an alias, and the Note's children move with it.
  It rewrites every other Note's `superseded-by` entry naming the old id or one of its aliases,
  and every Ref naming the moved file, as below (see Refs).
- `capcom know rm` deletes a Note file together with its aliases, and drops every other Note's
  `superseded-by` entries naming it; those Notes are reported as `superseded_by_dropped`. A Note
  with children is refused; move or remove them first.

An **etag** is a hash of a Note file's bytes: `capcom know show` prints it, and `know add`,
`know update` and `know mv` print the new one after a write. `know update`, `know mv` and
`know rm` take `--if-match <etag>` and refuse with a conflict, changing nothing, when the file's
etag differs, so an agent never overwrites a Note that changed since it last read it. `know mv`
and `know rm` also refuse with a conflict, taking back what they changed, when a Note file they
rewrite changes while they run. A hand edit
changes the file's bytes, and so its etag, like a write verb does: `--if-match` refuses a write
over a Note edited by hand since the agent last read it.

### Supersession

A **Retired** Note is one whose content no longer holds, kept so that old citations still resolve:
`retired: true` marks it. **Supersession** links a Note to the Notes that replace it: its
`superseded-by` list holds their ids. A Note replaced in whole is retired and names its
successors; one replaced in part stays current, names its successors and says in its body what
still holds. Neither key implies the other.

- `capcom know tree`, `capcom know search` and `capcom know show --with-children` leave out a
  retired Note and every Note below it, whatever their own `retired` key says; `--retired` brings
  them back. `capcom know tree` also leaves out a background Note and every Note below it unless
  `--background` is given (see Note files). `capcom know show <id>` always prints the Note it
  names, retired or not, with its `retired` and `superseded-by` lines, and `capcom know tree <id>`
  starts from a retired Note named directly.
- The Managed block in AGENTS.md leaves out a retired or background top-level Note (see The
  Managed block in AGENTS.md), and the Ref checks of `capcom know verify`, `capcom check` and `capcom prime` leave
  out the Refs of a retired Note and of every Note below it (see Refs).
- `capcom know update --retire` sets `retired: true` and `--unretire` removes it.
  `--add-superseded-by <note>` takes an id, an alias or a prefix and writes the id it resolves to,
  unless an entry already names that Note by its id or any alias, which adds nothing.
  `--remove-superseded-by <note>` follows `capcom related rm`: a `<note>` that is exactly a Note's
  id or alias removes every entry naming that Note, by its id or any alias; one that is not removes
  the entries that are its text when there are any, before it is matched as a prefix, and one that
  names no Note is matched only that way. One that matches no entry changes nothing. A prefix of
  several ids that no entry's text matches is refused naming the candidates, and a name two files
  claim is refused naming both files, as `capcom dep rm` refuses them; nothing is written. Both
  repeat, and the removals apply after the additions. An update that leaves a `retired` or
  `superseded-by` line in the Note file in a store below format 3, whether or not the update
  added it, fails with code `invalid` and writes nothing, as `capcom related add` fails below
  format 2 (see Config):

```text
capcom: .capcom/knowledge/old-flow.md: retired needs store format 3, but the store declares format 2
hint: ask the user before raising it for everyone: capcom upgrade --format 3
```

A `superseded-by` entry is spelled as an id or alias, appears once and never names the Note
itself; anything else is an error at the entry's line. A renaming `capcom know mv` rewrites every
entry naming the old id or one of its aliases to the new id, and `capcom know rm` drops every
entry naming the removed Note; a Note file that does not parse is left as it is, with a warning
naming it. `capcom check` reports a `superseded-by` entry that names no Note by id or by an alias
(`missing-superseded-by`), at the entry's line, and a `retired` or `superseded-by` key in a store
declaring a format below 3 (`format-too-old`), at the key's line, whatever it holds:
`retired: false` and `superseded-by: []` included.

### Refs

A **Ref** is either a path or `path#symbol`:

- the path is relative to the root of the working tree, with forward slashes, and names a file or a
  directory (`docs/site/reference/file-format.md`, `internal/lock`);
- an absolute path, or one that climbs out of the working tree (`../other`), is an error, and so is
  a path that leaves the tree through a symbolic link;
- after the first `#` comes a symbol: text the file must contain, found by a plain text search
  (`internal/lock/lock.go#func Open`). It is not parsed as code, so any text works, and a symbol
  needs a file, not a directory: a regular file of at most 1 MiB. A symbol whose file is a named
  pipe or another entry that is not a regular file, or is larger than 1 MiB, is not searched, and
  the Ref does not resolve;
- a Ref must name a path every clone has: one whose first component is `.git`, one that resolves
  inside the git directory or the git common directory, and one to a path git ignores is reported
  as `unshared-ref`, even when the file exists in this working tree. A tracked file is never
  ignored, even when an ignore pattern matches it. `capcom know add --ref` and
  `capcom know update --add-ref` refuse a Ref inside the git directory, and warn about one that
  does not resolve or that git ignores.

A Ref that no longer resolves leaves the Note usable. `capcom know verify` lists every such Ref as
`path:line: ref "<ref>": <why>`, citing the Ref's line in the Note file, and fails when it finds
one; `capcom check` reports them too (`broken-ref`), and `capcom prime` counts them in its
briefing. `capcom know verify`, `capcom check` and `capcom prime` list an `unshared-ref` Ref the
same way. All three leave out the Refs of a retired Note and of every Note below it.

`capcom mv` and `capcom know mv`, a rename or a move below another node alike, rewrite every Ref
whose path is the moved node file, its children directory or a path below that directory to the
path it has after the move, keeping its `#symbol`, in every Note, the moved Note and those below it
included. They print the ids of the Notes they rewrote as `refs_rewritten: [...]` in text (a line
only when there are any), `"refs_rewritten"` in `--json`, always present, and `REFS_REWRITTEN=` in
`--kv`. A Note file that does not parse is left as it is, with one warning naming it and the keys
left unchecked, such as `<path>: superseded-by and refs not checked for release-flow: the file does
not parse`; the move itself goes ahead.

## Config

`.capcom/config.yaml` is optional, and so is every key in it: a missing key takes the value shown
below, which is the file `capcom init` writes, except `format`, whose missing key means 1. An
unknown key or a bad value is an error citing its
line. A `config.yaml` that is not a regular file (a symlink, a named pipe, a directory) is never
followed or read: every command fails with `.capcom/config.yaml: not a regular file`, and with
`.capcom/config.yaml: file is larger than 1 MiB` for one larger than 1 MiB, except `capcom prime`,
which reports it as one `warning: store:` line and exits 0.

```yaml
# The store format version. capcom refuses a store whose format is newer than it reads.
format: 8

# Issue statuses in order, each mapped to its category: todo, doing, waiting, done or dropped.
# capcom's rules read only the category. The first status listed in a category is its default.
statuses:
  open: todo
  active: doing
  parked: waiting
  done: done
  dropped: dropped

# Issue types.
types: [bug, feature, task, chore]

# Directories, relative to the repository root, that an issue's plan: field is resolved against.
plans: [docs/plans, docs/plans/archived]

ready:
  # Issues carrying any of these labels are left out of ready unless asked for.
  hide: []

lock:
  # A Tree lock whose heartbeat is older than this, or dated more than this ahead, is stale.
  ttl: 2h

elsewhere:
  # Branches whose tip is older than this many days are not scanned.
  days: 30

# Agent guides that must reach AGENTS.md's Managed block by a link or an @AGENTS.md import (format 4),
# and the file that holds the block, which AGENTS.md must import when it is another file (format 6).
# agents:
#   file: AGENTS.md
#   guides: [CLAUDE.md, GEMINI.md]
```

- **format** — the store format version, a whole number of 1 or more; a missing key means 1
  ([ADR 0009](../../../.capcom/knowledge/decisions/adr-0009.md)). It is read before every other
  key: a store whose format is newer than the binary reads fails every command with
  `.capcom/config.yaml:<line>: store format <n> is newer than this capcom reads (up to <max>); upgrade capcom`,
  except `capcom prime`, which reports it as one `warning: store:` line and exits 0. Unknown keys
  stay errors, and each new key in an issue, a Note or this file comes with a new format. Format 2 adds
  the `related` key to issue files; format 3 adds the Note keys `retired` and `superseded-by`;
  format 4 adds the `agents.guides` key to `config.yaml`; format 5 adds the `standing` key to
  issue files; format 6 adds the `agents.file` key to `config.yaml`; format 7 keeps closed issues
  under `.capcom/issues-closed/` (see Closed issues); format 8 adds the `ext` key to issue files.
  `capcom init` writes `format: 8` into a store it creates; into an existing store without
  `config.yaml` it writes the same file with the `format:` line left as the commented
  `# format: 1`, so the store stays at format 1. A key line needs its format whatever it holds,
  an empty list or `retired: false` included, because a release older than the key rejects the
  file for the key alone. So a write that creates or edits an issue or a Note file carrying a key
  line of a newer format than the store declares fails with code `invalid`, writing nothing, and
  its hint reads `ask the user before raising it for everyone: capcom upgrade --format <n>`: a
  `related` line needs format 2, a `retired` or `superseded-by` line format 3, a `standing`
  line format 5 and an `ext` line format 8 (see Related links, Fields and Supersession). The format is raised only by
  `capcom upgrade [--format <n>]` ([ADR 0019](../../../.capcom/knowledge/decisions/adr-0019.md)),
  never by another write, and never lowered. `capcom mv`, `rm`, `know mv`, `know rm` and `fmt`
  neither fail on such a key line nor touch `config.yaml`; `capcom check` reports the key line,
  with the same advice. For `config.yaml`'s own keys, an `agents` key in a store declaring a format below 4 is an error at its line naming
  `format: 4` as the fix, and an `agents.file` key below format 6 likewise names `format: 6`:
  `.capcom/config.yaml:<line>: agents.file needs store format 6, but the store declares format <n>: set format: 6`.
- **statuses** — an ordered mapping of status name to Status category. Every rule in capcom reads
  the category, never the name (ADR 0003). At least one status must be in `todo` and one in
  `done`. When capcom moves an issue into a category (create, close, reopen) it uses the first
  status listed in that category.
- **types** — the issue types; at least one, no duplicates.
- **plans** — the directories a `plan:` basename is looked up in, in order. Each entry is a
  slash-separated path inside the repository, relative to its root. A plan is named by its
  basename alone: `create --plan` and `update --plan` refuse (`invalid`, exit 1) a value that is
  absolute, holds `/` or `\`, or is `.` or `..`, naming these directories; `--plan ""` clears the
  plan. A basename found in none of them is written with the warning
  `<issue path>: plan "<name>" is in none of the plans directories [<dirs>]`, the `missing-plan`
  problem `capcom check` reports.
- **ready.hide** — labels whose issues `ready` leaves out by default.
- **lock.ttl** — a positive duration (`2h`, `90m`).
- **elsewhere.days** — a whole number of days, 0 to 36500. The Elsewhere scan reads local and
  remote-tracking branches whose tip is newer than this; 0 turns the scan off. capcom never
  fetches, so a remote-tracking branch is as fresh as the last `git fetch`. A branch copy of an
  issue file larger than 1 MiB is not read: the scan reports no entry for it and a warning names it.
- **agents.guides** — the agent guides beside `AGENTS.md` that must reach its Managed block, by a
  link to `AGENTS.md` or an `@AGENTS.md` import line; `[CLAUDE.md, GEMINI.md]` when the key is
  absent, and `[]` turns the rule off. Each entry is a slash-separated path inside the repository,
  relative to its root, never `AGENTS.md` itself, and no two alike. The key needs store format 4.
- **agents.file** — the file that holds the Managed block, `AGENTS.md` when the key is absent: a
  slash-separated path inside the repository, relative to its root, and never one of the
  `agents.guides` entries, in any letter case. It is read cleaned (`./docs/block.md` is
  `docs/block.md`), and any letter case of `AGENTS.md` reads as `AGENTS.md`. The key needs store
  format 6.

## The user config

`capcom ui` keeps two files that belong to no repository: the per-user config described here,
`capcom/config.yaml` under the user config directory Go's `os.UserConfigDir` names
([ADR 0011](../../../.capcom/knowledge/decisions/adr-0011.md)), and `capcom/state.yaml` beside it
(see The state file):

| Platform | File |
|---|---|
| Linux and other Unix | `$XDG_CONFIG_HOME/capcom/config.yaml`, or `~/.config/capcom/config.yaml` when it is unset |
| macOS | `~/Library/Application Support/capcom/config.yaml` |
| Windows | `%AppData%\capcom\config.yaml` |

It is yours, not a repository's: it is never committed, and every repository you open with
`capcom ui` shares it. Only `capcom ui` reads it; no other command reads or creates it, so normal
capcom use leaves nothing in your home directory. The first time `capcom ui` starts without the
file, it creates the directory and writes this template, every key commented out at its default;
it never rewrites an existing file.

```yaml
# capcom user config: personal settings for capcom ui (ADR 0011).
#
# This file belongs to you, not to any repository: only capcom ui reads it, and every repository
# you open shares it. Every key below is commented out at its default; remove the leading "# " of
# a line to set it. An unknown key is ignored with a warning.
#
# ui:
#   # The colour preset: auto picks dark or light from the terminal background.
#   theme: auto        # auto | dark | light
#
#   # Colour overrides by role; none by default, so each role takes the preset's colour. A value
#   # is a quoted "#rgb" or "#rrggbb" colour (an unquoted # starts a comment) or a number 0-255.
#   # Roles: accent, border, muted, link, selection, heading, code, and one per status category:
#   # status-todo, status-doing, status-waiting, status-done, status-dropped. One per priority, the
#   # P<n> of an issue's row and detail header: priority-0, priority-1, priority-2, priority-3,
#   # priority-4. The status bar's lock badge: lock-held while another session holds the Tree lock,
#   # lock-free while it is free. The status bar's layout button: layout-button.
#   colors:
#     accent: "#7aa2f7"
#     status-doing: 214
#
# NO_COLOR in the environment turns colour off, whatever this file says.
```

- **ui.theme** — `auto`, `dark` or `light`; `auto` when absent. `auto` asks the terminal for its
  background colour and picks the light or the dark preset, dark until the terminal answers.
- **ui.colors** — a mapping of colour role to colour, overriding the preset's colour for that
  role; none when absent. The roles are `accent`, `border`, `muted`, `link`, `selection`,
  `heading`, `code`, and one per Status category: `status-todo`, `status-doing`,
  `status-waiting`, `status-done` and `status-dropped`, each covering every Status of its
  category. One per priority, `priority-0`, `priority-1`, `priority-2`, `priority-3` and
  `priority-4`, paints the `P<n>` of an Issue's row and detail header; the presets leave
  `priority-2`, the default priority, in the terminal's own colour. `lock-held` and `lock-free` fill the status bar's lock badge: `lock-held` while another
  session holds the Tree lock, `lock-free` while it is free. `layout-button` fills the status
  bar's layout button, its glyph in the `muted` colour. A colour is a quoted `"#rgb"` or
  `"#rrggbb"` (unquoted, `#` starts a YAML comment) or a 256-colour number from 0 to 255.

A non-empty `NO_COLOR` environment variable turns colour off, whatever the file says.

Since every capcom release on the machine reads the same file, it is read leniently, unlike
`.capcom/config.yaml`: an unknown key or colour role is ignored, with a `path:line:` warning in the
status bar of `capcom ui`. Malformed YAML, a theme other than the three, a colour of another form,
or a file that cannot be read is an error shown there the same way, and `capcom ui` runs on the
defaults; so it does when the file cannot be created. `capcom ui` reads the file once, when it
starts.

## The state file

`capcom ui` remembers its layout between runs in `capcom/state.yaml`, in the same directory as the
user config (ADR 0014):

| Platform | File |
|---|---|
| Linux and other Unix | `$XDG_CONFIG_HOME/capcom/state.yaml`, or `~/.config/capcom/state.yaml` when it is unset |
| macOS | `~/Library/Application Support/capcom/state.yaml` |
| Windows | `%AppData%\capcom\state.yaml` |

Unlike the user config, it is written by `capcom ui`, not by you: the divider positions and the
layout choice live here so that `config.yaml`, once created, is never rewritten. Every repository
you open shares it, and no other command reads or writes it. It holds the sidebar width you set by
dragging the divider or with `<` and `>` when the panes sit side by side, the sidebar height you
set the same ways when they are stacked (see
[Resizing the sidebar](../getting-started/terminal-ui.md#resizing-the-sidebar)), and the layout
you last switched to with `v` or the status bar's layout button (see
[Choosing the layout](../getting-started/terminal-ui.md#choosing-the-layout)):

```yaml
# capcom ui state: written by capcom ui, not meant for editing (ADR 0014).
ui:
  sidebar_ratio: 0.3
  stacked_ratio: 0.4
  layout: stacked
```

- **ui.sidebar_ratio** — the sidebar's width as a ratio of the terminal's width, a decimal more
  than 0 and less than 1, so the split holds when the terminal is resized or `capcom ui` starts in
  a terminal of another width; the default width, a third of the terminal between 28 and 48
  columns, when absent. On every terminal size the sidebar takes the ratio of its width, rounded
  to a column and clamped to the limits, at least 20 columns for the sidebar and 40 for the detail
  pane; neither a resize nor the clamp changes the stored ratio. A `sidebar_width` key is ignored.
- **ui.stacked_ratio** — the sidebar's height in the stacked layout, below 90 columns or by the
  layout choice, as a ratio of the rows between the rules under the tab bar and above the status
  bar, a decimal more than 0 and less than 1; the default height, a third of those rows rounded down, when absent. On every
  terminal size the sidebar takes the ratio of those rows, rounded to a row and clamped to the
  limits, at least 8 rows for the sidebar and 12 for the detail pane; neither a resize nor the clamp
  changes the stored ratio. It is kept apart from `sidebar_ratio`, so moving one divider leaves the
  other's position as stored.
- **ui.layout** — the layout choice: `split`, the panes side by side, or `stacked`, the sidebar
  above the detail pane. It picks the layout only on a terminal that fits both, at least 90
  columns wide and 25 rows tall; elsewhere the terminal's size alone does, and the choice stays
  stored. When absent the panes sit side by side.

`capcom ui` reads the file once, when it starts, and does not create it then. It writes the file,
creating its directory when missing, after a drag that changed a divider's position, on each `<`
or `>` that changed it, on a double-click reset, which drops that divider's key and leaves the
other as stored, and on every switch of the layout; with no key left, only the first comment line
remains. Every write holds both ratios and the layout choice `capcom ui` has, whatever changed. Each write replaces the whole file through a temp file renamed into place, so a key it does not know is not kept. When reading,
an unknown key is ignored silently, so a newer capcom's file loads in an older one, and so is a
`ui.layout` other than `split` or `stacked`, or one that is not a string: it loads as no layout
choice, the ratios still load, and the next write leaves it out. Malformed YAML,
a ratio that is not a decimal more than 0 and less than 1, or a file that cannot be read is reported in the
status bar, and `capcom ui` starts on the default width and height; a failed write is reported
there too, as `cannot save the layout: ` and the error, and the new position or layout still
applies. Deleting the file is safe: it only forgets the divider positions and the layout choice.
The tab and the
selections belong to one worktree and live in the worktree state file instead.

## The worktree state file

`capcom ui` remembers, for each worktree, the tab it was on and the Issue or Note selected on each
tab, in `<git-dir>/capcom/ui-state.yaml`, beside the index `index.db`
([ADR 0015](../../../.capcom/knowledge/decisions/adr-0015.md)). It lives under the git directory,
so it is never committed, and each linked worktree of a clone has its own. Like `state.yaml` it is
written by `capcom ui`, not by you, and no other command reads or writes it:

```yaml
# capcom ui worktree state: written by capcom ui, not meant for editing (ADR 0015).
ui:
  tab: "issues"
  selected:
    ready: "login-timeout-race"
    issues: "release-x"
    knowledge: "store-layout"
    closed: "session-store"
```

- **ui.tab** — the open tab: `ready`, `issues`, `knowledge`, `closed` or `board`. A name this
  capcom does not know opens Ready.
- **ui.selected** — the id selected on each tab, keyed by the same names; `board` selects nothing
  and has no key. An id that is gone, or
  not on its tab, selects the first row; one the Issues or Knowledge tree still holds, a closed
  Issue or a retired Note among them, is selected and revealed.

Every value is double-quoted, so an id such as `2026` or `true` reads back as a string; an empty
value leaves its key out. With no argument `capcom ui` opens on the stored tab, and on each tab
selects its stored id. The command line wins: `capcom ui <tab>` opens that tab and still selects
each tab's stored id, and `capcom ui <tab> <id>` selects that id on that tab. No file, no `tab` key
or no stored id is the start without it: the tab the command line names, Ready when it names none,
and the first row; none of these fallbacks is reported.

`capcom ui` reads the file once, when it starts, and does not create it then. A change of tab
writes it at once; a change of selection writes it one second after the last change, so a run of
moves writes it once, and quitting writes a change still waiting. A tab given as an argument is
saved on quitting only, so a killed terminal loses it: unless a save during the session has stored
it already, `capcom ui` then reads the file again and replaces only `tab`, keeping the selections
another session saved meanwhile. Each write creates the directory
when missing and replaces the whole file through a temp file renamed into place, so a key it does
not know is not kept; when reading, an unknown key is ignored silently. Malformed YAML, a value
that is not a string, or a file that cannot be read is reported once in the status bar, and
`capcom ui` starts as with no file; the first failed write of a session is reported there too, and
the tab and the selections still apply. Deleting the file is safe: it only forgets the tab and the
selections.

## The web UI record

`capcom ui --web` records the server it runs for a worktree in `<git-dir>/capcom/ui-web.json`,
beside the index `index.db`. It lives under the git directory, so it is never committed, and each
linked worktree of a clone has its own: one live server per worktree. It is JSON on one line,
written by `capcom ui --web`, not by you, with mode `0600`, readable by you alone, since it holds
the server's token in clear:

```json
{"pid":48213,"started":"1734512345","addr":"127.0.0.1:41733","token":"<token>","lock":"ui-web.json.1834405621.lock"}
```

- **pid**: the process that serves.
- **started**: that process's start stamp, as the operating system reports it, so a PID reused by
  another process does not pass for the server.
- **addr**: the address the server listens on, `127.0.0.1:<port>`.
- **token**: the secret a browser authenticates with; the URL the server prints carries it as
  `?t=<token>`.
- **lock**: the name of the server's lock file, an empty file beside the record that the server
  keeps locked while it runs. The operating system frees the lock when the process ends, however
  it ends. Left out by a capcom older than this field.

The server writes the file once it listens, creating it only where none exists, and removes it
when it stops, on idle, when the session it was started from ends, or on an interrupt; it never
removes a record that holds another server's token. While the file names a live server, a second
`capcom ui --web` in the worktree prints that server's URL and starts none.

A record is stale when nothing holds its lock file or that file is missing, or when it is not JSON
naming a PID above 0, an address and a token: a server killed before it could clean up leaves one.
The lock, unlike the PID, also tells a live server from inside a sandbox that hides the processes
outside it. When the lock file cannot be checked, the record stays and the command reports the
file. A record without **lock** is stale when its process is gone or its PID now belongs to a
process with another start stamp; a sandbox can still take such a server for ended. `capcom ui --web` and `capcom prime`, which names the URL of
the live server, remove a stale record and its lock file when they read it, unless the record changed since. Deleting the
file by hand while the server runs leaves the server running, but lets a second one start. If that
first server is then killed, its empty lock file stays behind and is safe to delete.

## The board records

A worktree keeps two records of a [Board](../concepts/boards.md) in `<git-dir>/capcom/`, beside the
index `index.db`. They live under the git directory, so they are never committed, and each linked
worktree of a clone has its own. Both are written by `capcom board`, not by you, with mode `0600`,
readable by you alone, since each holds the Board's token in clear. The Board itself, its messages
and its participants live only in the memory of its `capcom board open` process; these records only
point to it.

**`board.json`**, the hosted record, names the live Board this worktree serves. `capcom board open`
writes it once its server listens and removes it when the server stops, however the Board ends.
It is the same record, with the same fields and the same rules for a stale one, as
[the web UI record](#the-web-ui-record) `ui-web.json`:

```json
{"pid":48213,"started":"1734512345","addr":"127.0.0.1:41733","token":"<token>","lock":"board.json.1834405621.lock"}
```

While it names a live server, a second `capcom board open` in the worktree prints that Board's
address and starts none. `capcom prime` reads it for its `board: hosting <address>` line, and
removes a stale one as `capcom ui --web` does.

**`board-join.json`**, the join record, names the Board this worktree joined, so `post`, `read`,
`wait`, `leave` and `close` need no address:

```json
{
  "address": "http://127.0.0.1:41733/?t=<token>",
  "name": "web",
  "names": {
    "web": {
      "cursor": 3,
      "unread": 0,
      "seen": "2026-12-19T10:49:41.566114511+01:00"
    }
  },
  "server": {
    "machine": "07e5609d1ba6e354",
    "pid": 48213,
    "started": "1734512345"
  }
}
```

- **address**: the Board's address, its token included, as it was given to `capcom board join`. In
  the worktree that hosts the Board it is the address the Board is bound to, the one
  `capcom prime` prints too: for a Board that listens on every address that is
  `http://[::]:<port>/?t=<token>`, where `capcom board open` prints `<this-host>` as the host.
- **name**: the default name, the one the last `join` or `open` used; `post`, `read` and `wait` use
  it unless `--as` names another.
- **names**: one entry per name this worktree used on the Board:
  - **cursor**: the highest sequence number the name received; `read` and `wait` send it as their
    acknowledgement, so the Board moves the name's read position only past what arrived.
  - **unread**: the count of messages unread for the name in the last reply.
  - **seen**: when that reply arrived, an RFC 3339 time.
- **server**: the process that serves the Board, as the Board named it on `join`: **machine**, the
  first 16 hex digits of a SHA-256 over the serving machine's hostname and, on Linux, the server's
  PID and time namespaces, and its **pid** and
  **started**, the PID and start stamp `board.json` holds too. On the machine it names, a Board that
  does not answer and whose process has certainly ended counts as gone. Left out when unknown.

`capcom board join` writes it: joining the Board it names again keeps every name's cursor, and
joining another Board replaces it. `capcom board open` writes it for the host, with the host's
name, as soon as the server listens, and removes it on exit while it still names that Board.
`post`, `read` and `wait` update their name's entry after each reply, re-reading the file first,
so calls from several processes of one worktree do not undo each other. `capcom board leave` and
`capcom board close` remove it, and so does any call that finds the Board gone; a Board that is
only not reachable leaves it in place. `capcom prime`
reads it for its `board: joined as <name>, <n> unread (seen <age> ago)` line, from `name`'s entry,
and never connects to the Board.

Each write replaces the whole file through a temp file renamed into place. A file that does not
parse, or lacks `address` or `name`, is an error naming its path; `capcom board leave` removes it
all the same. Deleting either file by hand forgets the Board but leaves it running: delete
`board.json` while `open` serves and a second `open` can start beside it.

## The lock record

A Tree lock belongs to one worktree (ADR 0005). Its record is a JSON file under the git common
dir, shared by every worktree of the clone and never committed:

```text
<git-common-dir>/capcom/locks/
  _main.json         the primary worktree's lock
  _main.lck          the guard file of the record next to it
  _main.<hash>.token the Lock token kept for one purpose of the primary worktree
  wt-<name>.json     the lock of the linked worktree named <name>
  _claims.lck        the guard file capcom start holds while it looks at every worktree's lock
```

A worktree's key is `_main` for the primary worktree and `wt-` plus the linked worktree's name
otherwise (the last element of its git dir, `<git-common-dir>/worktrees/<name>`). A free lock has
no record file.

A linked worktree's first `lock acquire` writes a random id to `<git-dir>/capcom/worktree-id`, in
its own git dir, which git deletes with the worktree; the record copies it as `worktree`. A record
whose worktree's git dir is gone, or whose `worktree` is not the id kept there (a missing id
included), is **orphaned**: it holds no lock, `lock status` and `capcom prime` show it as
`free (orphaned record of a removed worktree)`, and the next acquire there takes it over. A record
an older capcom wrote names no id and is orphaned only when the git dir is gone; the primary
worktree's record is never orphaned.

Beside the records, capcom keeps each session's Lock token in a **token file**
`<key>.<hash>.token`, one per token (ADR 0016 and its amendment of 2026-10-26), never committed.
`<hash>` is the lowercase hex SHA-256 of the purpose the token is kept for. The file holds the
token on its first line and the purpose on its second, is readable and writable by its owner only,
and is replaced atomically. `lock acquire --purpose <text>` and `capcom start <id>` (purpose: the
Issue id) write it whenever they take or resume the lock; running either again reads it and resumes
the lock when its token still matches the record. A resume with `--token` under a new purpose moves
the file: it writes the new purpose's token file and deletes every other token file of the
worktree holding that token, so a session naming the old purpose then fails `locked`. `lock release` and `capcom finish` delete the token files holding the
token they released, and `lock break` deletes all of the worktree's token files. A token file
whose token no longer matches the record resumes nothing, and the next acquire for that purpose
replaces it. A token file is never read as a record: only `*.json` files are.

```json
{
  "token": "sha256:3f2b9c0d6a41e8d57b1c4a90e2f6d83b5c7a1e04d9b28f6c3a5e7d1b0c9f4a26",
  "purpose": "implementing the release plan",
  "holder": "airic@devbox",
  "host": "devbox",
  "user": "airic",
  "branch": "main",
  "since": "2026-10-11T14:08:52.330264702Z",
  "heartbeat": "2026-10-11T15:02:10.118520331Z",
  "worktree": "9c41d0e7b25a4f3e8d6c1b0a7e2f5d34",
  "process": {"pid": 48213, "started": "1874512"}
}
```

- **token** — `sha256:` and the lowercase hex SHA-256 of the Lock token, never the token itself.
  The token `lock acquire` hands the holder is 128 random bits in hex; the holder presents it to
  `lock touch`, `lock release` and `lock check`, capcom compares its digest with this one, and
  capcom keeps the token itself in a token file so that the same acquire or start resumes the lock.
  A reader of the record learns who holds the lock, not the token that acts as the holder; the
  token tells different work apart, and the lock stays advisory. A record an older capcom wrote
  holds the token in the clear: it still matches, and the next `lock touch`, or the next acquire
  or start that resumes it, rewrites it as a digest. An older capcom in the same clone compares
  the token itself, so it sees a record this one wrote as held by another session; `capcom lock
  break` clears it.
- **purpose** — what the holder is doing, from `--purpose`.
- **holder** — who holds the lock, from `--holder`; `user@host` by default.
- **host**, **user**, **branch** — where the lock was acquired: the machine, the user and the
  branch checked out.
- **since** — when the lock was acquired; resuming it with the token keeps this time.
- **heartbeat** — when the lock was last acquired, resumed or touched, or written under by its
  holder process: each Issue or Note write made there renews it.
- **worktree** — the id a linked worktree keeps in `<git-dir>/capcom/worktree-id`, when the lock
  was acquired; left out for the primary worktree and in a record an older capcom wrote.
- **process** — the holder process: the nearest ancestor of the capcom that acquired or last resumed
  the lock that is not a shell, a wrapper command or a capcom shim, usually the agent harness, as
  its `pid` and `started`, an opaque start stamp whose form differs per operating system, so a
  reused PID never matches (ADR 0005 and its amendment of 2026-11-22). A capcom whose process
  ancestry holds both is the holder: its writes add no lock warning and renew the heartbeat, and its
  `lock touch`, `lock release` and `lock check` need no `--token`. `lock touch` keeps it, and a
  resume replaces it with the resuming caller's. It is left out when that process was unknown and in
  a record an older capcom wrote, and an older capcom's touch or resume drops it.

Both times are RFC3339 in UTC. A lock whose heartbeat is older than `lock.ttl` in `config.yaml`
(2 h by default), or dated more than one `lock.ttl` ahead by a clock that ran fast, is **stale**:
it is still held, but another session may take it over with `lock acquire --take-stale`, and
`lock break` frees it whoever holds it. The lock is advisory; capcom installs no git hooks, and
`lock check` lets a repository opt in to a check of its own. A capcom command that writes is never
refused while the lock is held: it reads the record, renews the heartbeat when it runs in the
holder process, and otherwise adds a warning naming the holder and telling the writer to ask the
user before writing more; a write of only the Issue whose id is the lock's `purpose` stays silent
from any process (ADR 0017 and its amendment of 2026-11-22).
A record that does not parse or carries no token holds no lock: `lock break` discards it with a
warning, and `lock status --all` and `capcom prime` skip it with a warning naming the file.
Every change to a record runs under an OS file lock on its `.lck` file, held only for that read and
write, and the record is replaced atomically. Reading the lock (`lock check`, `lock status`,
`capcom prime`, and the check a writing command makes) takes no file lock and creates nothing;
only a holder write's renewal takes the file lock, as `lock touch` does.

## The Managed block in AGENTS.md

`AGENTS.md` at the root of the working tree stays a hand-written agent guide, and the home of
the block capcom owns in it, the **Managed block**, unless `agents.file` names another file (see
the last rule below): the lines from `<!-- BEGIN CAPCOM -->` to
`<!-- END CAPCOM -->`, each marker on a line of its own. The block holds a short paragraph naming
capcom as the issue register of record,
an install pointer for an agent without a `capcom` binary (capcom's source and the README's
install instructions, https://github.com/airiclenz/capcom#install), the commands an agent needs,
the work loop first in the order it runs (`next`, `ready`, `show` with `--section acceptance` for
one section, `start` to claim an issue and
take the Tree lock, `log`, `close`, `finish` to close it and free the lock, `reopen`), then
`create` with `--dep`, `apply` to file a linked set of issues all or none, `dep add` and `dep list`, `list <id>...` for the status of several issues or whether an id is free, `list --tree --depth 2`, `search`, `know tree` with `know show <id>...` for one Note or several, and `know search`, followed by one line pointing to `capcom <cmd> --help` for
each command's flags, a paragraph on what an issue's body holds (what is wrong
or wanted, why, and an `## Acceptance` section, readable on its own; the how and the order belong
in a plan), a map of the store (an issue is `.capcom/issues/<id>.md` with its children in the
directory `.capcom/issues/<id>/` beside it, Notes the same under `.capcom/knowledge/`; from store
format 7 the issue under `.capcom/issues/` is an open one, and a closed one sits at the same path
under `.capcom/issues-closed/`, moved there and back by close and reopen; prefer capcom
commands, whose writes are already validated, and run `capcom check` after a hand edit or a merge), a
paragraph recommending the Tree lock before
a change that spans several files or commits (`capcom lock acquire --purpose <text>`, or
`capcom start <id>` for an issue; capcom keeps the Lock token for the session, so running the same
acquire or start again resumes the lock after a restart or compaction; every capcom write the
holder makes renews the lock, so `touch` is for work that outlasts the TTL without one, and the
holder touches and releases without a token; asking the user when `capcom lock check` reports
another session's lock; and saying the lock is signalled, not enforced: a capcom write is never
refused, the holder's own writes are silent, and a write that warns means another session holds
the worktree, so the agent asks the user), and the top level of the Knowledge tree, one
`` - `<id>`: <title> `` line per top-level Note in id order, a retired one and one labelled
`background` left out, and so is one whose file a load problem names (a duplicate id or alias, an
invalid or repeated alias). The claim line names `capcom start`, and it and the Tree lock
paragraph's `capcom start` sentence are left out when the config declares no doing status, no status of the `doing` category in `config.yaml`; what that status is
called does not change the block. At store format 6 or below the map of the store keeps its earlier
wording, which names `.capcom/issues/` alone, so a block stays current until the store is raised to
format 7. The block is rendered from the Note files, whether a doing status is declared and the
store format alone, so the same tree and config always yield the same block.

- `capcom agents` writes the block: it replaces the lines between the markers, or appends the
  block to the end of the file when it has none, and creates `AGENTS.md` when there is none. Every
  byte outside the markers is kept, and so are the file's line endings (LF or CRLF).
- `capcom agents --check` fails when the block is out of date, and `capcom check` reports an
  out-of-date block as an `agents-block` problem at the begin marker's line. A file without the
  block is neither: the block is opt-in.
- A Note write that changes the top level of the Knowledge tree refreshes the block when
  `AGENTS.md` already holds one and it went out of date: a top-level `capcom know add`, a
  `capcom know update` of a top-level Note's title, retired flag or `background` label, a
  `capcom know mv` into, out of or within the top level, and a `capcom know rm` of a top-level Note. It never adds a block to
  a file without one. A write below the top level changes nothing, since the block lists only the
  top level. A hand edit of a Note, or of `config.yaml` adding or removing the doing status,
  refreshes nothing: `capcom check` reports the stale block, and `capcom agents` rewrites it.
- `capcom upgrade` refreshes a block that was current before it raised the store format, so a raise
  to format 7 leaves `capcom check` green; a block already out of date is left as it is.
- A marker that appears twice, an end marker before the begin marker, or a begin marker that is
  never closed is an error at that marker's line, for `agents` and `check` alike.
- Every other agent guide that `agents.guides` lists (see [Config](#config); `CLAUDE.md` and
  `GEMINI.md` by default) reaches the block in `AGENTS.md` and never holds a copy of it. A guide
  reaches it when it resolves to the same file as `AGENTS.md` (a link `CLAUDE.md -> AGENTS.md`, or
  the file an `AGENTS.md` link points to), or when one of its lines, white space trimmed, is
  `@<rel>` or `@./<rel>`, `<rel>` being the root `AGENTS.md` relative to the directory of the file
  the guide resolves to, in slash form: `@AGENTS.md` at the root, `@../AGENTS.md` one level down.
- `capcom agents` appends the import line `@<rel>` to each listed guide that exists but does not
  reach the block, after a blank line and in the file's line ending, keeping its permissions, and
  prints `added @AGENTS.md to CLAUDE.md`. It never creates a missing guide, and leaves a guide that
  links outside the working tree unread and unwritten (`skipped CLAUDE.md: links outside the
  working tree`). Guides that resolve to one file are read, and written, once.
- While `AGENTS.md` carries the block, `capcom check` reports each listed guide that exists but
  does not reach it as an `agents-guide` problem
  (`CLAUDE.md: does not reach the capcom block in AGENTS.md; run capcom agents to add @AGENTS.md`),
  and `capcom agents --check` fails on the first one once the block is current. A listed guide that
  is not a regular file, or is larger than 1 MiB, is an `agents-guide` problem too. A missing guide,
  one linking outside the working tree, an `AGENTS.md` without the block and `guides: []` report
  nothing.
- An `AGENTS.md` that is a symbolic link keeps its link: the block is written to the file it
  points to, but only when that file lies inside the working tree (`AGENTS.md -> CLAUDE.md`). An
  `AGENTS.md` link that resolves outside the working tree is neither read nor written.
  `capcom agents` fails on it; `capcom check`, `agents --check` and Note writes treat it as having
  no block. An `AGENTS.md` that is not a regular file (a named pipe or a directory, or a link to
  one), or is larger than 1 MiB, is never read either, but is an error for `agents`,
  `agents --check` and `check` alike (an `agents-block` problem in `check`); a Note write warns
  that the block was not refreshed.
- With `agents.file` naming another file (see [Config](#config)), every rule above that speaks of
  the block in `AGENTS.md` holds for that file instead: `capcom agents` writes the block there,
  creating the file and its directory when missing, Note writes refresh it
  (`refreshed: <file>`), and `check` reports its markers and staleness. `AGENTS.md` must then reach
  the block file as a guide reaches `AGENTS.md`: by resolving to it, or by a line `@<rel>` or
  `@./<rel>`, `<rel>` being the block file relative to the directory of the file `AGENTS.md`
  resolves to. `capcom agents` appends `@<rel>` to an `AGENTS.md` that does not reach it (`added
  @docs/capcom.md to AGENTS.md`) and leaves one that does untouched, so an `AGENTS.md` that already
  holds the line is never written; it never creates a missing `AGENTS.md`, but warns of it
  (`warning: AGENTS.md: is missing, ...`). The `agents.guides` entries keep reaching `AGENTS.md`,
  never the block file. While the block file carries the block, `capcom check` reports an
  `AGENTS.md` that does not reach it as an `agents-guide` problem
  (`AGENTS.md: does not reach the capcom block in docs/capcom.md; run capcom agents to add
  @docs/capcom.md`), a missing one as another, since no guide then reaches the block
  (`AGENTS.md: is missing, so no agent guide reaches the capcom block in docs/capcom.md; create
  AGENTS.md holding the line @docs/capcom.md`), and one still holding capcom markers as a third
  (`AGENTS.md: holds capcom markers, but the capcom block lives in docs/capcom.md; remove the
  capcom markers and what lies between them from AGENTS.md`); `capcom agents --check` fails on
  each once the block is current. capcom never removes those markers.

Edits inside the markers are overwritten on the next refresh; write anything else outside them.
