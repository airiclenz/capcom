---
name: capcom-setup
description: Set up capcom in a git repository step by step, asking the user each choice - the binary, the store, the agents in use and their session hooks, the agent guide, the merge driver, config.yaml, the base Knowledge and the commit. Use when the user asks to set up, install, configure or initialise capcom in a repository, to finish or check a capcom setup, or to add capcom for another agent (Claude Code, Codex, GitHub Copilot, apogee, OMP, pi).
license: MIT
---

# capcom setup

Walk the user through every setup choice capcom offers. Each step below is one question: give
each option one plain line, mark one option `(Recommended)`, and run only what the user picked.
Run every command from the repository root. Manual: https://airiclenz.com/capcom/

**Asking.** Ask through the agent's question tool when it has one (in Claude Code:
`AskUserQuestion`, at most four options per question, with the recommended option first and
`(Recommended)` in its label). Without one, ask in chat: a few questions at a time, each with
numbered options, then wait for the answer. Never pick for the user, and never guess a value the
user has not given.

After each step, say in one line what ran and what it printed. When a command fails, show the
error and its hint, and ask before going on.

## Step 0. Find what is already there

1. Run `git status --porcelain` and keep the list: Step 8 commits only the files this setup
   changed. Outside a git repository, stop: capcom needs one.
2. Run `capcom version`. When it is not found, start at Step 1 and come back here after it.
3. When `capcom init --help` does not list `--dry-run`, the binary is too old to detect the
   setup: offer to update it (Step 1), or ask the user which steps to run. An older
   binary may lack `--omp-hooks`, `--pi-hooks` or both: leave out below each of the two it does not
   list, and do not offer that agent.
4. Run `capcom init --dry-run --claude-hooks --codex-hooks --copilot-hooks --apogee-hooks
   --omp-hooks --pi-hooks --merge-driver --json`. It writes nothing. Its data holds:
   - `created`: the paths init would create; `.capcom` among them means there is no store yet.
   - `claude_hooks`, `codex_hooks`, `copilot_hooks`, `apogee_hooks`, `omp_hooks`, `pi_hooks`,
     `merge_driver`: `present` when the entry is already there, `would-add` when it is not.
5. When there is no store, count the agent guide and the Knowledge as missing and skip the next
   two probes: both fail `not_initialized` without `.capcom/`. Otherwise:
   - `capcom agents --check --json`: block `current` is done; block `absent`, or a failure with
     code `invalid` (a stale block, or a guide that does not reach it), is missing.
   - `capcom know seed --dry-run --json`: a Note whose outcome is `added` is missing from the
     base set.

Tell the user, in a short list, what is set up and what is missing. Then go through the steps in
order and skip every step with nothing to offer. On a repository that is already set up, Step 6
is offered only when the user asks for it, and Step 8 only when files changed.

## Step 1. Binary

Only when `capcom version` fails, or the binary lacks `init --dry-run`. Ask how to install it,
offering the ways that fit the platform:

- macOS or Linux: `brew install airiclenz/tap/capcom` (Recommended); update with
  `brew upgrade capcom`.
- Windows: `winget install AiricLenz.Capcom` (Recommended), or
  `scoop bucket add airiclenz https://github.com/airiclenz/scoop-bucket` then
  `scoop install capcom`.
- With Go: `go install github.com/airiclenz/capcom/cmd/capcom@latest`.
- Otherwise a release archive: https://github.com/airiclenz/capcom/releases

Run `capcom version` again afterwards, then go back to Step 0.

## Step 2. Store

Only when `.capcom/` is missing. Options:

- **Create the store (Recommended).** `capcom init` writes `.capcom/` with `issues/`,
  `knowledge/` and `config.yaml`.
- **Stop.** Nothing is written; capcom needs the store for every later step.

The hook and merge-driver flags come in Steps 3 and 5: `capcom init` on an existing store adds
only what its flags name and leaves the store as it is.

## Step 3. Agents in use

One multi-select question: which agents work in this repository. Mark as Recommended each agent
the repository already shows (`CLAUDE.md` or `.claude/` for Claude Code, `.codex/` for Codex,
`.github/copilot-instructions.md` or `.github/hooks/` for GitHub Copilot, `.apogee/` for apogee,
`.omp/` for OMP, `.pi/` for pi); with none, Claude Code. Offer only the agents whose hooks are
`would-add`.
With more than four to offer, show the recommended ones first and name the rest in the question,
for the user to type.

- **Claude Code.** Runs `capcom prime` at session start and before compaction.
- **Codex.** `capcom init --codex-hooks` adds the hooks to `.codex/hooks.json`; Codex runs them
  only with `[features] hooks = true` in its `config.toml`.
- **GitHub Copilot.** `capcom init --copilot-hooks` adds a `sessionStart` hook to
  `.github/hooks/capcom.json`; it needs GitHub Copilot CLI 1.0.22 or later.
- **apogee.** `capcom init --apogee-hooks` adds a reaction to `.apogee/config.yaml`, which apogee
  asks each user to adopt once; it needs apogee v0.28.0 or later.
