---
title: The docs do not say that capcom's hooks work in agents started through OpenRouter's ori
status: done
type: task
priority: 3
labels: [agents]
deps: [pi-hooks]
plan: 2027-01-01 - 00 - pi-hooks-plan
created: 2027-01-01T14:07:12Z
closed: 2027-01-01T16:11:19Z
reason: "Resolved by 2027-01-01 - 00 - pi-hooks-plan (a7ec440): agent-setup.md says the hooks of the four agents work through ori, what Codex needs, and that Ori Code has no hook."
---

OpenRouter's `ori` starts an existing coding agent on OpenRouter (`ori claude`, `ori codex`,
`ori omp`, `ori pi`). The docs do not say whether capcom's hooks work there.

They do: with ori 0.20.5 and a mock OpenRouter (2027-01-01), the first model request held the
Briefing for Claude Code, Codex, OMP and pi. Codex ran the hook only after the project and the hook
were trusted. Ori Code (`ori code`), OpenRouter's own agent, documents no session-start hook.

## Acceptance

- `docs/site/agents/agent-setup.md` says that the hooks of those four agents work when started
  through ori, what Codex needs, and that Ori Code has no hook.
