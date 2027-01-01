---
title: "The session briefing"
description: "What capcom prime prints at the start of an agent session (Ready work, Issues in progress, Tree locks, a live web UI as web_ui, the hosted and joined board as board, broken and unshared Note refs, store health, a missing capcom block as agents_block, Elsewhere) and when to run it."
sidebar: { order: 2 }
---

The **Briefing** is what capcom tells an agent at the start of a session, or after its context is
compacted: the work that is Ready, what is already in progress, who holds the Tree locks, the
changes waiting on other branches, and the Notes whose Refs are gone. `capcom prime` prints it.

## What `capcom prime` prints

```console
$ capcom prime
ready, planned: 0
ready, unplanned: 2
  session-refresh  open  P2  Refresh the session token
  rate-limit  open  P2  Rate-limit login attempts
doing: 1
  login-error-copy  active  P1  Reword the login errors
locks: 1
  _main: held by claude@devbox for 0m, heartbeat 0m ago: implementing the login rework
this worktree: held; if it is yours, run the same capcom lock acquire --purpose <text> or capcom start <id> again to resume it (or pass --token <token>), otherwise ask the user before editing it
web ui: http://127.0.0.1:43210/?t=3f9c1e7a52b8d604
board: joined as api, 2 unread (seen 4m ago)
broken Note refs: 0
check: no problems
elsewhere: rate-limit: active on rate-limit-work (unmerged)
```

Section by section:

