---
title: "capcom board close"
description: "Close the board this worktree joined, for every participant"
sidebar:
  order: 1
---

## capcom board close

Close the board this worktree joined, for every participant

### Synopsis

Close the board this worktree's join record names: the board ends for every participant and its open process exits. Any participant may close it.

close then removes the join record. With no join record, or with the board already gone, it fails not_found, exit code 3. It fails the same way when the board does not answer, but then keeps the record, since only the connection may be down; leave removes it.

```
capcom board close [flags]
```

### Examples

```
  capcom board close           # end the board for everyone
  capcom board close --json    # {state, address, name} in a JSON envelope
```

### Options

```
  -h, --help   help for close
```

### Options inherited from parent commands

```
      --json   print a versioned JSON envelope
```

### SEE ALSO

* [capcom board](capcom_board.md)	 - Exchange messages with agent sessions in linked repositories on a board

