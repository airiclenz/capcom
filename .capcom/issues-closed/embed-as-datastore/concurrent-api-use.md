---
title: The public package is safe to use from several goroutines in one process
status: done
type: feature
priority: 2
deps: [public-write-api]
plan: 2026-12-10 - 00 - embed-as-datastore-plan
created: 2026-12-10T12:32:54Z
closed: 2026-12-10T17:04:06Z
reason: per-root mutex, concurrency doc and -race test; resolved by plan 2026-12-10 - 00 - embed-as-datastore-plan (archived b6e19cb)
---

capcom runs today as one short-lived process per command. A server keeps a store open for
days and handles requests from several clients at the same time, so reads and writes on one
store run in parallel goroutines.

State which parts of the public package are safe for concurrent use, make the write path
safe for it, and keep the SQLite index consistent when two goroutines refresh it at once.
Two writes to the same Issue must not both succeed when both name the same if-match etag.

## Scope after ADR 0022

- One in-process mutex per working tree root, shared by every handle of that root, serialises
  the package's calls on it; every `*Store` method is safe from many goroutines.
- No cross-process lock: a CLI process writing the same store keeps today's guarantees.
- Every call takes a `context.Context`, honoured while it waits for the mutex.

## Why

A person edits a task on the phone while the assistant updates the same list on the hub.
Wrong answers here lose data silently.

## Acceptance

- The package doc says what is safe for concurrent use.
- A test runs parallel reads and writes on one store under `-race` and finds no race and no
  lost write; two writes with the same etag end in one success and one conflict.
