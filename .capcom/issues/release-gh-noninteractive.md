---
title: release gh() probes can prompt interactively
status: dropped
type: bug
priority: 1
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:07:50Z
reason: "Not a bug (triage 2026-12-04, HEAD 61220d8): execRunner leaves stdin nil (/dev/null) and captures stdout, so gh sees no terminal; unauthenticated gh api / gh pr list exit 4 with 'please run: gh auth login' and never prompt (checked with gh 2.46.0, also under a pty)."
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`cmd/release/smoke.go` (around line 26) documents that release verbs never prompt, and
`execRepo` honours this for remote calls through `nonInteractiveEnv` (`cmd/release/repo.go`
around lines 139-141). On the channel side `nonInteractiveEnv` is applied only in
`viewerOpenPulls` and `PublishFile`; the shared `gh()` helper (`cmd/release/channelrepos.go`
around line 88) that runs `gh api` and `gh pr list` — used by `Exists`, `ReadFile`,
`ListDirs`, `searchPulls` and the probes `status`, `publish` and `smoke` run first — passes a
nil environment. Running `release publish` or `release status` in a terminal without `gh` auth
hangs on GitHub's interactive login prompt instead of failing.

## Acceptance
- The `gh()` helper passes `nonInteractiveEnv` the way `execRepo` does.
- A test asserts the helper's environment blocks `gh` prompting.
