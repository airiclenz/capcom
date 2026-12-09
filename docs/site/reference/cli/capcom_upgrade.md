---
title: "capcom upgrade"
description: "Raise the store format on request"
sidebar:
  order: 1
---

## capcom upgrade

Raise the store format on request

### Synopsis

Raise the store format that .capcom/config.yaml declares to --format, by default the newest this capcom reads, creating config.yaml when there is none. It lists what each added format brings.

Raising a store to format 7 moves every closed issue to .capcom/issues-closed/, at the path it had under .capcom/issues/, rewriting the Note refs that name its file, and prints moved: <id> -> <path> for each.

When .gitattributes hands .capcom/issues/ to the capcom-log merge driver, it adds the same line for .capcom/issues-closed/; a .gitattributes it cannot read or write is a warning, never a failure.

A capcom block that was up to date before the raise is refreshed to the new format, and the run prints refreshed: <file>; one it cannot refresh is a warning.

capcom releases that read only an older format can no longer read the store afterwards: raise it once everyone sharing the repository runs a capcom that reads the new format.

A store already at that format or above is left as it is; capcom never lowers a store format.

```
capcom upgrade [--format <n>] [flags]
```

### Examples

```
  capcom upgrade              # raise the store to the newest format this capcom reads
  capcom upgrade --format 5   # raise it to format 5 and no further
  capcom upgrade --json       # {from, to, changed, adds, moved, gitattributes} in a JSON envelope
```

### Options

```
      --format int   the store format to raise the store to (default 7)
  -h, --help         help for upgrade
```

### Options inherited from parent commands

```
      --json   print a versioned JSON envelope
```

### SEE ALSO

* [capcom](capcom.md)	 - A git-native issue tracker and knowledge store for coding agents