- **`ready, planned` and `ready, unplanned`**: the [Ready](../concepts/issues.md#ready) Issues,
  split into the planned ones, whose `plan:` field resolves to a file in one of the config's
  `plans` directories, and the unplanned rest, a `plan:` that names no file included; each in the
  order `capcom ready` uses and capped at 15. A planned Issue usually has its how and
  its order written down already, so it is often the better place to start. A
  [Standing Parent](../concepts/issues.md#standing-parent) is never listed: it only groups its
  children, so never claim or close it; its open children are listed when they are Ready.
- **`doing`**: the Issues in the `doing` Status category: work someone has claimed. Check it before
  starting something new, so as not to pick up an Issue another session is on.
- **`locks`**: the [Tree locks](../concepts/tree-locks.md) held in every worktree of the clone, with
  their holder, age, heartbeat and purpose. The `this worktree:` line after the list says what to
  do about the lock of the worktree `prime` runs in:
  - `free`: nobody holds it; take it with `capcom lock acquire --purpose <text>` before a change
    that spans several files or commits, or with `capcom start <id>` for an Issue.
  - `held`: a session holds it; if it is yours, run the same `capcom lock acquire --purpose <text>`
    or `capcom start <id>` again to resume it, capcom having kept its Lock token for the session
    (or pass `--token <token>`); otherwise another session is editing the worktree, so ask the
    user before editing it.
  - `stale`: its holder stopped sending heartbeats; if it is yours, run the same acquire or start
    again to resume it (or pass `--token <token>`), otherwise ask the user before editing it.
  - `held by this session (<purpose>)`: the lock is held, live or stale, and `prime` runs in its
    [holder process](../concepts/tree-locks.md#the-holder-process), so it is this session's own:
    its capcom writes stay silent and renew the heartbeat, and `capcom lock touch`, `release` and
    `check` need no token.
  - `invalid`: its lock record does not parse, so `capcom lock acquire` fails; ask the user before
    `capcom lock break` frees it.
  - `unreadable`: its lock record cannot be read; ask the user before editing the worktree.

  A store whose `config.yaml` declares no doing status leaves `capcom start` out of these lines,
  since `capcom start` cannot claim an Issue there.

  A record a removed linked worktree left behind is orphaned: it holds no lock, and it is listed
  after the held locks as `<key>: free (orphaned record of a removed worktree)`, not counted.

  A lock record that is invalid or cannot be read, this worktree's or another's, is one
  `warning: locks: <record path>: …` line, and the other locks are still listed. The section and
  its `this worktree:` line are left out only when the locks directory cannot be listed; the
  warning then names it.
- **`web ui`**: printed only while [`capcom ui --web`](../reference/cli/capcom_ui.md) serves this
  worktree: `web ui: <url>`, the URL to open, its token included, right after the `this worktree:`
  line, or in that line's place when the lock section is left out. A server record whose process
  is gone prints no line and is removed; a record that cannot be read is one `warning: web ui: …`
  line naming it.
- **`board`**: printed only while this worktree hosts a live board or keeps the record of one it
  joined (see [`capcom board`](../reference/cli/capcom_board.md)), after any `web ui` line.
  `board: hosting <address>` names the address of the board this worktree's `capcom board open`
  serves, its token included; `board: joined as <name>, <n> unread (seen <age> ago)` names the
  join record's default name and the unread count that name last saw, `<age>` ago. The
  worktree that hosts a board has joined it too, so it prints both lines. `prime` reads both
  from the records on disk and never connects to the board, so the count is the one the last
  `post`, `read` or `wait` saw; run `capcom board read` for the messages themselves. The
  `joined` line does not say that the board still runs: once a board on another machine has ended, the
  line stays until `capcom board leave` (see
  [When the board does not answer](../concepts/boards.md#when-the-board-does-not-answer)). A hosted
  record whose process is gone prints no line and is removed; a record that cannot be read is one
  `warning: board: …` line naming it.
- **`broken Note refs`**: the [Refs](../concepts/knowledge.md#ref-and-suspect-notes) of Notes that
  no longer resolve, each as `path:line: ref "<ref>": <why>`. Those Notes are suspect: read them
  with care, and fix them when the work touches them.
- **`unshared Note refs`**: printed only when there are any. The Refs that resolve in this working
  tree but name a path a clone lacks, one inside the git directory or one git ignores, each as
  `path:line: ref "<ref>": <why>`. Point such a Ref at a tracked file, or drop it.
- **`check`**: the number of problems `capcom check` finds. Anything other than `no problems` is
  worth a `capcom check` before going further. A Standing Parent whose status was moved into the
  `doing` category or a closed one by hand is one of them.
- **`agent guide`**: printed only when the block file (`agents.file` in `config.yaml`, `AGENTS.md`
  by default) holds no [Managed block](managed-block.md): it is missing, or carries no capcom
  markers. The line reads `agent guide: no capcom block in <agents.file>; run capcom agents so
  every agent learns the commands, or install the capcom Claude Code plugin`, after the `check`
  line and before any `elsewhere` line. Without the block, an agent that does not run the capcom
  plugin never learns the commands. A block that is out of date, a block file that links outside
  the working tree, and markers that cannot be told apart print no line; `capcom check` reports
  the stale block and the tangled markers.
- **`elsewhere`**: [Issue changes on other branches](../concepts/branches-and-merging.md#elsewhere)
  that this one has not merged, here an Issue claimed on `rate-limit-work`.

## When to run it

- **At the start of every session.** The agent learns the state of the work before it touches
  anything. The [Claude Code, Codex, apogee, GitHub Copilot, OMP and pi hooks](agent-setup.md) do
  this automatically.
- **Around a context compaction.** A long session forgets its early context when it is compacted;
  the hooks run `prime` again so the agent keeps an up-to-date picture. GitHub Copilot's hook
  briefs only at session start, so after a Copilot compaction ask the agent to run `prime`.
- **After a merge or a branch switch.** The Ready list and the Elsewhere report are those of the
  checked-out branch, so they change when it does.

People can run it too: it is a quick answer to "where were we?" when coming back to a repository.

## It never fails

`capcom prime` is built to run unattended in a hook, so it always exits 0. A part it cannot read
becomes a `warning:` line, printed before the Briefing, and the rest of the Briefing is still
printed. A store written by a newer
capcom than the one installed is reported the same way, as one `warning: store:` line, where every
other command fails.

## As JSON

`capcom prime --json` returns the same Briefing in the [JSON envelope](../reference/json-output.md)
with kind `prime`. Its `data` holds:

| Key | Value |
| --- | --- |
| `ready_planned`, `ready_unplanned` | `{"count": N, "issues": [...]}`, the issues as `capcom show --json` describes them, capped at 15; one another worktree has [taken](../concepts/tree-locks.md#one-issue-one-worktree) carries `taken_by` |
| `doing` | the Issues in the `doing` category |
| `locks` | one object per held lock: `lock`, `worktree`, `holder`, `purpose`, `host`, `user`, `branch`, `since`, `heartbeat`, `stale`; then one per orphaned record, `lock` `free` with `"orphaned": true` |
| `worktree` | this worktree's Tree lock: `{"key": ..., "state": ..., "advice": ...}`, its key, its state (`free`, `held`, `stale`, `invalid` or `unreadable`) and `advice`, the `this worktree:` line of the text; left out when the lock section failed |
| `web_ui` | the URL of the web UI live for this worktree, the `web ui:` line of the text; left out when none is live |
| `board` | `{"hosting": ..., "joined": {"name": ..., "unread": N, "seen": ...}}`, the `board:` lines of the text: `hosting` the address of the board this worktree hosts, `joined` the join record's default name, its last-seen unread count and when it was seen; each left out when its record is absent, and `board` left out when both are |
| `broken_refs` | the Note Refs that do not resolve |
| `unshared_refs` | the Note Refs a clone lacks, in the shape of `broken_refs`; left out when there are none |
| `check_problems` | the number of problems `capcom check` finds |
| `agents_block` | `"missing"` when the block file holds no Managed block, the `agent guide:` line of the text; left out otherwise |

The Elsewhere entries sit in the envelope's top-level `elsewhere` array, as for every command.

`capcom prime --additional-context` prints the plain-text Briefing wrapped in one JSON object,
`{"additionalContext": "<text>"}`, the shape a GitHub Copilot `sessionStart` hook reads (see
[GitHub Copilot hooks](agent-setup.md#github-copilot-hooks)). It cannot be combined with `--json`.

## Next

- [Agent setup](agent-setup.md): run `prime` from Claude Code, Codex, apogee, GitHub Copilot,
  OMP and pi hooks.
- [The Managed block](managed-block.md): the standing instructions an agent reads beside the
  Briefing.
