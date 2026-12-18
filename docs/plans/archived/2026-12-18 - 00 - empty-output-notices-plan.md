# Plan: say so when check, ready, list and know tree have nothing to report

**Goal:** In text mode, `capcom check` ends a clean run with a `check: no problems (...)` verdict on
stdout, and `capcom ready`, `capcom list` and `capcom know tree` print one line on stderr when they
have nothing to show. `--json` and `--kv` output and every exit code stay as they are.
**Date:** 2026-12-18
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** e130cfd

**Regression check (2026-12-18, e130cfd):**
- 1: guard folded (retry-safe counts, acceptance_test.go caller, clean-check tests in agents_test.go and upgrade_test.go)
- 2: guard folded (decision: "nothing on stdout" means no result lines; gendocs and clidoc in Acceptance; output.go contract comments superseded)
- 3: guard folded (decision: same stdout clarification; fixed filter-flag order; --tree/--depth not filters; slice and bool rendering; tests in read_test.go and know_test.go)

**Sources:**
- `capcom show check-silent-success`
- `capcom show empty-output-notices`

**Ratified design calls** (Airic, 2026-12-18):
- **check line:** `check: no problems (1 config, 42 issues, 118 Notes)`; singular at 1 (`1 issue`, `1 Note`); the config part is left out when the store has no config.yaml.
- **list line:** filters given: `no issue matches <flags as set>`, e.g. `no issue matches --status open --label x`; no filters: `no issues to list; closed ones need --all`; `--all` alone: `no issues in this store`.
- **know tree line:** no Notes at all: `no Notes in this store`; Notes exist but all left out: `no Notes to show; --retired and --background include the ones left out`.
- **ready line:** `nothing is ready to work on`, the same words as `capcom next` (`nothingReadyMessage`).
- **Modes:** the new lines appear in plain text mode only; `--json` and `--kv` output stay byte-for-byte unchanged.
- **Channel:** check's verdict goes to stdout (it is the result); the empty lines of ready, list and know tree go to stderr, so stdout stays empty for scripts.

**Standing requirements:**
- skills: coding-standards
- Run tests per package with `GOMEMLIMIT=2GiB`; never `./...` with `-race`; never two test commands at once.
- Regenerate CLI reference pages with `go run ./cmd/gendocs`; commit only the pages of the commands the item changes.
- Any deviation from item text lands as a dated NOTES line under the item.

**Out of scope:**
- `capcom prime`'s `check: no problems` line (unchanged).
- `search`, `know search`, `next` (already say so, non-zero exits).
- `list <id>...` (named ids always print a line each).
- Any change to exit codes or to `--json` / `--kv` output.

## 1. check ends a clean run with a no-problems verdict — ✅ DONE (2026-12-18)

NOTES (2026-12-18): check.RunWithWarnings now returns a check.Result (Problems, Warnings, IssueFiles, NoteFiles); the counts are taken from the tree loadTree returns (Nodes plus LeftOut), not counted in readAliases, so a retried load counts each file once without touching dropFirstPass.
NOTES (2026-12-18): three tests whose names said "no output" were renamed to say what they now assert (TestCheck_CleanStore_ExitsZeroWithNoOutput, TestCheck_SeededStore_ExitsZeroWithNoOutput, TestCheck_ClosedRootInUse_CleanStore_ExitsZeroWithNoOutput -> ..._PrintsOnlyTheVerdictAndExitsZero); clean-check assertions with store-dependent counts use a new isCleanCheck helper in internal/cli/check_test.go.

