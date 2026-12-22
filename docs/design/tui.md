# capcom ui: a terminal UI

Status: design agreed 2026-10-15; implemented, and this document matches the build. Decisions
recorded in ADR 0011 (user-level config), ADR 0012 (shared ops package) and ADR 0013 (the UI
checks the Tree lock). The user manual page is `docs/site/getting-started/terminal-ui.md`.

## Purpose

`capcom ui` is a terminal UI for a person working next to coding agents: they watch the issues
and Knowledge change while agents work, and make the small changes a supervisor makes (claim,
status, close, a log line) without leaving the terminal. Anything larger opens the file in
`$EDITOR`. It ships in the capcom binary, through the same release channels.

It is a viewer with light writes, not an editor: it never creates, renames, moves or removes a
node, and it never edits dependencies, labels or titles.

## Command

```
capcom ui [issues|ready|knowledge|closed|board] [id]
```

- No argument reopens on the tab and each tab's selection last saved for this worktree in
  `<git-dir>/capcom/ui-state.yaml` (ADR 0015), and on Ready with no file. A tab name opens that
  tab; an id after it also selects that Issue or Note there (resolving aliases as `show` does).
  The arguments win: with a tab name every tab still selects its stored id, except the one an id
  names. An id the tab does not hold is a status-bar notice; a stored id that is gone or not on its
  tab, or a stored tab name this binary does not know, falls back to the first row or Ready
  silently. A stored id the Issues or Knowledge tree still holds, closed or retired among them, is
  selected and revealed. `board` takes no id: an id after it is a usage error.
- It needs a terminal: when stdin or stdout is not a TTY it fails with an error and exit code 1.
- `--json` does not apply and is refused.

## Layout

```
 Issues  │  Ready  │  Knowledge  │  Closed  │  Board  v0.7.0 · capcom
─────────────────────┬───────────────────────────────────────────────
▼ capcom-ui        ┃ │ Ready queue view                             ┃
┝ ▶ ready-view     ┃ │                                              ┃
┕ ▼ issue-detail   ┃ │ status: active · P1                          ┃
  ┕ · deep-links   ┃ │ deps: knowledge-view                         │
▶ release-x        │ │                                              │
· docs-pass        │ │ Body markdown...                             │
─────────────────────┴───────────────────────────────────────────────
 lock  free · ? help · q quit
```

- **Tab bar**: Issues, Ready, Knowledge, Closed, Board, in that order for `1 2 3 4 5`. Each tab
  keeps its own selection, expanded nodes and filter; Board has none of the three, and no count. The open tab and each tab's selection persist across runs
  in `ui-state.yaml`, per worktree (ADR 0015): a tab change saves at once, a selection change one
  second after the last (`internal/ui/uistate.go` debounces), and quitting flushes a pending save
  and stores a tab opened by argument;
  the first failed load or save of a session is a status-bar notice. A `─` rule in the border colour sets it off from the panes,
  with `┬` above the divider, mirroring the `┴` rule above the status bar. The bar's right end reads
  `v<version> · capcom` in the muted hints style, its last character in the frame's last column,
  with the version `capcom ui` was built with; the label is left out when it would leave fewer
  than two columns after the last tab, so the tabs are never cut for it, and a click on it opens
  no tab.
- **Sidebar**: the tab's list or tree; the selected row drives the detail pane. A tree row's arrow
  is `▼` for a node whose children are shown, `▶` for one whose children are hidden and `·` for a
  leaf. Below the top level, gray connectors in the border colour lead it: `┝` for a child a later
  sibling follows, `┕` for the last child, and `│` under a non-last ancestor (blanks under a last
  one). The selection and muted highlights start after the connectors.
