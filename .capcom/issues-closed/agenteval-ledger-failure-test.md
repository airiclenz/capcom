---
title: agenteval runAgent ledger-creation failure path is untested
status: done
type: task
priority: 2
plan: 2026-12-04 - 00 - code-audit-fixes-plan
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:36:27Z
reason: "Resolved by plan 2026-12-04 - 00 - code-audit-fixes-plan item 6 (0e53e35): test asserts runAgent errors naming the ledger and never starts the agent"
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`runAgent` creates the process-group ledger itself (`cmd/agenteval/workspace.go` around lines
134-139, 160-162), but `runScenario` pre-creates its own call log and the workspace tests build
workspaces by hand with the field set, so nothing exercises the "cannot create the process
group ledger" return. A silent skip of the sweep would let agents outlive their workspace —
the failure this branch exists to surface.

## Acceptance
- A test points the ledger path at an impossible location and asserts `runAgent` errors naming
  the ledger, mirroring `agent_test.go`.
