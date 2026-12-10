---
title: Decide the shape and stability promise of a public Go API
status: done
type: task
priority: 2
plan: 2026-12-10 - 00 - embed-as-datastore-plan
created: 2026-12-10T12:32:54Z
closed: 2026-12-10T17:04:06Z
reason: ADR 0022 recorded, child scopes updated; resolved by plan 2026-12-10 - 00 - embed-as-datastore-plan (archived b6e19cb)
---

capcom has no public Go API. Every package is under `internal/`, and the module root package
`capcom` only carries release metadata (`version.go`). Before code moves, decide what a
public API is, so that later changes do not break the programs that import it.

Questions the record must answer:

- The package path or paths (for example one facade package `github.com/airiclenz/capcom/store`,
  or several), and which `internal/` packages stay internal behind it.
- What it returns: typed values only, never rendered text; which of today's types
  (`issue.Issue`, `index.Entry`, `nodestore.Written`, `ops.CreateResult`) become public as they
  are and which get a stable copy.
- The stability promise: semantic versioning for the public package from v1, or an
  "experimental, may break in any minor release" label until then, and how a breaking change is
  announced in the CHANGELOG.
- How a library write treats the Tree lock (ADR 0005, ADR 0017): a program that is the only
  writer of its store needs no lock and no warning; a program sharing a worktree with agents
  does.
- How a library write treats the store format (ADR 0019): it must fail and name the format, as
  the CLI does, never raise it.
- Whether the program or capcom commits writes to git. ADR 0004 already keeps "capcom commits
  its own writes" open as a store setting; say whether the library needs it now.

## Why

A public API is a promise capcom cannot take back cheaply. The children of
`embed-as-datastore` build on this decision.

## Acceptance

- A decision record (Note under `decisions`) answers each question above.
- The other children of `embed-as-datastore` are updated where the record changes their scope.
