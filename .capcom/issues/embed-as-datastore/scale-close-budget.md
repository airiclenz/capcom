---
title: Closing an Issue at 10,000 Issues takes over its 300 ms budget
status: open
type: task
priority: 3
plan: 2026-12-10 - 00 - store-scale-budgets-plan
created: 2026-12-10T16:44:44Z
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
