---
title: agenteval agent reads stdin unbounded and uncancellable
status: open
type: bug
priority: 2
created: 2026-12-04T15:16:57Z
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`io.ReadAll(stdin)` in `cmd/agenteval/agent.go` (around line 218) has no size bound and no
deadline, and `cmd.Context()` — cancellable by the SIGTERM path (`cmd/agenteval/main.go` around
line 35) — is never observed. Started with a pipe or FIFO that never closes,
`agenteval agent` blocks forever before its first POST and ignores termination.

## Acceptance
- The read is bounded with `io.LimitReader` and performed under the request context so
  cancellation aborts it.
- A test feeds a never-closing pipe and asserts a bound or cancellation.
