---
title: "ADR 0023 rejected options: another key name, the map on Notes, typed or nested values, quoting non-strings, a read-only CLI, a per-key merge, first-class due, start and recur keys"
labels: [background]
---

- **Another key name,** `x`, `meta` or `extensions`. `x` says nothing to a reader of the file,
  `meta` reads as data about the Issue itself, which capcom's own keys already are, and
  `extensions` is long for a key written on many Issues. `ext` is short and names what it holds.
- **The map on Notes too.** No program has asked to keep data on a Note, and a Note's readers are
  agents reading prose. The key can follow on Notes with a format of its own when one does.
- **Typed scalars,** where a value keeps the type YAML resolves (a date, a number, a boolean).
  capcom would then own each type's parsing, canonical spelling and comparison, and `2026-12-24`
  could come back as a different string than was written. Strings keep the meaning with the
  program that wrote them.
- **Nested maps and lists.** They would need a canonical form of their own at every depth, a
  `--ext` syntax for paths, and they would make a line merge conflict more often. A program that
  needs structure can encode it in a value or spread it over keys.
- **Quoting every value that would read as a non-string,** such as `2026-12-24`, `12` or `true`.
  The quotes would mark a type the map does not have, and the file would read worse for the
  person editing it. A value is quoted only when a plain scalar would not read back as the same
  text.
- **A CLI that only reads the map,** leaving writes to the Go API. A person or an agent fixing a
  wrong due date would have to hand-edit the frontmatter, the way `capcom check` exists to catch
  mistakes in. `--ext` costs one flag on two commands.
- **A per-key merge** in the Log merge driver. Keys sorted one per line already merge apart from
  each other through git's text merge; a three-way merge per key would add parsing and conflict
  rules to the merge driver for the rare edit of the same key on two branches.
- **First-class `due`, `start` and `recur` keys.** capcom would then own recurrence rules and
  calendar logic that no coding agent needs, and the next program's fields would ask for keys of
  their own again.
