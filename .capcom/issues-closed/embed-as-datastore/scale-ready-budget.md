---
title: Ready at 10,000 Issues takes over its 200 ms budget
status: done
type: task
priority: 3
plan: 2026-12-10 - 00 - store-scale-budgets-plan
created: 2026-12-10T16:44:44Z
closed: 2026-12-10T20:51:56Z
reason: "Resolved by plan store-scale-budgets-plan (archived at 0d85914): ready 176/178 ms, within 200 ms; Note store-layout-scale records it"
---

`BenchmarkScale/ready` in `store/bench_test.go` measures `Ready` on a store of 10,000 Issues
(9,000 closed, 1,000 open) and 300 Notes at 616 to 868 ms on a Raspberry Pi 5 (commit
f1325ed, two runs), over the 200 ms budget Note `store-layout-scale` records. About 330 ms of
it is the warm refresh every read runs first (Issue `scale-warm-refresh-budget`); the rest is
building the Ready list.

## Acceptance

- `BenchmarkScale/ready` measures within 200 ms on a Raspberry Pi 5, and Note
  `store-layout-scale` records the new number.
