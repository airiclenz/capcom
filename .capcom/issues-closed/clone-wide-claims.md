---
title: Two worktrees can start the same Issue
status: done
type: feature
priority: 2
created: 2027-01-01T01:20:36Z
closed: 2027-01-01T01:35:50Z
reason: "start refuses an Issue another worktree's live Tree lock has as its purpose; ready and prime mark it, next and finish pass over it. Verified: lock, briefing, clidoc, store, cli and ui packages, go vet, and two independent checks with real worktrees and process races. Not verified: staticcheck, govulncheck, macOS, Windows."
---

Two worktrees of one clone can claim the same Issue. `capcom start <id>` checks only its own worktree's Tree lock, and the status change it writes is uncommitted, so the other worktree still sees the Issue as open and its `start` succeeds too. Two agents then do the same work. The Tree locks of all worktrees already sit together under the git common dir, each with the Issue id as its purpose, so the claim can be seen.

## Acceptance

- `capcom start <id>` fails `locked` (exit 3), writing nothing, while another worktree's live Tree lock has the Issue (its id or an alias) as its purpose; the error names that worktree and the holder.
- Two starts of one Issue at the same moment in two worktrees: exactly one succeeds.
- A stale lock in the other worktree does not refuse the start but gives a warning; an orphaned or released one does neither.
- Starting again in the worktree that holds the Issue still resumes.
- `capcom ready` and `capcom prime` mark a taken Issue in text and `--json`; `capcom next` and the next line of `capcom finish` pass over it.
- The manual, the CLI reference, the changelog and ADR 0005 say so.
