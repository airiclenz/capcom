---
title: Measure capcom with 10,000 Issues and set a time budget
status: done
type: task
priority: 3
plan: 2026-12-10 - 00 - embed-as-datastore-plan
created: 2026-12-10T12:32:54Z
closed: 2026-12-10T17:04:06Z
reason: benchmark and Note store-layout-scale, scale-*-budget issues filed; resolved by plan 2026-12-10 - 00 - embed-as-datastore-plan (archived b6e19cb)
---

capcom's own store holds a few hundred Issues. A personal task store grows by thousands of
closed tasks over the years: 10,000 Issues, 9,000 of them closed in
`.capcom/issues-closed/`, and a few hundred Notes is a plausible size after five years.

Generate such a store in a test helper, measure the cold index build, a warm refresh, `ready`,
`show`, `search`, `create` and `close`, and record the numbers. Set a time budget for each
operation and file an Issue for every one over it.

## Scope after ADR 0022

- It measures through the public package, `github.com/airiclenz/capcom/store`.
- The budgets, on a Raspberry Pi 5: cold index build within 10 s; warm refresh within 300 ms;
  `ready`, `show` and `search` within 200 ms; `create` and `close` within 300 ms.

## Why

A slow store shows up first as a slow app for the person, and it is cheaper to find before
real data depends on the format.

## Acceptance

- A Go benchmark (or `cmd/` dev tool) builds the store and measures each operation listed.
- The numbers and the budgets are recorded in a Note, with the machine they ran on.
- An Issue is filed for each operation over budget.
