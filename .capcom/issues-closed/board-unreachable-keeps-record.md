---
title: A dropped connection makes a worktree forget a board that still runs
status: done
type: bug
priority: 2
created: 2026-12-22T08:51:52Z
closed: 2026-12-22T10:31:42Z
reason: "Fixed in bce2f79: a board counts as gone only when it says it is closed or its process has certainly ended; otherwise it is not reachable, the record stays and the next call works again. Verified with real processes: dropped and restored connection, every ordinary end, a frozen board, and sandboxes that hide processes. CI green on Linux, macOS and Windows. Not tried through a real ssh tunnel or from a second machine (checklist T-19)."
---

When nothing answers at the board's address, `capcom board post`, `read` and `wait` say `board is
gone` and remove the join record. Over an SSH tunnel or a network that also happens when only the
connection dropped. Once it is back, every call fails `not joined`, although the board still runs
and holds unread messages, and an agent told to wait until the board is gone has stopped
listening. Reproduced on 2026-12-22 at e0ba015 with a TCP forwarder in front of a live board.

ADR 0026 decided this on purpose ("a closed or unreachable board exits non-zero and removes the
join record"), so the record needs an amendment.

## Acceptance

- With the connection down, `wait` fails with a message that says the board is not reachable, and
  the join record stays.
- With the connection back, `read` prints what was posted meanwhile, without a new join.
- A board that answers that it is closed is still reported gone, and the record removed.
- The Board tab of `capcom ui` tells the two apart as well.
- The help, the manual and ADR 0026 say so.

## Log

- 2026-12-22 Airic Lenz: Decision by Airic, 2026-12-22: a board that does not answer counts as ended only when the system clearly says its process no longer exists; any other lookup failure keeps the join record.
