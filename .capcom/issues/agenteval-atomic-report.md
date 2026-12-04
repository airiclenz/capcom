---
title: agenteval truncates the report file before rendering it
status: done
type: bug
priority: 2
plan: 2026-12-04 - 00 - code-audit-fixes-plan
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:36:27Z
reason: "Resolved by plan 2026-12-04 - 00 - code-audit-fixes-plan item 5 (0e53e35): report written to a temp file and renamed into place; failed render leaves the old one"
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`writeReport` in `cmd/agenteval/run.go` (around lines 298-306) calls `os.Create` first, and a
`renderReport` or `io.WriteString` failure (full disk, ENOSPC mid-write) returns without
restoring the previous content. `--out eval.md` over an existing report on a full volume
destroys the last run's report and leaves a partial or empty file.

## Acceptance
- The report is rendered to a temp file in the same directory and `os.Rename`d into place.
- A test injects a render failure and asserts a pre-existing report is untouched.
