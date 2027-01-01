---
title: "Before filing, starting or closing an issue: its body, claiming it, dependencies"
---

**The body.** An issue's body is self-contained: what is wrong or wanted, why, and how to tell it
is done under `## Acceptance`, readable without its plan. The plan says how and in what order, so
archiving a plan strands no issue. Never file a stub: `create` without a body warns.

**Starting work.** Start a session with `capcom next`: it prints the most urgent Ready issue in
full. `capcom ready` lists the rest.

**Claiming work.** `capcom start <id>` moves the issue to the first doing status and takes this
worktree's Tree lock with the issue id as its purpose, then prints the issue and the Lock token.
capcom keeps the token for the session in a token file, so running `capcom start <id>` again
resumes the lock after a restart or compaction and prints the token again.
`prime` lists the doing issues, so the next session sees who works on what. There is no assignee
key.

`start` refuses an issue that another worktree of the clone has started, while that worktree's Tree
lock is live (ADR 0005 amendment of 2027-01-01); `ready` and `prime` mark it `taken` and `next`
passes over it. The claim ends at `finish`, not at the merge: until the other branch is merged, read
the `elsewhere:` lines before you start.

**The lock is signalled, not enforced.** A capcom write while the Tree lock is held is never refused
(ADR 0017 and its amendment of 2026-11-22). The lock record names the holder process, the nearest
ancestor of the `start` or `acquire` that took it that is not a shell or a capcom shim: every write
made under it, of any issue or Note, stays silent and renews the heartbeat, so `lock touch` is
needed only when work outlasts the TTL without a capcom write, and `lock touch`, `release` and
`check` need no `--token` there. Any other session's write adds a warning naming the holder, the
purpose and the heartbeat age, ending "another session holds this worktree: the write landed, ask
the user before writing more"; only a write of the issue whose id is the lock's purpose stays silent
for it. To stay out of another session's way, run `capcom lock check` before a change and ask the
user when it exits 3, or when a write warns.

**Finishing work.** `capcom finish <id> --reason <text>` closes the issue, frees the Tree lock
through the token kept for the issue, deletes that kept token and names the Ready issue to work on
next; `--keep-lock` keeps the lock for more work under it, prints the token, and its next line
names `capcom start <next> --token <token>`, the start that resumes the lock for the next issue.

**Dependencies.**
- Record them with `capcom create --dep <id>` or `capcom dep add <id> <dep-id>`.
- Read them with `capcom dep list <id> --depth N` (deps and dependents, 0 prints every level),
  `capcom dep graph [id]` (a Mermaid flowchart, edges point dependency to dependent) and
  `capcom list --tree --depth N` (the parent and child outline).
- `capcom close <id>` ends its text with `now ready: a, b`, the issues this close made Ready.
- `capcom ready` ranks by priority, and a priority tie goes to the issue that unblocks more,
  shown as `-- unblocks N`.
