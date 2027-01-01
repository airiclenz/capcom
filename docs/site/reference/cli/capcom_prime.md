---
title: "capcom prime"
description: "Print the session Briefing: ready work, locks, other branches and store health"
sidebar:
  order: 1
---

## capcom prime

Print the session Briefing: ready work, locks, other branches and store health

### Synopsis

Print the Briefing an agent session starts with: the Ready Issues, split into those with a plan and those without, each list capped at 15; the Issues in progress; the Tree locks held in every worktree; changes to Issues on other branches that are not merged yet; Note refs that no longer resolve, and those a clone lacks; and the number of problems capcom check finds.

A Ready Issue another worktree of the clone has started is marked `-- taken in <worktree> by <holder>`, as capcom ready marks it.

While capcom ui --web serves this worktree, a line after the Tree locks names its URL.

While this worktree hosts a capcom board, a line names its address; while it keeps the record of a board it joined, a line names the name it joined as and the unread count it last saw. prime reads both from disk and never connects to the board.

It never fails: a part that cannot be read becomes a warning line, and the command exits 0.

init --claude-hooks and init --codex-hooks run it at session start and before compaction; init --apogee-hooks, init --omp-hooks and init --pi-hooks run it at session start and after compaction.

With --additional-context it prints the same text as the additionalContext string of one JSON object, which a GitHub Copilot sessionStart hook reads; init --copilot-hooks runs it that way at session start.

```
capcom prime [flags]
```

### Examples

```
  capcom prime          # the session-start Briefing
  capcom prime --json   # the same Briefing as a JSON envelope
```

### Options

```
      --additional-context   print the Briefing as the JSON a GitHub Copilot sessionStart hook reads
  -h, --help                 help for prime
```

### Options inherited from parent commands

```
      --json   print a versioned JSON envelope
```

### SEE ALSO

* [capcom](capcom.md)	 - A git-native issue tracker and knowledge store for coding agents

