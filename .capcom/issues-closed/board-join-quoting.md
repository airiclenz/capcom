---
title: The join command capcom board open prints fails in zsh
status: done
type: bug
priority: 2
created: 2026-12-22T08:51:52Z
closed: 2026-12-22T10:31:42Z
reason: "Fixed in 48aa294: the join line and the tunnel line print the address in double quotes. Both ran as printed in zsh 5.9 and joined a real board. Not tried on macOS itself."
---

`capcom board open` prints `join: capcom board join http://127.0.0.1:<port>/?t=<token>` without
quotes. In zsh, the default shell on macOS, the `?` is a wildcard, so the command as printed
fails with `zsh: no matches found` and joins nothing. The help and the manual already quote the
address. Reproduced with zsh 5.9 on 2026-12-22 at e0ba015.

## Acceptance

- The `join:` line, and the address the `ssh -L` line says to join, run in zsh and bash as
  printed.
- The `board:` line and `--json` are unchanged.
