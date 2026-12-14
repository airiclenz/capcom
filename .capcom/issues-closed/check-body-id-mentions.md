---
title: A misspelt item id in an issue or Note body passes check
status: done
type: task
priority: 3
labels: [agent-ergonomics]
plan: 2026-12-14 - 00 - open-issues-plan
created: 2026-12-14T20:52:24Z
closed: 2026-12-14T22:19:44Z
reason: resolved by plan 2026-12-14 - 00 - open-issues-plan (archived in 00fd1ae), item 5
---

An issue or Note body that names another item by id gets no check that the id exists. `capcom check` verifies Note Refs (files, directories, symbols), not item ids written in body text, so a typo in an id passes every write and every check.

Seen 2026-12-14 in a consuming repository: an issue body said "d2-desktop-desktop says desktop first" where the Note is `d2-desktop-first`. Nothing flagged it.

Which mentions count is the open design question: every token shaped like an id gives false hits on ordinary hyphenated words, so a narrower rule is likely needed, for example backticked id-shaped tokens only, tokens that share a prefix family with existing ids (`d2-…`), or a near-miss match against existing ids. Decide the rule in this issue before building it.

## Why

Cross-references are how issues and Notes point agents at the decision behind them; a dangling one sends the reader nowhere and looks valid.

## Acceptance

- The rule for which body tokens count as id mentions is chosen and written into this issue
- `capcom check` reports a mention under that rule that names no issue or Note, as a `warning:` line with the file, the line and the closest existing id when one is near
- The rule gives no warning on the bodies of capcom's own `.capcom/` store as it stands, apart from real dangling mentions
- Tests cover a dangling mention, a valid one and an ordinary hyphenated word that must not be flagged

## Rule

Decided 2026-12-14:

- A mention is an inline code span (in backticks) whose whole text is shaped like an id, the pattern `[a-z0-9]+(-[a-z0-9]+)+`, on a body line outside any fenced code block. Unbackticked words are never mentions.
- A mention that names an issue (open or closed), a Note or an Alias is valid.
- Any other mention is dangling when an issue id, Note id or Alias lies within edit distance 2 of it, and check names the closest one. A candidate equal to the mention once the digits are removed from both (`adr-0076` beside `adr-0016`) is no near miss, and a mention more than 2 edits from every id is not reported.
- Scope: the bodies of open issues and of Notes. Closed issues are not scanned; their ids still count as valid targets.
- Only `capcom check` reports mentions, as `warning:` lines that leave the exit code as it is; create and update do not check them.
