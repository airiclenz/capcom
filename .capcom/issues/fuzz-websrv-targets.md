---
title: CI does not fuzz the web layer's parsers
status: open
type: chore
priority: 3
created: 2026-12-22T08:51:52Z
---

`internal/websrv` has two fuzz targets, `FuzzParseHead` for an HTTP request head and
`FuzzReadFrame` for a websocket frame. `.github/workflows/fuzz.yml` lists its targets by hand and
lacks both, so CI runs only their seed inputs. These parsers read bytes from the network once
`capcom board open --listen` is used.

## Acceptance

- `.github/workflows/fuzz.yml` runs both targets, and the Fuzz workflow passes on `main`.
