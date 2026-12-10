---
title: check.Heal exclusions are untested
status: open
type: task
priority: 3
labels: [tests]
plan: 2026-12-10 - 00 - audit-2026-12-10-fixes-plan
created: 2026-12-10T22:29:39Z
---

Heal (`internal/check/issues.go:31`), the one step in package `check` that moves files,
promises to leave three kinds of issue alone: one that does not parse, one whose status the
config does not declare, and one below a directory without its node file. The tests cover a
duplicate id in both roots, a stopped move and a store below the closed-root format, but none
of these three exclusions.

A regression in the `isLinked`/Relocate guard would move the file of a broken issue to the
wrong root, and nobody would notice.

## Acceptance
- A case in the `TestHeal_NothingToMove_MovesNothing` table (or `TestHeal_UnreadableOrUndeclaredIssue_MovesNothing`) puts an unparseable issue (`badYAMLIssue`), an undeclared-status issue and an issue below a directory without its node file in the wrong root, and asserts that Heal makes no move and each file stays where it is.
