---
title: Issue listings of the store package leave out the ext map
status: done
type: feature
priority: 2
created: 2026-12-15T17:18:43Z
closed: 2026-12-15T17:42:58Z
reason: "IssueSummary carries Ext, read from a new ext column of the index (schema 16). Tree over 1000 Issues with ext: 24 ms before, 29.5 ms after."
---

`store.IssueSummary`, which `Store.Tree`, `Ready`, `Search` and the other listings return, has no `Ext` field, and the index never stores the map (`internal/index/index.go`, `Entry.Ext`). A Go program that keeps its own fields in `ext` can read them only with one `Store.Issue` call per Issue.

Wanted: `IssueSummary` carries `Ext`, without a separate read of each Issue by the caller.

## Why

The doolittle hub keeps due and start dates in `ext` and lists tasks by them. Measured on 2026-12-15 with v0.19.0 on a Raspberry Pi class machine, in a store of 1000 Issues: `Store.Tree` takes about 20 ms, while the hub's dated list, one `Tree` and 1000 `Issue` calls, takes about 8 s (about 8 ms a call). The order of sibling tasks, which doolittle wants to keep in `ext` next, needs the same reads.

## Acceptance

- Every `store` call that returns an `IssueSummary` fills `Ext`, nil when the Issue has none
- The map is a copy: changing it changes nothing in the store or in another returned value
- If the index comes to store `ext`, an index written by an older capcom is rebuilt, so no listing reports an `ext` as missing
- `Store.Tree` over 1000 Issues with `ext` stays in the range it has today, shown by a before and after measurement
