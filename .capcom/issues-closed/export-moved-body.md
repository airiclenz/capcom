---
title: export fails when an issue moves between roots during it
status: done
type: task
priority: 3
plan: 2026-12-10 - 00 - concurrent-move-followups-plan
created: 2026-12-09T20:30:08Z
closed: 2026-12-10T22:11:05Z
reason: resolved by plan 2026-12-10 - 00 - concurrent-move-followups-plan (archived in 8e276db), item 4
---

`capcom export` reads each issue body from the path the index names (`internal/export/issues.go`,
`readBody`). On a format 7 store, an issue another session closes or reopens during the export
has moved, and the read fails with `no such file or directory`, failing the export.

## Acceptance

- An export treats a body file gone since the index refresh as moved: it reads the issue from its other root, or leaves it out with a warning when it is in neither.
- A test removes or moves a file between the refresh and the read.
