---
title: capcom init cannot wire capcom prime into OMP (oh-my-pi)
status: done
type: feature
priority: 2
labels: [agents]
created: 2027-01-01T13:28:03Z
closed: 2027-01-01T13:44:13Z
reason: "capcom init --omp-hooks writes .omp/extensions/capcom.ts. Verified: internal/hooks and internal/cli tests; live in OMP 19.9.1 RPC mode against a mock model: Briefing after start, new, resume, branch, clear, manual, end-of-turn and mid-run compaction, no extra turns, subagents not briefed, warning when capcom fails. Not verified: interactive TUI, fork, session_tree, a prime timeout, a real model. No Go test covers the extension's own behaviour."
---

`capcom init` wires `capcom prime` into Claude Code, Codex, apogee and GitHub Copilot sessions. OMP
(oh-my-pi, https://github.com/can1357/oh-my-pi) has no such flag, so an OMP session starts without
the Briefing.

OMP has no shell-command hooks file. It loads TypeScript modules from `<cwd>/.omp/extensions/` of
the directory it starts in, without a trust prompt. A module can run a command with `pi.exec` and add
text to the model's context with `pi.sendMessage`, which starts no turn when idle. It fires
`session_start`, `session_switch` (new, resume, fork), `session_clear` and `session_compact`.

Sources: docs/extensions.md, docs/extension-loading.md and docs/hooks.md of that repository, and the
source of release 19.9.1 (checked 2027-01-01).

## Acceptance

- `capcom init --omp-hooks` creates `.omp/extensions/capcom.ts`, which briefs the main session with
  `capcom prime` on those four events, starts no turn, and does not brief subagents; when capcom
  cannot run, the user gets a warning and the session goes on.
- A second run adds nothing; `--json` reports `omp_hooks` as `added` or `present`, and a dry run
  `would-add`. A file there that does not run `capcom prime` is refused, naming its path, and kept.
- It writes only its own file and combines with the other flags.
- Checked live in OMP: the model request holds the Briefing after each of the four events.
- `docs/site/agents/agent-setup.md` has an OMP section, the setup skill offers OMP, and the CLI
  reference is regenerated.

## Log

- 2027-01-01 Airic Lenz: Installer, flag, tests and docs in place; live runs in OMP 19.9.1 against a mock model pass; independent verification next