- **OMP (oh-my-pi).** `capcom init --omp-hooks` writes the extension `.omp/extensions/capcom.ts`,
  which OMP runs without asking, and only when started in the directory that holds `.omp/`.
- **pi.** `capcom init --pi-hooks` writes the extension `.pi/extensions/capcom.ts`, which pi loads
  only when started in the directory that holds `.pi/`, and once each user trusts the project.

For Claude Code, ask one more question:

- **Plugin for you, `--claude-hooks` for the others (Recommended).** The capcom plugin brings the
  `capcom` skill and the hooks to you, in every repository; `capcom init --claude-hooks` adds the
  hooks to `.claude/settings.json`, so collaborators without the plugin get the Briefing too. The
  plugin's hook then stands down, so the Briefing never prints twice.
- **Plugin only.** Only users who install the plugin get the Briefing.
- **`--claude-hooks` only.** Every collaborator gets the Briefing, nobody the skill.

The plugin is installed once per user, by the user, in Claude Code:
`/plugin install capcom --marketplace airiclenz/capcom` (on Claude Code before 2.1.275:
`/plugin marketplace add airiclenz/capcom`, then `/plugin install capcom@airiclenz`). When this
skill runs from the plugin, it is already installed for this user.

Run one `capcom init` with every flag picked.

## Step 4. Agent guide

The capcom block tells every agent the commands and lists the Knowledge tree. First ask where it
goes:

- **`AGENTS.md` (Recommended).** The file most agents read.
- **Another file.** Ask for its path (for example `docs/capcom.md`); it must not be `CLAUDE.md`,
  `GEMINI.md` or another guide of the next question. `AGENTS.md` then imports it.

Then ask which guides must reach the block:

- **`CLAUDE.md` and `GEMINI.md`, the default (Recommended).** Each that exists gets an
  `@AGENTS.md` import line.
- **Another list.** Ask for the file names.
- **None.** `[]` turns the rule off: nothing checks that a guide reaches the block.

When the answers differ from the defaults, write them into `.capcom/config.yaml` first, under
`agents:` as `file:` and `guides:`: `capcom agents` reads them. `agents.guides` needs store
format 4 and `agents.file` format 6; on an older store, ask before running `capcom upgrade`.
Then run `capcom agents`, and `capcom agents --check` to confirm.

Warn when no guide reaches the block: `capcom agents` warns when `AGENTS.md` is missing while the
block lives in another file, and Claude Code reads `CLAUDE.md`, not `AGENTS.md`. When Claude Code
is in use and `CLAUDE.md` is missing, offer to create it with the line `@AGENTS.md`.

## Step 5. Merge driver

It helps when several branches or worktrees edit the same Issues: git then merges an Issue's Log
by entry instead of leaving a conflict. Only when `merge_driver` is `would-add`. Options:

- **Add it (Recommended).** `capcom init --merge-driver` adds the entries to `.gitattributes`.
  It prints two `git config` commands: run them too. They define the driver in this clone only,
  and each collaborator runs them once in theirs.
- **Skip.** One person on one branch rarely needs it; without the driver git merges as usual.

## Step 6. Config

`.capcom/config.yaml` works as `capcom init` wrote it. Options:

- **Keep the defaults (Recommended).**
- **Change some.** Ask which, then each value:
  - `statuses`: the issue statuses in order, each mapped to todo, doing, waiting, done or dropped.
  - `types`: the issue types. An open question needs no new type: it is a `task` labelled
    `question`, or `decision` for a choice between options (capcom's ADR 0024).
  - `plans`: the directories an Issue's `plan:` is looked up in.
  - `ready.hide`: labels whose Issues `capcom ready` leaves out unless asked for.
  - `lock.ttl`: how old a Tree lock's heartbeat may grow before the lock is stale, `2h` by
    default.

Leave `agents.file`, `agents.guides` and `format` alone: Step 4 and `capcom upgrade` own them.
Run `capcom check` after the edit.

## Step 7. Knowledge

First the base set, when `know seed --dry-run` shows Notes to add:

- **Add the base set (Recommended).** `capcom know seed` adds the rules capcom ships for any
  repository (secrets, destructive and outward actions, scope, done means verified); it never
  changes a Note that exists.
- **Skip.**

Then a first Note on what the repository is, when `capcom know tree` shows none:

- **Write it from your words (Recommended).** Ask the user what the repository is, what it is
  for, and what an agent must know first. Write their answer as the Note:
  `capcom know add --id <slug> --title <title> --body-file -`. Never fill in what they did not say.
- **Skip.**

## Step 8. Commit

List the files this setup created or changed, leaving out those `git status --porcelain` showed
in Step 0. Never commit unasked (capcom's ADR 0025). Options:

- **Commit them on the current branch (Recommended).** One commit with only these files.
- **Commit them on a new branch.** Ask for its name.
- **Leave them uncommitted.** Name the files left.

The `git config` lines of Step 5 and the plugin are not files: there is nothing to commit for
them. After setup, the `capcom` skill covers the daily work loop.
