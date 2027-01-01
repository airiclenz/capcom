---
title: "Tree locks"
description: "The Tree lock: an advisory claim one agent session holds on a working tree, its Lock token, when it goes Stale, and acquire, touch, release, break, check and status."
sidebar: { order: 5 }
---

Two agent sessions editing the same checkout at the same time will trip over each other: one
runs the tests while the other is halfway through a change, or both edit the same file. A
**Tree lock** lets a session say "I am working in this tree" so that every other session, and
every person, can see who, why and since when.

## Tree lock

A **Tree lock** is the advisory claim one agent session holds on one working tree (one checkout
or one git worktree) while it changes it. It names the holder, the purpose and the time it was
taken. Each worktree of a clone has its own Tree lock, so sessions in separate worktrees
edit side by side; only the start of an Issue another worktree has already started is refused (see
[One Issue, one worktree](#one-issue-one-worktree)). The locks of all worktrees can be seen together.

The lock is **advisory**: capcom installs no git hooks and stops no edits. It binds only the
sessions that check it, which is why the [Managed block](../agents/managed-block.md) and the
session [briefing](../agents/briefing.md) show it to every agent.

The lock is signalled, not enforced. A capcom command that writes (`create`, `update`, `mv`,
`know add` and the rest) is never refused while the lock is held. The lock knows its
[holder process](#the-holder-process), and every write made under it stays silent and renews the
lock's heartbeat. A write by any other session adds a warning naming the holder, the purpose and
the heartbeat age, and says what to do:

```text
warning: /home/you/your-repo/.git/capcom/locks/_main.json: locked by claude@devbox (implementing the login rework) for 12m0s, heartbeat 1m0s ago; another session holds this worktree: the write landed, ask the user before writing more
```

A stale lock's warning ends "another session's stale lock holds this worktree: the write landed,
ask the user before writing more or taking it over". The warning comes with the command's other
warnings, printed before its result in text output and in the `warnings` of `--json` and `--kv`,
and the command still exits 0. Outside the holder process, a write to the Issue whose id is the
lock's purpose stays silent too, so `capcom log <id>`, `update <id>` and `close <id>` after
`capcom start <id>` warn nothing in any process. `start`, `finish`, the `lock` commands and the
commands that only read never warn. A lock record that cannot be read warns too, naming
`capcom lock status`, and never fails the write.

The lock record is a small JSON file under the git directory, shared by every worktree of the
clone and never committed. Its fields are listed under
[The lock record](../reference/file-format.md#the-lock-record).

## Acquire, and the Lock token

`capcom lock acquire` claims the lock for a purpose and prints a **Lock token**:

```console
$ capcom lock acquire --purpose "implementing the login rework" --holder claude@devbox
_main: acquired by claude@devbox since 2026-10-13T18:57:00Z (heartbeat 2026-10-13T18:57:00Z): implementing the login rework
token 6071ae76aab99defb4d17a08f832bf3d
```

`_main` names the primary worktree; a linked worktree is `wt-<name>`. The token marks the lock as
yours: `touch` and `release` take it outside the [holder process](#the-holder-process), and
capcom keeps it for you (see
[The kept token](#the-kept-token)). `status` never shows it. `--holder` defaults to `user@host`.

While the lock is held, a second session's `acquire` fails with exit code 3. Its hint names the
`acquire` that resumes the lock when this worktree keeps a token for the held purpose, and
otherwise `capcom lock status`:

```console
$ capcom lock acquire --purpose "fixing the docs"
capcom: /home/you/your-repo/.git/capcom/locks/_main.json: locked by claude@devbox (implementing the login rework) for 0s, heartbeat 0s ago
hint: capcom lock acquire --purpose "implementing the login rework" if the lock is yours; otherwise ask the user
```

A stale lock's refusal also names the `acquire --take-stale` that takes it over:

```console
$ capcom lock acquire --purpose "fixing the docs"
capcom: /home/you/your-repo/.git/capcom/locks/_main.json: locked by claude@devbox (implementing the login rework) for 3h0m0s, heartbeat 3h0m0s ago, stale
hint: capcom lock acquire --purpose "implementing the login rework" to resume it, or capcom lock acquire --purpose "fixing the docs" --take-stale to take it over
```

`capcom lock check` refused by a held lock hints the same, with `<purpose>` in place of the
purpose to take it over for, and `capcom start <id>` names `capcom start <id> --token <token>`.

Running the same `acquire --purpose` again resumes your lock, even a stale one, prints the token
again and keeps its original `since` time:

```console
$ capcom lock acquire --purpose "implementing the login rework" --holder claude@devbox
_main: resumed by claude@devbox since 2026-10-13T18:57:00Z (heartbeat 2026-10-13T19:20:41Z): implementing the login rework
token 6071ae76aab99defb4d17a08f832bf3d
```

## The kept token

capcom keeps each session's Lock token in a token file under the git directory, one per token,
named for the purpose it is kept for, beside the lock record (ADR 0016 and its amendment;
[The lock record](../reference/file-format.md#the-lock-record) has the layout). `lock acquire`
and `capcom start` write it whenever they take or resume the lock. Acquiring again with the same
`--purpose` reads it, and resumes the lock when its token still holds it; this is how a session
that lost its context to a restart or a compaction carries on, without having kept anything
itself. A `--token` given on the command line is used in place of the kept one; it is the way back
into a lock taken by an older capcom that kept no token file. Resuming with `--token` under a new
purpose moves the token file to that purpose, so a session naming the old one then fails `locked`.

The token tells different work apart, not who may touch the worktree: any session that names the
same purpose resumes the lock, and a session naming a different purpose fails `locked`. It is a
public signal between agents, not a secret; the lock stays advisory. `lock release` and `capcom finish`
delete the kept token they release, and `lock break` deletes all of the worktree's kept tokens.

## The holder process

`lock acquire` and `capcom start` also record the **holder process** in the lock record: the
nearest ancestor of capcom that is not a shell, a wrapper command (`sh`, `bash`, `env`,
`timeout` and the like) or a capcom shim, usually the agent harness the session runs in, by its
PID and start stamp (ADR 0005, ADR 0017 and their amendments of 2026-11-22). A capcom shim is a
process named `capcom` that runs capcom once per call, such as a script that logs each call:
every call starts a fresh one, so the harness above it is the holder. The harness outlives the
fresh shell it opens for each command, so every capcom the session runs, its sub-agents' included,
descends from it. Resuming the lock records the resuming caller's process; `touch` keeps it.

A capcom run whose process ancestry holds the holder process is the holder:

- its writes of Issues and Notes add no lock warning, whatever they write, and each renews the
  lock's heartbeat;
- `lock touch`, `lock release` and `lock check` need no `--token`: capcom uses the token it keeps
  for the lock (ADR 0016 and its amendment of 2026-11-22);
- `capcom prime` says `this worktree: held by this session (<purpose>)`.

The holder process only recognises the holder: the Lock token still decides acquire, resume,
touch and release, and a lock is live or stale by its heartbeat alone. Any other process passes
`--token`. A record an older capcom wrote names no holder process and works through the token
alone. Two shells that share their nearest ancestor that is not a shell or a capcom shim, such
as two panes of one tmux server, are one holder to capcom.

## Touch: keep it fresh

A held lock carries a heartbeat. Every capcom write in the holder process renews it, so
`capcom lock touch` is needed only when the work outlasts the lock's TTL without a capcom write.
In the holder process it needs no token; from any other process pass `--token <token>`:

```console
$ capcom lock touch
_main: held by claude@devbox since 2026-10-13T18:57:00Z (heartbeat 2026-10-13T18:57:00Z): implementing the login rework
token 6071ae76aab99defb4d17a08f832bf3d
$ capcom lock touch --token 6071ae76aab99defb4d17a08f832bf3d
_main: held by claude@devbox since 2026-10-13T18:57:00Z (heartbeat 2026-10-13T18:57:00Z): implementing the login rework
token 6071ae76aab99defb4d17a08f832bf3d
```

## Stale

A lock is **Stale** when its holder has not renewed it within the TTL: `lock.ttl` in
`.capcom/config.yaml`, two hours by default (see [Config](../reference/file-format.md#config)).
A heartbeat dated more than one TTL in the future, from a clock that ran fast, is stale too; one
less than a TTL ahead stays live. A stale lock is still held. It stays held until one of three things happens:

- its holder resumes it by running the same `lock acquire --purpose` again, or renews it with
  `lock touch` or a capcom write in the holder process;
- another session takes it over on purpose with `lock acquire --take-stale`, which gives it a
  new token;
- someone breaks it.

```console
$ capcom lock status
_main: stale by claude@devbox since 2026-10-13T18:56:56Z (heartbeat 2026-10-13T09:00:00Z): implementing the login rework
$ capcom lock acquire --purpose "fixing the docs" --take-stale --holder codex@devbox
_main: acquired by codex@devbox since 2026-10-13T18:56:56Z (heartbeat 2026-10-13T18:56:56Z): fixing the docs
token 9baba9b72be5cfc3acc014df4156af49
```

A stale lock is a question, not an answer: the holder may simply have been thinking for a long
time. Taking one over is a deliberate act.

## Release and break

`capcom lock release` frees the lock you hold and deletes the kept token files holding that
token; in the holder process it needs no token, and from any other process it takes
`--token <token>`. Releasing a lock that is already free succeeds, deleting only those kept token
files, so it is safe on every exit path:

```console
$ capcom lock release --token 6071ae76aab99defb4d17a08f832bf3d
_main: released
$ capcom lock release --token 6071ae76aab99defb4d17a08f832bf3d
_main: free
```

`capcom lock break` frees the lock whoever holds it, without a token, and deletes the worktree's
kept token files. Use it when the holder is gone for good, or when the lock record itself is
damaged. The session that held the lock is not told; its next `touch` fails.

## Check and status

`capcom lock status` shows this worktree's lock (`free`, `held` or `stale`, with the holder,
purpose and times). A record that does not parse shows as `invalid`, and one that cannot be read
as `unreadable`, each with a warning naming the file; the command still exits 0, and `lock break`
frees an invalid record. `lock check`, `lock acquire`, `lock touch`, `lock release` and
`capcom start` fail on an invalid record with exit 1 and error `invalid`, saying the lock record
cannot be read, with the hint `capcom lock status, then capcom lock break`. `capcom lock status --all` shows every held lock in the repository, one
per worktree, with one warning per invalid or unreadable record:

```console
$ capcom lock status --all
_main: held by claude@devbox since 2026-10-13T18:56:56Z (heartbeat 2026-10-13T18:56:56Z): implementing the login rework
```

A linked worktree keeps an id of its own in `<git-dir>/capcom/worktree-id`, and its lock record
names that id. When the worktree is removed, or removed and added again at the same path, the
record it left behind is **orphaned**: it holds no lock, `lock check` passes, and the next
`lock acquire` there takes it over with a new token. `lock status` and `lock status --all` show it
as `free (orphaned record of a removed worktree)`, with `"orphaned": true` in `--json`, and
`capcom prime` lists it the same way after the held locks without counting it under `locks:`.
Deleting `<git-dir>/capcom` deletes the id with it, so it orphans a live lock in that worktree
too.

`capcom lock check` is for scripts and hooks that want to refuse to edit a tree someone else
holds. It exits 0 when the lock is free or yours, and 3 when another session holds it, stale or
not. The lock is yours when `--token` is its Lock token, or, without `--token`, when capcom runs in
the holder process and keeps the lock's token; any other caller counts a held lock as another's:

```sh
capcom lock check || exit 1                          # from the holder process
capcom lock check --token "$CAPCOM_TOKEN" || exit 1  # from anywhere
```

`capcom prime` lists the held locks at the start of every session, then says what to do about the
lock of the worktree it runs in (`free`, `held`, `stale`, `invalid` when its record does not parse,
or `unreadable` when it cannot be read):

```text
locks: 1
  _main: held by claude@devbox for 0m, heartbeat 0m ago: implementing the login rework
this worktree: held; if it is yours, run the same capcom lock acquire --purpose <text> or capcom start <id> again to resume it (or pass --token <token>), otherwise ask the user before editing it
```

Run from the holder process, the same line says `this worktree: held by this session (<purpose>)`.

## Start and finish: the lock with an Issue

Work on an Issue takes the lock with the Issue. `capcom start <id>` claims a Ready Issue and
acquires the lock with the Issue id as its purpose, printing the Issue and the token:

```console
$ capcom start db-schema
...
_main: acquired by claude@devbox since 2026-10-22T09:45:59Z (heartbeat 2026-10-22T09:45:59Z): db-schema
token 670fa2ee31064cc626fff5a087e22d95
```

capcom keeps the token for the Issue id, so running `capcom start <id>` again after a restart
resumes your lock and prints the token again, as a repeated `acquire` does. A lock another session
holds refuses the start with exit code 3, and the Issue is not claimed.

### One Issue, one worktree

A start also looks at the locks of the other worktrees of the clone. While a live one has the Issue
as its purpose, the Issue is **taken** there, and the start is refused with exit code 3, naming that
worktree and its holder. Of two starts at the same moment, one wins. `capcom ready` and
`capcom prime` mark the Issue, and `capcom next` and `capcom finish` pass over it:

```console
$ capcom ready
db-schema  open  P2  Add the sessions table  -- unblocks 1  -- taken in wt-login by claude@devbox
login-copy  open  P2  Reword the login errors
```

What a claim does not cover:

- It lasts as long as the lock. Once `capcom finish` or `capcom lock release` frees the lock, this
  worktree can start the Issue again until the other branch is merged. A committed change shows as
  [Elsewhere](branches-and-merging.md#elsewhere) until then, so look at those lines first.
- A stale lock does not refuse the start; it gives a warning that names the other worktree.
- An Issue the other worktree renamed before starting it is not recognised here until the rename is
  merged.
- It reaches the worktrees of one clone, not another clone or machine.
- Only `capcom start` looks. `capcom update <id> --status active` and `capcom lock acquire` do not.

When two worktrees hold live locks for one Issue anyway, as after a plain `lock acquire`, a start is
refused in both until one of them releases its lock.

A session that moves to another worktree is refused by its own claim: run `capcom finish` or
`capcom lock release` in the first worktree.

`capcom finish <id> --reason <text>` closes the Issue and releases the lock through the token kept
for it, deleting that kept token, then names the Ready Issue to work on next:

```console
$ capcom finish db-schema --reason "Added in the sessions migration."
db-schema  closed
now ready: session-refresh
_main: released
next: session-refresh  Refresh the session token
```

`--token` on `start` and `finish` is optional and, when given, is used in place of the kept token.
When neither holds the lock, `finish` still closes the Issue and leaves the lock alone, naming
`capcom lock status`; `--keep-lock` keeps it for more work under it. When the token kept for the
Issue holds the lock, `--keep-lock` prints that token and its next line names the start that
resumes the lock for the next Issue, which moves the kept token to it:

```console
$ capcom finish db-schema --reason "Added in the sessions migration." --keep-lock
db-schema  closed
now ready: session-refresh
_main: held by claude@devbox since 2026-10-13T18:57:00Z (heartbeat 2026-10-13T19:20:41Z): db-schema; kept (--keep-lock)
token 6071ae76aab99defb4d17a08f832bf3d
next: session-refresh  Refresh the session token; capcom start session-refresh --token 6071ae76aab99defb4d17a08f832bf3d
```

A bare `capcom start session-refresh` is refused `locked` there, its hint naming
`capcom start session-refresh --token <token>`.
`acquire` and `release` remain the way to hold the lock for a change outside an Issue.

## A session's lock, end to end

```sh
capcom start login-flow
# ... work: every capcom write from this session renews the heartbeat;
# touch only when the work outlasts the TTL without one:
capcom lock touch
# ... and when done:
capcom finish login-flow --reason "Reworked in 3f2a1c9"
```

From a process that does not descend from the holder process, a script or a hook, take the token
from `capcom start login-flow --kv` (its `TOKEN=` line) and pass it with `--token`. Outside an
Issue, `capcom lock acquire --purpose <text> --kv` resumes the same way and prints the same
`TOKEN=` line, and `capcom lock release` (or `capcom lock release --token "$token"` from another
process) frees the lock on any exit path.

The `--kv` output prints one `KEY=VALUE` line per field, the token as `TOKEN=`, and ends with
`STATUS=`; see [JSON and KV output](../reference/json-output.md).

## Next

- [The session briefing](../agents/briefing.md): what `capcom prime` tells an agent, locks
  included.
- [The lock record](../reference/file-format.md#the-lock-record): the JSON file behind a lock.
