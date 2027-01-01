---
title: "Agent setup"
description: "Wire capcom into a coding agent: the Managed block in AGENTS.md, session hooks that run capcom prime for Claude Code, Codex, apogee, GitHub Copilot, OMP and pi, and the Claude Code plugin."
sidebar: { order: 1 }
---

capcom is a plain command-line tool, so any agent that can run a shell command can use it: Claude
Code, OpenAI Codex, Cursor, Gemini CLI, Aider, GitHub Copilot's agent mode or your own scripts.
Wiring it in takes two things:

1. **Tell the agent capcom exists.** `capcom agents` writes a short [Managed block](managed-block.md)
   into `AGENTS.md`, the instructions file most coding agents read on start-up.
2. **Brief the agent when a session starts.** `capcom prime` prints the
   [session briefing](briefing.md): the Ready work, the Issues in progress, who holds the Tree
   locks, changes on other branches and the health of the store. A session hook runs it for you.

The rest of this page sets both up, with Claude Code as the worked example.

## Step 1: the Managed block

From the repository root:

```console
$ capcom agents
wrote the capcom block to AGENTS.md
```

This adds a marked section to `AGENTS.md` (creating the file when there is none) and leaves the
rest of the file alone. [The Managed block](managed-block.md) explains what it holds and how it
stays current.

`AGENTS.md` is the block's home unless `agents.file` names another file (see below). An agent that reads a different instructions file reaches it
through that file: Claude Code reads `CLAUDE.md`, Gemini CLI reads `GEMINI.md`, and a guide holding
the line `@AGENTS.md` makes the agent read `AGENTS.md` too; capcom's own repository does exactly
that. The `agents.guides` key of `config.yaml` lists the guides that must reach the block,
`[CLAUDE.md, GEMINI.md]` by default, and `capcom agents` appends `@AGENTS.md` to each one that
exists without reaching it:

```console
$ capcom agents
wrote the capcom block to AGENTS.md
added @AGENTS.md to CLAUDE.md
```

