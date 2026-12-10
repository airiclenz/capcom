---
title: The public package reports which Issues and Notes changed outside it
status: done
type: feature
priority: 3
deps: [public-read-api]
plan: 2026-12-10 - 00 - embed-as-datastore-plan
created: 2026-12-10T12:32:54Z
closed: 2026-12-10T17:04:06Z
reason: Store.Refresh reports outside changes; resolved by plan 2026-12-10 - 00 - embed-as-datastore-plan (archived b6e19cb)
---

A program that keeps a store open for a long time is not the only writer of its files: a
`git pull`, a merge or a hand edit changes them too. The index notices on its next refresh,
but the program does not learn what changed.

Let a refresh report the ids of the Issues and Notes added, changed (new etag) and removed
since the last refresh in the same process.

## Scope after ADR 0022

- `Refresh(ctx)` refreshes the index and returns the changes found since the previous call;
  the baseline is taken at Open, and the refresh every read makes finds changes too.
- The package's own writes are never reported.
- A close, a reopen or a reparent is a change; a rename is the old id removed plus the new id
  added.

## Why

The task manager pushes changes to its connected apps as events. Without this report it must
compare the whole store after every refresh itself.

## Acceptance

- A test edits one Issue file, adds one and removes one behind the package's back; the next
  refresh reports exactly those three ids with the right kind of change.
