---
title: Copying text in a browser session never reaches the clipboard
status: done
type: bug
priority: 2
created: 2026-12-19T16:54:31Z
closed: 2026-12-19T19:02:46Z
reason: "The page now handles OSC 52 and writes the copied text to the browser's clipboard; a read request is ignored. Verified by a second agent with Playwright in Chromium, Firefox and Linux WebKit: accents, CJK and joined emoji copied exactly, nothing ran on the serving machine, 11 read or malformed sequences had no effect, a refused write left the session running, and Shift+drag with Ctrl+Insert works. The test in internal/uiweb fails without the handler. Not verified: real Safari and macOS."
---

In `capcom ui --web`, dragging over text in the detail pane shows `copied N chars` in the status
bar, but the browser's clipboard does not change. The server sends the OSC 52 sequence; the page
drops it, because the vendored xterm.js registers no OSC 52 handler and `internal/uiweb/app.js`
adds neither one nor the clipboard addon. Observed on 2026-12-19 at `1fceb6f` in Chromium, where
the clipboard was read back unchanged, and in Firefox and Linux WebKit, where the page made no
clipboard write.

## Why

The notice claims a copy that did not happen, and the manual promises one
(`docs/site/getting-started/terminal-ui.md`, "Copy through the browser only"). A browser session
has no other copy path, since the host clipboard is switched off there on purpose.

## Acceptance

- After a drag in the detail pane of a browser session, the browser's clipboard holds the dragged
  text, non-ASCII text included; the serving machine's clipboard and tmux buffer stay unchanged.
- A clipboard read request (OSC 52 with `?`) from the server side is never answered.
- A browser that refuses the clipboard write leaves the session running, and the manual says what
  the user can do then.
- A test in `internal/uiweb` fails when the page no longer handles OSC 52.
