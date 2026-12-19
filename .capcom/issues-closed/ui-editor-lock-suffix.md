---
title: An editor edit under another session's Tree lock gets no foreign-write suffix
status: done
type: bug
priority: 3
created: 2026-12-19T02:54:44Z
closed: 2026-12-19T16:24:45Z
reason: "An e edit that changes its file after y to the Tree lock question ends its check report with the same suffix as a key write; an editor closed without a change adds none. Verified: go test passes for internal/ui (new tests: both suffixes, free lock, n, closed unsaved), internal/uiweb and internal/clidoc. Not tried in a live terminal."
---

`capcom ui` adds a foreign-write suffix to a write's status-bar notice when the write lands after
the user answered `y` to the Tree lock question (`; written under another session's lock
(<purpose>)`, or `; written despite an unreadable lock record`), set in `land` through
`lockSuffix` (`internal/ui/write.go:264`, `internal/ui/write.go:300`). An `e` edit asks the same
question (`internal/ui/editor.go:150`, `prepareEdit`) but its result carries no suffix, so an edit
made under another session's lock reads like any other. The terminal-ui page records the gap
(`docs/site/getting-started/terminal-ui.md:280-288`). Deferred from item 11 of the ui-web plan,
which kept `editor.go` out of scope.

## Acceptance

- An `e` edit that lands after `y` to the Tree lock question shows the same suffix as a key write:
  `; written under another session's lock (<purpose>)` for a held lock, `; written despite an
  unreadable lock record` when the record could not be read.
- An edit with the lock free, or answered `n`, shows no suffix.
- A test in `internal/ui` covers both suffixes for an edit, and the terminal-ui page no longer
  names the gap.
