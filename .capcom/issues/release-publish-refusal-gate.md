---
title: release publish converges a tag step before honouring its own refusal
status: dropped
type: bug
priority: 1
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:07:50Z
reason: "Not a bug (triage 2026-12-04, HEAD 61220d8): runPublish prints the step table and returns 'refusing to publish ..., nothing was changed' on any refusal, unknown probes included, before run.converge (since a101b473); TestPublishRefusesBeforeChangingAnything covers it."
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`runPublish` in `cmd/release/publish.go` (around lines 141-142 and 315-325) collects `unknown`
probe results as refusals but still runs the tag step's convergence — pushing `main` and waiting
up to ten minutes for the CI-made tag — and only afterwards exits 1 on the refusal. The
dry-run branch applies the gate correctly; the real path does not. A `gh` authenticated for the
capcom repo but lacking tap read access (or any probe failing mid-run) triggers it: the run
pushes, burns ten minutes, then fails, against the promise that the verb "refuses before
changing anything".

## Acceptance
- The non-dry-run path prints the probe table and returns the refusal error before calling
  `run.converge`, reusing the dry-run branch's gate.
- A test drives a failing probe and asserts nothing is pushed.
