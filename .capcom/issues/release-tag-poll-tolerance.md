---
title: release tag wait aborts on the first transient probe error
status: open
type: bug
priority: 2
plan: 2026-12-04 - 00 - code-audit-fixes-plan
created: 2026-12-04T15:16:57Z
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`waitForTag` in `cmd/release/tag.go` (around lines 79-82) returns immediately on the first
error from `RemoteHasTag`, although the loop's purpose is to poll for minutes while the
tag-on-version-bump workflow runs. One brief network drop or `git ls-remote` hiccup inside the
poll window fails the tag step and ends the publish run, even though the tag appears seconds
later.

## Acceptance
- A probe error is treated as "not there yet" and polling continues until `tagTimeout` expires;
  consecutive failures are tracked so a persistent error still surfaces.
- A test injects a transient error followed by success and asserts the poll survives.
