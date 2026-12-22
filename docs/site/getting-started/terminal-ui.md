---
title: "Terminal UI"
description: "Watch the Issues, the Knowledge and the Board change while agents work, and claim, set a status, close, reopen or log an Issue, or post to the Board, from capcom ui, in a terminal or in a browser."
sidebar: { order: 4 }
---

`capcom ui` is a terminal UI for the person working next to the coding agents. It shows the Ready
queue, the Issue tree, the Knowledge tree, the closed Issues and the [Board](../concepts/boards.md)
this worktree joined, redraws them as the agents change the files and post, and makes the small
changes a supervisor makes: claim an Issue, set its Status, close or reopen it, add a Log entry,
post to the Board. Anything larger opens the file in your editor.

It is a viewer with light writes, not an editor: it never creates, renames, moves or removes an
Issue or a Note, and it never edits dependencies, labels or titles. Every write it makes is the
one the matching CLI command makes, through the same code (ADR 0012).

## Start it

```sh
capcom ui                           # the last tab and selection in this worktree
capcom ui issues                    # the Issues tab
capcom ui issues login-timeout-race # the Issues tab with that Issue selected
capcom ui knowledge store-layout    # the Knowledge tab with that Note selected
capcom ui closed login-timeout-race # the Closed tab with that closed Issue selected
capcom ui board                     # the Board tab
```

With no argument `capcom ui` reopens where you left it in this worktree: on the tab you were on,
with the Issue or Note you had selected on each tab selected again, a closed Issue or a retired
Note revealed in its tree. The first time, it opens on the Ready tab. The first argument names the
tab (`ready`, `issues`, `knowledge`, `closed` or `board`), and an id after it selects that Issue
or Note there, on every tab but `board`, which takes none; an Alias resolves as it does for `capcom show`. The arguments win: a tab name opens that
tab, and every tab still selects what it last had, except where an id names the selection. An id
the tab does not hold is reported in the status bar; a remembered one that is gone just selects
the first row.

