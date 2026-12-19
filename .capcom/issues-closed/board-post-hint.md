---
title: Board tab shows the p post hint with no join record
status: done
type: bug
priority: 3
created: 2026-12-19T13:41:45Z
closed: 2026-12-19T16:24:10Z
reason: "The Board tab's key hints and help screen name p only while a join record names a board (canPost in internal/ui/board.go). Verified: go test ./internal/ui passes, with a new test of the hint with and without a join record and board-empty-120x30.golden updated. Not tried in a live terminal."
---

The Board tab of `capcom ui` shows the key hint `p post` in the status bar in any session that may post, even when the worktree has no join record. There p does nothing: `openBoardPrompt` returns at once when `m.board.address` is empty (internal/ui/board.go:163). The hint is chosen in `keyHints` on `m.tab == TabBoard && !m.isReadOnly` alone (internal/ui/statusbar.go:197), and the help screen keeps the post entry by the same test (internal/ui/help.go:61). The golden internal/ui/testdata/golden/board-empty-120x30.golden:30 shows the hint over the empty state.

## Why

A hint for a key that does nothing misleads the user; delivered by the board-followups plan (Board tab).

## Acceptance

- With no join record, the Board tab's status-bar hints and help screen do not name p
- board-empty-120x30.golden no longer shows p post; a test covers the hint with and without a join record
