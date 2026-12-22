---
title: Copy the selected id with ctrl+c in capcom ui
status: done
type: feature
priority: 2
created: 2026-12-22T10:46:27Z
closed: 2026-12-22T11:06:36Z
reason: "ctrl+c copies the selected id, or the highlighted text, in capcom ui; a second ctrl+c while the notice shows quits. Cmd+C copies and never quits. Verified: the whole test suite; by a second agent in tmux on every tab, in the dependency view, with a held lock at 80 columns and in the prompts, and in Chromium and Firefox through capcom ui --web. Its findings (hidden highlight, quit warning cut by a long id, demo recording's quit key) were fixed after that and checked by tests and a tmux run only; no demo take was recorded. Not verified: a real Mac, Safari, which Mac terminals pass Cmd+C on, and Windows."
---

`capcom ui` has no way to copy the id of the Issue or Note the cursor is on. A drag over the detail
pane's text copies text, but the sidebar's rows cannot be copied, and ctrl+c quits the UI, as `q`
does. Wanted: ctrl+c, or Cmd+C where it reaches the UI, puts the selected id on the clipboard.

## Why

An id is what a user hands to an agent or types after a capcom command. Today it has to be typed
from the screen, and the usual copy key closes the UI instead.

## Decisions

Made by the user on 2026-12-22:

- ctrl+c copies, and a second ctrl+c while its notice still shows (about 2 seconds) quits. `q`
  quits as before.
- While dragged text in the detail pane is highlighted, ctrl+c copies that text again, not the id.

Following from them: another key or a click between two ctrl+c makes the second a first one again, so
copying two ids in quick succession never quits.

## Acceptance

- On the Issues, Ready, Knowledge and Closed tabs ctrl+c copies the id of the selected Issue or
  Note over the same routes as a drag, and the status bar shows `copied <id>` and that ctrl+c again
  quits. In the dependency view it copies the id of the row under the cursor.
- With nothing selected, and on the Board tab, ctrl+c copies nothing, says so, and a second one
  quits.
- With highlighted text, ctrl+c copies that text and keeps the highlight.
- In a confirmation, a text prompt, the status picker and the help screen ctrl+c quits at once, as
  before.
- Cmd+C copies the same way in a browser session on a Mac and in a terminal that passes the key on,
  and never quits. Text selected in the page itself is still copied by the browser.
- The help screen, `capcom ui --help` and the manual name the keys, and say that many Mac terminals
  keep Cmd+C for themselves.
