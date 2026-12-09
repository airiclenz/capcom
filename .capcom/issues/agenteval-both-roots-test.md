---
title: Test agenteval reading issues from both roots
status: open
type: task
priority: 3
created: 2026-12-09T17:18:22Z
---

The closed-issues-dir plan taught the eval harness to read issues from both `.capcom/issues/` and `.capcom/issues-closed/`: `loadIssues` (cmd/agenteval/store.go:33) and `checkMoveUnderParent` (cmd/agenteval/scenario_shape.go:126). No test covers either reading a closed issue from `issues-closed/`, because the seeded eval stores stay at store format 6 until the fixture store is raised to format 7.

## Why

A regression in the harness's two-root read would misjudge scenarios that close an issue, unnoticed.

## Acceptance

- A test seeds a format-7 store with a closed issue in issues-closed/ and asserts loadIssues returns it
- A test asserts checkMoveUnderParent finds a moved issue that sits in issues-closed/
