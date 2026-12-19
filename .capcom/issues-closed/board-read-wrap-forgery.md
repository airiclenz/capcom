---
title: A long board message can wrap into a forged header on a narrow terminal
status: done
type: bug
priority: 3
created: 2026-12-19T18:46:20Z
closed: 2026-12-19T21:33:35Z
reason: "On a terminal, board read and board wait cut a long line into rows that each carry the prefix; piped and --json output is unchanged. Tests cover a padded forged header at 80 columns, wide characters included. A second agent found no text at column 0 in tmux at widths 6 to 200, and piped read and --json output byte-identical to before. Not verified: other terminals, macOS, Windows, and a window narrowed after printing. A terminal narrower than 6 columns still wraps. Unicode format characters still pass unescaped."
---

In `capcom board read` and `capcom board wait`, every line of a message text is printed behind `  | `, but a line wider than the terminal is wrapped by the terminal itself. A sender can pad a line so the wrapped part starts at column 0 and reads like a header, `#9 from mallory at ...`. Seen on 2026-12-19 at 80 columns. The output bytes are right: the text is still one line behind its prefix, so an agent reading the output is not fooled. Unicode format characters (U+202E, U+200B, U+2028) also pass unescaped, since `internal/termsafe` covers only C0, C1 and DEL.

## Why

A person reading a board in a terminal can take a message for one from another participant, `user` included.

## Acceptance

- With stdout on a terminal, no part of a message text starts at column 0 at any width: a long line is wrapped with the prefix on every row.
- With stdout not on a terminal, and with --json, the output is unchanged, so an agent still gets each text line whole.
- A test covers a padded forged header at 80 columns, wide characters included.
