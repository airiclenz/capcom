---
title: Reading one Issue at 10,000 Issues takes over its 200 ms budget
status: open
type: task
priority: 3
plan: 2026-12-10 - 00 - store-scale-budgets-plan
created: 2026-12-10T16:44:44Z
---

`BenchmarkScale/show` in `store/bench_test.go` measures `Issue`, one Issue in full, on a
store of 10,000 Issues (9,000 closed) and 300 Notes at 288 to 290 ms on a Raspberry Pi 5
(commit f1325ed, two runs), over the 200 ms budget Note `store-layout-scale` records. Nearly
all of it is the warm refresh every read runs first (Issue `scale-warm-refresh-budget`).

## Acceptance

- `BenchmarkScale/show` measures within 200 ms on a Raspberry Pi 5, and Note
  `store-layout-scale` records the new number.
