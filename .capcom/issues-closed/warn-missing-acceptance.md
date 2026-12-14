---
title: An issue body without an Acceptance section passes create, update and check silently
status: done
type: task
priority: 2
labels: [agent-ergonomics]
plan: 2026-12-14 - 00 - open-issues-plan
created: 2026-12-14T20:52:24Z
closed: 2026-12-14T22:19:44Z
reason: resolved by plan 2026-12-14 - 00 - open-issues-plan (archived in 00fd1ae), items 2-4
---

`capcom create` warns when an issue has no body (`emptyBodyWarning`, `internal/cli/create.go:27`), but not when the body has no `## Acceptance` section, and `capcom check` does not report one either. capcom's own agent guide says every issue body says how to tell it is done under `## Acceptance`.

Seen 2026-12-14 in a consuming repository: a small model filed eight issues through `capcom create --body` with a `## Rules` heading in place of `## Acceptance` and no `## Why`. Every write and `capcom check` passed silently; a review by a larger model caught it afterwards.

## Why

The Acceptance section is how an agent knows when an issue is done; an issue without one is closed on judgement, and a small model that files it gets no signal to fix it.

## Acceptance

- `capcom create` and `capcom update` warn, in the style of the no-body warning, when an open, non-standing issue's body has no `## Acceptance` heading, naming the flag or command that adds one
- `capcom check` lists such an issue as a `warning:` line that does not change the exit code
- Standing issues and closed issues are never warned about
- Tests cover a body with Acceptance (no warning), one with another heading instead (warning), and a standing issue (no warning)