It never creates a guide that does not exist. A guide that is a symbolic link to `AGENTS.md`
reaches the block as it is, and so does the reverse link `AGENTS.md -> CLAUDE.md`, where capcom
writes the block into the file the link points to. While `AGENTS.md` carries the block,
`capcom check` and `capcom agents --check` report a listed guide that does not reach it
([Other agent guides](managed-block.md#other-agent-guides) has the details). Commit `AGENTS.md`
and every guide `capcom agents` changed.

To keep the block out of `AGENTS.md`, for instance when that file is read-only, name another file
in the `agents.file` key of `config.yaml` (store format 6). `capcom agents` then writes the block
there, and `AGENTS.md` reaches it with an import line such as `@docs/capcom.md`, which capcom
appends or you add once by hand
([Keeping the block in another file](managed-block.md#keeping-the-block-in-another-file)).

## Step 2: Claude Code hooks

Claude Code runs commands from hooks declared in `.claude/settings.json`. capcom needs two:

- **`SessionStart`**, so every new, resumed or cleared session, and every session continuing after
  compaction, starts with the briefing;
- **`PreCompact`**, which runs it again just before Claude Code compacts a long conversation.

`capcom init --claude-hooks` merges both into `.claude/settings.json`, creating it when needed and
keeping every other setting:

```console
$ capcom init --claude-hooks
initialized capcom store at /home/you/your-repo/.capcom
created .capcom
created .capcom/issues
created .capcom/knowledge
created .capcom/config.yaml
run capcom agents to write the capcom block into AGENTS.md
added the capcom prime hooks to .claude/settings.json
```

It works on a store that already exists too (it then says `capcom store already initialized`),
and a re-run reports `.claude/settings.json already runs capcom prime` and changes nothing. The
hooks it writes are:

```json
{
  "hooks": {
    "SessionStart": [
      {
        "matcher": "startup|resume|clear|compact",
        "hooks": [
          {
            "type": "command",
            "command": "capcom prime"
          }
        ]
      }
    ],
    "PreCompact": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "capcom prime"
          }
        ]
      }
    ]
  }
}
```

Plain `capcom init`, without `--claude-hooks`, prints this same snippet after its own output,
headed "To brief Claude Code at every session start and before compaction, add to
.claude/settings.json (or run capcom init --claude-hooks):", so you can add it by hand, to
`.claude/settings.json` or to your user-level settings. Add both hooks, not `SessionStart` alone:
together they brief the agent at the start of every session and again around every compaction.

Commit `.claude/settings.json` so every clone gets the hooks.

## Claude Code plugin

capcom's repository is also a Claude Code plugin marketplace. In Claude Code 2.1.275 or later:

```console
/plugin install capcom --marketplace airiclenz/capcom
```

On an older Claude Code, add the marketplace first:

```console
/plugin marketplace add airiclenz/capcom
/plugin install capcom@airiclenz
```

The plugin installs once for you, not per repository, and brings three things:

- **A `capcom` skill.** It tells Claude how to install the binary, work an Issue from
  `capcom next` through `capcom start` to `capcom finish`, and file and edit Issues and Notes.
- **A `capcom-setup` skill.** This is the way to set up a repository with the plugin: ask Claude
  to set up capcom, and it walks you through every choice in turn (the binary, the store, the
  agents you use and their session hooks, the agent guide, the merge driver, `config.yaml`, the
  base Knowledge and the commit), after checking what is already in place with
  `capcom init --dry-run`.
- **The same two hooks as above**, running `capcom prime` at session start and before compaction.
  They stay silent when the `capcom` binary is missing, when the repository has no `.capcom/`, and
  when `.claude/settings.json`, `.claude/settings.local.json` or your user-level settings already
  run `capcom prime` as a hook, so a repository set up with `--claude-hooks` is never briefed
  twice.

The plugin does not install the binary or replace Step 1: the Managed block in `AGENTS.md` is
still what tells every agent, and every collaborator, how the repository uses capcom. Keep
`--claude-hooks` for collaborators who do not have the plugin.

## Codex hooks

`capcom init --codex-hooks` does the same for OpenAI Codex, merging `SessionStart` and
`PreCompact` hooks that run `capcom prime` into `.codex/hooks.json`:

```console
$ capcom init --codex-hooks
...
added the capcom prime hooks to .codex/hooks.json
Codex runs hooks only with [features] hooks = true in its config.toml
```

As the last line says, Codex ignores its hooks file until hooks are switched on: add this to
Codex's `config.toml`:

```toml
[features]
hooks = true
```

The hook flags are independent and combine with each other and with `--merge-driver`:
`capcom init --claude-hooks --codex-hooks --apogee-hooks --copilot-hooks --omp-hooks --pi-hooks`
sets up all six agents at once.

## apogee hooks

`capcom init --apogee-hooks` does the same for [apogee](https://github.com/airiclenz/apogee),
adding a reaction that runs `capcom prime` to the repository's `.apogee/config.yaml`:

```console
$ capcom init --apogee-hooks
...
added the capcom prime reaction to .apogee/config.yaml
apogee asks to adopt reaction capcom-prime at the next session start
needs apogee v0.28.0 or later; an older apogee ignores the capcom-prime entry
```

It creates the file when it is missing and otherwise adds one entry under `reactions:`, keeping
everything else in the file as it was:

```yaml
reactions:
  - id: capcom-prime
    on: [session-started, compaction-finished]
    advise: ["capcom", "prime"]
```

An `advise:` reaction is one whose output the model reads. On `session-started` the Briefing lands
ahead of the session's first prompt, and on `compaction-finished` it lands again after every
compaction fold. That is the one difference from Claude Code and Codex: their `PreCompact` hook
runs before the fold, while apogee's `compaction-finished` briefs the model after it. The run
starts as the fold begins, and its answer lands once the fold has replaced the conversation.

**Adopt it once.** apogee treats a reaction in a project's config as proposed until each user
adopts it, and keeps that answer on the user's own machine, never in the repository. Until then the
entry stays inert. apogee offers it in a pane at the next session start; the `/settings` screen and
`apogee project adopt`, run from a shell, answer it too. Changing the entry's `id` or `advise:`
asks again; changing `on:`, `timeout:`, `enabled:` or `workspace:` does not.

**Where it runs.** apogee runs `capcom prime` in the Project root. With `confine-to-workspace` on,
it runs inside apogee's workspace box, and on a host that cannot build that box it does not run.
The run has a default `timeout:` of 10 s, and the model reads at most 8 KiB of its output.

**Which apogee.** Briefing on `session-started` and `compaction-finished` needs apogee v0.28.0 or
later. An older apogee ignores the capcom-prime entry, with one start-up line naming it, and loads
the rest of the project config. apogee's retracted 1.x releases (v1.0.0 to v1.8.0) predate it
despite their higher numbers.

Commit `.apogee/config.yaml` so every clone gets the reaction.

## GitHub Copilot hooks

`capcom init --copilot-hooks` does the same for GitHub Copilot, adding a `sessionStart` hook that
runs `capcom prime --additional-context` to the repository's `.github/hooks/capcom.json`, the file
GitHub Copilot CLI, VS Code and the Copilot cloud agent read:

```console
$ capcom init --copilot-hooks
...
added the capcom prime hook to .github/hooks/capcom.json
needs GitHub Copilot CLI 1.0.22 or later
```

It creates the file when it is missing and otherwise adds one entry to `hooks.sessionStart`,
keeping everything else in the file as it was:

```json
{
  "version": 1,
  "hooks": {
    "sessionStart": [
      {
        "type": "command",
        "command": "capcom prime --additional-context"
      }
    ]
  }
}
```

`--additional-context` prints the same Briefing as one JSON object, `{"additionalContext": "..."}`,
the shape a Copilot `sessionStart` hook hands to the model. Run again, init reports that the file
already runs the command and changes nothing.

**Session start only.** Copilot briefs the model once, when a session starts. There is no
re-brief around a compaction: the output of Copilot's `preCompact` hook never reaches the model,
and Copilot has no event after the fold. After a long session is compacted, ask the agent to run
`capcom prime` itself.

**Which Copilot.** GitHub Copilot CLI 1.0.22 or later, the first release that fires `sessionStart`
once per session. VS Code's agent hooks are in preview and may change.

**Alongside `--claude-hooks`.** Copilot also runs the hooks in `.claude/settings.json`, so a
repository set up with both flags runs a second, plain `capcom prime` at session start. It is
harmless: its output is text, not JSON, and Copilot drops it. The Briefing reaches the model once,
from `.github/hooks/capcom.json`.

**The cloud agent.** The Copilot cloud agent reads `.github/hooks/capcom.json` from the
repository's default branch, so the hook takes effect there once it is merged. The agent runs in
its own environment, which has no `capcom` until `.github/workflows/copilot-setup-steps.yml`
installs it; capcom does not write that workflow. A minimal one, using the Go install from the
README (its job must be named `copilot-setup-steps`):

```yaml
name: Copilot Setup Steps
on: workflow_dispatch
jobs:
  copilot-setup-steps:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/setup-go@v6
        with:
          go-version: stable
      - run: go install github.com/airiclenz/capcom/cmd/capcom@latest
```

Commit `.github/hooks/capcom.json` so every clone gets the hook.

## OMP hooks

`capcom init --omp-hooks` does the same for [OMP](https://github.com/can1357/oh-my-pi) (oh-my-pi).
OMP has no hooks file that names a shell command, so capcom writes a small TypeScript extension,
`.omp/extensions/capcom.ts`, that runs `capcom prime` and hands the Briefing to the model:

```console
$ capcom init --omp-hooks
...
added the capcom prime extension to .omp/extensions/capcom.ts
OMP loads it only when started in the root of the working tree
```

**When it briefs.** With the first prompt of a session, and with the next prompt after a new,
resumed, forked or cleared session, a branch or a compaction. After a compaction in the middle of a
run, the Briefing follows the next tool result. It never starts a turn of its own, and subagents
are not briefed. When `capcom prime` cannot run, OMP shows a warning and the session goes on.

**Start OMP in the root of the working tree.** OMP looks for project extensions only in the
directory it starts in, so a session started in a subdirectory gets no Briefing.

**No trust prompt.** OMP runs a project's extensions without asking, so once the file is committed
it runs for everyone who opens the repository in OMP.

**The file is yours once written.** Run again, init leaves a file that runs `capcom prime` as it is,
your edits included, and fails on one that does not. To take a newer capcom's version, delete the
file and run `capcom init --omp-hooks` again.

Checked with OMP 19.9.1. Commit `.omp/extensions/capcom.ts` so every clone gets the extension.

## pi hooks

`capcom init --pi-hooks` does the same for [pi](https://github.com/earendil-works/pi). As for OMP,
capcom writes a small TypeScript extension, `.pi/extensions/capcom.ts`, that runs `capcom prime` and
hands the Briefing to the model:

```console
$ capcom init --pi-hooks
...
added the capcom prime extension to .pi/extensions/capcom.ts
pi loads it only when started in the root of the working tree, once you trust the project
```

**When it briefs.** With the first prompt of a session, and with the next prompt after a new,
resumed or forked session, a move in the session tree or a compaction. After a compaction in the
middle of a run, the Briefing follows the next tool result. It never starts a turn of its own, and
`/reload` does not repeat a Briefing the model already has. When `capcom prime` cannot run, pi
shows a warning and the session goes on.

**Start pi in the root of the working tree.** pi looks for project extensions only in the directory
it starts in, so a session started in a subdirectory gets no Briefing.

**Trust the project once.** Unlike OMP, pi asks each user to trust the project before it loads the
extension. Print, JSON and RPC modes cannot ask: there the extension loads only with a saved trust
decision, with `--approve`, or with `defaultProjectTrust: "always"` in the user's own pi settings.

**The file is yours once written.** Run again, init leaves a file that runs `capcom prime` as it is,
your edits included, and fails on one that does not. To take a newer capcom's version, delete the
file and run `capcom init --pi-hooks` again.

Checked with pi 1.12.0. Commit `.pi/extensions/capcom.ts` so every clone gets the extension.

## Agents started through OpenRouter's ori

OpenRouter's [`ori` command](https://openrouter.ai/docs/guides/ori/harness) starts a coding agent you
already use on OpenRouter's models. capcom's hooks work there without extra setup, because ori
starts the real agent, which loads the hook its own `capcom init` flag wrote:

| Started with | Briefed by the hook from |
| --- | --- |
| `ori claude` | `capcom init --claude-hooks` |
| `ori codex` | `capcom init --codex-hooks` |
| `ori omp` | `capcom init --omp-hooks` |
| `ori pi` | `capcom init --pi-hooks` |

**Each agent's own conditions still hold.** Codex runs the hook only once you trust both the project
and the hook, and pi loads its extension only once you trust the project. The sections above have
the rest, such as the directory to start in.

**Ori Code has no hook.** Ori Code (`ori code`), OpenRouter's own agent, documents no session-start
hook, so follow [Other agents](#other-agents) for it.

Checked with ori 0.20.5. Other agents that ori can start were not checked.

## Other agents

An agent without session hooks still reads `AGENTS.md`, and the Managed block tells it which
commands to run. To give it the briefing as well, run `capcom prime` as the first step of the
session yourself, or add a line asking for it to the hand-written part of your `AGENTS.md`.

Agents that parse output should use `--json`, or `--kv` where a command offers it; see
[JSON and KV output](../reference/json-output.md). Two habits help an agent work safely beside
others:

- claim the working tree with a [Tree lock](../concepts/tree-locks.md) before editing it, and
  release it on every exit path;
- run `capcom check` after a hand edit or a merge, and fix what it reports, file and line, in a
  loop.

## Next

- [The session briefing](briefing.md): what `capcom prime` prints and how to read it.
- [The Managed block](managed-block.md): what capcom writes into `AGENTS.md`.
- [Quick start](../getting-started/quickstart.md): a whole session from `capcom init` to close.
