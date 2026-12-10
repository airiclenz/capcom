---
title: The public package runs every Issue and Note write with an etag check
status: done
type: feature
priority: 2
deps: [public-read-api, explicit-log-author]
plan: 2026-12-10 - 00 - embed-as-datastore-plan
created: 2026-12-10T12:32:54Z
closed: 2026-12-10T17:04:06Z
reason: store package Issue and Note writes with etag check and Apply batch; resolved by plan 2026-12-10 - 00 - embed-as-datastore-plan (archived b6e19cb)
---

Make the writes of `internal/ops` (ADR 0012) reachable from the public package: create,
update (title, body, status, type, priority, labels, plan, standing), claim, close, reopen,
append a Log entry, add and remove a dependency, add and remove a Related link, rename and
move, remove; and the Note writes (add, update, move, retire, remove). Each write takes an
optional if-match etag and an optional author (`explicit-log-author`) and returns a typed
result: the new etag, and for a close the Issues it made Ready.

A batch of Issue writes, all or none, as `capcom apply` runs it, is part of the API: a person
or an assistant often changes several tasks in one step.

## Scope after ADR 0022

- The writes still made in `internal/cli` (related links, moving, renaming and removing an
  Issue, the Note writes) move into `internal/ops` first; the CLI and the package both call ops.
- A batch takes typed ops matching `capcom apply`'s: create, update, dep add, close and log.
- The Tree lock check is off by default; the Open option `WithLockCheck()` makes every write
  result carry ADR 0017's warning as data.
- A write carrying a key the store's format does not admit returns the format refusal as a
  typed error; the package never raises the format.
- The package writes files only and the program commits them; its Note writes never touch
  AGENTS.md.

## Why

The task manager writes every change through capcom. With the CLI as the only way in, each
change is a process start and a parse of the JSON envelope, and the binary's version must
match the program's.

## Acceptance

- An external test creates, updates, closes and reopens an Issue, appends a Log entry with a
  named author, adds a Note, and runs a batch that fails half-way and writes nothing.
- A write with a stale etag fails with a conflict error the caller can test for with
  `errors.Is` or `errors.As`.
- The CLI calls the same functions, so the two cannot drift.
