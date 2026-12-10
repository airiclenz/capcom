---
title: A public package opens or creates a store at a path and reads Issues and Notes
status: done
type: feature
priority: 2
deps: [public-api-decision]
plan: 2026-12-10 - 00 - embed-as-datastore-plan
created: 2026-12-10T12:32:54Z
closed: 2026-12-10T17:04:06Z
reason: store package Open/Init and typed reads with example; resolved by plan 2026-12-10 - 00 - embed-as-datastore-plan (archived b6e19cb)
---

A Go program outside this module cannot read a capcom store today. `store.Open(cwd)` and
`store.Init(cwd)` (`internal/store/store.go`) find the store from a directory, and the index,
the tree and the briefing are all internal.

The public package must let a program:

- open the store of a given working tree root, with no dependence on the process's working
  directory, and hold several stores open at once;
- create a store there, like `capcom init` without any agent hooks or AGENTS.md handling;
- read what the CLI reads: one Issue or Note with its etag, the Issue tree, `ready`, `next`,
  dependencies and dependents, search over Issues and Notes, the Knowledge tree, the config
  (statuses with their categories, types);
- resolve a name as the CLI does (id, alias, prefix), check that a text is a valid id, and ask
  whether an id or alias is already taken anywhere in the tree, closed Issues included. capcom
  never generates ids (ADR 0002), so a program that creates Issues for a person must invent
  them and needs this check.

## Scope after ADR 0022

- One package, `github.com/airiclenz/capcom/store`, with its own types: no exported signature
  names an `internal/` type, and it is experimental until a v1 the user names.
- `Open(ctx, root)` takes the exact working tree root holding `.capcom/` and refuses any other
  path; it never walks up. `Init(ctx, root)` follows the same rule and writes a bare store: no
  hooks, AGENTS.md, `.gitattributes` lines or seeded Notes.
- Every read refreshes the index first, so a change made outside the package is seen by the
  next read.
- Every call takes a `context.Context`.

## Why

Reading is the first half of using capcom as a datastore, and the smaller one: ADR 0012 notes
that reads already go straight to `index`, `briefing`, `tree` and `issue`.

## Acceptance

- A test in a separate Go module (or an external `_test` package that imports only the public
  path) creates a store in a temp git repository, reads an Issue, a Note, `ready` and a search
  result, and checks an id for being taken.
- The public package's doc comment shows a complete open-and-read example.
