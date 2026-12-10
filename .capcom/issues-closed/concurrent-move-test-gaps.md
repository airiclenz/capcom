---
title: Pin the untested paths of the concurrent-move fix
status: done
type: task
priority: 4
plan: 2026-12-10 - 00 - concurrent-move-followups-plan
created: 2026-12-09T20:30:08Z
closed: 2026-12-10T22:11:05Z
reason: resolved by plan 2026-12-10 - 00 - concurrent-move-followups-plan (archived in 8e276db), item 2
---

Two code paths from `concurrent-move-lstat` have no test that fails without them:

- `internal/nodestore/refs.go` (`removal.rewritten = rewrite.Path`, in planRefDrop): reverting it to `other.Path` passes every nodestore test, although it feeds `removalPaths`.
- The load retry is pinned only by `TestLoad_TwoRoots_FileMovedBetweenTheWalkAndItsRead`; `TestLoad_TwoRoots_FileGoneFromTheOldRootBeforeItsRead_IsFoundInTheNewRoot` passes with the retry removed.

Also two doc texts assume two roots, although a hard link within one root is a linked copy too:
the Heal doc ("in the other root") and `linkedNameMessage` in `internal/check/problem.go` ("remove
the name in the root its status does not belong in").

## Acceptance

- Each path above has a test that fails when it is reverted.
- The two texts are right for a linked pair within one root.
