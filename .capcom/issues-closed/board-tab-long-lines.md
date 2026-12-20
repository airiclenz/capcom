---
title: The Board tab cuts long message lines and drops TAB characters
status: done
type: bug
priority: 3
plan: 2026-12-19 - 01 - ready-issues-plan
created: 2026-12-19T18:46:21Z
closed: 2026-12-20T02:47:46Z
reason: "Fixed in 359a334: the Board tab wraps long message lines and shows a TAB as spaces, both tested (plan \"2026-12-19 - 01 - ready-issues-plan\", archived in e7d7238)"
---

The Board tab of `capcom ui` cuts a message line wider than the pane with `…`, and no key shows the rest. It also drops TABs: `tab<TAB>here` shows as `tabhere`. `messageLines` neither wraps nor expands tabs; the markdown view has `expandTabs`. Seen on 2026-12-19. `capcom board read` shows the whole text.

## Why

Agents often post one long line, so the tab hides most of what they say.

## Acceptance

- A message line wider than the pane is readable in full on the Board tab.
- A TAB shows as space.
- A test covers a message with a TAB and one wider than the pane.
