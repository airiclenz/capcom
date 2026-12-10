---
title: Export of an unparseable issue file is untested
status: done
type: task
priority: 3
labels: [tests]
plan: 2026-12-10 - 00 - audit-2026-12-10-fixes-plan
created: 2026-12-10T22:29:39Z
closed: 2026-12-10T23:08:55Z
reason: Resolved by plan 2026-12-10 - 00 - audit-2026-12-10-fixes-plan (archived in 30f324c)
---

`readBody` (`internal/export/issues.go:259`) returns the findings text in place of the body
when an issue file no longer parses, so one hand-broken or merge-conflicted file still exports.
`export_test.go` covers only moved and gone files. A regression would either abort the whole
export or publish an empty page for the broken issue.

## Acceptance
- A test adds an issue with invalid frontmatter (for example an unknown key) to the fixture store, runs `WriteHTML`, and asserts that it succeeds, the issue's page exists, and the page text holds the finding message with its file line.
