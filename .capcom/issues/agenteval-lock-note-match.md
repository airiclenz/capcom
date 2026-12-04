---
title: agenteval lock-note check passes a log entry that denies it
status: open
type: bug
priority: 2
created: 2026-12-04T15:16:57Z
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`checkFindLockNote` in `cmd/agenteval/scenario_find.go` (around line 92) passes when any `Log`
entry merely contains the substring `tree-lock`; an entry saying "tree-lock is unnecessary"
passes. This false pass overstates measured capability.

## Acceptance
- The check matches a recorded id reference the way capcom renders log id mentions (whole-word
  or bracketed id), not a bare substring.
- Table cases cover a denying entry (fails) and a genuine reference (passes).
