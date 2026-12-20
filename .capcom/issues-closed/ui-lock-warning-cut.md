---
title: The UI status bar cuts off the warning of a write under another session's lock
status: done
type: bug
priority: 3
plan: 2026-12-19 - 01 - ready-issues-plan
created: 2026-12-19T18:46:21Z
closed: 2026-12-20T02:47:46Z
reason: "Fixed in 650c4cf: the foreign-lock warning leads the status bar until the next key press, tested at 80 and 120 columns (plan \"2026-12-19 - 01 - ready-issues-plan\", archived in e7d7238)"
---

A write that lands after `y` to the Tree lock question, and an `e` edit, end their report with `; written under another session's lock (<purpose>)`. `statusBar` in `internal/ui/statusbar.go` puts the lock text first and the report last, and cuts a long row at its end. Beside the long `held by` text the warning is cut before it can be read at 80 and 120 columns (seen in tmux on 2026-12-19). A board refusal is cut the same way at 120 columns (`... refused (full): board full: th…`).

## Why

The warning is there so the user learns that another session holds the worktree; nobody can read it at a common terminal width.

## Acceptance

- At 80 and 120 columns, after a write under a foreign lock, the status bar shows that the write landed under another session's lock.
- A test renders the status bar at 80 columns with a foreign lock and that report.
