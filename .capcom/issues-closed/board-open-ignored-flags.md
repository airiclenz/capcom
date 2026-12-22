---
title: A second capcom board open ignores its flags without a word
status: done
type: bug
priority: 3
created: 2026-12-22T08:51:52Z
closed: 2026-12-22T10:31:42Z
reason: "Fixed in fdcbce5: a second open given --listen, --idle or --as warns that the running board's settings stand, also under --json; without them there is no warning. Verified with the real binary and a test."
---

With a board already live in the worktree, `capcom board open --listen 0.0.0.0:7700 --idle 5h
--as lead` prints the live board's address and exits 0. None of the flags apply, and nothing says
so: the user believes the board is reachable from the network. `capcom ui --web` warns in the same
case that its settings stand.

## Acceptance

- A second `open` given `--listen`, `--idle` or `--as` warns that the running board's settings
  stand; with `--json` the warning is in `warnings`.
- A second `open` without these flags prints no warning.
