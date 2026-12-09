---
title: Test agenteval reading issues from both roots
status: done
type: task
priority: 3
plan: 2026-12-09 - 01 - pre-release-fixes-plan
created: 2026-12-09T17:18:22Z
closed: 2026-12-09T18:04:15Z
reason: "Resolved by plan '2026-12-09 - 01 - pre-release-fixes-plan' item 1 (6a8bde9): checkMoveUnderParent tested across both issue roots"
---

The closed-issues-dir plan taught the eval harness to read issues from both `.capcom/issues/` and `.capcom/issues-closed/`: `loadIssues` (cmd/agenteval/store.go:33) and `checkMoveUnderParent` (cmd/agenteval/scenario_shape.go:126). Seeded eval stores are format 7 since commit 2af593e, and the reopen-with-reason scenario tests (cmd/agenteval/scenarios_test.go) already seed a closed issue in `issues-closed/` that `loadIssues` reads. No test covers `checkMoveUnderParent` finding the moved issue when the agent also closed it, so that it sits under `.capcom/issues-closed/<parent>/`, nor failing when a leftover copy sits in the other root.

## Why

A regression in the harness's two-root read would misjudge scenarios that close an issue, unnoticed.

## Acceptance

- A test asserts checkMoveUnderParent passes when invoice-pdf was moved under its parent and closed, so it sits under issues-closed/
- A test asserts checkMoveUnderParent fails when a copy of invoice-pdf is left at the top level of either root
