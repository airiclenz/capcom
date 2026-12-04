---
title: agenteval shape check fails an indented heading
status: dropped
type: bug
priority: 2
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:07:50Z
reason: "Not a bug (triage 2026-12-04, HEAD 61220d8): capcom's own issue.Sections/headingLevel only count a '#' in column 0, so an indented heading is not an Acceptance section to capcom either; the filed TrimSpace fix would make the judge looser than capcom and accept a 4-space code-block line."
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`hasHeading` in `cmd/agenteval/scenario_shape.go` (around lines 16-23) trims only trailing
whitespace (`strings.TrimRight(line, " \t\r\n")`), so `"  ## Acceptance"` does not match and
`checkFileWithDep` false-fails an agent that indents a heading inside a list or fenced block.
The eval understates model capability on a reasonable formatting choice.

## Acceptance
- `hasHeading` compares `strings.TrimSpace(line)` against the heading, comment updated to match.
- A table case covers an indented heading.
