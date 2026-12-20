---
title: Docs lag behind the board and web UI in four places
status: done
type: task
priority: 4
plan: 2026-12-19 - 01 - ready-issues-plan
created: 2026-12-19T18:46:21Z
closed: 2026-12-20T02:47:46Z
reason: "Fixed in 12adb6e: websrv.md, json-output.md and llms.txt match the code; the duplicate changelog entries were merged in 4068ae7 (plan \"2026-12-19 - 01 - ready-issues-plan\", archived in e7d7238)"
---

Found by the test checklist of 2026-12-19:

- `docs/design/websrv.md`, line 3, still says the server is not built.
- The `json-output.md` reference leaves `capcom board` out of the command groups that refuse `--json` (lines 11-12).
- The briefing line of `llms.txt` leaves out the web UI and the board.
- The Unreleased section of `CHANGELOG.md` describes the `unread` line, refused names and the Board tab twice each.

## Acceptance

- Each of the four places matches the code, and the release notes name each board change once.

## Log

- 2026-12-19 Airic Lenz: The duplicate board entries in the Unreleased section of CHANGELOG.md are merged; the other three places are open.
