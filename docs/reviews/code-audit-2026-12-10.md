# Code Review — changes since release v0.18.0 — 2026-12-10

**Scope:** the diff since release v0.18.0 (`git diff v0.18.0...HEAD`): the CLI command layer, config, check, index, ops, export/frontmatter, batch, nodestore, tree, gitx, issue, the public `store` package and the root files.
**Mission:** capcom is a git-native issue tracker and knowledge store for coding agents, written in Go, with Issues and Notes as markdown files under `.capcom/` and a disposable SQLite index.
**Files reviewed:** 149

## Executive Summary

The most important finding is that the `--kv` output mode skips the terminal-escape protection that text mode applies, so a hostile repository can put ESC/CSI/OSC sequences in an issue title or other field and have them reach the user's terminal or an agent harness. The rest of the review is mostly sound: the write paths, parsers, batch apply and the read-only git layer match their stated contracts. One real behaviour gap remains in `know mv --json`, which does not report that `AGENTS.md` was refreshed. The other findings are missing tests on safety-relevant branches (`check` Heal and file reads, Note Ref gating, export of a broken issue file). Machine checks (the non-race test run) passed everywhere; staticcheck, govulncheck and the race detector did not run.

## Critical & High Findings

None.

## Medium Findings

### Medium — `--kv` output and error text are not terminal-escaped `[Security]`

- **Where:** `internal/cli/output/output.go:263-290`, `internal/cli/output/output.go:320`
- **What:** The text renderer passes all output through `termsafe.Escape` (lines 164, 192), but the `--kv` renderer (`writeKVLine`) and `RenderError` only flatten CR/LF. Issue titles, ext values, plans, labels and error text are written raw (for example `TITLE=` from `issueKV`, `issue_render.go:320`).
- **Why it matters:** Anyone who controls `.capcom/` content (a cloned repo, a merged branch) can embed `\x1b[2J` or OSC sequences in an issue title. `capcom show <id> --kv` then rewrites the screen, fakes lines or writes the title or clipboard of a terminal, or an agent harness that displays command output. *(independently verified)*
- **Fix:** Run the `--kv` values and `RenderError` output through `termsafe.Escape` as text mode does, or strip C0/C1 control characters in `writeKVLine`. Add a test that a title holding `\x1b[2J` does not reach stdout raw.

### Medium — `know mv --json` omits the AGENTS.md refresh outcome `[Correctness]`

- **Where:** `internal/cli/mv.go:167` (with `internal/cli/node_verbs.go:201-202`, `internal/cli/know_add.go:173-178`)
- **What:** `addSyncEffects` adds the `agents: refreshed` key only when `result.Data` is a `map[string]string` or `*noteRemoveData`. `moveResult` has already replaced `Data` with a `moveData` struct, so neither case matches. The managed block file is rewritten and text mode prints `refreshed: AGENTS.md`, but the `--json` envelope reports nothing, unlike `know add`, `know update` and `know rm`.
- **Why it matters:** An agent reading the envelope cannot tell that `AGENTS.md` changed and needs staging, so a moved top-level Note can leave an unstaged guide file behind. The existing refresh tests (`know_mv_test.go`) assert only the text line.
- **Fix:** Add an `Agents string \`json:"agents,omitempty"\`` field to `moveData` and a `moveData` case in `addSyncEffects`, or make `moveResult` carry the sync outcome. Add a `--json` assertion to the refresh tests.

### Medium — `check.Heal` exclusions are untested `[Critical-Path Tests]`

- **Where:** `internal/check/issues.go:31`
- **What:** Heal, the one step in package `check` that moves files, promises to leave alone an issue that does not parse, one whose status the config does not declare, and one below a directory without its node file. The tests cover a duplicate id in both roots, a stopped move and a store below the closed-root format, but none of these three exclusions.
- **Why it matters:** A regression in the `isLinked`/Relocate guard would move the file of a broken issue to the wrong root, and the user would not notice.
- **Fix:** Add a `TestHeal_UnreadableOrUndeclaredIssue_MovesNothing` case to the table in `TestHeal_NothingToMove_MovesNothing`, using `badYAMLIssue` and an undeclared-status file in the wrong root, asserting that no move is made and the file stays put.

