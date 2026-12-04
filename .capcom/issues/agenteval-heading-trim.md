---
title: agenteval shape check fails an indented heading
status: open
type: bug
priority: 2
created: 2026-12-04T15:16:57Z
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`hasHeading` in `cmd/agenteval/scenario_shape.go` (around lines 16-23) trims only trailing
whitespace (`strings.TrimRight(line, " \t\r\n")`), so `"  ## Acceptance"` does not match and
`checkFileWithDep` false-fails an agent that indents a heading inside a list or fenced block.
The eval understates model capability on a reasonable formatting choice.

## Acceptance
- `hasHeading` compares `strings.TrimSpace(line)` against the heading, comment updated to match.
- A table case covers an indented heading.
