---
title: know mv --json omits the AGENTS.md refresh
status: done
type: bug
priority: 2
plan: 2026-12-10 - 00 - audit-2026-12-10-fixes-plan
created: 2026-12-10T22:29:39Z
closed: 2026-12-10T23:08:55Z
reason: Resolved by plan 2026-12-10 - 00 - audit-2026-12-10-fixes-plan (archived in 30f324c)
---

`addSyncEffects` (`internal/cli/node_verbs.go:201-202`, `internal/cli/know_add.go:173-178`)
adds the `agents: refreshed` key only when `result.Data` is a `map[string]string` or a
`*noteRemoveData`. `moveResult` (`internal/cli/mv.go:167`) has already replaced `Data` with a
`moveData` struct, so neither case matches. The managed block file is rewritten and text mode
prints `refreshed: AGENTS.md`, but the `--json` envelope says nothing, unlike `know add`,
`know update` and `know rm`.

An agent reading the envelope cannot tell that `AGENTS.md` changed and needs staging, so moving
a top-level Note can leave an unstaged guide file behind. The refresh tests in
`know_mv_test.go` assert only the text line.

Found by docs/reviews/code-audit-2026-12-10.md.

## Acceptance
- `capcom know mv --json` on a move that refreshes the agents file reports `agents: refreshed` in its data, as `know add`, `know update` and `know rm` do.
- The `know mv` refresh tests assert the `--json` key as well as the text line.
