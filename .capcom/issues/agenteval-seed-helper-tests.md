---
title: agenteval seed-helper mode and installShim have no direct tests
status: done
type: task
priority: 2
plan: 2026-12-04 - 00 - code-audit-fixes-plan
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:36:28Z
reason: "Resolved by plan 2026-12-04 - 00 - code-audit-fixes-plan item 7 (0e53e35): runSeedHelper exits tested directly (child exit passes through per its contract; signal gives 1) and installShim"
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`runSeedHelper` (`cmd/agenteval/workspace.go` around line 246) — the mode that seeds every
task's workspace and anchors the lock holder — has no test: its three documented failure cases
(no `<capcom>` argument, unreadable capcom path, non-zero child exit) are asserted nowhere, and
`workspace_unix_test.go`'s lock-holder-ancestry test reaches the code only through
`prepareWorkspace`. No test calls `installShim` either. A break here silently changes which
process owns a seeded lock, the invariant the resume-lost-token scenario exists to judge; a
shim installed without its exec bits fails the same way, far from its cause.

## Acceptance
- `runSeedHelper` is called directly with (a) only the helper argument, (b) a nonexistent
  capcom path, (c) a child exiting 5, each asserting exit 1 with a stderr line naming the
  problem, plus exit-code pass-through on success.
- A test asserts `installShim` copies with the shim's exec bits (and the `.exe` rule on
  Windows builds where applicable).
