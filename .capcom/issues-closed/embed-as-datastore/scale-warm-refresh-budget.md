---
title: A warm refresh at 10,000 Issues takes over its 300 ms budget
status: done
type: task
priority: 3
plan: 2026-12-10 - 00 - store-scale-budgets-plan
created: 2026-12-10T16:44:44Z
closed: 2026-12-10T20:51:56Z
reason: "Resolved by plan store-scale-budgets-plan (archived at 0d85914): warm refresh 133/131 ms, within 300 ms; Note store-layout-scale records it"
---

`BenchmarkScale/warm-refresh` in `store/bench_test.go` measures `Refresh` on an untouched
store of 10,000 Issues (9,000 closed) and 300 Notes at 332 to 621 ms on a Raspberry Pi 5
(commit f1325ed, two runs), over the 300 ms budget Note `store-layout-scale` records. Every
read through the store package refreshes first, so `ready`, `show` and `search` pay this
before their own work: the refresh alone is over their 200 ms budget.

The time goes into `index.(*refresher).sync`, which looks at every file and directory of the
three trees on each refresh.

## Acceptance

- `BenchmarkScale/warm-refresh` measures within 300 ms on a Raspberry Pi 5, and Note
  `store-layout-scale` records the new number.
