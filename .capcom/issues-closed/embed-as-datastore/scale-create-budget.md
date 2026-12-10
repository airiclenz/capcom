---
title: Creating an Issue at 10,000 Issues takes over its 300 ms budget
status: done
type: task
priority: 3
plan: 2026-12-10 - 00 - store-scale-budgets-plan
created: 2026-12-10T16:44:44Z
closed: 2026-12-10T20:51:57Z
reason: "Resolved by plan store-scale-budgets-plan (archived at 0d85914): create 245/240 ms, within 300 ms; Note store-layout-scale records it"
---

`BenchmarkScale/create` in `store/bench_test.go` measures `Create` of one top-level Issue
on a store of 10,000 Issues (9,000 closed) and 300 Notes at 2.24 to 2.28 s on a Raspberry
Pi 5 (commit f1325ed, two runs), over the 300 ms budget Note `store-layout-scale` records,
by seven times.

A CPU profile puts about half of it in `ops.(*Ops).CreateIssue`, which loads the whole
issue tree and parses the frontmatter of every file (`tree.LoadContentFS`,
`issue.Parse`, `frontmatter.Decode`) for one write, and most of the rest in the index
refresh after the write (`index.(*Index).writeRefresh`). The CLI's `capcom create` runs the
same ops write.

## Acceptance

- `BenchmarkScale/create` measures within 300 ms on a Raspberry Pi 5, and Note
  `store-layout-scale` records the new number.