### Medium — `check.Heal` partial-failure path is untested `[Critical-Path Tests]`

- **Where:** `internal/check/issues.go:52-55`
- **What:** When Relocate fails partway, Heal is documented to return the moves already made together with the failure. No test makes Relocate fail.
- **Why it matters:** Callers rely on this partial result to report what already moved; the contract is unpinned and can silently regress.
- **Fix:** Make the target root unwritable or collide the destination, then assert `Heal` returns the earlier moves with a non-nil error.

### Medium — `check` read failure on an issue file is untested `[Critical-Path Tests]`

- **Where:** `internal/check/problem.go:161-163`
- **What:** `readFile`'s generic read failure (other than a regular-file refusal) must make `Run` fail with an error naming the file, but no test covers it. The only `SetReadRegularFile` users (`check_test.go:1355`, `1387`) simulate a vanished file for the retry.
- **Why it matters:** A swallowed or unwrapped read error would turn a store that cannot be read into a clean "no problems" result for `capcom check`.
- **Fix:** Inject a read returning an `fs.ErrPermission`-style error for one issue file and assert `Run` returns a non-nil error mentioning the relative path and reports no problems.

### Medium — export of an unparseable issue file is untested `[Critical-Path Tests]`

- **Where:** `internal/export/issues.go:259`
- **What:** `readBody` returns the findings text in place of the body when an Issue file no longer parses, so one hand-broken or merge-conflicted file still exports. `export_test.go` covers only moved and gone files.
- **Why it matters:** A regression would either abort the whole export or publish an empty page for a broken issue.
- **Fix:** Add an Issue with invalid frontmatter (for example an unknown key) to the fixture store, run `WriteHTML`, and assert it succeeds, the issue's page exists, and the page text contains the finding message with its file line.

### Medium — Note Ref safety and verification path is untested `[Critical-Path Tests]`

- **Where:** `internal/ops/notes.go:319-334`
- **What:** `checkNewRefs` is the only gate keeping a Ref inside the git directory (`*GitDirRefError`) out of a Note, and the only source of the `Unresolved` Findings that `capcom check` later fails on. No ops or stage test mentions `GitDirRefError`, `IsInGitDir` or `Unresolved`; only the wrong-form refusal is covered.
- **Why it matters:** A regression would let a clone-breaking Ref such as `.git/config#x` be written, or drop the warning for refs that do not resolve or are git-ignored, with no failing test.
- **Fix:** Add tests for `Notes.Add` and `Notes.Update` (AddRefs): a `.git/...` Ref returns `*GitDirRefError` and writes nothing (Update: a `*ChangeError` wrapping it, file unchanged); a missing-path Ref and a git-ignored Ref come back in `NoteWritten.Unresolved` while the Note is still written; a Ref added then removed in one update is not reported.

## Recommended Action Order

1. Escape `--kv` output and error text (security, small change, add the test with it).
2. Carry the AGENTS.md refresh outcome in `know mv --json` (user-visible gap for agents).
3. Add the three `internal/check` tests (Heal exclusions, Heal partial failure, read failure); `internal/check` is the lowest-covered internal package at 74.6%.
4. Add the `checkNewRefs` tests for the git-directory Ref gate.
5. Add the export test for an unparseable issue file.
6. Install staticcheck and govulncheck and run the race detector on a host with enough memory, since none of them ran for this review.

## What Looked Good

The write paths and parsers hold up: `apply` stays all-or-none, the batch parser refuses hostile keys and aliases, the `gitx` layer stays read-only with sound error handling, `internal/issue`, `internal/tree` and the node store keep their move and rollback ordering, and the public `store` package is a thin, consistent facade at 93% coverage. Leave those alone.
