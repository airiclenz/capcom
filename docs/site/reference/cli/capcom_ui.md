---
title: "capcom ui"
description: "Open the terminal UI"
sidebar:
  order: 1
---

## capcom ui

Open the terminal UI

### Synopsis

Open the terminal UI over this store: the Ready, Issues, Knowledge, Closed and Board tabs.

The Board tab shows the board this worktree joined or hosts, from <git-dir>/capcom/board-join.json: its address without the token and the name it joined under, or how to open or join one when there is none.

With no argument it reopens on the tab and the selection of each tab it last had in this worktree, kept in <git-dir>/capcom/ui-state.yaml, and on the Ready tab the first time.

A tab name opens that tab, and an id after it selects that Issue or Note there; the arguments win over what was kept. The board tab takes no id.

It needs a terminal: when stdin or stdout is not one, it fails.

With CAPCOM_UI_TRACE set to a path, it appends to that file one line per detail-pane read event (requested, applied, stale, rendered, slow-read notice), per wait over 100ms for the store, and per change of the detail pane it draws, each a UTC time, an event and key=value fields; a path it cannot open fails it before the screen opens.

ctrl+c copies the id of the selected Issue or Note, or the highlighted text of the detail pane; pressed again while the status bar says so, it quits, as q does at once. Cmd+C copies too where the terminal passes it on; many Mac terminals keep it for themselves, and the manual's terminal UI page says how to pass it on in VS Code.

With --web it serves the UI to a browser instead, in the foreground, and needs no terminal. It listens on 127.0.0.1 on a free port and prints two lines: the URL to open, which carries the server's token, and the ssh -L form that reaches it from another machine.

Its record, the token included, is <git-dir>/capcom/ui-web.json (mode 0600), one live server per worktree: while one runs, capcom ui --web prints its URL and exits 0, and warns that its settings stand when given --idle or --allow-writes.

A tab and an id open every new browser session there. At most 4 browser sessions run at once, each read-only unless --allow-writes is given, which lets them write to issues and post to the board as user; none runs $EDITOR or writes the host clipboard. CAPCOM_UI_TRACE applies to the terminal UI only.

It stops after --idle (30m by default, at least 1m) with no browser connected or loading, when the process that started it is gone, and on an interrupt, each time exiting 0 with one line on stderr saying why.

--json applies only with --web: it prints one envelope once the server is up, kind ui-web, its data the url, port, pid and reused, true when the server was already running.

```
capcom ui [issues|ready|knowledge|closed|board] [id] [flags]
```

### Examples

```
  capcom ui                           # the last tab and selection in this worktree
  capcom ui issues                    # the Issues tab
  capcom ui issues login-timeout-race # the Issues tab with that Issue selected
  capcom ui knowledge store-layout    # the Knowledge tab with that Note selected
  capcom ui closed login-timeout-race # the Closed tab with that closed Issue selected
  capcom ui board                     # the Board tab
  capcom ui --web                     # serve it to a browser, read-only
  capcom ui --web issues --allow-writes # every browser session on the Issues tab, writes allowed
```

### Options

```
      --allow-writes    with --web, let browser sessions write to issues and post to the board
  -h, --help            help for ui
      --idle duration   with --web, stop after this long with no browser; at least 1m (default 30m0s)
      --web             serve the UI to a browser instead of this terminal
```

### Options inherited from parent commands

```
      --json   print a versioned JSON envelope
```

### SEE ALSO

* [capcom](capcom.md)	 - A git-native issue tracker and knowledge store for coding agents

