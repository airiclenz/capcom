---
title: Issues can carry an extension map that capcom keeps but does not interpret
status: done
type: feature
priority: 2
plan: 2026-12-10 - 00 - embed-as-datastore-plan
created: 2026-12-10T12:32:54Z
closed: 2026-12-10T17:04:06Z
reason: ADR 0023, ext map in files, format, CLI, show and store package; resolved by plan 2026-12-10 - 00 - embed-as-datastore-plan (archived b6e19cb)
---

An Issue file allows only the keys in the file format's Fields table; "any other key is an
error" (`docs/site/reference/file-format.md`). A program that keeps its own data in a capcom
store has nowhere to put fields capcom does not know. The task manager needs a due date, a
start date and a recurrence rule on a task, and will need more later.

Add one optional key holding a map that capcom stores, validates as YAML and writes back in
canonical form, but never interprets: for example

```yaml
ext:
  due: 2026-12-24
  start: 2026-12-20
  recur: FREQ=WEEKLY;BYDAY=MO
```

The key needs a new store format (ADR 0009), which only `capcom upgrade` raises (ADR 0019).

Questions for the decision record:

- The key's name (`ext`, `x`, `meta`, ...) and whether Notes get it too.
- Which values are allowed: scalars only, or nested maps and lists; any size limit.
- The canonical form of the map (key order, flow or block style).
- Whether `show`, `--json`, `--kv`, `search` and `capcom ui` show it, and whether the CLI
  can set it (`capcom update --ext key=value`) or only the Go API.
- How a three-way merge of two edits to the map behaves (the Log merge driver).

Rejected for the task manager: first-class `due`, `start` and `recur` keys. capcom would then
own recurrence rules and calendar logic that no coding agent needs.

## Scope after ADR 0022

- The public package reads an Issue's map and sets it through its create and update writes and
  its batch's create and update ops.
- A write that sets the key in a store below its format returns the format refusal as a typed
  error; the package never raises the format.
- The questions above are answered in their own decision record, not in ADR 0022.

## Why

Without it, every program on top of capcom must hide its fields in the body, where a person or
an agent can break them while editing.

## Acceptance

- A decision record answers the questions above.
- An Issue with the key reads, writes back byte for byte in canonical form, and survives every
  write command that does not touch it.
- `capcom check` reports the key in a store below the new format (`format-too-old`), and
  `capcom upgrade` raises a store to it.
- The public package (`public-write-api`) can read and set it.
