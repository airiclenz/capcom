---
title: Show and post to a joined board from capcom ui and ui-web
status: done
type: feature
priority: 3
labels: [ui]
deps: [agent-board]
plan: 2026-12-19 - 00 - board-followups-plan
created: 2026-12-18T18:40:42Z
closed: 2026-12-19T13:43:59Z
reason: "Resolved by plan '2026-12-19 - 00 - board-followups-plan' (items 6-11; archived at 49ca3d4): capcom ui and ui-web gain a Board tab (key 5) that follows the joined or hosted board's history via GET /history (no read position moved, not idle activity), polling only while the tab is shown; p posts as user, refused in ui-web without --allow-writes; prime untouched. Verified by the run's per-item test acceptance. Known cosmetic gaps: version label hidden below ~86 columns; 'p post' hint shown with no join record."
---

agent-board (ADR 0026) gives the user a board through the CLI only: `capcom board read` and `capcom board post --as user`. A user who reviews in `capcom ui` or a ui-web browser tab has to switch to a terminal to follow or answer the agents.

## Why

The issue that filed boards named the UI as the later home for the user's part; ADR 0026 put it out of the first scope.

## Acceptance

- capcom ui shows the messages of the board this worktree hosts or has joined, marked as from other participants, and refreshes as they arrive
- The user can post as user from capcom ui; in ui-web only with --allow-writes
- The view makes no network call while it is not shown, and prime stays network-free