The tab and the selections are kept in `ui-state.yaml` under the repository's git directory, beside
the index, so they are never committed and each worktree of a clone keeps its own. A change of tab
is saved at once and a change of selection a second after the last one; quitting saves what is
still waiting. A file that cannot be read is reported in the status bar, and so is the first write
of a session that fails; `capcom ui` runs on as without the file. The file is described under
[The worktree state file](../reference/file-format.md#the-worktree-state-file).

`capcom ui` needs a terminal: when stdin or stdout is not one, it fails with exit code 1. `--json`
does not apply and is refused. `q` quits, and so does ctrl+c pressed
twice; pressed once it [copies](#copying-an-id). `capcom ui --web` serves the same UI to a
browser instead and needs no terminal; see [In a browser](#in-a-browser). The flags are in the
[CLI reference](../reference/cli/capcom_ui.md).

## The screen

```text
 Issues [12]  │  Ready [4]  │  Knowledge [9]  │  Closed [31]  │  Board   vX.Y.Z · capcom
─────────────────────┬─────────────────────────────────────────────────────────────────
▼ capcom-ui        ┃ │ Ready queue view                                               ┃
┝ ▶ ready-view     ┃ │                                                                ┃
┕ ▼ issue-detail   ┃ │ status: active · P1                                            ┃
  ┕ · deep-links   ┃ │ deps: knowledge-view                                           │
▶ release-x        │ │                                                                │
· docs-pass        │ │ Body markdown...                                               │
─────────────────────┴─────────────────────────────────────────────────────────────────
 lock  free · ? help · q quit
```

- **Tab bar**: Issues, Ready, Knowledge, Closed and Board. `Tab` moves to the next one, and `1`,
  `2`, `3`, `4` and `5` open Issues, Ready, Knowledge, Closed and Board directly. Each tab keeps its
  own selection, expanded nodes and filter. Each label but Board's counts what its tab lists with
  no filter, as `Ready [4]`:
  the Issues outside a closed category, the Ready queue, the Notes the Knowledge tree shows, and
  the Issues in a closed category. With a filter in effect
  it counts the matches the tab shows over that total, as `Ready [1/4]`; a `status:` filter naming
  a closed Status counts the Closed Issues in the total too. The counts of the tabs not open are
  drawn in a dim grey. A rule under it sets it off from the
  panes. Its right end names the worktree and
  capcom's version, as `~/repos/capcom · vX.Y.Z · capcom`: the worktree's top directory, your
  home directory shown as `~`. A terminal too narrow for that shows the version alone, as
  `vX.Y.Z · capcom`, and a narrower one neither.
- **Sidebar**: the tab's list or tree. The selected row drives the detail pane. In a tree, `▼`
  marks a node whose children are shown, `▶` one whose children are hidden and `·` a node with no
  children; the gray `┝`, `┕` and `│` connectors before a row show where it sits under its Parent.
- **Detail pane**: the selected Issue or Note. An Issue shows its title, its Status, priority and
  type, then its labels, Parent, dependencies, related, plan, aliases, created and closed times and
  close reason; a Note shows its labels, Refs, retired, superseded-by and aliases. A field that is
  empty is left out, and `retired` shows only when true. The body follows, rendered as markdown:
  headings, lists, code, tables, blockquotes and links. The pane is never blank without a word:
  while it has nothing to show and the selection is still being read, as on a tab switch or at
  the start, it holds one dim line, `loading <id>…`. Moving the selection keeps the Issue or Note
  on screen until the new one is read, then shows the new one in its place.
- **Status bar**: the Tree lock of this worktree (`lock  free`, `lock  held by <holder>: <purpose>`
  or `lock  stale: <purpose>`, with the heartbeat's age), the filter in effect, notices and the
  report of the last write, edit or post, then the key hints. A new report goes ahead of the Tree
  lock until the next key press, so its start can be read on a narrow terminal. A read of the
  selection that takes longer than 2 seconds is reported there, as `reading <id>: waiting <N>s on <holder>`, brought up to date each
  second; see [A slow read](#a-slow-read). The word `lock`, with a space either side, is a
  badge: filled with the `lock-held` colour while another session holds the lock, live or stale,
  and with `lock-free` while it is free. Under `NO_COLOR` a held lock's badge is drawn in reverse.
  On a terminal that fits both the split and the stacked layout, the layout button fills the
  bar's last three columns: `───` while the panes sit side by side and ` │ ` while they are
  stacked, the divider of the layout a click switches to (see
  [Choosing the layout](#choosing-the-layout)). It is filled with the `layout-button` colour, its
  glyph in the `muted` colour, and drawn in reverse under `NO_COLOR`.
- **Scrollbars**: each pane has one at its right edge. The heavy `┃` thumb shows where the visible
  rows sit among all of them; the bar stays blank while everything fits.

Below 90 columns the panes no longer fit side by side. A terminal at least 25 rows tall stacks them
instead: the sidebar on top, a `─` rule across the screen, and the detail pane below, each pane full
width with its own scrollbar. The sidebar takes a third of the rows between the rules under the tab
bar and above the status bar, and keeps at least 8 of them while the detail pane keeps at least 12.
Every key and click acts as it does side by side. A shorter terminal shows one pane at a time: the
sidebar fills the screen, Enter opens the selected Issue or Note full width, and Esc goes back to
the sidebar. The layout follows the terminal's size as you resize it, and where the terminal fits
both the split layout, the panes side by side, and the stacked one, you choose between them.

### Choosing the layout

A terminal at least 90 columns wide and 25 rows tall fits both the split and the stacked layout.
There `v`, or a click on the layout button at the right end of the status bar, switches to the
layout not on screen; the button shows `─` while the panes sit side by side and `│` while they are
stacked. A click on the button works while the filter line or the status picker is open, and
either stays open; `v` does not, since the filter line takes it as text and the picker takes every
key. While the help screen or a prompt is open the button is not drawn.

`capcom ui` remembers the layout choice in `capcom/state.yaml`, beside the divider positions (see
[Resizing the sidebar](#resizing-the-sidebar)), and applies it whenever the terminal fits both
layouts, in every repository; without a choice the panes sit side by side. Elsewhere the size
alone picks the layout: below 90 columns as above, and below 25 rows the split layout. There `v`
does nothing and the button is not drawn, and the choice stays stored for a terminal that fits
both again. A choice that cannot be saved is reported in the status bar, as
`cannot save the layout: ` and the error, and the switch still applies.

### Resizing the sidebar

While the panes sit side by side, the divider between them moves. Drag it with the mouse, on the
`│` or the blank column either side of it, on any row of the panes; or press `<` to narrow the
sidebar and `>` to widen it, 4 columns a press. The panes reflow as the divider moves, and while
the button is held it shows bold in the accent colour. The sidebar keeps at least 20 columns and
the detail pane, its scrollbar included, at least 40. A double-click on the divider returns it to
the default width: a third of the terminal, between 28 and 48 columns.

In the stacked layout the rule between the panes is the divider, and it moves the same ways: drag
the rule row, which draws like the side-by-side divider while the button is held, or press `<` to shorten the sidebar (the rule moves up) and `>` to lengthen it, 2
rows a press. The sidebar keeps at least 8 rows and the detail pane at least 12, and a
double-click on the rule returns the sidebar to a third of the rows. The one-pane layout has no
divider to move.

The width you set is kept as a ratio of the terminal's width, so the split holds when you resize
the terminal: a sidebar a third of the way across stays a third of the way across. The stacked
layout's height is kept apart from it, as a ratio of the rows the panes share, so moving one
divider never moves the other, and resizing the terminal changes neither. `capcom ui` remembers
both ratios in `capcom/state.yaml`, beside your [user config](#theme), and starts on them the next
time, in every repository, with the layout choice; the tab and the selections are kept per
worktree instead (see [Start it](#start-it)). Where the ratio would break a limit the sidebar
takes what fits, and the ratio stays for a terminal where it fits again; a double-click reset
forgets that divider's ratio. A position that cannot be saved is reported in the status bar, as
`cannot save the layout: ` and the error, and the new one still applies. The file is
described under [The state file](../reference/file-format.md#the-state-file).

## The tabs

- **Ready** lists the queue `capcom ready` prints with no flags, most urgent first: each Issue's
  id, Status, priority and title.
- **Issues** shows the Tree `capcom list --tree` prints, each row with its Status and priority and,
  for a Parent, how many of its children are closed. Closed Issues are hidden, as in the CLI; a
  [filter](#filter) on a closed Status shows them.
- **Knowledge** shows the Note tree `capcom know tree` prints. Retired and Background Notes are
  hidden, as in `know tree`. The only write here is `e`, the editor.
- **Closed** lists the Issues in a closed category, most recently closed first: each Issue's
  Closed date (`2026-10-26`, in UTC), id, priority, type and title; two closed at the same time sort by id. The
  only writes here are `R`, which reopens the Issue and takes it off the tab, and `e`; `a`, `s`,
  `c` and `L` do nothing.
- **Board** shows the [Board](#the-board-tab) this worktree joined or hosts, and posts to it with
  `p`. It is one pane across the screen, with no sidebar, filter or detail pane.

On the Ready and Issues tabs the Statuses line up in one column and the priorities in another, at
every depth of the Tree, so they stay put as you scroll.

### Priority colours

Each priority has its own colour, in every row that shows it and in the detail header: P0 red and
bold, P1 amber, P2 (the default) in the terminal's own colour, P3 muted and P4 dimmer still. Under
`NO_COLOR` nothing is coloured and P0 stays bold. The colours can be changed per priority in the
[Theme](#theme).

Both trees open collapsed to the top level. Selecting an id, from the command line or by following
a link, expands its ancestors; a hidden one (a Closed Issue, a Retired or Background Note) shows
muted, with its ancestors, for as long as it stays selected.

### The Board tab

The Board tab follows the [Board](../concepts/boards.md) named by this worktree's join record, the
one `capcom board open` or `capcom board join` wrote. It shows the Board's host and port, never
its token, and the name the worktree joined under, then every message on the Board, oldest first
and the newest at the bottom: a header line `#<seq> <from> <hh:mm>`, in your local time, then the
text with every line behind `  | `. A line too long for the pane wraps at its words into rows that
each carry the `  | `, a word wider than the pane is broken, and a TAB shows as four spaces. A sender
or a text holding a control character shows it as visible `\xHH` text, so a message cannot move the
cursor, set the title or recolour the screen.

```text
board  127.0.0.1:32811
name   api

#1 web 09:49
  | api-limits: the 429 body now carries retry_after
#2 user 09:51
  | merged: go ahead
```

With no join record the tab says how to get one:
`no board: capcom board open, or capcom board join <address>`. It reads the join record each time
you open the tab, so a Board joined or left since shows there, and it never joins, leaves or
rewrites the record itself.

While the tab is shown it reads the Board's new messages about once a second, from every sender,
`user` and this worktree's own name included. Reading them joins no
name, moves no one's read position and does not keep the Board alive: `capcom board read` in any
session still prints what that session has not received, and a Board nobody else uses still ends
at its idle time while you watch it. A pane scrolled to its last line follows the newest message;
scrolled up, it stays where it is, and a resize keeps the message line on its top row there. The
arrows, `j` `k`, PgUp, PgDn, ctrl+u, ctrl+d and the wheel scroll it. A Board that is gone shows
`board closed` under its messages and is read no more until
you open the tab again. One that does not answer, though it may still run, shows `board not
reachable: it has ended or the connection to it is down; trying again` until it answers; a read that fails shows `board: <error>` there until one succeeds.

`p` opens a one-line prompt, `post as user: `, and Enter posts the line to the Board as `user`,
the post `capcom board post --as user` makes, so `user` joins the Board as a name of its own on
its first post. The post moves no read position, and it shows in the pane on the next read. A
blank line posts nothing, and a post the Board refuses, such as one past its 1000 messages, shows
`board post: <error>` in the status bar. A post writes nothing to the store, so the Tree lock is
not asked about. With no Board joined `p` does nothing, and neither the key hints nor the
help screen name it.

`?`, Tab, `1` to `5`, ctrl+l, ctrl+c and `q` act there as on every tab, though ctrl+c finds no id to
copy there. Every other key does nothing on the
Board tab: Enter, Esc, the writes on an Issue, `e`, `/`, `d`, `<`, `>` and `v` among them. A click in the pane does nothing, and the layout button is not drawn.

## Keys

```text
move     ↑↓←→  j k h l
expand   → / l    collapse ← / h
tabs     Tab  1 Issues  2 Ready  3 Knowledge  4 Closed  5 Board
open     Enter    back     Esc
scroll   PgUp PgDn  ctrl+u ctrl+d
resize   < >      drag the divider, double-click resets
layout   v        copy     ctrl+c or Cmd+C the id, drag the text
filter   /        deps     d
status   s        claim    a
close    c        reopen   R
log      L        editor   e
help     ?        quit     q, or ctrl+c twice
repaint  ctrl+l   post     p
```

- The up and down arrows and `j` `k` move the sidebar's selection. On a tree, → and `l` expand the
  selected node, ← and `h` collapse it or, when it is collapsed, move to its Parent.
- PgUp and PgDn scroll the detail pane a page, ctrl+u and ctrl+d half a page, wherever the
  selection is: the sidebar keeps it. Where the detail pane fills a narrow screen, the arrows and
  `j` `k` scroll it too.
- `<` and `>` narrow and widen the sidebar, or shorten and lengthen it in the stacked layout; see
  [Resizing the sidebar](#resizing-the-sidebar).
- `v` switches between the split and the stacked layout on a terminal that fits both; see
  [Choosing the layout](#choosing-the-layout).
- ctrl+c copies the id of the selected Issue or Note, and pressed again while the status bar says so
  it quits; see [Copying an id](#copying-an-id).
- `?` shows the full key map; `?` or Esc closes it.
- ctrl+l clears the screen and repaints the whole frame, for a screen a terminal fault left blank
  or garbled. It works on every tab and on the help screen, but not while a prompt, the status
  picker or the filter line is open. The UI repaints the same way when the
  editor exits.
- `p` posts to the Board on the Board tab; see [The Board tab](#the-board-tab). The help screen
  and the key hints name it there only while a Board is joined, and leave it out in a read-only
  browser session.
- Prompts (a reason, a Log entry, a post, a confirmation) take Enter to submit and Esc to cancel; a
  confirmation also takes `y` and `n`.

### Dependencies

On the Ready, Issues and Closed tabs, `d` swaps the detail pane for the selected Issue's
dependencies, as `capcom dep list` prints them: what it **waits on** and what it **blocks**, each
row with its id, Status, priority and title. A dependency that names no Issue is marked missing.
The arrows and `j` `k` move a cursor over the rows, Enter selects that Issue in the Issues tab,
and `d` or Esc returns to the detail pane. Moving the sidebar's selection closes the view.

### Filter

`/` opens a filter line over the current tab's sidebar. Enter keeps the filter, Esc on the line
clears it, and Esc from the sidebar clears a kept one. The words of the line all have to match:

- free text matches the id, title and body, as `capcom search` (or `capcom know search` on the
  Knowledge tab) finds them when an item holds every word; the filter does not fall back to items
  holding only some of the words;
- `status:<name>` keeps the Issues in that Status; the Status must be declared in
  `config.yaml`, and Notes have none. On the Closed tab it must be a closed Status: an open one,
  such as `status:active`, is reported in the sidebar, as `status:` is on the Knowledge tab;
- `label:<name>` keeps the Issues or Notes carrying that Label; some Issue or Note must carry it.

In a tree a match keeps its ancestors, all expanded, so the shape stays readable. Text and label
filters keep the default visibility; a `status:` filter naming a closed Status, such as
`status:done`, is the way to Closed Issues in the Issues tab: it then shows the Closed Issues in
that Status, with their ancestors, ready to read or reopen. The Closed tab lists every Closed
Issue without one.

## Writes

The writes act on the Issue the detail pane shows, on the Ready and Issues tabs; on the Closed
tab only `R` and `e` do:

| Key | Action | Same as |
|---|---|---|
| `a` | claim: set the first Status of the doing category (`active` in the default config) | `capcom update <id> --status active` |
| `s` | pick a Status: the configured ones outside the closed categories, the cursor on the current one; Enter sets it, Esc cancels | `capcom update <id> --status <s>` |
| `c` | close: asks for a reason, then names the Issues the close made Ready | `capcom close <id> --reason <r>` |
| `R` | reopen a Closed Issue: asks for a reason | `capcom reopen <id> --reason <r>` |
| `L` | add a Log entry: asks for the line | `capcom log <id> <text>` |
| `e` | open the Issue or Note file in your editor, on every tab | editing by hand |

A blank reason or Log line is refused, as the CLI refuses one. An Issue whose file does not parse
takes no write: fix its file first, with `e`. The status bar reports each write that landed, such
as `closed login-timeout-race; now ready: session-store`.

### The editor

`e` opens the selected file in `$VISUAL`, or in `$EDITOR` when `$VISUAL` is unset; with neither
set it says so. In a browser session there is no editor: `e` shows
`the editor is not available in a web session` (see [In a browser](#in-a-browser)). The UI hands the terminal to the editor and comes back when it exits, clearing
the screen and repainting the frame, as ctrl+l does. It then runs
the [`capcom check`](../reference/cli/capcom_check.md) checks and reports the first problem in the
file you edited, else the first problem anywhere, with how many there are, or that check found
none.

### The Tree lock

The status bar always shows this worktree's [Tree lock](../concepts/tree-locks.md), except that a
write's report goes ahead of it until your next key press, and the notice of a copy by key for about
two seconds; either may push it off a narrow terminal.
While another session holds it, live or Stale, every write and `e` first asks:

```text
locked by <purpose>, write anyway? (y/n)
```

When the lock record cannot be read, the question names the failure instead. `y` goes ahead, `n`
or Esc cancels. A write that lands after `y` says so in the status bar, as
`under another session's lock: claimed alpha (<purpose>)`, or
`despite an unreadable lock record: claimed alpha` when the record could not be read. An `e` edit
starts its check report the same way, unless you close the editor without changing the file. The UI
never acquires, touches or releases the lock: its writes are single-file edits, not the multi-file changes
the lock exists for (ADR 0013). A UI write is never the holder's own, even when the UI was started
from the holder's session: it asks all the same and leaves the lock record unchanged. The same
holds in a browser session, whose writes are never the lock holder's even when the session that
holds the lock started `capcom ui --web`: the question comes first and the warning comes with
the write's report.

### Conflicts

Each write is made on the version of the Issue on screen: it carries that version's ETag, as an
if-match. When an agent changed the file in the meantime, the write is refused and nothing is
written. The UI reloads the Issue and asks:

```text
changed on disk: status, log — run close again? (y/n)
```

The question names the frontmatter fields that changed, then `body` and `log`, or `file` when only
the formatting did. Read the new version in the detail pane: `y` runs the action again on it, `n`
cancels.

## Live refresh

The UI polls about once a second: it refreshes the index, the same incremental refresh the CLI
runs, and redraws when an Issue or a Note changed. Selection, expanded nodes, scroll position and
the filter survive a refresh; when the selected node is gone, the selection moves to its Parent
or nearest sibling. The Tree lock in the status bar is read again on every poll.

A change to `config.yaml` re-opens the store on the new config. One the UI cannot use keeps the
previous config in effect, with the error in the status bar, until the file changes again. When
another capcom version rebuilt the index, polling stops with `index changed by another capcom
version: restart capcom ui`.

### A slow read

Everything the UI reads or writes takes its turn on the index, one access at a time: the poll,
each read and each write. A read of the selection still waiting after 2 seconds is reported in the status bar, with the whole
seconds it has waited and, while something else has the index, what that is:

```text
reading login-timeout-race: waiting 3s on the index poll
```

The holder is `the index poll`, `a write`, `the editor's check` or `another read`; with nothing
holding the index the line ends at the seconds. It is brought up to date each second, and goes
when the read is shown or a newer one replaces it, as when you move the selection on.

### Tracing the detail pane

To find out why the detail pane went blank, set `CAPCOM_UI_TRACE` to a file before you start
`capcom ui`:

```sh
CAPCOM_UI_TRACE=/tmp/capcom-ui.trace capcom ui
```

The UI appends to that file, created readable by you alone when it is missing, one line per event:
its time in UTC to the millisecond, the event, then `key=value` fields, a value holding a space
or `=` in quotes.

| Event | When |
|---|---|
| `requested` | a read of the selection is asked for: its `id`, whether it reads a Note (`note`) and its number (`seq`) |
| `applied` | that read is shown in the detail pane |
| `stale` | that read is dropped, with the `reason`: `deselected`, `selection-moved`, `other-tab` or `superseded` |
| `rendered` | the shown Issue or Note is rendered: its `id`, its `lines` and the `width` |
| `watch` | the status bar reports a slow read: its `id` and the `notice` |
| `wait` | an access waited more than 100ms for the index: its `purpose`, how long it `waited` and the `holder` it found |
| `drawn` | the detail pane drawn differs from the last one drawn: the shown `id`, the rows holding text (`text_rows`), the pane's `left` column, `width` and `rows` |

A `drawn` line with text rows over a blank screen points at the terminal, and a `drawn` line with
none at capcom. Unset, nothing is traced. A path that cannot be opened stops `capcom ui` before
the screen opens, with `CAPCOM_UI_TRACE: <path>: <error>`.

## Mouse

- A click selects a tab, a sidebar row, a dependency row or a link. A click on a tree row's arrow
  expands or collapses it.
- In the detail pane, the links that are followed are the ids of Issues and Notes: a markdown link
  whose target is an id, a code span that is exactly an existing id, and the Parent,
  dependencies, related, Refs and superseded-by naming one. A click selects that Issue in the
  Issues tab or that Note in the Knowledge tab. URLs and file references are styled but not
  followed. Body links are mouse-only.
- The wheel over the sidebar moves the selection a row; over the detail pane it scrolls three rows,
  or moves the dependency view's cursor; over the Board tab's pane it scrolls three rows.
- A drag on the divider between the panes resizes the sidebar, and a double-click on it resets
  it; in the stacked layout the divider is the rule row between the panes. See
  [Resizing the sidebar](#resizing-the-sidebar).
- A drag in the detail pane selects its text, on every tab, and
  releasing the button copies it. See [Copying text](#copying-text).
- A click on the layout button at the right end of the status bar switches between the split and
  the stacked layout. See [Choosing the layout](#choosing-the-layout).
- While the help screen or a prompt is open, the mouse does nothing. While the filter line or the
  status picker is open, it does nothing but a click on the layout button, which switches the
  layout and leaves the line or the picker open.

### Copying an id

ctrl+c copies the id of the Issue or Note selected in the sidebar, on every tab but the Board, and
the status bar shows `copied <id>` for about two seconds, ahead of the Tree lock, and `ctrl+c again
quits` in place of the key hints. In the dependency view it copies the id of the row under the cursor. While text in the detail
pane is highlighted, ctrl+c copies that text instead and keeps the highlight. Where there is no id
to copy, such as on the Board tab, it says `nothing to copy`.

A second ctrl+c while that notice shows quits the UI, and so does holding the key down. Any other
key, a click or the wheel in between makes the next ctrl+c copy again. In a prompt, the status
picker and the help screen ctrl+c quits at once; in the filter line it does nothing.

Cmd+C on a Mac copies the same and never quits, where it reaches the UI: in a
[browser session](#in-a-browser), and in a terminal that passes the key on. Many Mac terminals keep
Cmd+C for their own copy:

- **Terminal.app** does not pass Cmd+C on. Press ctrl+c there.
- **VS Code** passes it on with a keybinding. Run `Preferences: Open Keyboard Shortcuts (JSON)` from
  the Command Palette and add this entry to the list:

  ```json
  {
    "key": "cmd+c",
    "command": "workbench.action.terminal.sendSequence",
    "args": { "text": "\u001b[99;9u" },
    "when": "terminalFocus && terminalAltBufferActive && !terminalTextSelected"
  }
  ```

  Cmd+C still copies text selected in the terminal, and a shell prompt gets nothing. Any other
  full-screen program in the terminal, such as an editor, gets the key too.

### Copying text

Press the left button on the text of an Issue or a Note in the detail pane and drag: the text you
drag over is highlighted, across lines, and stays selected while you scroll the pane with the
wheel. When you release the button, the selected text is copied as it is shown, without colours
and without trailing spaces, and the status bar shows `copied N chars` for about two seconds.

A copy, of text or of an id, goes to the terminal's clipboard (OSC 52), to your system clipboard when a clipboard
program is installed (`pbcopy` on macOS; `wl-copy`, `xclip`, `xsel`, `termux-clipboard-set` or
`clip.exe` elsewhere; Windows needs none), and to tmux's paste buffer when you run inside tmux. A
clipboard program found inside the repository's working tree is never run. In a browser session
the copy goes to the browser's clipboard alone, never to the clipboard or the tmux buffer of the
machine that serves it; see [In a browser](#in-a-browser) for what to do when the browser refuses
it.

A click without a drag copies nothing: on a link it follows the link, as before. A key press other
than ctrl+c and Cmd+C, a click elsewhere, opening another Issue or Note, or a resize that rewraps the selected lines clears
the selection.

The UI turns on the terminal's mouse reporting, so a plain drag elsewhere on the screen (the
sidebar, the tab bar, the status bar) no longer selects text; only the detail pane selects on its
own. To select text anywhere else, hold Shift while you drag, or the modifier your terminal uses
to bypass mouse reporting (Option in iTerm2).

## In a browser

`capcom ui --web` serves the UI to a browser, from the same store, in the foreground of the
terminal you start it in:

```sh
capcom ui --web                       # serve it, read-only
capcom ui --web issues --allow-writes # every browser session on the Issues tab, writes allowed
```

It listens on `127.0.0.1` on a free port and prints two lines:

```text
web ui: http://127.0.0.1:41733/?t=<token>
from another machine: ssh -L 41733:127.0.0.1:41733 <this-host>, then open the same URL
```

Open the URL. Its `t` is the server's token: the first request trades it for a cookie, kept for
that port, and moves the browser on to the same address without it, so the token does not stay
in the address bar. A request without the token or the cookie is refused, and so is one that names
a host other than a loopback address. The server listens on the loopback interface only: to reach
it from another machine, run the printed `ssh -L` command there, with the serving machine's name
for `<this-host>`, and open the same URL in that machine's browser.

The page is xterm.js on xterm.js's dark default colours, and the screen, the keys and the mouse
are those of the terminal UI; the [Theme](#theme) in your user config on the serving machine
applies. A tab, and an id
after it, open every new browser session there, as they open the terminal UI. Each session keeps
`ui-state.yaml` and `state.yaml` as a terminal session does; when several sessions run, the last
to write wins.

- **Read-only unless `--allow-writes`.** Without the flag no browser session writes: `a`, `s`,
  `c`, `R` and `L` show `read-only: restart capcom ui --web with --allow-writes to change Issues`
  in the status bar, and the help screen leaves them out. `p` on the Board tab shows
  `read-only: restart capcom ui --web with --allow-writes to post to the board` and opens no
  prompt; the tab still shows the Board's messages. `--allow-writes` lets every session make the
  writes under [Writes](#writes), with the same Tree lock question, and post to the Board as
  `user`.
- **No editor.** `e` never runs `$VISUAL` or `$EDITOR`, which would open on the serving machine;
  it shows `the editor is not available in a web session`, and the help screen leaves it out.
- **Copy through the browser only.** A drag in the detail pane, ctrl+c and Cmd+C copy to the browser's
  clipboard, and never to the clipboard or the tmux buffer of the serving machine. A browser may refuse the
  copy, for one when the button was held for more than about five seconds, and the status bar
  still shows `copied N chars`. Drag again, faster, or select in the page itself: hold Shift while
  you drag (Option on a Mac), then press Ctrl+Insert (Cmd+C on a Mac). Ctrl+C goes to
  the UI, which copies the selected id; Cmd+C does too when no text is selected in the page.
  `CAPCOM_UI_TRACE` applies to the terminal UI only.
- **At most four sessions.** Each browser tab is one session, with its own copy of the UI. A fifth
  is turned away, and its page says so: close another tab and reload.
- **One server per worktree.** The server's record, the token included, is
  `<git-dir>/capcom/ui-web.json` (see
  [The web UI record](../reference/file-format.md#the-web-ui-record)). While a server runs,
  `capcom ui --web` in the same worktree starts no second one: it prints the running one's two
  lines and exits 0, with the warning `a web ui is already running: its settings stand` when you
  pass `--idle` or `--allow-writes`, since the running server keeps its own.
  [`capcom prime`](../agents/briefing.md) names the URL of a running server too.

The server stops on its own, exiting 0 with one line on stderr that says why:

| Line | When |
|---|---|
| `web ui: stopped: no browser for 30m` | no browser was connected or loading for `--idle` (30 minutes by default, at least 1 minute; never off) |
| `web ui: stopped: the process that started it is gone` | the session it was started from has ended: the first process above `capcom ui --web` that is not a shell or a wrapper, such as an agent's; with no such process it never stops this way |
| `web ui: stopped` | an interrupt, ctrl+c in its terminal or a SIGTERM |

When a session ends, the page says how: `session ended; reload to open a new one` after `q`,
the four-session line above, or, when the server stopped or the connection was lost, a line to run
`capcom ui --web` again or reload.

With `--json`, which `capcom ui` takes only with `--web`, it prints one envelope of kind `ui-web`
once the server is up; see [JSON and KV output](../reference/json-output.md#ui-web).

## Theme

The colours come from your own config file, not from the repository's: `capcom/config.yaml` in
your user config directory (`~/.config` on Linux, `~/Library/Application Support` on macOS,
`%AppData%` on Windows). `capcom ui` creates it the first time it starts, with every key present
as a commented default; no other command reads or creates it, and every repository you open shares
it.

```yaml
ui:
  theme: auto        # auto | dark | light
  colors:            # optional overrides, per role
    accent: "#7aa2f7"
    status-doing: 214
```

- `theme: auto`, the default, asks the terminal for its background colour and picks the dark or
  light preset; `dark` and `light` pick one outright.
- `colors` overrides the preset by role: `accent`, `border`, `muted`, `link`, `selection`,
  `heading`, `code`, and one per Status category, `status-todo`, `status-doing`,
  `status-waiting`, `status-done` and `status-dropped`, each covering every Status of its
  category, one per priority, `priority-0`, `priority-1`, `priority-2`, `priority-3` and
  `priority-4`, each painting the `P<n>` of an Issue's row and detail header (the presets leave
  `priority-2`, the default, in the terminal's own colour), `lock-held` and `lock-free`, the status
  bar's lock badge, and `layout-button`, the fill of the status bar's layout button. A value is a
  quoted `"#rgb"` or `"#rrggbb"` colour or a 256-colour number from 0 to 255.
- `NO_COLOR` in the environment turns colour off, whatever the file says.

The file is read when `capcom ui` starts: restart it after an edit. An unknown key or role is
ignored with a warning in the status bar, and a file that cannot be used is reported there while
the UI runs on the defaults. The full format is under
[The user config](../reference/file-format.md#the-user-config).
