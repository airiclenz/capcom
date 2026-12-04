---
title: agenteval re-opens the store for every load during judging
status: open
type: task
priority: 3
created: 2026-12-04T15:16:57Z
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md) — flagged as a candidate
for an architecture pass, not a local fix; discuss the design before patching:
`loadIssues`, `loadNotes` and `loadConfigAndIssues` in `cmd/agenteval/store.go` (around lines
30, 52) each call `store.Open(repo)` and discard the opened store; the check functions call the
loaders back to back on the same path (`cmd/agenteval/scenario.go` around line 165), so each
rediscovers the git dir and re-reads the config. No opened store is shared across one task's
judging, and no single object owns "the store under test" — the seam a future check would need.

## Acceptance
- One `*store.Store` is threaded through the check path instead of re-opening per load, with no
  behavioural change to any scenario verdict.
