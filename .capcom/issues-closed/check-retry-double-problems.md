---
title: check reports a problem twice when its load retries
status: done
type: task
priority: 3
plan: 2026-12-10 - 00 - concurrent-move-followups-plan
created: 2026-12-09T20:30:08Z
closed: 2026-12-10T22:11:05Z
reason: resolved by plan 2026-12-10 - 00 - concurrent-move-followups-plan (archived in 8e276db), item 3
---

When a store load retries because a node file went missing mid-read (`internal/tree/tree.go`,
`isGoneMet`), check's alias callback runs a second time for every file and records its problems
again (`internal/check/issues.go`, `internal/check/notes.go`, `internal/check/problem.go`). Running
`capcom check` while another session closes, reopens or removes an issue can print the same
problem twice, for example `bad.md:2 frontmatter invalid YAML…`, and a file moved during the
check leaves a problem behind at its old path. Nothing is hidden and the exit code is right; the
output is noisy and misleading.

## Acceptance

- A check whose load retried reports each problem once, and none at a path the retry no longer found.
- A test drives a retry during check and asserts the problem list.
