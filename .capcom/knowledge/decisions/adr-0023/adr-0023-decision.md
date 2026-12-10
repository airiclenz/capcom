---
title: "ADR 0023 decision: one ext key on Issues, a flat string map sorted one key per line, shown and set by the CLI, merged by git's line merge, in a new store format"
---

An Issue file allows only the keys in the file format's Fields table, and any other key is an
error. A program that keeps its own data in a capcom store, the task manager `embed-as-datastore`
is built for, had nowhere to put a field capcom does not know: a due date, a start date, a
recurrence rule, and more later. Hidden in the body, such a field is one careless edit by a person
or an agent away from broken. ADR 0022 left the shape of a home for these fields to its own record
(`extension-field`).

**The key.** An Issue may carry one optional key, `ext`, holding the **Ext map**: data capcom
keeps for another program but never interprets. Nothing capcom decides reads it: not readiness,
not order, not the Tree, not `capcom check` beyond the rules below. Notes do not get the key;
Knowledge is written for agents to read, and no program has asked to keep data on a Note.

**The values.** The map is flat, string keys to string values (`map[string]string` in Go). A key
matches `[a-z0-9][a-z0-9_-]*`; a map holds at most 64 keys and a value at most 1 KiB. A value that
is a map or a list is an error, as are a repeated key and a key outside the pattern, and
`capcom check` reports each. A value is read as the text it spells: `due: 2026-12-24` reads as the
string `2026-12-24`, never as a date, and the program that wrote it gives it its meaning.

**The canonical form.** capcom writes the map in block style, its keys sorted, one key per line:

```yaml
ext:
  due: 2026-12-24
  recur: FREQ=WEEKLY;BYDAY=MO
  start: 2026-12-20
```

A value is written plain when a plain scalar reads back as the same text, and double-quoted
otherwise, as a value YAML would read as null, one that holds `: ` or ` #`, or one with leading
or trailing space is. An Issue already in canonical form reads and writes back byte for byte, and every
write that does not touch the map keeps it as it is.

**The CLI.** `capcom show` prints the map, its `--json` and `--kv` output carry it, and
`capcom ui` shows it on the Issue. `capcom create` and `capcom update` set a key
with `--ext key=value`, repeatable, and `--ext key=` unsets one; `capcom apply`'s create and
update ops accept an `ext` map. A person or an agent can thus read and mend the data without the
program. `capcom search` ignores the map: its words are the id, the title and the body. The public
Go API (ADR 0022) reads the map and sets it through its create and update writes and its batch's
create and update ops.

**The merge.** The Log merge driver merges the Log by entry and everything else by git's text
merge, and the map is part of everything else: no change to the merge driver. Since each key sits
on its own line in a fixed order, two branches that change keys apart from each other merge
cleanly; two that change the same key, or neighbouring lines, conflict as any other frontmatter
line does, and the conflict is resolved by hand.

**The format.** The key needs a new store format (ADR 0009): the format after `FormatClosedDir`.
`capcom check` reports an `ext` key in a store below it as `format-too-old`, a write that would set
it there is refused with the format refusal, which names `capcom upgrade`, and only
`capcom upgrade` raises a store to it (ADR 0019).
