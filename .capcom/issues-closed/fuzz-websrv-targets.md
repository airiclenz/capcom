---
title: CI does not fuzz the web layer's parsers
status: done
type: chore
priority: 3
created: 2026-12-22T08:51:52Z
closed: 2026-12-22T10:31:42Z
reason: "Fixed in 9cfc7cd: fuzz.yml runs FuzzParseHead and FuzzReadFrame; both passed in the Fuzz run of e7d04a1."
---

`internal/websrv` has two fuzz targets, `FuzzParseHead` for an HTTP request head and
`FuzzReadFrame` for a websocket frame. `.github/workflows/fuzz.yml` lists its targets by hand and
lacks both, so CI runs only their seed inputs. These parsers read bytes from the network once
`capcom board open --listen` is used.

## Acceptance

- `.github/workflows/fuzz.yml` runs both targets, and the Fuzz workflow passes on `main`.
