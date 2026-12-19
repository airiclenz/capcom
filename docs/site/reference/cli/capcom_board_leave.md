---
title: "capcom board leave"
description: "Forget the board this worktree joined"
sidebar:
  order: 1
---

## capcom board leave

Forget the board this worktree joined

### Synopsis

Remove this worktree's join record. The board keeps the names this worktree used, and joining again resumes them.

With no join record, leave prints the notice no joined board and exits 0.

```
capcom board leave [flags]
```

### Examples

```
  capcom board leave           # forget the joined board
  capcom board leave --json    # {state, address, name} in a JSON envelope
```

### Options

```
  -h, --help   help for leave
```

### Options inherited from parent commands

```
      --json   print a versioned JSON envelope
```

### SEE ALSO

* [capcom board](capcom_board.md)	 - Exchange messages with agent sessions in linked repositories on a board

