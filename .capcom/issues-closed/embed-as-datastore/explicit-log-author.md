---
title: A write can name its author instead of the one git would record
status: done
type: feature
priority: 2
plan: 2026-12-10 - 00 - embed-as-datastore-plan
created: 2026-12-10T12:32:54Z
closed: 2026-12-10T17:04:06Z
reason: ops AppendLog and Reopen take an optional author; resolved by plan 2026-12-10 - 00 - embed-as-datastore-plan (archived b6e19cb)
---

`ops.AppendLog` (`internal/ops/ops.go`) attributes every Log entry to `gitx.AuthorName`:
`GIT_AUTHOR_NAME`, then `git config user.name`, then `USER`. These are settings of the whole
process. A server that writes for different actors (the owner from the desktop app, an AI
assistant acting for the owner, later perhaps a second person) cannot name the actor per
write.

Let the caller pass the author of a write. Without one, capcom keeps today's lookup. The same
goes for any other place that records an author.

## Scope after ADR 0022

- The CLI gets no `--author` flag: only `internal/ops` and the public package take an author.
- The author is optional on every write that records one (a Log entry, a reopen); a blank one
  keeps today's lookup.

## Why

The task manager keeps "who acted" explicit in every operation, so that the history shows
which changes the assistant made and which the person made.

## Acceptance

- `ops` takes an optional author on every write that records one, and the Log entry carries it.
- The CLI is unchanged unless the decision in `public-api-decision` adds a flag such as
  `--author`.
- Tests cover a write with an author and one without.
