---
title: A walk misses a reopen that creates the directory in the open root
status: done
type: task
priority: 3
plan: 2026-12-10 - 00 - concurrent-move-followups-plan
created: 2026-12-09T20:30:08Z
closed: 2026-12-10T22:11:05Z
reason: resolved by plan 2026-12-10 - 00 - concurrent-move-followups-plan (archived in 8e276db), item 1
---

The walk re-lists the earlier roots' copies of a directory to catch a reopen that lands between
the root listings (`gainsNodeFile`, `internal/tree/walk.go`), but only directories an earlier root
already held. If a reopen creates the directory in the open root (a closed parent `p` with no
`issues/p/` yet, child `c` reopened after `issues/` was listed and before `issues-closed/p` was),
the walk returns neither copy of `c` and reports no problem. A command run at that instant does
not see the issue. This predates the re-list, so it is not a regression; the Walk doc states the limit.

## Acceptance

- A walk that misses a child directory newly created in an earlier root starts over once, like a newly appeared node file.
- A test covers the reopen that creates the directory in the open root.
- The Walk doc no longer states the limit.
