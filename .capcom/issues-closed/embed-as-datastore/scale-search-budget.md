---
title: Search at 10,000 Issues takes over its 200 ms budget
status: done
type: task
priority: 3
plan: 2026-12-10 - 00 - store-scale-budgets-plan
created: 2026-12-10T16:44:44Z
closed: 2026-12-10T20:51:56Z
reason: "Resolved by plan store-scale-budgets-plan (archived at 0d85914): search 190/191 ms, within 200 ms; Note store-layout-scale records it and that search sits at 190 to 201 ms, the closest to its budget"
---

`BenchmarkScale/search` in `store/bench_test.go` measures `Search` for one word found in
about 5% of the Issues, on a store of 10,000 Issues (9,000 closed) and 300 Notes, at 343 to
354 ms on a Raspberry Pi 5 (commit f1325ed, two runs), over the 200 ms budget Note
`store-layout-scale` records. About 330 ms of it is the warm refresh every read runs first
(Issue `scale-warm-refresh-budget`).

## Acceptance

- `BenchmarkScale/search` measures within 200 ms on a Raspberry Pi 5, and Note
  `store-layout-scale` records the new number.
