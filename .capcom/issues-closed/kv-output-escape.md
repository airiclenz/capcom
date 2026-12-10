---
title: --kv output and error text are not terminal-escaped
status: done
type: bug
priority: 2
labels: [security]
plan: 2026-12-10 - 00 - audit-2026-12-10-fixes-plan
created: 2026-12-10T22:29:39Z
closed: 2026-12-10T23:08:55Z
reason: Resolved by plan 2026-12-10 - 00 - audit-2026-12-10-fixes-plan (archived in 30f324c)
---

The text renderer passes all output through `termsafe.Escape`
(`internal/cli/output/output.go:164`, `:192`), but the `--kv` renderer (`writeKVLine`,
`output.go:263-290`) and `RenderError` (`output.go:320`) only flatten CR and LF. Issue titles,
ext values, plans, labels and error text are written raw, for example `TITLE=` from `issueKV`
(`internal/cli/issue_render.go:320`).

Anyone who controls `.capcom/` content (a cloned repository, a merged branch) can put
`\x1b[2J` or OSC sequences in an issue title. `capcom show <id> --kv` then clears the screen,
fakes lines, or sets the title or clipboard of the terminal or of an agent harness that shows
command output. Text mode is already protected; `--kv` is the gap.

Found by docs/reviews/code-audit-2026-12-10.md (independently verified).

## Acceptance
- `--kv` values and `RenderError` output go through `termsafe.Escape`, or `writeKVLine` strips C0 and C1 control characters, matching text mode.
- A test shows that an issue title holding `\x1b[2J` does not reach stdout raw under `--kv`, and an error message holding an escape byte does not either.
