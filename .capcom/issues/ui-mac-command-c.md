---
title: Cmd+C does not copy the selected id in VS Code and Terminal.app on a Mac
status: active
type: bug
priority: 2
created: 2026-12-22T15:08:20Z
---

On a Mac, Cmd+C is the copy key, but in `capcom ui` only ctrl+c copies the selected id. Reported by
the user on 2026-12-22 with v0.20.0, in the VS Code terminal and in Terminal.app, without tmux.

`capcom ui` copies on Cmd+C whenever the key arrives (`super+c`, sent as `CSI 99;9u`). In both
programs it never arrives:

- **VS Code** binds Cmd+C to its own Copy command, also with nothing selected, and never hands a
  Cmd key bound to a command to the program in the terminal. A user keybinding can send the
  sequence instead.
- **Terminal.app** keeps Cmd+C for Edit > Copy and sends the program nothing. No setting for passing
  it on was found, and capcom cannot react to a key it never receives.

## Why

The manual and the help screen only say that many Mac terminals keep the key, not how to get it
through, so a Mac user is left with a key that does nothing.

## Acceptance

- The manual gives a VS Code keybinding that makes Cmd+C copy the selected id in `capcom ui`, leaves
  VS Code's own copy of selected text alone, and sends nothing to a shell prompt.
- The manual says that Terminal.app does not pass Cmd+C on, and to press ctrl+c there.
- The help screen and `capcom ui --help` point to the manual for it.
- The keybinding is tried in VS Code on a Mac.

## Log

- 2026-12-22 Airic Lenz: Manual, help screen and --help changed. Verified in tmux on Linux: the bytes the VS Code keybinding sends (CSI 99;9u) copy the id in v0.20.0, and pressed twice they do not quit. Open: try the keybinding in VS Code on a Mac, then close.
