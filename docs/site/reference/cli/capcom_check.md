---
title: "capcom check"
description: "Validate every config, issue and Note file of the store"
sidebar:
  order: 1
---

## capcom check

Validate every config, issue and Note file of the store

### Synopsis

Validate the whole store from its files, never the index: the config, every Issue and Note file, and the trees they form.

Each problem is listed as path:line: message, and any problem fails the command, exit code 1, after the list. With no problem, check ends with check: no problems and what it checked, such as (1 config, 42 issues, 118 Notes); the config is left out when the store has no config.yaml.

A write made through a capcom command is already validated: one that leaves a problem check reports warns with check's own words for it. Run check after a hand edit of a store file, after a merge, and before committing hand-edited store files.

From store format 7 on closed issues live in .capcom/issues-closed/. Before it checks, check moves every issue a hand edit of its status left in the wrong root to the right one, rewriting the Note refs that name its file, and prints moved: <id> -> <path> for each.

Moves alone exit 0. An id in both roots is a problem check leaves for you to resolve, but for one case.

When git stops a merge on a close on one branch and an edit on the other, check merges the two copies against the common ancestor git's index holds, as the Log merge driver does, keeps the result in one root and prints merged: <id> -> <path>.

capcom stages nothing: once check reports no conflict, run git add -A on the store directory and commit the merge.

A Note that capcom know seed added, that is still as it was seeded and that this capcom ships a newer text for is no problem: check prints a warning: line for it, naming capcom know seed --update, and the exit code stays as it is without it. A Note seeded with a text this capcom does not know comes from a newer capcom and gets no warning.

An open issue that is not standing and whose body has no Acceptance section, a heading of any level named Acceptance, is no problem either: check prints a warning: line for it, naming its file and capcom update <id> --body-append, and the exit code stays as it is. Closed and standing issues never get one.

In the body of an open issue or of a Note, a backticked id-shaped word, such as `d2-desktop-frst`, that names no issue, Note or Alias but lies within two edits of one gets a warning: line too, naming the file, the line and the closest id; the exit code stays.

One inside a fenced code block gets none, and neither does one that differs from the closest id in its digits alone, such as adr-0076 beside adr-0016.

The --json data is the list of problems as {path, line, code, message} objects; the warnings, each merged: and moved: line and the hint among them, are in the envelope's warnings member.

```
capcom check [flags]
```

### Examples

```
  capcom check          # validate the whole store
  capcom check --json   # the problems as a JSON envelope
```

### Options

```
  -h, --help   help for check
```

### Options inherited from parent commands

```
      --json   print a versioned JSON envelope
```

### SEE ALSO

* [capcom](capcom.md)	 - A git-native issue tracker and knowledge store for coding agents

