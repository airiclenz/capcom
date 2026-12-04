---
title: agenteval never asserts the agent environment wiring
status: done
type: task
priority: 2
plan: 2026-12-04 - 00 - code-audit-fixes-plan
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:36:28Z
reason: "Resolved by plan 2026-12-04 - 00 - code-audit-fixes-plan item 6 (0e53e35): test asserts binDir leads PATH and AGENTEVAL_PROCESS_GROUPS names the ledger"
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
Nothing checks that `binDir` is *first* on `PATH`, or that `AGENTEVAL_PROCESS_GROUPS` names the
ledger file the sweep later reads (`cmd/agenteval/workspace.go` around lines 164-170). Scenario
tests reach the shim only indirectly, through the fake agent's by-name `capcom` calls. A
regression that appends instead of prefixes passes every test on a machine with no stray
`capcom` in `PATH`, and silently loses the eval's counts in CI.

## Acceptance
- One `runAgent` test whose agent script prints `$PATH` and `$AGENTEVAL_PROCESS_GROUPS`,
  asserting `binDir` leads `PATH` and the ledger variable names the swept file.
