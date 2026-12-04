---
title: release dist --out containment guard misses a subdirectory target
status: done
type: bug
priority: 1
plan: 2026-12-04 - 00 - code-audit-fixes-plan
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:36:27Z
reason: "Resolved by plan 2026-12-04 - 00 - code-audit-fixes-plan item 1 (0e53e35): dist refuses an --out inside the source tree in both directions, default dist exempt"
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`isWithin(sourceDir, outDir)` in `cmd/release/dist.go` (around line 132) refuses only when the
out directory contains or equals the source tree. When `--out` points at a subdirectory of the
source tree (`--out docs`, or a mistyped `--out .git`) the check passes —
`filepath.Rel(outDir, sourceDir)` starts with `..` — and `os.RemoveAll(outDir)` (dist.go around
line 153) deletes that part of the checkout before any archive is written. A single mistyped
flag destroys untracked files, or `.git` itself, which git cannot restore.

## Acceptance
- The guard refuses a user-supplied out directory that lies within the source tree in both
  directions, exempting only the default `<src>/dist` explicitly.
- A test covers `--out` inside the source tree (subdirectory and `.git`) and the default.
