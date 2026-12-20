---
title: capcom ui does not remember a tab opened by argument
status: done
type: bug
priority: 4
plan: 2026-12-19 - 01 - ready-issues-plan
created: 2026-12-19T18:46:21Z
closed: 2026-12-20T02:47:46Z
reason: "Fixed in bd855a4: a tab opened by argument is saved on quit, with tests (plan \"2026-12-19 - 01 - ready-issues-plan\", archived in e7d7238)"
---

`capcom ui board`, then `q`, then `capcom ui` can reopen on the earlier tab; `capcom ui issues` and `knowledge` do the same. `trackWorktreeState` in `internal/ui/uistate.go` saves only a change made while running. `docs/site/getting-started/terminal-ui.md` says it reopens on the tab you were on. Present in 0.19.5 too. Seen on 2026-12-19.

## Acceptance

- After capcom ui <tab> and q, capcom ui opens on that tab, or the manual says a tab given as an argument is not remembered.
- A test covers it.