- **Divider**: ` │ `, the pane separator with a blank column either side. It moves: a drag on
  the `│` or a margin column, on any body row, or `<`/`>` (4 columns a press) set the sidebar's
  width, moving it in columns, at least 20 for the sidebar and 40 for the detail pane (from
  `detailLeft` to the right edge, scrollbar included). The panes reflow on every motion, and while the button is
  held the divider and its `┬`/`┴` joints draw bold in the accent colour. A double-click resets
  the default, a third of the width within 28-48. The width set is kept as `sidebarRatio`, its
  ratio of the terminal's width, so the split holds when the terminal's width changes: at every
  width the sidebar is the ratio times the width, rounded and clamped to the limits, and neither a
  resize nor the clamp changes the ratio. The ratio persists across runs as `ui.sidebar_ratio` in
  `<os.UserConfigDir>/capcom/state.yaml` (ADR 0014), beside the user config, which stays
  hand-owned: it is written once per finished drag that changed it, per resize key and per reset,
  which clears it, and once per layout toggle; a failed write is a status-bar notice
  (`cannot save the layout: `) and the width or the layout still applies. In the stacked layout (see Narrow terminals) the divider is the full-width
  `─` rule row between the panes, drawn in the border style and in `dividerActive` while dragged;
  that row alone is its hit area. A drag on it or `<`/`>` (2 rows a press, `<` up, shrinking the
  sidebar) set the sidebar's height in rows, at least 8 for the sidebar and 12 for the detail pane,
  and a double-click resets the default. The height set is kept as `stackedRatio`, the sidebar's
  rows over the body's, and persists as `ui.stacked_ratio` in the same file, apart from
  `ui.sidebar_ratio`: every save writes both ratios and the layout choice the model holds, so
  moving one divider never drops the other, and a divider change that ends unsaved (a release with no net move, a layout
  change mid-drag) restores the ratio held at the press. The one-pane layout has no divider to
  move.
- **Scrollbars**: each pane ends in a blank gutter column and a bar, apogee's: a heavy `┃` thumb
  marks the shown rows on a light `│` track, and the bar is blank while the pane's rows fit.
- **Detail pane**: the selected Issue or Note: its frontmatter as a header, then the body rendered
  as markdown. An Issue's header is its title, then status, priority and type on one line, then
  labels, parent, deps, related, plan, aliases, created, closed and reason; a Note's is its title,
  then labels, refs, retired, superseded-by and aliases. Each is a `key: value` line in the
  file's key order, left out when empty (`retired` only when true); times read in UTC to the
  minute. Followable links are Issue and Note ids only: markdown links whose target is an id,
  inline-code spans exactly matching an existing id, and the parent, deps, related, refs and
  superseded-by naming an id. URLs and file refs are styled but inert. Body links are mouse-only.
  With no Issue or Note shown and a detail read pending (a tab switch, the start), the pane holds
  one line, `loading <id>…` in the muted row style, never a silent blank; on a selection move the
  old Issue or Note stays until the new read applies (see The detail read).
- **Status bar**: the Tree lock (free, held by this worktree's other session with its purpose,
  or stale), the filter in effect, transient messages with the report of the last write, edit or
  post at their end, and key hints. That report goes ahead of the lock until the next key press, so
  its start can be read on a narrow terminal; the copy notice goes ahead of both, and the notice of a
  copy by key goes ahead of the lock for as long as it shows. The lock's text opens with
  ` lock `, the word padded with a space each side, then one plain space and the state (` lock  free`,
  ` lock  held by <holder>: <purpose> (heartbeat <age> ago)`, ` lock  stale: …`, ` lock  invalid`),
  no colon after the word. The padded word is a badge: filled with the `lock-held` colour while
  the lock is held or stale, with `lock-free` while it is free, its text black or white, whichever
  reads on the fill, and the space and state after it unstyled; invalid, unreadable and the first
  read's `reading` leave it plain. Under `NO_COLOR` a held or stale badge is drawn in reverse and
  a free one plain. Where the terminal fits both the split and the stacked layout (see Layout
  choice) and neither the help screen nor a prompt is open, the layout button fills the row's last
  3 columns, blanks padding the row between the hints and it: `───` while the split layout is on
  screen and ` │ ` while the stacked one is, the divider of the layout a toggle brings. It is
  filled with the `layout-button` colour, its glyph in the `muted` colour; under `NO_COLOR` it is
  drawn in reverse. Without the button the row is unpadded.
