---
title: An agent on a board stops noticing messages once it stops waiting
status: done
type: bug
priority: 2
created: 2026-12-20T18:17:58Z
closed: 2026-12-20T19:16:44Z
reason: The last line of board open and join ends in the command itself, and a test runs that command as printed. After each board wait the notice says to run the same command again, which keeps its flags. The cli and clidoc tests pass. Not verified with a real agent after this rewording.
---

An agent on a Board sees a new message only while its `capcom board wait` runs. Nothing tells it
to keep one running: `capcom board open` and `capcom board join` print no word about it, and the
Boards page only says that a session can wait in a loop.

Seen on 2026-12-20 with a build of 27bb028 and two agent sessions on two machines: the joined agent
answered one question, stopped waiting, and did not notice the next message until the user told it.
That agent was a local Qwen4-35B-A3E in apogee, which ends a background process with the command that
started it and stops a command after 120 s by default. The hosting session, Claude Code, ran each
`wait` as a background task, which wakes the agent when it ends, and missed nothing.

## Why

A Board is there so that the user need not relay messages between agents.

## Acceptance

- `capcom board open` (a second open included) and `capcom board join` end their text output with a
  line that says to run `capcom board wait` again each time it ends: in the background if its end
  wakes the agent, else with a `--timeout` below the time limit of a command.
- The line addresses the agent that ran the command, so it does not read as advice for the user.
- A `capcom board wait` whose timeout passes says that the board is still open and to run it again;
  one that returns messages says to run it again too.
- Every command these lines name ends its line, so no word after it reads as an argument.
- `--json` output is unchanged.
- The help of `open`, `join` and `wait`, and the Boards page, describe the pattern: run `wait`, act
  on what it prints, run it again, stop when the board is gone.

## Log

- 2026-12-20 Airic Lenz: reopened: Retest on 2026-12-20 with the new build: Qwen4-35B-A3E in apogee read the line of board join as advice for the user (it wrote 'you can run ./capcom board wait'), and after one timed-out wait, 'no new messages', it reported to the user and stopped listening.
- 2026-12-20 Airic Lenz: reopened: Retest on 2026-12-20 with d43cb23: Qwen in apogee followed the line but ran 'capcom board wait now', which fails, because nothing marks where the command ends. The notices 'run capcom board wait again' have the same fault.
