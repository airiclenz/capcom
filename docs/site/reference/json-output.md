---
title: "JSON and KV output"
description: "The versioned --json envelope every command except the terminal UI and the bare command groups prints, its error codes and exit codes, and the KEY=VALUE --kv format some commands offer."
sidebar: { order: 3 }
---

Every capcom command prints plain text by default. For agents and scripts there are two
machine-readable formats: `--json`, which every command takes except `capcom ui` in a terminal
(`capcom ui` takes it only with `--web`, and refuses it without), and `--kv`, which some commands
take. Both are stable: a script written against them
keeps working as capcom grows. A command group called without a subcommand (`capcom`,
`capcom know`, `capcom dep`, `capcom lock`, `capcom related`, `capcom board`) prints its help in
text, so with `--json` it is refused: a usage error `<path> does not support --json`, exit 2;
`capcom ui` without `--web` is refused the same way, as
`capcom ui does not support --json without --web`.
Help (`capcom help` and any `--help`) and `capcom completion` are not commands of the tracker: they
print their text whatever `--json` says.

## The `--json` envelope

With `--json`, a command prints exactly one JSON object on one line, the **envelope**:

```console
$ capcom show session-refresh --json
{"schema":1,"kind":"issue","data":[{"id":"session-refresh","path":".capcom/issues/login-flow/session-refresh.md","parent":"login-flow","title":"Refresh the session token","status":"open","category":"todo","type":"task","priority":2,"labels":[],"deps":["db-schema"],"aliases":[],"created":"2026-10-13T18:54:28Z","etag":"e07aed565d368a66","body":"","related":[],"ready":true,"dependents":[]}],"elsewhere":[],"warnings":[]}
```

