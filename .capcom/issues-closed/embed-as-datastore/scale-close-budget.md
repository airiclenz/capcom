---
title: Closing an Issue at 10,000 Issues takes over its 300 ms budget
status: done
type: task
priority: 3
plan: 2026-12-10 - 00 - store-scale-budgets-plan
created: 2026-12-10T16:44:44Z
closed: 2026-12-10T20:51:56Z
reason: "Resolved by plan store-scale-budgets-plan (archived at 0d85914): close 276/276 ms, within 300 ms (thin margin; timed region includes the sub-benchmark's own Open); Note store-layout-scale records it"
---

`BenchmarkScale/close` in `store/bench_test.go` measures `CloseIssue` of one open Issue
with no children on a store of 10,000 Issues (9,000 closed) and 300 Notes at 1.42 to
1.59 s on a Raspberry Pi 5 (commit f1325ed, two runs), over the 300 ms budget Note
`store-layout-scale` records. It was not profiled on its own; like `Create` (Issue
`scale-create-budget`) it ends with the index refresh after the write, which the create
profile puts at about 550 ms per write.

## Acceptance

- `BenchmarkScale/close` measures within 300 ms on a Raspberry Pi 5, and Note
  `store-layout-scale` records the new number.
