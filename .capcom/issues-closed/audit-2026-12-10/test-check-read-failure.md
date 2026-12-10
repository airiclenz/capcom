---
title: check read failure on an issue file is untested
status: done
type: task
priority: 3
labels: [tests]
plan: 2026-12-10 - 00 - audit-2026-12-10-fixes-plan
created: 2026-12-10T22:29:39Z
closed: 2026-12-10T23:08:55Z
reason: Resolved by plan 2026-12-10 - 00 - audit-2026-12-10-fixes-plan (archived in 30f324c)
---

`readFile`'s generic read failure (`internal/check/problem.go:161-163`), other than a
regular-file refusal, must make `Run` fail with an error naming the file. No test covers it:
the only `SetReadRegularFile` users (`check_test.go:1355`, `1387`) simulate a vanished file for
the retry. A swallowed or unwrapped read error would turn a store that cannot be read into a
clean "no problems" result for `capcom check`.

## Acceptance
- A test injects a read that returns an `fs.ErrPermission`-style error for one issue file and asserts that `Run` returns a non-nil error naming the file's relative path and reports no problems.
