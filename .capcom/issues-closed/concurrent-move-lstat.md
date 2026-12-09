---
title: A command fails when another session moves an issue between roots while it loads the store
status: done
type: task
priority: 1
created: 2026-12-09T19:18:01Z
closed: 2026-12-09T20:44:21Z
reason: "Fixed in b36f987: loads retry and drop a gone file, the walk re-lists for a reopen and treats a linked pair as one node, mv/rm re-read moved dependents, check reports a stopped move. Stress green on main (run 48398440853). Follow-ups filed."
---

A capcom command that loads the store fails when another session closes or reopens an issue
while it runs. On a format 7 store, `close`, `finish` and `reopen` move the issue's file between
`.capcom/issues/` and `.capcom/issues-closed/`; a concurrent command lists a root, then Lstats a
file that has just moved, and exits 1 with:

    capcom: <worktree>/.capcom/issues/<id>.md: lstat <worktree>/.capcom/issues/<id>.md: no such file or directory

(some runs print the first path relative: `.capcom/issues/<id>.md: lstat ...`). Seen with
`capcom create`, the failing command in `TestStress_Worktrees`.

Shipped in v0.18.0. The Stress workflow has failed on every push since 3c766a6 (ubuntu and
macos) and passed on e942343; locally
`CAPCOM_STRESS_WORKERS=16 go test -tags stress -count=1 -run 'TestStress_Worktrees$' ./internal/cli`
fails 3 runs out of 3, while 4 workers pass. The tree walk (`internal/tree/walk.go`, leftOutFileOf)
and the index walk (`internal/index/walk.go`) already skip a file gone since its directory was
read, so the failing Lstat is elsewhere on the load path.

Before format 7 a file never vanished under a reader except by deletion, so every reader that
assumes a listed file is still there is suspect. A move made by `nodefile.MoveFileExclusive` (hard
link, then remove) also leaves the file in both roots for an instant, which a concurrent reader
may take for a duplicate id.

## Acceptance

- A command that loads the store treats an issue file that moved or vanished after its directory
  was read as not there (or found in its new root), and never fails for it.
- A unit test drives the failing read path with a file removed between the listing and the read.
- `CAPCOM_STRESS_WORKERS=16 go test -tags stress -count=1 -run 'TestStress_Worktrees$' ./internal/cli`
  passes three runs in a row, and the Stress workflow is green on main.
