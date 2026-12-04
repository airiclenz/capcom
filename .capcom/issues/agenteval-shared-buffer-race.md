---
title: agenteval stdout and stderr share one unsynchronised buffer
status: dropped
type: bug
priority: 0
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:07:50Z
reason: "Not a bug (triage 2026-12-04, HEAD 61220d8): os/exec gives a child one pipe and one copy goroutine when Stdout and Stderr are the same comparable writer (exec.go Stdout doc, childStderr), and awaitGoroutines waits for it before output.String(); a -race probe of 20x4000 interleaved lines found no race and no loss. Splitting the buffer would lose the documented combined-output interleaving."
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md, the only High finding):
`runShellCommand` in `cmd/agenteval/agent.go` (around line 334, wired at :365) assigns both
`process.Stdout` and `process.Stderr` to the same `*cappedBuffer`. Because it is not an
`*os.File`, `os/exec` gives each stream its own pipe and copy goroutine, and `bytes.Buffer` has
no internal lock — the two goroutines call `Write` concurrently. Any ordinary command writing to
both streams (`sh -c 'echo out; echo err >&2'`, build tools, git) races: output can be torn or
lost, or the loop panics mid-run, and the harness then feeds the model corrupted tool output.
The race-enabled test run reported nothing, so no test reliably reaches the interleaving.

## Acceptance
- `cmd/agenteval/agent.go` guards the shared capped buffer's `Write`/`String` with a mutex, or
  gives each stream its own buffer and joins them under the combined cap.
- A regression test drives one command writing to both streams under `-race` without a data race.
