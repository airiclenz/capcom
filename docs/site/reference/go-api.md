---
title: "Go API"
description: "The experimental Go package github.com/airiclenz/capcom/store, which lets another Go program use a capcom store as its datastore: opening and creating a store, reads, writes, batches, the report of outside changes, errors and concurrency."
sidebar: { order: 6 }
---

A Go program can use a capcom store as its own datastore through one package,
`github.com/airiclenz/capcom/store`. It opens the store of a git working tree, reads its Issues and
Notes as typed values and writes them through the same write path as the `capcom` command, without
running the command. Everything else in the module is internal; the package defines its own types
and never returns rendered text
([ADR 0022](../../../.capcom/knowledge/decisions/adr-0022.md)).

```console
$ go get github.com/airiclenz/capcom/store
```

The full reference of every type and method is the package's Go documentation
(`go doc github.com/airiclenz/capcom/store`); this page explains how the parts fit together.

## Stability

**The package is experimental.** Its API may change in any release until a v1 is announced. Every
breaking change is listed in the CHANGELOG under an entry that starts `Go API (breaking):`, so a
search of the CHANGELOG for that text lists everything to check before you upgrade capcom in your
`go.mod`. See [Compatibility](compatibility.md#what-may-change-in-any-release).

The store files the package writes are the ones the `capcom` command writes, and the promises
about them in [Compatibility](compatibility.md#store-files) hold for both.

## Opening a store

`store.Open(ctx, root)` opens the store whose working tree root is `root`, and `store.Init(ctx,
root)` creates one there first. `Close` releases the handle.

- **`root` is the exact working tree root** that holds `.capcom/`. Open never walks up from a
  directory below it: a subdirectory, a path outside git or a root without a store fails with
  `ErrNotStoreRoot`. A store at a newer store format than this capcom reads fails with
  `ErrFormatTooNew`.
- **Init writes a bare store**: `.capcom/` with `config.yaml` at the newest store format,
  `issues/` and `knowledge/`. It writes only what is missing, so on an existing store it writes
  nothing, and it installs no git hooks, agent guides, gitattributes or seed Notes. For those, run
  [`capcom init`](cli/capcom_init.md) and [`capcom agents`](cli/capcom_agents.md) instead.
- **The package writes files and never commits them.** When and what to commit is your program's
  decision.
- **Git location variables are ignored.** Once a program has opened or created a store, the git
  commands the package runs drop the location variables the program inherited, such as `GIT_DIR`
  and `GIT_WORK_TREE`, so git finds the repository from `root`.
- **The Tree lock is not consulted** unless the handle was opened with `store.WithLockCheck()`.
  Then every write result carries the [Tree lock](../concepts/tree-locks.md)'s warning as data, a
  `*LockWarning`, while another session holds the lock. The lock is signalled, not enforced: the
  write has landed all the same.

```go
ctx := context.Background()
handle, err := store.Open(ctx, "/path/to/repo", store.WithLockCheck())
if err != nil {
	return err
}
defer handle.Close()

result, err := handle.Create(ctx, store.NewIssue{
	ID:    "book-flights",
	Title: "Book flights",
	Ext:   map[string]string{"due": "2026-12-24"},
})
if err != nil {
	return err
}
if result.Lock != nil {
	log.Printf("the Tree lock is held by %s: %s", result.Lock.Holder, result.Lock.Purpose)
}

issue, err := handle.Issue(ctx, "book-flights")
if err != nil {
	return err
}
fmt.Println(issue.Title, issue.Ext["due"])
```

## Reads

The reads return what the `capcom` commands show, as typed values:

| Method | Returns | Command |
| --- | --- | --- |
| `Issue` | One Issue in full, with its etag. | [`capcom show`](cli/capcom_show.md) |
| `Note` | One Note in full, with its etag. | [`capcom know show`](cli/capcom_know_show.md) |
| `Resolve` | The id an Issue name resolves to. | |
| `IDTaken` | Whether an Issue or a Note already has an id or alias. | |
| `Tree` | The Issue tree. | [`capcom list --tree`](cli/capcom_list.md) |
| `Ready`, `Next` | The Ready Issues, and the first of them. `Next` does not pass over an Issue another worktree has taken, as `capcom next` does. | [`capcom ready`](cli/capcom_ready.md), [`capcom next`](cli/capcom_next.md) |
| `Deps`, `Dependents` | The dependencies and dependents of an Issue. | [`capcom dep list`](cli/capcom_dep_list.md) |
| `Search` | Issues and Notes matching words, with excerpts. | [`capcom search`](cli/capcom_search.md) |
| `KnowledgeTree` | The Knowledge tree. | [`capcom know tree`](cli/capcom_know_tree.md) |
| `Config` | The statuses, with their categories, and the Issue types. | |

An Issue name is resolved as the command resolves it: its id, one of its aliases or a prefix of
one id. capcom never invents an id: a program that creates Issues picks one, checks it with
`store.ValidID` and asks `IDTaken` before it creates.

The lists, trees and walks return an `IssueSummary` or a `NoteSummary` for each Issue or Note: every
field but the body and the etag, which `Issue` and `Note` read from its file. An `IssueSummary`
carries the Issue's [ext map](file-format.md#fields) in `Ext`, nil when it has none, so a program
can list Issues by a field it keeps there without reading each one.

Every read first brings the store's index up to date with the files, so a hand edit, a merge, a
`git pull` or a `capcom` command is seen by the next read without a call.

## Writes

Each write lands in the Issue's or Note's file before it returns, and reports the file as written:

- **Issues:** `Create`, `Update`, `Claim`, `CloseIssue`, `Reopen` and `AppendLog`. `CloseIssue`
  also names the Issues the close made Ready. `Claim` moves the Issue to the first status of the
  doing category, as `capcom start` does, without taking the Tree lock.
- **Links and places:** `AddDep` and `RemoveDep` edit an Issue's dependencies, `AddRelated` and
  `RemoveRelated` its related links, `Move` renames it or moves it below another Issue, and
  `Remove` deletes it.
- **Notes:** `AddNote`, `UpdateNote` (which also retires and unretires a Note), `MoveNote` and
  `RemoveNote`. A Note write changes the Knowledge tree only: it never touches `AGENTS.md` or the
  capcom block in it, which [`capcom agents`](cli/capcom_agents.md) refreshes.

**If-match.** Every write but a create takes an optional if-match etag, as `Issue` or `Note`
returned it, and fails with a `*ConflictError` when the file changed since. Pass `""` to skip the
check. Each write that leaves a file behind returns its new etag, for the next write.

**Authors.** `Reopen` and `AppendLog` take an optional author for the Log entry they add. Leave it
empty and the entry records the author git would record: `GIT_AUTHOR_NAME`, then
`git config user.name`, then `USER`.

**The ext map.** `NewIssue.Ext` and `IssueUpdate.SetExt`/`UnsetExt` write an Issue's
[ext map](file-format.md#fields): text your program keeps on the Issue, such as a due date, which
capcom stores and writes back but never interprets. It needs store format 8. On a store below it,
the write fails with a `*FormatError` naming the format it needs, and writes nothing: the package
never raises a store's format. Raising it is the user's decision, with
[`capcom upgrade`](cli/capcom_upgrade.md), and every older capcom then cannot read the store.

## Batches

`Apply` runs a batch of Issue writes all or none, as [`capcom apply`](apply-file.md) runs an apply
file. The ops are a `CreateOp`, `UpdateOp`, `DepAddOp`, `CloseOp` or `LogOp` each, the writes an
apply file takes. They are staged in memory in order, each against the Issues as the ops before it
left them, and the files land together only once every op has passed.

```go
result, err := handle.Apply(ctx, []store.Op{
	store.CreateOp{Issue: store.NewIssue{ID: "pack-bags", Title: "Pack the bags"}},
	store.DepAddOp{Ref: "pack-bags", Dep: "book-flights"},
	store.LogOp{Ref: "book-flights", Text: "fares compared"},
})
```

The first op that fails stops the batch with a `*BatchError` naming the op by its index, and
nothing is written. A `*BatchError` matches what the op's own write method would fail with, so
`errors.Is(err, store.ErrNotFound)` works on it as on the write. One time serves the whole batch,
and an if-match etag is compared with the etag the Issue's file had before the batch.

## Changes from outside

Your program is rarely the only writer: a person edits a file, `git pull` brings in a teammate's
Issues, an agent runs `capcom close`. `Refresh(ctx)` brings the index up to date, as every read
does, and returns the `Changes` found since the handle was opened or `Refresh` last returned: the
ids of the Issues and Notes `Added`, `Changed` and `Removed`.

- The handle's own writes never appear; a write through another handle on the same root does.
- A close, a reopen and a move below another parent count as changed; a rename counts as the old
  id removed and the new id added.
- What the reads' own refreshes found in between is included, so no change is lost when a read
  refreshed before `Refresh` was called. An Issue or Note that came and went again between two
  calls does not appear.

## Errors

The failures the package names are sentinel errors, to match with `errors.Is`, and error types
carrying details, to match with `errors.As`:

| Sentinel | Meaning |
| --- | --- |
| `ErrNotStoreRoot` | The path is not the working tree root of a capcom store. |
| `ErrFormatTooNew` | The store's format is newer than this capcom reads. |
| `ErrClosed` | The handle was closed. |
| `ErrNotFound` | A name answers to no Issue or Note. |
| `ErrInvalidID` | The text is no valid id. |
| `ErrExists` | The id is taken in its own tree: by another Issue for an Issue, by another Note for a Note. |
| `ErrInvalidValue` | A value the store does not accept, or an update that changes nothing. |
| `ErrConflict` | The file changed since it was read. |
| `ErrRefused` | The write breaks the rules of the Issue, such as closing a closed Issue. |

| Type | Reports | Matches |
| --- | --- | --- |
| `*AmbiguousError` | A name that is the prefix of several ids, with the candidates. | |
| `*ConflictError` | The file, the etag given and the etag now. | `ErrConflict` |
| `*FormatError` | The key that needs a newer store format, and the format needed and declared. | |
| `*RefusalError` | A refused dependency, related link or superseded-by entry, such as one that would close a cycle. | `ErrRefused`, or `ErrNotFound` when it names nothing |
| `*DependentsError` | The removal of an Issue other Issues depend on, with their ids. | `ErrRefused` |
| `*BatchError` | The op of a batch that failed, by its index. | What its op's failure matches |

A failed write writes nothing.

## Concurrency

Every method of a `*Store` is safe for use by many goroutines, and a process may open many handles
on one working tree root. All handles of one root share one mutex and one index, so the calls on
that root run one at a time, whichever handle they come through.

- **Context.** Every call takes a `context.Context`. A call waiting for the mutex gives up with the
  context's error when the context ends.
- **Fresh names.** Every write brings the index up to date before it resolves the names it was
  given, so a write right after another handle's close or move finds the Issue as that write left
  it.
- **If-match races.** Of two writes given the same if-match etag, one succeeds and the other fails
  with a `*ConflictError`.
- **No lock across processes.** A `capcom` command or another process writing the same store gets
  the guarantees two `capcom` commands give each other and no more, so its writes can interleave
  with the package's. Use if-match etags where that matters, and the Tree lock to say who is
  working on the tree.
