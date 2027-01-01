---
title: "capcom init"
description: "Create the capcom store (.capcom/) in this git repository"
sidebar:
  order: 1
---

## capcom init

Create the capcom store (.capcom/) in this git repository

### Synopsis

Create the capcom store in the current git working tree: .capcom/ with its issues and knowledge directories and config.yaml.

An existing store is left as it is.

Without --claude-hooks it prints the Claude Code hooks that run capcom prime at session start and before compaction, for you to add; --claude-hooks merges those SessionStart and PreCompact hooks into .claude/settings.json, and --codex-hooks into .codex/hooks.json.

--apogee-hooks adds a reaction running capcom prime on apogee's session-started and compaction-finished to .apogee/config.yaml, which apogee asks each user to adopt once; it needs apogee v0.28.0 or later.

--copilot-hooks adds a sessionStart hook running capcom prime --additional-context to .github/hooks/capcom.json, which GitHub Copilot CLI, VS Code and the Copilot cloud agent read; it needs GitHub Copilot CLI 1.0.22 or later.

--omp-hooks writes .omp/extensions/capcom.ts, an extension that runs capcom prime at session start and after compaction in OMP (oh-my-pi). OMP loads it only when started in the directory that holds .omp/, and without asking. A file already there is kept: init fails when it does not run capcom prime.

--pi-hooks writes .pi/extensions/capcom.ts, which does the same in pi. pi loads it only when started in the directory that holds .pi/, once you trust the project. A file already there is kept: init fails when it does not run capcom prime.

--merge-driver hands issue files to the capcom-log merge driver in .gitattributes and prints the two git config commands that define it.

The flags are independent and can be combined.

--dry-run writes nothing: it lists the paths init would create and, for each flag given, whether init would add its entry or finds it already there; it prints no notes, no hooks snippet and no git config commands.

```
capcom init [flags]
```

### Examples

```
  capcom init                  # create .capcom/ in this git repository
  capcom init --claude-hooks   # ...and run capcom prime from Claude Code's session hooks
  capcom init --codex-hooks    # ...and from Codex's, which needs [features] hooks = true
  capcom init --apogee-hooks   # ...and from apogee's session-started and compaction-finished reaction
  capcom init --copilot-hooks  # ...and from GitHub Copilot's sessionStart hook
  capcom init --omp-hooks      # ...and from an OMP (oh-my-pi) extension
  capcom init --pi-hooks       # ...and from a pi extension
  capcom init --merge-driver   # ...and merge issue Logs by entry (prints two git config lines)
  capcom init --dry-run --claude-hooks  # print what init would do, and write nothing
```

### Options

```
      --apogee-hooks    also add a reaction running capcom prime at session start and after compaction to .apogee/config.yaml
      --claude-hooks    also add SessionStart and PreCompact hooks running capcom prime to .claude/settings.json
      --codex-hooks     also add SessionStart and PreCompact hooks running capcom prime to .codex/hooks.json
      --copilot-hooks   also add a sessionStart hook running capcom prime --additional-context to .github/hooks/capcom.json
      --dry-run         print what init and each flag given would do, and write nothing
  -h, --help            help for init
      --merge-driver    also hand issue files to the capcom-log merge driver in .gitattributes
      --omp-hooks       also write an OMP extension running capcom prime at session start and after compaction to .omp/extensions/capcom.ts
      --pi-hooks        also write a pi extension running capcom prime at session start and after compaction to .pi/extensions/capcom.ts
```

### Options inherited from parent commands

```
      --json   print a versioned JSON envelope
```

### SEE ALSO

* [capcom](capcom.md)	 - A git-native issue tracker and knowledge store for coding agents

