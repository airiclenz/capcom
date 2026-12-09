---
title: Keep closed issues in .capcom/issues-closed/, moved automatically on close and reopen
status: done
type: feature
priority: 2
plan: 2026-12-09 - 00 - closed-issues-dir-plan
created: 2026-12-09T13:16:38Z
closed: 2026-12-09T17:20:58Z
reason: Resolved by plan 2026-12-09 - 00 - closed-issues-dir-plan (archived a8f406e); update --status still refuses to cross the closed boundary, per the plan's ratified design
---

Every Issue, open or closed, lives under `.capcom/issues/`. Once hundreds are closed, browsing
the directory (in an editor, a file tree or `ls`) no longer shows what is still open: the few open
files drown among the closed ones. Here 131 of 134 issue files are closed.

Wanted: closed issues live in a separate root, `.capcom/issues-closed/`, and capcom moves an issue
between the two roots by itself whenever it is closed or reopened.

Design (settled in a grilling session, 2026-12-09):

- **What counts as closed.** An issue whose status is in the `done` or `dropped` category
  (ADR 0003: rules read the category, never the status name). Every other category stays in
  `issues/`. A standing issue never closes, so it never moves.
- **Mirrored tree.** A closed issue sits at the same relative path in `issues-closed/` that it
  would have in `issues/`, and each issue moves alone: a closed child of an open or standing parent
  goes to `issues-closed/<parent>/<child>.md` while `<parent>.md` stays in `issues/`. So a
  children directory may exist in one root without its parent's file in that root; the parent's
  file is in the other. This amends ADR 0001 (the directory tree is the hierarchy): the hierarchy is
  the union of both roots.
- **Writes move.** Every capcom write that changes the category into or out of closed moves the
  file: `close`, `finish`, `reopen`, `update --status`, `apply` and `capcom ui`. A directory left
  empty by a move is removed. Output is unchanged except that the issue's `path` names its new
  location. capcom still runs no writing git command; git sees a rename.
- **check heals.** `capcom check` moves every issue that sits in the wrong root (after a hand edit
  of `status:` or a merge) and prints one line per move, `moved: <id> -> <path>`; moves alone do
  not fail it. Since check now writes, it warns under another session's Tree lock like any capcom
  write. With the post-merge hook running check, a merge heals itself.
- **Same id in both roots** (for example a merge where git did not see the rename) is a check
  problem, never resolved automatically.
- **Rollout.** The layout applies from store format 7 only. `capcom upgrade` raises a store to 7,
  moves every existing closed issue and extends the `capcom-log` merge rule in `.gitattributes` to
  `.capcom/issues-closed/**/*.md`. `capcom init` creates format-7 stores. A store at format 6 or
  below behaves exactly as today, and an older binary refuses a format-7 store (ADR 0009), so it
  can never miss closed issues.

## Why

A human reviewing agent work, or an agent listing files, should see what is open at a glance in the file tree, without capcom commands.

## Acceptance

- At store format 7, closing an issue (close, finish, update --status to a done or dropped status, apply, capcom ui) moves its file to the mirrored path under .capcom/issues-closed/, and reopening (reopen, or a status change out of done/dropped) moves it back under .capcom/issues/.
- A closed child of an open or standing parent lands at issues-closed/<parent>/<child>.md while the parent file stays in issues/; a reopened child of a closed parent lands at issues/<parent>/<child>.md.
- A directory emptied by a move is removed; capcom mv of an issue moves its descendants in both roots.
- capcom check moves every issue in the wrong root, printing moved: <id> -> <path> for each, and does not fail on moves alone; it warns under another session's Tree lock like any write.
- The same id in both roots is reported by capcom check as a problem and left alone.
- Index, reindex, list/show/search, the Elsewhere branch scan, export and capcom ui find issues in both roots.
- capcom upgrade to format 7 moves every existing closed issue and adds .capcom/issues-closed/**/*.md to the capcom-log rule in .gitattributes; capcom init starts at format 7; a store at format 6 or below behaves as today.
- A new ADR records the layout as an amendment to ADR 0001; docs/site/reference/file-format.md and the store-layout Note describe issues-closed/.
