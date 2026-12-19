---
title: On Windows, removing a Lock token file fails while another process reads it
status: open
type: bug
priority: 3
plan: 2026-12-19 - 01 - ready-issues-plan
created: 2026-12-19T18:46:21Z
---

`removeFile` in `internal/lock/token.go` calls `os.Remove` once. Windows refuses to remove a file another process has open, so a release can fail when another capcom reads the token file at that moment. From reading code, not observed; the same fault in the board records failed CI on 2026-12-19 and was fixed in `146493a` with `nodefile.RemoveFile`, which retries.

## Acceptance

- removeFile in internal/lock goes through nodefile.RemoveFile, and its other removals that a reader can block are checked.
