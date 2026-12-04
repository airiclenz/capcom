---
title: agenteval judge sinks a whole task on one unparseable file
status: done
type: bug
priority: 2
plan: 2026-12-04 - 00 - code-audit-fixes-plan
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:36:28Z
reason: "Resolved by plan 2026-12-04 - 00 - code-audit-fixes-plan item 8 (0e53e35): a corrupt bad.md beside a correct result fails the check with a verdict naming it"
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`loadIssues` in `cmd/agenteval/store.go` (around line 31) fails the entire load when any file
does not parse, and no test leaves a malformed issue or Note behind (`scenarios_test.go` covers
the empty, unreadable-store and happy paths). The model under test is exactly the party that
may write a broken YAML header, and every scenario check depends on this loader — a judge that
errors out instead of naming the offending file misgrades every task.

## Acceptance
- A scenario where the fake agent writes garbage frontmatter asserts the check fails with a
  verdict naming the file, plus one case where a corrupt file sits beside an otherwise correct
  result.
