---
title: A move stopped after its link is reported only by check
status: done
type: task
priority: 3
plan: 2026-12-10 - 00 - concurrent-move-followups-plan
created: 2026-12-09T20:30:08Z
closed: 2026-12-10T22:11:05Z
reason: resolved by plan 2026-12-10 - 00 - concurrent-move-followups-plan (archived in 8e276db), items 5 and 6
---

A close or reopen killed between its link and its remove leaves one file under two names. Since
`concurrent-move-lstat`, ordinary commands and the index walk hide the second name
(`dropLinkedCopies`) so that a move in flight is not a duplicate, and only `capcom check` reports
the pair. At v0.18.0 every command warned `duplicate id`. A user can therefore work for a long
time with a stopped move nobody mentions, and `capcom rm x` on such a pair makes `x` reappear
from the other root.

## Acceptance

- The index refresh warns about a linked pair once it outlives a move in flight (for example, still present on the walk's retry or older than a few seconds), naming both paths and `capcom check`.
- `capcom rm` on an id held under two names either removes both names or refuses, naming them.
- Tests cover both.
