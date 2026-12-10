---
title: check.Heal partial-failure result is untested
status: open
type: task
priority: 3
labels: [tests]
plan: 2026-12-10 - 00 - audit-2026-12-10-fixes-plan
created: 2026-12-10T22:29:39Z
---

When Relocate fails partway, Heal (`internal/check/issues.go:52-55`) is documented to return
the moves already made together with the failure. No test makes Relocate fail, so callers that
report what already moved rely on an unpinned contract.

## Acceptance
- A test makes a later Relocate fail (an unwritable target root, or a colliding destination) and asserts that Heal returns the earlier moves together with a non-nil error.
