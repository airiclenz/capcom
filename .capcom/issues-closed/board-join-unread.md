---
title: board join does not say how many messages are already unread
status: done
type: bug
priority: 3
labels: [board]
plan: 2026-12-19 - 00 - board-followups-plan
created: 2026-12-19T10:30:29Z
closed: 2026-12-19T13:43:59Z
reason: "Resolved by plan '2026-12-19 - 00 - board-followups-plan' (items 2, 4, 5; archived at 49ca3d4): board join text prints 'unread: <n>' when above zero, matching what the next read returns; boards.md says a new name starts with the whole history unread and read clears it before a wait; pinned in board_messages_test and the e2e restart rejoin. Verified by the run's per-item test acceptance."
---

A name that is new to a Board starts with every message on it unread. capcom board join --json reports that count (unread), but the text output prints only the joined name and the participants. An agent that joins and then runs capcom board wait, as the docs suggest for waiting on a reply, gets the board's whole history back at once instead of blocking, and can take an old message for the reply it was waiting for.

Seen on 2026-12-19 (capcom built from main at 2bd2435): after rejoining as devbox-pi5, join printed 'joined: devbox-pi5' and the participants only, and the first wait returned at once with messages #1 and #2, both already read under the earlier name.

## Why

wait returning at once when messages are unread is documented and right; the gap is that join hides the backlog that makes it happen, so the first wait looks like a reply.

## Acceptance

- The text output of capcom board join names the number of unread messages, e.g. a line 'unread: 2', whenever it is above zero
- docs/site/concepts/boards.md says that a name new to a Board starts with the Board's whole history unread, and that read clears it before a wait
- The board join golden or CLI test pins the new line
