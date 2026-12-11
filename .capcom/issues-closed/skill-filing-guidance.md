---
title: The capcom skill teaches the work loop but not how to file and edit
status: done
type: feature
priority: 2
labels: [agent-ergonomics]
related: [guided-setup-skill]
plan: 2026-12-11 - 00 - skill-guidance-and-setup-plan
created: 2026-12-11T15:00:22Z
closed: 2026-12-11T15:47:32Z
reason: "Resolved by plan 2026-12-11 - 00 - skill-guidance-and-setup-plan (archived 03f1d7b): SKILL.md Filing and editing section, decision Notes, Briefing missing-block line"
---

The capcom skill (`plugins/capcom/skills/capcom/SKILL.md`) teaches the work loop: next, start,
log, finish. It says little about filing and editing: which record to write, how to shape it, how
to change it later. A session that only files work hits gaps that neither the skill nor the
`AGENTS.md` block covers. Some repositories also never reach the skill at all.

## What happened

On 2026-12-11 a Claude Code session in another repository (capcom 0.19.0) turned short user
requests into a standing parent, 10 Issues with deps and 2 Notes. The repository was set up with
`capcom init --claude-hooks`, had no `AGENTS.md`, and the plugin was not installed. So the session
got only the `capcom prime` Briefing, with no skill and no capcom block. It learned the CLI from 6
`--help` calls and guessed the conventions:

1. **Issue or Note.** The user asked for a "central knowledge issue" describing the repo. The agent
   had to decide by itself that a Note was meant.
2. **Open questions.** The user asked to file a question ("Dataverse, Azure or both?"). With no
   convention, the agent invented type `task` + label `question`.
3. **Editing a body.** `--body-append` adds text after `## Why` and `## Acceptance`, so context
   meant for the description landed below the acceptance list. It took a second call with
   `--body-replace-old/new` to fix.
4. **Lock for store-only writes.** The Briefing says to take the lock before a multi-file change.
   It was unclear whether filing many Issues counts.
5. **Committing.** Nothing says whether or when to commit store-only changes when the repository's
   own guide is silent. The session left them uncommitted.
6. **Facts the user did not give.** Nothing says to ask instead of inventing them in a body or
   Note. The agent asked what "Columbus" is only by its own choice.
7. **Discovery.** The agent never learned that `capcom apply` files a linked set in one call.

## Wanted

### A. A "Filing and editing" section in SKILL.md (sketch)

- **Pick the record.** Issue: work to do. Note: a fact, decision or rule that lasts. `capcom log`:
  progress on an Issue. A request to "describe the repo" or "record knowledge" is a Note.
- **Search first.** Run `capcom search` / `capcom know search` against duplicates, and
  `capcom list <id>...` to check that ids are free.
- **Write the body.** Say what is wrong or wanted, why, and `## Acceptance`. For a fact the user did
  not give and the code does not show, ask, or write it as an `Open:` line. Never guess.
- **A linked set.** Write one file, run `capcom apply --dry-run`, then `capcom apply`.
- **Grouping.** Use a standing parent (`--standing`), and `capcom mv <id> --parent <id>` for
  existing Issues.
- **Open questions and decisions.** File an Issue whose acceptance ends in "the answer is recorded
  as a Note". When it is answered, add the Note and close the Issue with a `--reason` that names
  the Note. (Decide: a label convention, or a `question` / `decision` type in the default
  config.)
- **Editing.** `--body-append` adds at the very end, after `## Why` and `## Acceptance`. To change
  the description or a list, use `--body-replace-old` / `--body-replace-new`.
- **Lock and commit for store-only writes.** State the rule (to decide). Then say at the end of
  the turn what is still uncommitted, unless the repository's guide says otherwise.

Keep it short. Flags stay in `--help`, and `AGENTS.md` still wins where it differs.

### B. Reach repositories without the plugin

`capcom init --claude-hooks` gives collaborators the Briefing but not the skill. A repository with
no `AGENTS.md` gives them no capcom block either. Options, pick one or more:

- (a) The `capcom prime` Briefing names the gap, and the fix (`capcom agents` or the plugin), when
  no agent guide reaches the capcom block.
- (b) `capcom init --claude-skill` (or a flag on `capcom agents`) writes the skill to
  `.claude/skills/capcom/`, versioned with the binary like the block.
- (c) `capcom check` warns when no agent guide reaches the block. Today a repository without the
  block passes.

The guided setup skill (`guided-setup-skill`) covers new set-ups. (a) and (c) are still needed for
repositories set up by hand or before it.

## Acceptance

- SKILL.md covers gaps 1-7: each is answered, or points to the command that answers it.
- The open-question convention and the lock/commit rule for store-only writes are decided and
  recorded as Notes.
- In a repository set up with `capcom init --claude-hooks`, no `AGENTS.md` and no plugin, the
  Briefing or `capcom check` tells the agent how to get the guidance.
