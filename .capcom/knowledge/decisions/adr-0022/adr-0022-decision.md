---
title: "ADR 0022 decision: one facade package with its own types, experimental until a v1; writes through ops with an optional etag and author, the lock check opt-in, the program commits"
---

capcom had no public Go API: every package sat under `internal/`, which Go forbids other modules to
import, and the module root package carried only release metadata. The first program to embed
capcom is a long-running service that keeps a person's tasks in a capcom store
(`embed-as-datastore`): it opens a store at a path, serves several clients at once and names who
made each change. A public API is a promise capcom cannot take back cheaply, so its shape was
decided before code moved.

**One package.** `github.com/airiclenz/capcom/store` is the only importable package. Every other
package stays under `internal/`, so capcom can keep reshaping them. `cmd/capcom` never imports the
facade: the CLI and the facade are two front ends over the same internal packages.

**Its own types.** The facade defines its own types and converts internal values into them; no
exported signature names an `internal/` type. `issue.Issue`, `index.Entry`, `nodestore.Written` and
`ops.CreateResult` each get a facade copy, and none becomes public as it is. It returns typed
values, never rendered text: what the CLI prints is the CLI's business. Errors are typed as well:
sentinels such as `ErrNotStoreRoot`, `ErrFormatTooNew`, `ErrNotFound` and `ErrConflict` for
`errors.Is`, and structured errors such as `*ConflictError` for `errors.As`.

**Stability.** The package is experimental until a v1 the user names: any release before it may
break it. Every break is a CHANGELOG entry starting `Go API (breaking):`, so a program learns what
to change before it upgrades. Semantic versioning of the package starts at that v1.

**One write path.** The writes still made in `internal/cli` (related links, moving, renaming and
removing an Issue, the Note writes) move into `internal/ops`, and the CLI and the facade both call
ops (ADR 0012), so the two cannot drift. Every write takes an optional if-match etag, and a stale
one fails with a conflict error. A write that records an author, a Log entry or a reopen, takes an
optional one; a blank author keeps today's lookup (`GIT_AUTHOR_NAME`, then `git config user.name`,
then `USER`). The CLI gets no `--author` flag. A batch is a list of typed ops matching
`capcom apply`'s (create, update, dep add, close and log), written all or none.

**The Tree lock.** A facade write checks no Tree lock by default: a program that is the only writer
of its store needs neither a lock nor a warning. The Open option `WithLockCheck()` makes every
write result carry the warning ADR 0017 defines, as data, with its silent cases unchanged, for a
program that shares a worktree with agents. The facade never takes, renews or breaks a lock, and a
lock never refuses its write (ADR 0017).

**The store format.** Open refuses a store newer than the binary understands, with
`ErrFormatTooNew` (ADR 0009). A write carrying a key line the store's format does not admit returns
the CLI's format refusal, `*store.FormatError`, which names the key, the format it needs and
`capcom upgrade`, as a typed error. The facade never raises the format and has no `Upgrade`: only
`capcom upgrade` raises it (ADR 0019).

**Git.** The library writes files only, and the program commits them when it chooses. ADR 0004
keeps "whether capcom commits its own writes" open as a setting of a later central store; it stays
open, since the library does not need it. A process that opened a store through the facade runs
its git subprocesses without git's location variables (`GIT_DIR`, `GIT_WORK_TREE`,
`GIT_INDEX_FILE` and the like), so a program started where they are set, under a git hook for
example, cannot point capcom at another repository. The CLI's git environment is unchanged.

**Opening a store.** `Open(ctx, root)` takes the exact working tree root holding `.capcom/` and
refuses any other path with `ErrNotStoreRoot`; it never walks up, and nothing depends on the
process's working directory, so a program can hold several stores open at once. `Init(ctx, root)`
creates a bare store under the same exact-root rule: no hooks, no AGENTS.md, no `.gitattributes`
lines and no seeded Notes. A facade Note write never touches AGENTS.md either.

**Reads and outside changes.** Every read refreshes the index first, so a hand edit, a merge or a
`git pull` is seen by the next read without a call. `Refresh(ctx)` refreshes and returns the
Issues and Notes added, changed and removed outside the facade since the previous call. The
baseline is taken at Open; the facade's own writes are never reported; a close, a reopen or a
reparent counts as changed, and a rename as removed plus added.

**Concurrency.** Every public call takes a `context.Context`, honoured while it waits for the
store and between steps. One in-process mutex per working tree root, shared by every handle of that
root, serialises the calls on it, so every method is safe from many goroutines. There is no
cross-process lock: a CLI process writing the same store keeps today's guarantees, the if-match
etag check among them.

**Scale.** The facade is measured at 10,000 Issues, 9,000 of them closed, and 300 Notes on a
Raspberry Pi 5, against these budgets: a cold index build within 10 s, a warm refresh within
300 ms, `ready`, `show` and `search` within 200 ms, `create` and `close` within 300 ms. An operation
over its budget is filed as an Issue.

An Issue's extension map, which the facade reads and sets, has its own decision record.
