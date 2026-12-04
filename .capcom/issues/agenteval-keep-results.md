---
title: agenteval discards completed task results on the first failure
status: dropped
type: bug
priority: 1
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:07:51Z
reason: "Declined (triage 2026-12-04): dropping the report on the first task error is the documented contract (run.go, docs/agent-eval.md); rows are only lost when a later seed fails, and the filed fix would break the signal no-report behaviour (TestMainSignal_StopsTheAgentAndWritesNoReport)."
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`runRun` in `cmd/agenteval/run.go` (around lines 164-169) returns on the first `runTask` error
before `writeReport`, so scenarios that already ran and passed are lost and the run produces no
markdown — only transcripts. A seeding bug in the build under test (a failing `create` or
`know update --body-append`) destroys a whole evaluation run's results.

## Acceptance
- `runRun` records the error, breaks out of the loop, writes the report for the tasks that did
  run, then returns the error.
- A test fails the second task and asserts the report contains the first task's result.