- **Narrow terminals** (below 90 columns): with a body of 21 rows or more (a terminal of 25 or
  more; the sidebar's 8, the rule's 1 and the detail pane's 12) the panes stack: the sidebar on
  top, a full-width `─` rule, the detail pane below, each full width with its own scrollbar, and
  every key and click but the divider's acting as side by side. The sidebar takes `stackedRatio`
  of the body's rows, rounded, or a third of them rounded down when unset, clamped to the
  minimums. A shorter body collapses to drill-down: the sidebar fills the screen, Enter opens the
  detail full width, Esc goes back. Below 90 columns the layout is chosen from the terminal's size
  alone, live on every resize, and a resize changes neither stored ratio.
- **Layout choice**: a terminal of at least 90 columns and 25 rows (`narrowWidth` and a body of
  `stackBodyMinRows`) fits both the split and the stacked layout, and there the layout choice
  picks one: `v`, or a left click on the status bar's layout button, switches to the layout not on
  screen, abandons a drag of the divider the switch takes off screen, and saves the choice as
  `ui.layout: split | stacked` in `state.yaml` (ADR 0014), with both ratios. With no choice stored
  the split layout shows. A chosen stacked layout is the narrow terminal's stacked layout, its
  divider and `stackedRatio` included. Elsewhere `v` does nothing, the button is not drawn and the
  terminal's size alone picks the layout; the choice stays stored, and applies again whenever both
  fit. A stored value other than `split` or `stacked`, or a non-string, loads as no choice,
  silently, the ratios still loading, and the next save drops it.

## Views

### Issues tab

- **Tree**: the outline `capcom list --tree` prints, collapsible, with each row's status,
  priority and type and a parent's `(<closed>/<total> closed)` progress, as
  `id  status  P<n>  type  title`. The statuses, the priorities, the types and the titles each
  start at one column, at every depth, measured over every visible row so scrolling never shifts
  them; the type column is as wide as the widest type, at most 10 cells, a longer type cut to that
  width ending in `…`. The CLI's output stays unaligned. Closed issues follow the CLI's
  default visibility; a `status:<name>` filter naming a closed-category status shows them (see
  Filter). The tree opens collapsed to the top level; selecting an id expands its ancestors, and
  a selected node the outline hides (a Closed issue) shows muted, with its ancestors, while it
  stays selected.
- **Dependency view**: `d`, on the Ready, Issues and Closed tabs, swaps the detail pane for the
  selected issue's "waits on" and "blocks" lists, both sides as `capcom dep list` prints them
  (`id  status  P<n>  title`, unaligned and without the type), a dep naming no issue marked
  missing. It has its own cursor (↑↓, j k); Enter selects that issue
  in the Issues tab; Esc or `d` returns to the detail. Moving the sidebar's selection closes it.

### Ready tab

The queue `capcom ready` prints, most urgent first, through `briefing.ReadyList`, its statuses,
priorities, types and titles aligned in columns as on the Issues tab.

### Knowledge tab

The Note tree `capcom know tree` prints, and the selected Note in the detail pane with its labels,
refs, retired flag, superseded-by and aliases. Retired and Background Notes are hidden, as in
`know tree`, and revealed muted while selected, as in the Issues tree; the tree opens collapsed to
the top level. The only write here is `e` (`$EDITOR`).

### Closed tab

The issues in a closed category, as an `index.List` over `config.ClosedCategories()`, newest
Closed time first and, on a tie, by id. Each row is `<closed date>  id  P<n>  type  title`: the Closed
time's day in UTC as `2006-01-02`, the id padded to the widest id of the whole list, and the type
padded to the widest type of the whole list, at most 10 cells, a longer type cut to that width
ending in `…`, so scrolling never shifts the types or the titles. It shares Ready's flat entry list (`internal/ui/entrylist.go`). `R`
reopens the selected issue, which leaves the tab on the next read; `e` opens its file; `a`, `s`,
`c` and `L` do nothing here. `d` opens the dependency view as on the Ready and Issues tabs.

### Board tab

One pane across the body, no sidebar, detail pane, divider or layout button
(`internal/ui/board.go`). Opening the tab reads `<git-dir>/capcom/board-join.json`; with none it
shows `no board: capcom board open, or capcom board join <address>`. With a record it shows the
board's host and port, never the token, and the joined name, then every message as
`#<seq> <from> <hh:mm>` (local time) with each text line behind `  | `, sender and text through
`termsafe.Escape`. The header stays one row; a text line wraps at white space to the pane's width,
every row behind `  | `, a word is broken only when it is wider than the pane, and a TAB becomes
four spaces. The wrapped rows are kept in the model and wrapped again only when the width or the
painter's measure changes; new messages add theirs. While the tab is shown, each tick runs at most
one `boardlink.Client.History` read above the last sequence shown (`GET /history?after=<seq>`, 10s timeout): it joins nobody,
moves no read position and is a quiet route, so watching never keeps a board alive (ADR 0026
amendment of 2026-12-19). It goes through a `Client`, never a `Session`, so a gone board leaves
the join record in place: the pane ends in `board closed` and stops reading until the tab is opened
again. A board that does not answer counts as gone only when the join record's server has ended
(ADR 0026 amendment of 2026-12-22); otherwise the pane says it is not reachable and reads on.
Another failure shows `board: <error>` until a read succeeds. A pane at its last line
follows new messages and stays there through a resize; scrolled up, the message line on its top row
stays on top.

`p` opens a one-line prompt (`post as user: `) and posts the line as `user` with ack 0, off the
update loop; a blank line posts nothing and a refusal is a `board post: <error>` notice. The post
touches no store file, so it asks no Tree lock question. A read-only (ui-web without
`--allow-writes`) session refuses `p` with
`read-only: restart capcom ui --web with --allow-writes to post to the board`. `?`, Tab, the tab
keys, the scroll keys, ctrl+l and `q` act as elsewhere; every other key and a click in the pane
do nothing, and the wheel scrolls three rows.

### Filter

`/` opens a filter line over the current sidebar: free text matches the title and body (as
`search` or `know search` does), and `status:<name>` and `label:<name>` narrow by field; every
term must hold. Enter keeps the filter, Esc on the line or from the sidebar clears it. A status
`config.yaml` does not declare, a label nothing carries, `status:` on the Knowledge tab and a
`status:` naming an open-category status on the Closed tab are reported instead. In the tree a
match keeps its ancestors, expanded, so the shape stays readable.

Text and label filters keep the default visibility. A `status:<name>` filter naming a
closed-category status (e.g. `status:done`) includes Closed issues, shown with their ancestors:
that is the route to a Closed issue in the Issues tree, to read or reopen it; the Closed tab lists
them all. There is no toggle key.

## Writes

| Key | Action | Same as |
|---|---|---|
| `a` | claim: set the first status of the doing category (`active` in the default config) | `capcom update <id> --status active` |
| `s` | pick a status from the configured statuses outside the closed categories | `capcom update <id> --status <s>` |
| `c` | close; prompts for a reason, then names the issues the close made ready | `capcom close <id> --reason <r>` |
| `R` | reopen; prompts for a reason | `capcom reopen <id> --reason <r>` |
| `L` | add a log line | `capcom log <id> <text>` |
| `e` | open the Issue or Note file in `$EDITOR` (`$VISUAL` first); the UI suspends, then runs the `capcom check` checks and shows any problem | editing by hand |

Every write goes through the shared ops package (ADR 0012), the same code path the CLI uses.
The writes act on the Ready and Issues tabs, and `R` and `e` on the Closed tab; a blank reason or
log line is refused, and an issue whose file does not parse takes no write.

**Conflicts.** Each write sends the ETag of the version on screen as if-match. When the file
changed in the meantime, the write is refused; the UI reloads the issue and asks
`changed on disk: <fields> — run <action> again? (y/n)`, naming the changed frontmatter fields,
then `body` and `log`, or `file` when nothing but the formatting changed. y re-runs the action on
the new ETag, n cancels.

**The Tree lock.** The status bar always shows it, with two short exceptions (ADR 0013): until the
next key press the report of a write goes ahead of it, and for about two seconds the notice of a copy
by key does, and a narrow terminal may cut the lock.
When another session holds this worktree's lock, live or stale, each write first asks "locked by <purpose>, write anyway? (y/n)"; `$EDITOR`
asks the same, and a lock record that cannot be read asks with its error in place of the purpose.
A write that lands after y reports "under another session's lock: <report> (<purpose>)", the
purpose read when the question was asked, or "despite an unreadable lock record: <report>"; a
conflict's re-run keeps that warning, and terminal and web sessions share the one path.
The UI never acquires, touches or releases the lock, nor calls `CheckWrites`: its writes are
single-file edits, not the multi-file changes the lock exists for (ADR 0013), and a UI write is never
the holder's, even from a process that descends from the holder process.

## Keys

```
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

`?` shows the full map. `v` toggles the layout where the terminal fits both (see Layout). Prompts (reason, log text, confirmations) take Enter to submit and Esc
to cancel; a confirmation also takes y and n.

**Repaint**: ctrl+l returns `tea.ClearScreen` wherever `handleKey` sees it, the help screen
included, so the terminal is cleared and the whole frame drawn again: the remedy for a screen a
terminal fault left blank or garbled. A prompt, the status picker and the filter line take their
keys first, so it does nothing while one is open. The editor's return clears and repaints the
same way, whether or not the editor ran.

**Detail scroll**: PgUp/PgDn scroll the detail pane a page and ctrl+u/ctrl+d half a page, from
anywhere; the sidebar keeps focus. In the one-pane narrow detail view j/k and the arrows also
scroll.

**Mouse**: a click selects a tab, a sidebar row, a dependency-view row or follows a link;
clicking a tree arrow expands or collapses. A drag on the divider resizes the sidebar and a
double-click on it resets it, the width side by side or the height when stacked (see Layout). The wheel over the sidebar moves the selection a
row, over the detail pane it scrolls three rows (or moves the dependency view's cursor). A left
click on the status bar's layout button toggles the layout as `v` does. The mouse does nothing
while the help screen or a prompt is open, and nothing but a click on the layout button while the
filter line or the status picker is open: that click toggles the layout and leaves either open.

**Selecting and copying**: on every tab a left press in the detail pane
anchors a selection and a drag extends it, across lines; the selected cells are painted in the
`selection` role over the rendered markdown. The selection is held in content coordinates
(rendered line, column), so a wheel scroll keeps it; motion outside the detail pane does not
extend it. Release copies the selected text right away: what is shown, each
line cut by display cell through `markdown.Measure`, ANSI codes stripped, trailing spaces
trimmed, lines joined with `\n`. The copy goes out through OSC 52 (`tea.SetClipboard`), the native
clipboard (best effort: `pbcopy`, `wl-copy`, `xclip`, `xsel`, `termux-clipboard-set` or
`clip.exe`, the Win32 API on Windows) and, when `TMUX` is set, `tmux load-buffer -w -`; a
clipboard or tmux program that `PATH` resolves inside the working tree is refused and never runs.
The status bar shows `copied N chars` for about two seconds, even when a native or tmux write
fails. A bare click (press and release on one cell) selects nothing and copies nothing: it
follows a link as before, and a drag over blank cells only copies nothing. A keypress other than ctrl+c
and Cmd+C, a press elsewhere, loading another Issue or Note, or a re-render that changes a line the selection spans
clears it. Elsewhere on the screen (the sidebar, the dependency view, the help screen), terminal
text selection still needs shift-drag (or the terminal's own modifier), as mouse reporting is on.

**Copy keys**: ctrl+c, and Cmd+C (`super+c`) where a terminal passes it on, copies the highlighted
text, or with none the id under the cursor: the dependency view's row while it is open, otherwise
the sidebar's selection, on one line with control bytes escaped. It takes the routes above, and the
notice is `copied <id>`, or `nothing to copy` with no id. ctrl+c also arms the quit: `ctrl+c again
quits` takes the place of the key hints, which no long id cuts, and another ctrl+c while it shows quits; any other key, a click, the
wheel or a newer notice disarms it. Cmd+C never quits. A confirmation, a text prompt, the status
picker and the help screen quit on the first ctrl+c, and the filter line ignores it. Terminal.app and
VS Code keep Cmd+C for their own copy; the manual gives a VS Code keybinding that sends the key. In a web
session xterm.js sends nothing for Cmd+C, so the page sends `CSI 99;9u`, unless text is selected in
the page itself.

## Live refresh

The UI polls about once a second: it refreshes the index (the existing incremental refresh, which
stats every file and re-parses only changed ones), re-reads the Tree lock for the status bar, and
redraws when any Issue or Note changed. Selection,
expanded nodes and scroll position survive a refresh; when the selected node vanished, the
selection moves to its parent or nearest sibling.

Each poll first compares `config.yaml`'s modification time and size with what the UI loaded: on a
change it re-opens the store and the index on it, so a refresh never rebuilds the index under a
stale config; a `config.yaml` it cannot use keeps the old one in effect, with the error in the
status bar, until the file changes again. An index another capcom version rebuilt (its schema
version is not this binary's) stops polling with `index changed by another capcom version: restart
capcom ui`; the UI never rebuilds it back. The filter in effect is matched again on every reload.

The index is not safe for concurrent use, so one session owns it: the poll, reads and writes
all run as Bubble Tea commands serialised through its mutex. `Index.Refresh` is the exported
refresh for this: it runs the full incremental refresh every call, as `Open` does, and reports
whether any Issue or Note changed. Each access names its purpose as it takes the mutex (`the index
poll`, `a write`, `the editor's check`, else `another read`), and `session.holder` reports it
and since when, under a mutex of its own, so it answers while the session's is held.

### The detail read

The detail pane has at most one pending read: `requestDetail` and `requestNoteDetail` number each
read they ask for with the next `detailSeq` and make it the pending one, so a read asked for later
supersedes it. An answer applies only while it is the pending read's and the sidebar still
selects its id on the tab of its kind; the pending read's answer clears it, applied or dropped.
A read the pane does not need is not asked for: not while a read of the same id is pending, nor
for the id already shown, and landing on the shown id drops a pending read of another. A re-read
of the shown id that is dropped or superseded before it answers marks it outdated, and landing on
an outdated shown id reads it again, so a live refresh's edit is not lost to a key away and
back. A tab switch empties the pane and drops the pending read, so the new tab's read shows the
loading line.

**The watch.** Each request also starts a tick: 2 seconds on, while that read is still pending,
the status bar reports `reading <id>: waiting <N>s`, followed by ` on <purpose>` while the
session's mutex is held, and the tick repeats each second. A tick for a read no longer pending
changes nothing, and the report goes when the read applies or is superseded.

**The trace.** `CAPCOM_UI_TRACE=<file>` makes `ui.Run` open that file for appending (mode 0600)
before the screen opens, failing with `CAPCOM_UI_TRACE: <path>: <error>` when it cannot, and close
it after the session. One line per event, a UTC time to the millisecond, the event and
`key=value` fields: `requested`, `applied` and `stale` (with its reason: `deselected`,
`selection-moved`, `other-tab` or `superseded`) for each read; `rendered` with the line count;
`watch` with the status bar's report; `wait` for an access that waited on the session's mutex past
100ms, with the holder it found; and `drawn`, the detail pane `View` drew, its text rows, left
column, width and rows, written only when it differs from the last. A pane drawn with text over a
blank screen is then the terminal's fault, a pane drawn blank the model's. Unset, the tracer is
nil and costs nothing. `internal/ui/interleave_test.go` drives randomized interleavings of
selection moves, tab switches, answers and ticks against these rules.

No file watcher: polling needs no new dependency, behaves the same on every OS, and reuses the
refresh the CLI already trusts.

## Theme

Set in the user-level config (ADR 0011), `<os.UserConfigDir>/capcom/config.yaml`:

```yaml
ui:
  theme: auto        # auto | dark | light
  colors:            # optional overrides, per role
    accent: "#7aa2f7"
    status-doing: "#9ece6a"
```

- `auto` (the default) asks the terminal for its background colour and picks the light or dark
  preset; until the terminal answers the background counts as dark.
- The presets' colours live in `internal/ui/schemes/dark.yaml` and `light.yaml`, embedded in the
  binary: one quoted `"#rrggbb"` per role, or `""` for no colour, which only `priority-2` has.
- Overrides name roles, not elements: `accent`, `border`, `muted`, `link`, `selection`, `heading`,
  `code`, one per status category: `status-todo`, `status-doing`, `status-waiting`,
  `status-done`, `status-dropped`, one per priority: `priority-0`, `priority-1`, `priority-2`,
  `priority-3`, `priority-4`, the status bar's lock badge: `lock-held`, `lock-free`, and
  the status bar's layout button: `layout-button`. A value is a quoted `"#rgb"`/`"#rrggbb"` or a number 0-255.
- An Issue's `P<n>`, in every row that shows it (Ready, Issues, Closed, the dependency view) and in
  the detail header, is painted in its priority's role: red for P0, which is also bold so it shows
  under `NO_COLOR`, amber for P1, none for P2, the default, and muted and dimmer still for P3 and
  P4. The header's `P<n>` is painted after the markdown renders, so a pane narrow enough to wrap
  the status line before the `P<n>`, moving it to the next line, leaves it plain.
- The selected row of a list is filled with the `selection` colour, its text in its usual colours
  (a status keeps its category's); under `NO_COLOR` it is drawn in reverse instead.
- `NO_COLOR` turns colour off, whatever the config says.
- The file is created the first time `capcom ui` starts, with every key present as a commented
  default; no other command reads or creates it. It is read once, at start.
- It is lenient: an unknown key or role is a warning in the status bar; a file that cannot be used
  is an error there, and the UI runs on the defaults.

## Architecture

- **`internal/ui`**: the Bubble Tea v2 model, views and widgets. `cli` adds a `ui` command that
  hands it the opened store and index.
- **`internal/ops`**: the write glue moved out of `internal/cli` (`editIssue`, `editNode`,
  `closeResult`, the dep and log helpers), so the CLI and the UI share one path (ADR 0012). Reads
  go straight to `index`, `briefing`, `tree` and `issue`.
- **`internal/outline`**: the issue and Note outline builders (`outline.Issues`, `outline.Notes`),
  moved out of `internal/cli`, so `list --tree`, `know tree` and the UI's trees build one outline.
- **`internal/ui/markdown`**: the markdown renderer of the detail pane.
- **`internal/userconfig`**: loads and creates the user-level config (ADR 0011), loads and
  saves the state file `state.yaml` (ADR 0014), and loads and saves the per-worktree
  `ui-state.yaml` (ADR 0015), whose path under the git dir `internal/ui` passes in.
- **Dependencies**: `charm.land/bubbletea/v2`, `charm.land/lipgloss/v2`, `charm.land/bubbles/v2`.
  They declare go 1.25.0 and need `golang.org/x/sys` v0.46, so `go.mod` declares go 1.25.0 and
  `x/sys` v0.46.0 (up from go 1.24.0 and v0.37). CI and release read `go.mod` and build with
  `CGO_ENABLED=0`; the charm libraries are pure Go, so the six release targets are unaffected.

### Taken from apogee

- **Copied** into `internal/ui/markdown`: `internal/tui/markdown.go` and `internal/tui/mdtable.go`
  (headings, fenced code, bullet and numbered lists, GFM pipe tables, inline code and bold), with
  the wrap and width helpers they use and a small capcom theme in place of apogee's `theme`.
- **Added to the copy**: links (rendered and clickable, for issue and Note ids and refs) and
  blockquotes.
- **Ported as is**: `listCursor` from `internal/tui/listsurface.go` (move, clamp, keys, wheel),
  as `internal/ui/listcursor.go`.
- **Ported**: the scrollbar, from `Model.renderScrollbar` in `internal/tui/model.go` and
  `scrollbarThumb` in `internal/tui/boxdraw.go`, as `internal/ui/scrollbar.go`, with its `┃`
  thumb and `│` track glyphs and the blank gutter before the bar.
- **Ported**: the detail pane's drag selection, from `transcriptSel`, `spanUnchanged`,
  `shadeCells` and `transcriptSelectionText` in `internal/tui/mouse.go`, as
  `internal/ui/selection.go`, measuring through `markdown.Measure` (ADR 0030's one width
  authority).
- **Ported**: the clipboard routes, from `internal/tui/clipboard.go`,
  `internal/present/clipboard.go` and the working-tree fence in `internal/security/execsafety.go`:
  OSC 52, the native clipboard and tmux, as `internal/clipboard` and `internal/ui/clipboard.go`.
- **Written new**: the tree sidebar, the tab bar, mouse hit-testing, the layout. apogee's
  `panes.go` serves its own model, and capcom borrows its patterns, not its code; from apogee's
  `mouse.go` only the selection is ported, the rest of capcom's mouse handling is its own.
- A shared module comes later, if ever: only once both UIs exist and show what they share.

## Testing

Per the Note `cli-test-harness` and ADR 0007:

- Tests drive the model with key, mouse and window-size messages at a fixed size, against a
  temporary store built the way `runCLI` builds one. No real terminal, never parallel.
- `View()` is compared with golden files for each tab, the narrow one-pane and stacked layouts,
  the help screen, prompts and a conflict.
- Behaviour tests cover each write, the ETag conflict, the lock confirmation, live refresh keeping
  the selection, and the first-start creation of the user config.
- The markdown renderer keeps its own table tests from apogee, plus links and blockquotes.

## Docs

- The manual page `docs/site/getting-started/terminal-ui.md`: tabs, keys, mouse, writes, the lock
  prompt, conflicts, the theme config.
- `go run ./cmd/gendocs` for the CLI reference page `docs/site/reference/cli/capcom_ui.md`.
- The file-format reference's section The user config describes the user-level config, its
  section The state file describes `state.yaml`, and its section The worktree state file describes
  `ui-state.yaml`.

## Out of scope for v1

Creating, renaming, moving or removing nodes; editing deps, labels, titles or bodies inside the
UI; Note writes other than `$EDITOR`; acquiring the Tree lock; a file watcher; a shared module
with apogee; a VSCode extension.
