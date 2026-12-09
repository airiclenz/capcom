---
title: apply names a dropped-comments warning at the old path for a file the batch never wrote directly
status: done
type: bug
priority: 3
plan: 2026-12-09 - 01 - pre-release-fixes-plan
created: 2026-12-09T17:18:22Z
closed: 2026-12-09T18:04:15Z
reason: "Closed as unreachable by plan '2026-12-09 - 01 - pre-release-fixes-plan' (6a8bde9): no apply op rewrites a file other than its own target and the only sync hook is on Notes, which never move"
---

`batchWarnings` in internal/cli/apply.go:279 builds `movedTo` only from each op result's own `Path`, and `warnDroppedCommentsAt` (internal/cli/node_edit.go:128) maps a dropped-comments path through it. A comment drop on a file the batch never wrote directly (a sync-hook rewrite, or a relocated child's note) that a later close in the same batch moves to `.capcom/issues-closed/` is still named at its old path, which no longer exists.

## Why

The warning sends the reader to a file that is not there.

## Acceptance

- A dropped-comments warning in capcom apply names every file at the path it has once the whole batch ran, including files the batch did not write directly
- A test covers a close that moves such a file after an earlier op dropped its comments
