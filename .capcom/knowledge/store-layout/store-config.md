---
title: "What config.yaml controls: statuses, types, plans, ready.hide, lock.ttl, elsewhere.days, agents.guides, agents.file and format"
labels: [architecture]
refs: [docs/site/reference/file-format.md, internal/config/config.go#FormatVersion]
---

`.capcom/config.yaml` is optional, and so is every key in it; a missing key takes the default
`capcom init` writes. What each key controls:

- `statuses`: the issue statuses in order, each mapped to a category (todo, doing, waiting, done,
  dropped). Every rule reads the category, never the name (ADR 0003); the first status listed in a
  category is the one capcom moves an issue into.
- `types`: the issue types an issue may carry.
- `plans`: the directories an issue's `plan:` basename is looked up in, in order.
- `ready.hide`: labels whose issues `ready` leaves out unless asked for.
- `lock.ttl`: how old a Tree lock's heartbeat may grow before the lock is stale.
- `elsewhere.days`: how recent a branch tip must be for the Elsewhere scan to read it.
- `agents.guides`: the agent guides beside AGENTS.md (CLAUDE.md and GEMINI.md by default) that must
  reach its Managed block; `[]` turns the rule off. The key needs format 4.
- `agents.file`: the file that holds the Managed block, `AGENTS.md` by default; never one of
  `agents.guides`. The key needs format 6.
- `format`: the store format version, a missing key meaning 1 (ADR 0009). A binary refuses a store
  whose format is newer than it reads (`prime` only warns), and any new key in an issue, a Note or
  `config.yaml` comes with a new format, which only `capcom upgrade` raises a store to (ADR 0019);
  format 7 keeps closed issues in `.capcom/issues-closed/` and format 8 adds the issue key `ext`
  (ADR 0023), so `init` writes `format: 8`. The highest format this capcom reads is `FormatVersion`.

`docs/site/reference/file-format.md` `## Config` is the reference: the file `init` writes, the
allowed values and the keys each format adds.
