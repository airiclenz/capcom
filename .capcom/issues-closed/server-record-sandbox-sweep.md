---
title: A command in a sandbox can delete the record of a live board or web UI
status: done
type: bug
priority: 3
created: 2026-12-22T10:09:52Z
closed: 2027-01-01T17:07:30Z
reason: "A server now holds a lock file beside its record while it runs, and websrv.Live removes a record only when that lock is free or its file is missing (ADR 0026 amendment of 2027-01-01). Verified with bwrap on Linux: prime, board open and ui --web in a PID-namespaced sandbox keep the record of a live board and web UI; records of killed servers, also of one killed with its sandbox, are removed. Affected packages and make lint pass. Not verified: locking was not run on macOS or Windows, only built and vetted. A server or sandboxed command of an older capcom still goes by the PID."
---

`websrv.Live` takes a server for ended when a process lookup finds nothing, and removes its record.
In a sandbox with a PID namespace of its own the lookup finds nothing for a live server. `bwrap
--dev-bind / / --unshare-pid --proc /proc capcom prime` in the host worktree removed the
`board.json` of a running board, and the next `capcom board open` outside started a second board
beside it (2026-12-22). `ui-web.json` is read the same way.

The join record had the same fault, fixed under `board-unreachable-keeps-record`: `proc.HasEnded`
counts only proof, and `proc.Table` tells whether the PIDs of two processes can be compared.

## Acceptance

- From a sandbox with its own PID namespace, `capcom prime`, `capcom board open` and `capcom ui
  --web` leave the record of a live server in place.
- A record whose process has certainly ended is still removed.
