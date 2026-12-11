---
title: Set up capcom through a skill that asks the user each choice
status: done
type: feature
priority: 2
labels: [agent-ergonomics]
plan: 2026-12-11 - 00 - skill-guidance-and-setup-plan
created: 2026-12-11T15:02:38Z
closed: 2026-12-11T15:47:32Z
reason: "Resolved by plan 2026-12-11 - 00 - skill-guidance-and-setup-plan (archived 03f1d7b): capcom-setup skill, capcom init --dry-run, skill and docs point to it"
---

Today a repository is set up by hand, or by an agent that follows section 2 of the capcom skill
(`plugins/capcom/skills/capcom/SKILL.md`). That section runs `capcom init` and `capcom agents`,
and mentions `--claude-hooks` as optional. The user never sees the other choices
(`--codex-hooks`, `--copilot-hooks`, `--apogee-hooks`, `--merge-driver`, config, `know seed`),
and nothing explains what each one is for.

Example (2026-12-11): a repository was set up with `capcom init --claude-hooks` and
`--copilot-hooks`, without `capcom agents` and without the plugin. Its agent sessions got the
Briefing, but no capcom block and no skill (see `skill-filing-guidance`).

## Wanted

A setup skill that walks the user through every choice capcom offers. It asks each question with
the agent's question tool (in Claude Code: `AskUserQuestion`). It explains each option in one plain
sentence, recommends one, and runs only what the user picked.

Proposed steps, each one a question:

1. **Binary.** `capcom version`. If it is missing, ask how to install it (brew, scoop, winget, go,
   archive).
2. **Store.** Run `capcom init` when `.capcom/` is missing.
3. **Agents in use** (multi-select): Claude Code (the plugin, or `--claude-hooks` for collaborators
   without it), Codex (`--codex-hooks`), GitHub Copilot (`--copilot-hooks`), apogee
   (`--apogee-hooks`).
4. **Agent guide.** Run `capcom agents`: the block goes in `AGENTS.md` or in another file
   (`agents.file`), and the guides that must reach it (`agents.guides`). Warn when no guide
   reaches the block.
5. **Merge driver** (`--merge-driver`). Explain when it helps: several branches or worktrees edit
   the same issues.
6. **Config.** Keep the defaults, or change statuses, types (for example add `question` /
   `decision`), plan folders, `ready.hide` labels or `lock.ttl`.
7. **Knowledge.** Run `capcom know seed` (baseline rules). Offer a first Note on what the
   repository is; its text comes from the user's answer, never from a guess.
8. **Commit.** Show the files that changed and ask whether to commit them, and where.

**Re-run on a set-up repository.** The skill checks what is already there and offers only what is
missing. The example repository would have been offered `capcom agents` and the plugin.

**Without a question tool.** Ask the same questions in chat, a few at a time, as numbered options,
and wait for the answer.

To decide: a separate `capcom-setup` skill in the plugin, so that "set up capcom" triggers it and
the main skill stays short and points to it, or a longer section 2 in the main skill. I lean
towards a separate skill.

## Acceptance

- One skill covers every `capcom init` flag, `capcom agents`, the main config keys, `know seed`
  and the commit, each as a question with one plain-language line per option and a recommended
  choice.
- Every choice goes through the question tool when the agent has one, and through numbered chat
  options when it does not.
- On a repository that is already set up, the skill offers only what is missing.
- The capcom skill's section 2 points to it, and the docs (agent setup page, README) name it as the
  way to set up a repository.
