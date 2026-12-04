---
title: agenteval live-groups ledger collapses pgid history to one boolean
status: done
type: bug
priority: 2
plan: 2026-12-04 - 00 - code-audit-fixes-plan
created: 2026-12-04T15:16:57Z
closed: 2026-12-04T16:36:27Z
reason: "Resolved by plan 2026-12-04 - 00 - code-audit-fixes-plan item 3 (0e53e35): liveGroups walks the ledger in order; a reused pgid's live group is swept"
---

From the 2026-12-04 code audit (docs/reviews/code-audit-2026-12-04.md):
`liveGroups` in `cmd/agenteval/agent_unix.go` (around lines 130-145) keys the `ended` map by
pgid, so a group's whole history collapses to a single boolean. If pgid `P` is listed live,
then `-P` is written when the group empties, and the system later reuses `P` for a new group
whose started line landed but whose ended line did not, the sweep sees `ended[P] == true` and
skips the new group, which then survives the run.

## Acceptance
- The sweep walks the ledger as an ordered event stream and decides per occurrence — a `-<pgid>`
  cancels only the earliest preceding live line for that pgid.
- A test reuses a pgid across two groups and asserts the second is swept.
