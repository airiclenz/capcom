---
title: A board reply cut off halfway is not reported as not reachable
status: open
type: bug
priority: 4
created: 2026-12-22T10:09:52Z
---

When the connection drops after the status line of a reply, a `capcom board` call fails with exit
1 and a hint naming the command's help. The join record stays. A connection that drops before the
status line gives exit 3, `board is not reachable` and the hint to try again. Seen on 2026-12-22
with a test server that cuts its reply; a tunnel that drops at that moment should look the same.

## Acceptance

- A reply cut short is reported as `board is not reachable`, with the retry hint and exit 3.
- A reply that arrives whole but malformed is still an error of its own.
