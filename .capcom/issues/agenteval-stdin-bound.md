---
title: agenteval agent reads stdin unbounded and uncancellable
status: dropped
type: bug
priority: 2
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:07:51Z
reason: "Declined (triage 2026-12-04): under the harness stdin is a strings.Reader os/exec copies and closes, so the read always ends; by hand, waiting for EOF is normal filter behaviour and a second signal kills the process (context.AfterFunc restores default handling)."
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
