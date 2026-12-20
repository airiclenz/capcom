---
title: capcom board open --listen prints addresses another machine cannot use
status: done
type: bug
priority: 3
plan: 2026-12-19 - 01 - ready-issues-plan
created: 2026-12-19T18:46:21Z
closed: 2026-12-20T02:47:46Z
reason: "Fixed in 65a09e8: an unspecified listen address prints <this-host> with a hint, and the ssh -L line names a target the board listens on; not tried from a second machine (plan \"2026-12-19 - 01 - ready-issues-plan\", archived in e7d7238)"
---

Seen on 2026-12-19: `capcom board open --listen 0.0.0.0:<port>` prints `http://[::]:<port>/?t=<token>` in the `board:` and `join:` lines. It names no host, so another machine cannot reach the board with it (inferred; no second machine was used). With `--listen <LAN address>:<port>` the address is right, but the `ssh -L <port>:127.0.0.1:<port> <this-host>` line names a target that refuses connections, since the board listens only on the LAN address. `docs/site/concepts/boards.md` says `open` warns about `--listen` on stderr; the warning is on stdout.

## Why

`--listen` exists for other machines, and what it prints is what the user copies there.

## Acceptance

- With --listen on an unspecified address, the printed address and join command work from another machine, or the output says to put this machine's address in.
- The ssh -L line names a target the board listens on, or is left out.
- The manual names the stream the warning goes to.
- A test with a real server on 0.0.0.0:0 checks the printed address.
