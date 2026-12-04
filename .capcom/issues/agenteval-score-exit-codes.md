---
title: agenteval scores every non-zero capcom exit as a failed call
status: done
type: bug
priority: 2
plan: 2026-12-04 - 00 - code-audit-fixes-plan
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:36:27Z
reason: "Resolved by plan 2026-12-04 - 00 - code-audit-fixes-plan item 4 (0e53e35): score no longer counts lock check exit 3 or next exit 4 as failed"
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md; independently verified):
Scoring in `cmd/agenteval/score.go` (around line 75) counts any non-zero capcom exit code as a
failed call. But exit 3 means *locked* for `capcom lock check` (`internal/cli/lock.go` around
line 138) and `CodeLocked` for `capcom start` on another session's issue — successful outcomes
for the agent that acted correctly, and `AGENTS.md` tells agents to run `lock check` before
editing. The `Failed` and `RepeatedFailures` columns overstate failure for good agent
behaviour. The pass/fail verdict itself is judged from repo state, so only report accuracy
suffers. Verification note: the "run threshold" half of the original claim was refuted (that
trigger is impossible via the shim); the lock-check mis-scoring was confirmed.

## Acceptance
- Scoring treats exit 3 from the lock-family commands as a success signal (or at minimum
  excludes it from failure counting and `RepeatedFailures`).
- A test scores a lock-check exit-3 outcome as not-failed.
