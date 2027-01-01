---
title: capcom init cannot wire capcom prime into pi
status: done
type: feature
priority: 2
labels: [agents]
plan: 2027-01-01 - 00 - pi-hooks-plan
created: 2027-01-01T14:07:12Z
closed: 2027-01-01T16:19:24Z
reason: "Shipped in 7846a27, e80cd2c and 504e702. Live in pi 1.12.0 (RPC mode, mock model): after moving back in the session tree with ctx.navigateTree, the next request holds a new Briefing and the move itself starts no turn; with the session_tree handler removed no new Briefing appears. Start, new, resume, fork, compact and reload were checked live in the plan run. Not checked: the interactive /tree menu itself, and no automated test covers session_tree."
---

`capcom init` wires `capcom prime` into Claude Code, Codex, apogee, GitHub Copilot and OMP. pi
(https://github.com/earendil-works/pi), which OMP was forked from, has no such flag, so a pi session
starts without the Briefing.

pi loads TypeScript extensions from `.pi/extensions/` of the directory it starts in, once the user
trusts the project. Its events differ from OMP's: `session_start` carries a `reason` and covers new,
resumed and forked sessions, and there is no `session_switch`, `session_branch` or `session_clear`.
A prototype briefed pi 1.12.0 after every one of these and after compactions (2027-01-01).

## Acceptance

- `capcom init --pi-hooks` creates `.pi/extensions/capcom.ts`, which briefs the model with
  `capcom prime` at session start, after a new, resumed or forked session, after `/tree` and after a
  compaction, starts no turn, and warns the user when capcom cannot run.
- A second run adds nothing; `--json` reports `pi_hooks` as `added` or `present`, a dry run
  `would-add`. A file there that does not run `capcom prime` is refused, naming its path, and kept.
- Checked live in pi: the model request after each event holds the Briefing.
- The docs and the setup skill offer pi, and name the trust step. The CLI reference is regenerated.

## Log

- 2027-01-01 Airic Lenz: Landed with 2027-01-01 - 00 - pi-hooks-plan (a7ec440): --pi-hooks, docs and setup skill. Left open: the run's live pi check covers start, new, resume, fork, compact and reload, but not /tree, which Acceptance asks for.
