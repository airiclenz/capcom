---
title: "What capcom keeps where: files in .capcom, index and locks under the git dir"
labels: [architecture]
refs: [docs/site/reference/file-format.md, internal/index/index.go#index.db, internal/lock/lock.go#locksDir, internal/store/store.go#func Open, internal/ui/uistate.go, internal/websrv/record.go, internal/boardlink/record.go]
---

Committed, versioned with the code: `.capcom/config.yaml`, `.capcom/issues/`,
`.capcom/issues-closed/` and `.capcom/knowledge/` (ADR 0004). From store format 7 the closed Issues
(category done or dropped) sit in `.capcom/issues-closed/` at the path they would have under
`.capcom/issues/`, and capcom moves a file between the two roots on close and reopen (ADR 0021); the
root appears with the first close. Never committed, under the git directory: the SQLite index at
`<git-dir>/capcom/index.db` (per worktree, disposable, rebuilt by `capcom reindex`), beside it
capcom ui's worktree state `<git-dir>/capcom/ui-state.yaml` (per worktree: the tab and each tab's
selection, ADR 0015), while capcom ui --web serves the worktree its server record
`<git-dir>/capcom/ui-web.json` (per worktree, mode 0600: pid, start stamp, address and the token
in clear; one live server per worktree, removed when the server stops, a stale one swept by the
next reader, `internal/websrv/record.go`; beside each server record the lock file it names,
`<record>.<random>.lock`, held by the server while it runs, `internal/websrv/serverlock.go`), the board records beside it, both mode 0600 and holding
the board's token (`internal/boardlink/record.go`): `<git-dir>/capcom/board.json`, the websrv
server record of the live board `capcom board open` serves (written once it listens, removed when
it stops), and `<git-dir>/capcom/board-join.json`, the join record (the board's address, its
serving process, the default name and per name the cursor, unread count and seen time; written by `board join` and by
`board open` for its host, removed by `board leave`, `board close`, a call that finds the board
gone, but not one that only cannot reach it, and `open`'s exit), a linked worktree's id `<git-dir>/capcom/worktree-id`
(not disposable:
deleting it, or all of `<git-dir>/capcom`, orphans that worktree's live lock) and the Tree lock
records at `<git-common-dir>/capcom/locks/<key>.json` (shared by every worktree of a clone,
ADR 0005), each beside its kept Lock tokens, one token file
`<key>.<purpose-hash>.token` per purpose (ADR 0016). The store root is resolved from the working
directory, never hard-coded, and capcom never runs a writing git command.
`docs/site/reference/file-format.md` is the full reference.
