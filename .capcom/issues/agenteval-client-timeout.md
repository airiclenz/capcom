---
title: agenteval agent HTTP client has no timeout
status: open
type: bug
priority: 2
created: 2026-12-04T15:16:57Z
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`&http.Client{}` in `cmd/agenteval/agent.go` (around line 181) carries no `Timeout` and no
per-request deadline is set, so the only bound on a POST is the caller's context. Run directly,
as the documented example shows, against an OpenAI-compatible server that accepts the
connection then stalls — common under load with a local model — the process hangs indefinitely
with no output and no exit.

## Acceptance
- The client carries a timeout, or each post is wrapped in `context.WithTimeout`.
- A test points the client at a stalling server and asserts the run ends with an error.
