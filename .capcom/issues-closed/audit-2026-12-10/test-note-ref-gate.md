---
title: Note Ref git-directory gate and Unresolved refs are untested
status: done
type: task
priority: 3
labels: [tests]
plan: 2026-12-10 - 00 - audit-2026-12-10-fixes-plan
created: 2026-12-10T22:29:39Z
closed: 2026-12-10T23:08:55Z
reason: Resolved by plan 2026-12-10 - 00 - audit-2026-12-10-fixes-plan (archived in 30f324c)
---

`checkNewRefs` (`internal/ops/notes.go:319-334`) is the only gate keeping a Ref inside the git
directory (`*GitDirRefError`) out of a Note, and the only source of the `Unresolved` findings
that `capcom check` later fails on. No ops or stage test mentions `GitDirRefError`,
`IsInGitDir` or `Unresolved`; only the wrong-form refusal is covered. A regression would let a
clone-breaking Ref such as `.git/config#x` be written, or drop the warning for refs that do not
resolve or are git-ignored, with no failing test.

## Acceptance
- `Notes.Add` with a `.git/...` Ref returns `*GitDirRefError` and writes nothing.
- `Notes.Update` adding a `.git/...` Ref returns a `*ChangeError` wrapping `*GitDirRefError` and leaves the file unchanged.
- A Ref to a missing path and a Ref to a git-ignored path come back in `NoteWritten.Unresolved` while the Note is still written.
- A Ref added and removed in the same update is not reported.
