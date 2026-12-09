---
title: A relocation does not report the Notes it could not check or an emptied directory it left
status: done
type: bug
priority: 3
plan: 2026-12-09 - 01 - pre-release-fixes-plan
created: 2026-12-09T17:18:22Z
closed: 2026-12-09T18:04:15Z
reason: "Resolved by plan '2026-12-09 - 01 - pre-release-fixes-plan' items 2-3 (6a8bde9): relocations now warn of unchecked Notes and emptied directories not removed, with tests"
---

When a write moves an issue between `.capcom/issues/` and `.capcom/issues-closed/`, `Kind.relocate` (internal/nodestore/edit.go:191) rewrites the file references of the Notes that point at the old path. A Note it cannot check is left as it is, and `removeEmptiedDirs` (called at internal/nodestore/edit.go:227) removes the emptied old directories best effort. Neither is reported: `Written` (internal/nodestore/kind.go:82) has no field for the Notes it could not check, and a directory it failed to remove is left in place silently.

## Why

A Note left pointing at the old path, or an empty directory left behind, goes unnoticed until `capcom check` or a reader trips over it.

## Acceptance

- A relocation that leaves a Note unchecked names that Note in the command's warnings
- A relocation that fails to remove an emptied directory names the directory in the command's warnings
- Tests cover both warnings