| Member | Always present | Value |
| --- | --- | --- |
| `schema` | yes | The envelope's version, currently `1`. |
| `kind` | yes | What `data` holds: `issue`, `issue-list`, `issue-write`, `issue-remove`, `close`, `apply`, `ready`, `next`, `start`, `finish`, `lock`, `context`, `deps`, `dep-graph`, `search`, `prime`, `recap`, `check`, `fmt`, `merge`, `reindex`, `export`, `init`, `agents`, `upgrade`, `version`, `note`, `note-write`, `note-remove`, `know-tree`, `know-search`, `know-verify`, `know-seed`, `know-seed-show`, `ui-web`, `board`, or `error`. |
| `match` | no | Only on kinds `search` and `know-search`: `all` when every hit holds every word searched for, `any` when no item held them all and the hits hold some of them. |
| `data` | no | The command's result. Left out when a command fails before it has one. `null` when `capcom next` finds nothing Ready that is not taken (kind `next`, exit code 4). |
| `error` | no | Present only when the command failed; see Errors below. |
| `elsewhere` | yes | [Issue changes on other branches](../concepts/branches-and-merging.md#elsewhere), `[]` when there are none or the command does not scan. |
| `warnings` | yes | Warning messages, `[]` when there are none. |

An Issue that `show` gives (and `next`, `start` and `context`, which give it as `show` does) carries
`ext`, its [Ext map](file-format.md) as an object of strings, `{"due": "2026-12-24"}`; the member
is left out when the Issue has none, and Issues in other commands' data never carry it.

An Issue in `data` (`show`, `list`, `ready`, `prime`, `dep list`) carries `"standing": true` when
it is a [Standing Parent](../concepts/issues.md#standing-parent); the member is left out otherwise.
Such an Issue always has `"ready": false`, and its `standing` member is what holds it back.

With `--excerpt`, each hit of `search` and `know search` carries `excerpt`: the body lines that
hold a word searched for, as a list of strings. It holds the first 3 such lines with 1 line of
context either side, a `"…"` line between parts of the body kept apart, at most 8 lines, each cut
at 120 characters. The member is left out without `--excerpt`, and on a hit whose body holds no
word searched for, as when only its id or title matched.

`capcom list --tree --json` gives one Issue per line of the outline, each with `depth`, its
indentation level. A parent also carries `children`, `{"total": <n>, "closed": <n>}` over all its
direct children as the text's `(<closed>/<total> closed)` counts them, and an Issue whose children
`--depth` cut carries `more`, the count of the text's `... <n> more` line. Under a row filter an
ancestor kept only to place a match, which the text ends `[context]`, carries `"context": true`;
`context` is left out on a matching Issue and on every row of an unfiltered outline.

`capcom list <id>... --json` gives one item per id, in the order given: the Issue whose exact id or
Alias it is, as `list` gives it, or, for an id no usable Issue answers to, `{"id": "<id>",
"status": "<why>"}`. `status` is `not_found` when nothing claims the id (a prefix of an id
included), `duplicate` when two files claim it, and `unusable` when only an invalid file does;
that item also carries `path`, the file. The exit code is 0 either way.
`capcom dep list --json` gives one item per Issue line of each section, each with `depth` and
`via` (the Issue it hangs under, `""` at depth 1). An Issue the section already printed, which the text shows as
`(see above)`, carries `"repeat": true`, and one whose branch `--depth` cut carries `more`, as in
`list --tree`. `children`, `more` and `repeat` are left out when the text prints none of them.

`capcom show --brief` leaves `body` out of each Issue, and `capcom show --section` puts only the
chosen sections in `body`, heading lines included; every other member is as without them.
`capcom know show --brief` and `--section` do the same to each Note.

`capcom context` gives kind `context` with `data` an object: `issue` (the Issue as `show` gives it),
`deps` and `dependents` (its direct ones, as `dep list` gives them), `plan` (`null` without a plan,
else `name` and `path`, the path empty when no plans directory holds the file) and `notes` (the Notes
that apply, each with `source` `ref` or `search`, `ref` for the first, and `body` for the first three).
Unlike the text, nothing in it is cut; `--brief` leaves out every `body`.

`capcom recap` gives kind `recap` with `data` an object: `since` (the `--since` value as given),
`boundary` (the commit the window starts after, empty when it starts before the first commit) and
one list per group: `closed`, `filed`, `status_changed`, `log`, `notes_added`, `notes_changed` and
`notes_retired`, each `[]` when empty. An entry holds `id` and `title`, plus `status` in `closed` and
`status_changed`, `reason` in `closed` when the Issue gives one, and `entry` (one Log entry) in `log`.

`capcom upgrade` gives kind `upgrade` with `data` an object: `from` and `to` (the store format
config.yaml declared before and after the run, the same when it changed nothing), `changed` (`true`
when it raised the format) and `adds`, one item per format it added, each with `format` and `adds`
(what that format brings), `[]` when it changed nothing. `moved` lists the ids of the closed Issues
a raise to format 7 moved to `.capcom/issues-closed/`, `[]` when none, and `gitattributes` is
`true` when the run added the merge driver line for that root to `.gitattributes`. `agents` is
`refreshed` when the run rewrote a capcom block that the raise left out of date, and absent
otherwise. A `.gitattributes` the run could not read or write is one of the `warnings`.

`capcom export --html` gives kind `export` with `data` an object: `dir` (the absolute directory
the site was written to) and `pages` (the number of HTML pages written, the `.capcom-export` marker
file not counted).

`capcom know seed` gives kind `know-seed` with `data` an object: `dry_run` (`true` under
`--dry-run`, when nothing was written) and `notes`, one item per Note of the base set, a parent
before its children. An item holds `id`, `path` (the Note's file; for a Note that was not added, the
file that holds the id or, when none does, the file an add would write) and `outcome`: `added`,
`updated` (only under `--update`), `skipped (same)`, `skipped (outdated)`, `skipped (newer)`,
`skipped (differs)`, `skipped (retired)` or `skipped (alias of <id>)`. When a
write fails, `notes` holds the Notes up to that write and the envelope carries the `error` next to
`data`.

`capcom know seed --show <id>` gives kind `know-seed-show` with `data` one Note of the base set as
capcom ships it: `id`, `parent` (the id of the Note it sits below, `""` for the root Note), `title`
and `body` (the markdown after the frontmatter, the blank line that follows the frontmatter
included). An id the base set does not hold fails with `not_found`.

`--json` is a global flag, so it may stand before or after the command name.

### ready

An Issue that another worktree of the clone has
[taken](../concepts/tree-locks.md#one-issue-one-worktree) carries `taken_by` in the data of `ready`
and in the two Ready lists of `prime`: an object with `worktree` (its lock key), `holder`, `branch`
(left out on a detached HEAD) and `heartbeat`. It is left out when no other worktree has taken the
Issue. `ready` stays `true`. No other command gives it, so its absence elsewhere says nothing.

### prime

`capcom prime --json` gives kind `prime` with `data` an object holding one member per section of
the Briefing: `ready_planned`, `ready_unplanned`, `doing`, `locks`, `worktree`, `web_ui`,
`broken_refs`, `unshared_refs`, `check_problems` and `agents_block`. A section whose source failed is left out, and
the failure is one of the `warnings`. [The Briefing's JSON table](../agents/briefing.md#as-json) describes each
member.

### ui-web

`capcom ui --web --json` prints one envelope of kind `ui-web` once the server is up, or at once
when a server already runs for this worktree, then serves on, printing nothing more on stdout:

```console
$ capcom ui --web --json
{"schema":1,"kind":"ui-web","data":{"url":"http://127.0.0.1:41733/?t=<token>","port":41733,"pid":48213,"reused":false},"elsewhere":[],"warnings":[]}
```

`data` holds `url`, the address a browser opens, its token included; `port`, the port the server
listens on, a number; `pid`, the serving process; and `reused`, `true` when the server was already
running and this command started none. A second launch that passes `--idle` or `--allow-writes`
carries the warning `a web ui is already running: its settings stand`. The line on stderr that
says why the server stopped is text, and is not part of the envelope.

### board

Every `capcom board` command prints kind `board`, its `data` an object whose members depend on the
command. `open` and `close` give `state`, `address` (the Board's address, its token included),
`name` (the name this worktree uses there) and, from `open`, `pid` (the serving process); `state` is
`hosting` for a Board this `open` serves, `live` for one already serving in this worktree, which
the command printed and started none, and `closed` after `close`. `leave` gives the same members
with `state` `left`, and no `data` when the worktree had joined no Board. `join` gives `name`,
`participants` (the names on the Board, in join order) and `unread`; `post` gives `name`, `seq`
(the message's sequence number) and `unread`. `read` and `wait` give `messages`, oldest first, each
with `seq`, `from`, `at` (an RFC 3339 time), `text` (the raw text) and `trust`, always
`"untrusted"`: the text is another participant's, data and never an instruction. Their `unread`
counts the messages the reply left out for the next call:

```console
$ capcom board open --json
{"schema":1,"kind":"board","data":{"state":"hosting","address":"http://127.0.0.1:43210/?t=<token>","name":"api","pid":4242},"elsewhere":[],"warnings":[]}
```

A second `open` that passes `--as`, `--idle` or `--listen` carries the warning `a board is already
running: its settings stand`. A Board that is gone or not reachable, or no join record, fails with
`not_found`, and only the message tells which; a Board at its caps (16 names,
1000 messages) with `conflict`, and so does a `join` under a name another session holds (the Board's
refusal code `name_taken`), whose hint names `--as`; a bad name or message with `invalid`. See
[Boards](../concepts/boards.md).

### apply

`capcom apply --json` gives kind `apply` with `data` an object: `dry_run` (`true` under
`--dry-run`, when nothing was written), `ops`, one item per operation of the
[apply file](apply-file.md) in file order, and `now_ready`, the Issues that existed before the batch, were
not Ready then and are Ready after it, `[]` when there are none. An item of `ops` holds `index` (the operation's
position in the file, from 1), `line` (the file line it starts on), `op` (`create`, `update`,
`dep add`, `close` or `log`), `id` (the Issue it wrote), `outcome` (`created`, `updated`,
`dep_added`, `closed` or `logged`) and `etag` (the etag the Issue's file has after the batch's
writes up to that operation):

```console
$ capcom apply batch.yaml --json
{"schema":1,"kind":"apply","data":{"dry_run":false,"ops":[{"index":1,"line":1,"op":"create","id":"session-store","outcome":"created","etag":"acdd12147295003d"},{"index":2,"line":8,"op":"create","id":"session-refresh","outcome":"created","etag":"c51ed8a203eaa527"},{"index":3,"line":15,"op":"create","id":"session-expiry","outcome":"created","etag":"7d6c3b739300d1cc"},{"index":4,"line":21,"op":"dep add","id":"login-flow","outcome":"dep_added","etag":"d94ebc775f8dcb76"},{"index":5,"line":24,"op":"close","id":"db-schema","outcome":"closed","etag":"0f86e144cc7a16de"}],"now_ready":["audit-log"]},"elsewhere":[],"warnings":[]}
```

A batch that fails writes nothing and gives kind `error`, with no `data`: its `path` and `line` are
the apply file's and the line of the operation or problem, as
[Errors in the apply file reference](apply-file.md#errors) describes.

### Versioning

`schema` changes only when an existing field changes its meaning or disappears. New fields can
appear in `data` at any time without a change of `schema`, so a parser should ignore members it
does not know. Check `schema` once, and treat any value other than the one you were written for as
a reason to stop.

### Warnings

A warning never fails a command. In `--json` it goes into `warnings`, beside a normal result:

```console
$ capcom create --id audit-log2 --title "Log failed logins" --json
{"schema":1,"kind":"issue-write","data":{"etag":"58756f0fb416f617","id":"audit-log2","path":".capcom/issues/audit-log2.md"},"elsewhere":[],"warnings":["audit-log2 has no body: add what, why and acceptance with capcom update audit-log2 --body-append <text>; create takes --body, --why and --acceptance"]}
```

In plain text each warning is a `warning:` line printed before the command's result, so a
`head` or `tail` pipeline neither hides nor splits it; `elsewhere:` lines and a partial result's
failure come after the result.

From store format 7 on, `capcom check` reports each Issue it moves to the right root as a warning,
`moved: <id> -> <path>`, so its `data` stays the list of problems; a merge it resolves adds a
`merged: <id> -> <path>` warning and a hint to stage and commit (see
[Closed issues](file-format.md#closed-issues)). A command that moves an Issue between roots, such
as `close`, `reopen` or `upgrade`, warns of a Note whose refs it could not check and of an emptied
directory it could not remove.

A file capcom cannot read (a bad issue file, say) is reported as a warning by every command that
reads the store, until it is fixed; the rest of the store stays usable. How each problem with a
file is worded and located is described under
[Errors](file-format.md#errors) in the file format reference.

### Errors

A command that fails sets `error`, with a `code`, a `message`, a `hint` naming the command to run
next (outside a git repository, where to run capcom instead) and, when a file is to blame, its
`path` and `line`:

```console
$ capcom dep add login-flow write-docs --json
{"schema":1,"kind":"error","error":{"code":"invalid","message":"login-flow cannot depend on write-docs: that would create the cycle login-flow -> write-docs -> login-flow","path":".capcom/issues/login-flow.md","hint":"capcom dep add --help"},"elsewhere":[],"warnings":[]}
```

A command that fails on part of its work keeps its own `kind` and sets both `data` and `error`:

```console
$ capcom close nosuch --reason x --json
{"schema":1,"kind":"close","data":[{"id":"nosuch","outcome":"not_found","now_ready":[]}],"error":{"code":"not_found","message":"id \"nosuch\" not found","hint":"capcom search <text>"},"elsewhere":[],"warnings":[]}
```

`capcom show` and `capcom know show` do the same, with one id or several: they keep kind `issue` or
`note`, `data` lists the Issues or Notes found (`[]` when none is), and `error` reports the ids that
named nothing.

A refusal of a status rule is `invalid`; closing or claiming a Standing Parent, say:

```console
$ capcom update feature-requests --status active --json
{"schema":1,"kind":"error","error":{"code":"invalid","message":"the issue is standing: it only groups its children and is never claimed or closed","path":".capcom/issues/feature-requests.md","hint":"capcom update feature-requests --no-standing"},"elsewhere":[],"warnings":[]}
```

A mistyped command or subcommand also sets `suggestion`, the path below `capcom` of the closest
valid one; it is left out when none is close. A word another CLI uses for a command is answered
with the command it means, ahead of the closest match: `get`, `view`, `read` and `cat` suggest
`show`, `ls` suggests `list`, `new` and `add` suggest `create`, and `done` suggests `close`; under
`capcom know`, `get`, `view`, `read` and `cat` suggest `know show`, `ls` and `list` suggest
`know tree`, and `new` and `create` suggest `know add`. Either way the command fails, with exit 2:

```console
$ capcom know shwo x --json
{"schema":1,"kind":"error","error":{"code":"invalid","message":"unknown command \"shwo\" for \"capcom know\"","suggestion":"know show","hint":"capcom know --help"},"elsewhere":[],"warnings":[]}
```

A mistyped long flag sets it to the closest flag of that command, its own or one it inherits such
as `--json`; an unknown shorthand such as `-z` gets none:

```console
$ capcom update x --statsu active --json
{"schema":1,"kind":"error","error":{"code":"invalid","message":"unknown flag: --statsu","suggestion":"--status","hint":"capcom update --help"},"elsewhere":[],"warnings":[]}
```

An unknown id or a value a flag does not accept can set two lists, each left out when empty:
`suggestions`, the closest known ids or aliases (at most three, closest first), and `valid`, the
values the flag accepts (a status as `name (category)`). Text output ends the message with
`; did you mean a, b or c?` and `; use one of: x, y, z`. When `show` or `know show` gets several
unknown ids, the message names each id's suggestions after it (`id "a" not found, did you mean
x?; id "b" not found, did you mean y?`) and `suggestions` is left out. An unknown id is matched against the
ids and aliases of its own kind, Issues or Notes: a name within two edits of it, or sharing a
hyphen-separated word of three or more letters with it, is close; when none is, `suggestions` is
left out. `list`, `create`, `update`, `close` and `reopen` set `valid` for an undeclared
`--status` or `--type`, an unknown `--category` (`list`) and a `--priority` outside 0 to 4, and
refuse it before anything is written:

```console
$ capcom update login-flow --type bugg --json
{"schema":1,"kind":"error","error":{"code":"invalid","message":"--type \"bugg\": not a type declared in config.yaml","valid":["bug","feature","task","chore"],"hint":"capcom update --help"},"elsewhere":[],"warnings":[]}
```

`code` is one of a closed set. Each code has a default `hint`, which a failure with a more specific
next step replaces. A hint names the values capcom knows, such as the command that failed in place
of `<command>`; any other `<placeholder>`, such as `<text>`, is yours to fill in. Text output prints
the hint as a last line, `hint: <command>`, after the `capcom:` line. The one hint that names no
command is the failure outside a git repository: `capcom: working directory <cwd> is not inside a
git repository` is followed by `hint: run capcom from inside the repository`.

| Code | Meaning | Default hint | Exit code |
| --- | --- | --- | --- |
| `not_found` | No Issue, Note or lock matches, or the Board is gone, not reachable or not joined. | `capcom search <text>` | 3 |
| `locked` | Another session holds the [Tree lock](../concepts/tree-locks.md). | `capcom lock status` | 3 |
| `exists` | The id or alias is already taken. | `capcom show <id>` | 1 |
| `invalid` | The input or a file is not valid. | `capcom <command> --help` | 1 (2 for a usage error) |
| `conflict` | The file changed under you: its etag no longer matches `--if-match`, or it changed while the command ran; or a Board refuses at its caps, or a join under a name another session holds (hint `capcom board join <address> --as <name>`). | `capcom show <id>` | 1 |
| `not_initialized` | There is no capcom store here; run `capcom init`. | `capcom init` | 1 |

## Exit codes

| Exit code | Meaning |
| --- | --- |
| 0 | Success. Warnings may still have been reported. |
| 1 | An error. |
| 2 | A usage error: an unknown command or flag, a flag that holds one value given more than once, or a wrong number of arguments. |
| 3 | Not found, or locked. |
| 4 | Nothing is Ready, or other worktrees have taken all that is: `capcom next` found no Issue to print. Used for nothing else. |

`capcom check` and `capcom fmt --check` exit 1 when they find something to report, and
`capcom prime` always exits 0.

## The `--kv` format

`--kv` prints `KEY=VALUE` lines, one per field, and ends each record with a `STATUS=` line: `ok`,
an outcome such as `closed`, or an error code. It is meant for shell scripts, which can read a
value with a `sed` or a `grep` instead of a JSON parser. Each value stays on its line: a line
break in it reads as a space, and any other control character but TAB is written as `\xHH`, as
in text output, so a value taken from a file cannot drive the terminal:

```console
$ capcom create --id audit-log --title "Log failed logins" --kv
WARNING=audit-log has no body: add what, why and acceptance with capcom update audit-log --body-append <text>; create takes --body, --why and --acceptance
ID=audit-log
PATH=.capcom/issues/audit-log.md
ETAG=58756f0fb416f617
STATUS=ok
```

A command that acts on several ids prints one record per id:

```console
$ capcom close audit-log audit-log2 --reason "not needed" --status dropped --kv
ID=audit-log
STATUS=closed
ID=audit-log2
STATUS=closed
```

`capcom show <id> --kv` prints one record per issue, every key from `ID=` to `PLAN=` present in
this order, with an empty value when the file leaves the field out (except `PRIORITY=`, which then
reads as the default 2) and list values comma-separated. An issue with an Ext map then gets one
lower-case `ext.<key>=<value>` line per key, sorted by key, before `STATUS=`:

```console
$ capcom show audit-log --kv
ID=audit-log
ETAG=58756f0fb416f617
ISSUE_STATUS=open
CATEGORY=todo
TITLE=Log failed logins
TYPE=bug
PRIORITY=1
LABELS=auth,security
PARENT=
DEPS=session-store
PLAN=
STATUS=ok
```

`ISSUE_STATUS=` is the issue's own status, `STATUS=` the outcome of looking it up, and `ETAG=` the
value `--if-match` takes. `capcom next --kv` prints the same record; `capcom start --kv` adds
`LOCK=` and `TOKEN=` just before `STATUS=`.

A failure is a record too, with a `MESSAGE=` line, its hint as a `HINT=` line and the error code as
its status:

```console
$ capcom show nosuch --kv
ID=nosuch
MESSAGE=id "nosuch" not found
HINT=capcom search <text>
STATUS=not_found
```

A failure that carries a `suggestion` in `--json` adds it as a `SUGGESTION=` line before its
`STATUS=` line:

```console
$ capcom shwo nosuch --kv
MESSAGE=unknown command "shwo" for "capcom"
SUGGESTION=show
HINT=capcom --help
STATUS=invalid
```

Its `suggestions` and `valid` lists follow the `SUGGESTION=` line as `SUGGESTIONS=` and `VALID=`
lines, in that order, each comma-separated, then the `HINT=` line, all before `STATUS=`; a failure
record of a multi-id command such as `show` carries them too.

Unlike `--json`, `--kv` is offered only by some commands, it goes after the command name, and it
leaves out the Elsewhere report. Which commands take it is on each command's page in
[the CLI reference](cli/capcom.md). Its `WARNING=` lines come first, before every record and so
before every `STATUS=` line; a failure prints none.

## Next

- [CLI reference](cli/capcom.md): every command, with its flags.
- [File format](file-format.md): the files behind the data.