**What:**
**Goal:** In text mode, `capcom check` with no problems ends its stdout with exactly one line
`check: no problems (<counts>)`, the counts naming config (when config.yaml exists), issue and Note
files checked, worded per the header's check-line call. It is the only line on a clean store, and
the last line after merged:/moved:/hint:/warning: lines when there are no problems. With problems,
text and exit code 1 are as before; `--json` is unchanged.
**Regression guard.** Counts survive a load retry: count from the tree `loadTree` returns (`len(loaded.Nodes())` plus `LeftOut`), or reset the counters in `dropFirstPass` (`LoadParallelOnRetry` calls `readAliases` again for every file; `dropFirstPass` rewinds only `c.problems`); a check-package test using `retryingRead` pins the count.
Changing `RunWithWarnings`' return breaks `runCheckWithWarnings` (`internal/check/acceptance_test.go`): update it, or keep `RunWithWarnings` and add a counting entry point it wraps.
Clean-check assertions in `internal/cli/agents_test.go` (`checkOut != ""`) and `internal/cli/upgrade_test.go` (`mustRun "check" != ""`, twice) become "ends with / equals the verdict line".
**Approach (assumed at the header base):**
`check.RunWithWarnings` (`internal/check/check.go`) returns the problems and warnings; give it the
counts too by returning a result struct (problems, warnings, issue-file count, Note-file count)
instead of the three values. The checker counts each file its `issues()` and `notes()`
`readAliases` closures read (parsed or not), under `c.mu`. `check.Run` keeps its signature (the UI
in `internal/ui/editor.go` uses it). `app.checkStore` (`internal/cli/check.go`) carries the counts
and whether config.yaml exists (stat of the store's config file) on `checked`; `newCheckCommand`
appends the verdict line to `text` when `!a.isJSON` and there are no problems. The line format is
one package-level format helper in `internal/cli/check.go`. Update `checkLong` to describe the line.
**Files:** internal/check/check.go, internal/check/issues.go, internal/check/notes.go, internal/check/check_test.go, internal/check/acceptance_test.go, internal/cli/check.go, internal/cli/check_test.go, internal/cli/check_rejoin_test.go, internal/cli/agents_test.go, internal/cli/upgrade_test.go, docs/site/reference/cli/capcom_check.md
**Read first:** internal/check/check.go — RunWithWarnings, Run; internal/check/problem.go — checker.loadTree; internal/cli/check.go — newCheckCommand, app.checkStore;
internal/check/acceptance_test.go — runCheckWithWarnings; internal/check/check_test.go — retryingRead; internal/cli/check_test.go — TestCheck_CleanStore_ExitsZeroWithNoOutput
**Closes:** check-silent-success
**Tests:**
- `internal/cli/check_test.go`: clean store → exactly `check: no problems (1 config, N issues, M Notes)\n`, exit 0; heal-only (a moved: line) → verdict last; warning-only (an open issue without Acceptance) → verdict last; store without config.yaml → no config part; one issue / one Note → singular nouns; with a problem → no verdict, exit 1; `--json` clean → `data` is `[]` and no verdict text.
- `internal/check/check_test.go`: a load that retries (`retryingRead`) reports each issue and Note file once in the counts.
- Update every test that asserts check's clean text output is empty (`grep -rn '"check"' internal/cli/*_test.go`), including `internal/cli/agents_test.go` and `internal/cli/upgrade_test.go`.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/check/ ./internal/cli/`
- `GOMEMLIMIT=2GiB go vet ./internal/check/ ./internal/cli/`
- `go run ./cmd/gendocs && git diff --stat docs/site/reference/cli/` shows `capcom_check.md` changed.
**Commit:** `fix(check): end a clean run with a no-problems verdict`

## 2. ready says when nothing is ready — ✅ DONE (2026-12-18)

NOTES (2026-12-18): output.Result gains a text-only Notice field; textRenderer writes it to stderr, escaped and newline-terminated, after the stdout write (warnings, result, Elsewhere lines) and before any Failure; JSON and KV renderers ignore it. ready sets it when nothing is listed and allHiddenWarnings returned none.

**What:**
**Goal:** In plain text mode, `capcom ready` with nothing to show prints exactly one stderr line
`nothing is ready to work on`, nothing on stdout, exit 0 — except when the existing all-hidden
warning is printed, which stays as the only message. `--json` and `--kv` output are unchanged.
First half of `empty-output-notices` (item 3 closes it).
**Regression guard.** In the Goal and Tests, "nothing on stdout" means no result lines on stdout; warning: lines and elsewhere lines that text mode already writes to stdout (index, lock, elsewhere scan) are unchanged and may still appear, so tests use a store where none fire.
`readyLong` changes, so regenerate `capcom_ready.md` or `TestReferenceUpToDate` (`internal/clidoc/reference_test.go`) fails. Supersedes the in-code contract "any warnings, then the result, to stdout; failures to stderr" (`internal/cli/output/output.go`, `NewRenderer` and `textRenderer` comments) and the `Result` doc comment: both are updated to name the Notice on stderr.
**Approach (assumed at the header base):**
Add a text-only notice to `output.Result` (`internal/cli/output/output.go`): a `Notice string`
field that `textRenderer` writes to stderr, newline-terminated and escaped like other text, after
the result; the JSON and KV renderers ignore it. This is the one place mode-dependent empty lines
live; items 2 and 3 both use it. In `newReadyCommand` (`internal/cli/ready.go`) set
`Notice: nothingReadyMessage` when `listed` is empty and `allHiddenWarnings` returned none. Update
`readyLong` to describe the line.
**Files:** internal/cli/output/output.go, internal/cli/output/output_test.go, internal/cli/ready.go, internal/cli/ready_test.go, docs/site/reference/cli/capcom_ready.md
**Read first:** internal/cli/output/output.go — Result, textRenderer.Render, NewRenderer; internal/cli/ready.go — newReadyCommand, allHiddenWarnings;
internal/cli/next.go — nothingReadyMessage; internal/cli/ready_test.go — newAllHiddenStore, TestReady_AllReadyHidden_TextIsOnlyTheWarning
**Tests:**
- `output_test.go`: text renderer writes Notice to stderr only; JSON and KV renderers omit it.
- `ready_test.go`: nothing Ready (all closed; all blocked) → stderr exactly `nothing is ready to work on\n`, stdout empty, exit 0; all Ready issues hidden → only the existing hidden warning; `--json` with nothing Ready → envelope unchanged, stderr empty. Each on a store where no warning: or elsewhere line fires.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/output/ ./internal/cli/ -run 'Ready|Render|Output'`
- `GOMEMLIMIT=2GiB go vet ./internal/cli/...`
- `go run ./cmd/gendocs && git diff --stat docs/site/reference/cli/` shows `capcom_ready.md` changed.
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc/`
**Commit:** `fix(ready): say when nothing is ready`

## 3. list and know tree say when they have nothing to show — ✅ DONE (2026-12-18)

**What:**
**Goal:** In plain text mode, `capcom list` (flat and `--tree`) with no issue to show and
`capcom know tree` with no Note to show each print exactly one stderr line worded per the header's
list-line and know-tree-line calls, nothing on stdout, exit 0. `--json` and `--kv` output are
unchanged. Depends on item 2.
**Regression guard.** same clarification as item 2 for list and know tree.
The filter text walks a fixed list of filter flags in definition order (status, category, label, no-label, type, priority, parent, plan, planned, unplanned), not cobra's visit order (pflag sorts by name); `--tree` and `--depth` are not filters either.
Slice values come from the options fields joined with ","; `--planned` and `--unplanned` render as the bare flag name. Tests go in `read_test.go` (`newReadStore`) and `know_test.go` (`newRetiredKnowStore`, `writeNoteFiles`); `list_test.go` and `know_tree_test.go` do not exist.
**Approach (assumed at the header base):**
Use item 2's `output.Result.Notice`. In `internal/cli/list.go`, `listFlaggedResult` and the
`--tree` result set the notice when no issue is listed; the filter text is the changed filter
flags in the order cobra visits them, rendered as `--name value` (comma-joined for slice flags),
built where list already visits its local flags; `--all`, `--limit`, `--no-elsewhere` are not
filters. `--all` alone gives `no issues in this store`. In `internal/cli/know_tree.go`, when
`lines` is empty: `no Notes in this store` when the store holds no Note at all, else the
left-out wording. Update `listLong` and `knowTreeLong`.
**Files:** internal/cli/list.go, internal/cli/read_test.go, internal/cli/know_tree.go, internal/cli/know_test.go, docs/site/reference/cli/capcom_list.md, docs/site/reference/cli/capcom_know_tree.md
**Read first:** internal/cli/list.go — newListCommand, listFlaggedResult, issueTreeResult; internal/cli/know_tree.go — newKnowTreeCommand; internal/index/notes.go — Index.Notes;
internal/cli/read_test.go — newReadStore; internal/cli/know_test.go — newRetiredKnowStore, writeNoteFiles
**Closes:** empty-output-notices
**Tests:**
- `read_test.go`: no open issues, no flags → `no issues to list; closed ones need --all`; `--all` on an empty store → `no issues in this store`; `--status open --label x` matching none → `no issue matches --status open --label x`; `--label x --status open` → the same line; `--planned` matching none → `no issue matches --planned`; `--tree` with no match → same lines; each: stdout empty, exit 0, on a store where no warning: or elsewhere line fires; `--json` empty → envelope unchanged, stderr empty.
- `know_test.go`: no Notes → `no Notes in this store`; only retired Notes → the left-out line; `--json` → unchanged.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/ -run 'List|KnowTree'`
- `GOMEMLIMIT=2GiB go vet ./internal/cli/`
- `go run ./cmd/gendocs && git diff --stat docs/site/reference/cli/` shows `capcom_list.md` and `capcom_know_tree.md` changed.
**Commit:** `fix(list): say when list and know tree have nothing to show`
