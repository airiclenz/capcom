---
title: "Web UI is mangled: lines break in the wrong places and depend on window size"
status: done
type: bug
priority: 1
created: 2026-12-19T08:15:15Z
closed: 2026-12-19T08:21:32Z
reason: "Cause: with a pipe as input Bubble Tea's renderer assumes a tty's ONLCR (bare LF also returns to column 0); xterm.js only moves down, so rows started where the row above ended. Fix: frameWriter in internal/uiweb/session.go turns each LF into CRLF. Verified: reproduced the staircase in headless Chromium driven over DevTools, then after the fix the screen at 109x26 matches capcom ui in tmux at 109x26 line for line, and a window resize redrew at the new size with nothing left over. Guard: TestFrameWriter_TurnsEachLineFeedIntoCarriageReturnLineFeed and TestSession_EveryLineFeedReachesTheBrowserAfterACarriageReturn fail without the fix, pass with it; internal/uiweb and internal/websrv tests, go vet and staticcheck pass. Not verified: Firefox and Safari by hand (the fix is server-side, so it is the same bytes for every browser)."
---

`capcom ui --web` (shipped by `ui-web`, commits b2fb93c..1158bc6) shows a mangled screen in the
browser. What is drawn depends on the browser window size, lines break in the wrong places, and
the content is garbled. It happens the same way in every browser tried, so the cause is most
likely capcom's side of the terminal, not one browser's quirk.

Reported by the user on 2026-12-19 after a hand test. Nothing was measured yet.

Places to look first. These are suspects, not findings:
- The size handshake: `internal/uiweb/assets/app.js` (the fit addon, the first size frame and
  the resize frames it sends) and `internal/uiweb/session.go` (the first size passed as
  `ui.Options` Width/Height, later sizes fed on `Resizes`). If the program's columns and rows
  differ from xterm.js's, every line wraps in the wrong place.
- Resize handling: whether a resize redraws the whole screen in `internal/ui` when it is not on
  a TTY (item 9 of the ui-web plan, `internal/ui/ui.go`).
- What is written to the socket: whether the program's output reaches xterm.js unchanged
  (binary frames, UTF-8 split across frames, line endings: a bare `\n` without `\r` gives this
  kind of staircase), and the colour profile and Environment chosen for a remote terminal.
- The page layout: whether `index.html`'s CSS gives the terminal element a real size before
  `fit()` runs, so the first size the page measures is not 0 or a default.

Every ui-web test drives the server with `internal/websrv/websrvtest`, never with a real
xterm.js, so none of them would catch this.

## Why

The web UI is the whole of the `ui-web` feature, and it is unusable as shipped. `agent-board`
builds on the same web layer.

## Acceptance

- In Chrome, Firefox and Safari, `capcom ui --web` draws the same screen as `capcom ui` in a
  terminal of the same columns and rows: no line broken mid-row, no garbled or overlapping text.
- Resizing the browser window redraws the UI to fit the new size, with nothing left over from
  the old size.
- A test guards the cause found, for example one that checks the size the page reports matches
  the size the program draws at, or that feeds the program's real output to a terminal emulator
  and checks the screen.
