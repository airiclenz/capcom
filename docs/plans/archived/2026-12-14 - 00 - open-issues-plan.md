# Plan: the three ready issues (winget PrivacyUrl, missing Acceptance, dangling id mentions)

**Goal:** Close `winget-template-privacyurl`, `warn-missing-acceptance` and `check-body-id-mentions`:
the winget manifest links the privacy policy, capcom warns about an issue body without an
Acceptance section, and `capcom check` warns about a backticked near-miss of an item id.
**Date:** 2026-12-14
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** eec5de7

**Regression check (2026-12-14, eec5de7):**
- 1: guard folded (writer decision: no second CHANGELOG entry)
- 2: recast (writer decision: one shared Acceptance-warning decision in internal/issue, empty bodies included; whole-package Acceptance)
- 3: guard folded (writer decision: item 2's shared decision on the written issue; no Acceptance warning beside the no-body warning; whole-package Acceptance)
- 4: recast (writer decision: decide from each body-written issue's final staged file after the whole batch, through item 2's shared decision; no batch result flag; whole-package Acceptance)
- 5: guard folded (writer decision: whole-package Acceptance; plus verified guards: length-gap pre-filter, unparsed files quiet, open by status category, internal/clidoc in Acceptance)
- 1a, 1b: added at the re-check (writer decision on item 2: fixture fallout split out of item 2 — on-disk format fixture stores in 1a, in-test fixture builders in 1b; test-only, whole-package Acceptance)
- 2: recast (re-check, writer decision: Depends on items 1a and 1b; adjusts only tests that assert the new warning; plus regression-4 guards: internal/clidoc in Acceptance, Goal drops "reused by items 3 and 4" (kept in Approach), warnings decided from checker.issues, no second loadTree)
- 4: guard folded (re-check, writer decision: regression-4 GUARD — unconditional applyLong Acceptance fix with internal/clidoc in Acceptance; body-written ids from the operations; named warning constant; caller rule in the Goal; TestApply_DryRunText's dry-run-line structure kept)

**Sources:**
- `.capcom/issues/winget-template-privacyurl.md`
- `.capcom/issues/warn-missing-acceptance.md`
- `.capcom/issues/check-body-id-mentions.md`
- Note `release-process`, Note `cli-test-harness`, Note `coding-conventions`

**Ratified design calls** (Airic, 2026-12-14):
- **Mention rule:** a backticked id-shaped token (`[a-z0-9]+(-[a-z0-9]+)+`, outside fenced code) that names no issue, Note or Alias but is within edit distance 2 of one counts as a dangling mention; a candidate equal to the token once digits are removed from both (`adr-0076` vs `adr-0016`) is not a near miss.
- **Mention scope:** bodies of open issues and of Notes; closed issues are not scanned (their ids still count as valid targets).
- **Acceptance warning on writes:** only a write that sets or changes the body warns (create, apply create, update/apply update with a body flag or field); a write that leaves the body alone stays quiet, `capcom check` still lists the issue.

**Standing requirements:**
- skills: coding-standards
- Deviations from item text land as a dated NOTES line under the item.
- CLI help text that changes is followed by `go run ./cmd/gendocs`, committing the regenerated `docs/site/reference/cli/` pages in the same item.

**Out of scope:**
- Mention checks at write time (create/update); only `capcom check` reports mentions.
- Unbackticked mentions and wholly wrong ids (edit distance > 2).
- Requiring `## Why`; any change to existing issue bodies other than the rule written into `check-body-id-mentions`.

## 1. Emit PrivacyUrl in the winget defaultLocale manifest — ✅ DONE (2026-12-14)

NOTES (2026-12-14): cmd/release/render_test.go left unchanged: TestRenderWingetManifestsMatchTheGoldenManifests compares the rendered defaultLocale manifest byte for byte with the updated golden, which pins the PrivacyUrl line (the plan's Tests line allows the golden comparison).

**What:** Defect: a rendered winget defaultLocale manifest lacks `PrivacyUrl`, which winget policy 1.5.1 requires, so a regenerated submission is held at moderation.
**Regression guard.** The item records no CHANGELOG entry: CHANGELOG.md [Unreleased] already says the winget listing links it as PrivacyUrl.
**Goal:** The rendered defaultLocale manifest carries `PrivacyUrl: https://github.com/airiclenz/capcom/blob/main/PRIVACY.md`, and a test pins it.
**Approach (assumed at the header base):** add the line after `LicenseUrl` in `cmd/release/templates/winget/winget.defaultLocale.yaml.tmpl`; update the golden `cmd/release/testdata/winget/AiricLenz.Capcom.locale.en-US.yaml` the render test compares against. The field is a fixed string, not a template value.
**Files:** cmd/release/templates/winget/winget.defaultLocale.yaml.tmpl; cmd/release/testdata/winget/AiricLenz.Capcom.locale.en-US.yaml; cmd/release/render_test.go
**Read first:** cmd/release/templates/winget/winget.defaultLocale.yaml.tmpl — LicenseUrl line; cmd/release/testdata/winget/AiricLenz.Capcom.locale.en-US.yaml — golden; cmd/release/render_test.go — TestRenderWingetManifestsMatchTheGoldenManifests, goldenSums, goldenVersion; cmd/release/prepare_test.go — readTestFile; cmd/release/winget.go — wingetManifests, renderWingetManifests, submitWingetManifests; cmd/release/render.go — wingetDefaultLocaleTemplate, templateFiles
**Closes:** winget-template-privacyurl
**Tests:** a render test asserting the rendered defaultLocale manifest holds the exact `PrivacyUrl:` line (golden comparison counts if the golden carries it).
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/release/`
- `grep -n 'PrivacyUrl: https://github.com/airiclenz/capcom/blob/main/PRIVACY.md' cmd/release/templates/winget/winget.defaultLocale.yaml.tmpl`
**Commit:** `fix(release): emit PrivacyUrl in the winget defaultLocale manifest`

## 1a. Give the on-disk format fixture stores' open issues an Acceptance section — ✅ DONE (2026-12-14)

**What:** Added at the regression check (2026-12-14): the fixture fallout of item 2, split out so internal/cli stays green on its own. Test-only; no production change.
**Regression guard.** Writer decision on item 2: every open, non-standing issue in the internal/cli test fixture stores gets an Acceptance section, with no production change, so the whole internal/cli package stays green on its own; the fixture sites exceed ~8 files, so this item covers the on-disk stores read through `copyFixtureStore` and item 1b the in-test fixture builders.
**Goal:** every issue file under `internal/cli/testdata/stores/format-1` … `format-8` whose status is in an open category (open, parked) and that is not standing carries an `## Acceptance` section; the whole internal/cli package passes unchanged in behaviour.
**Approach (assumed at the header base):** append a short `## Acceptance` section to each such file: `error-messages.md`, `release-script.md` and `docs-refresh.md` in every format-N store, and `parser-rewrite.md` in format-1 … format-4 (standing from format-5 on). The `newer` store is left alone: check stops at its too-new config. Adjust any test that pins one of these bodies byte for byte.
**Files:** internal/cli/testdata/stores/format-{1..8}/issues/{error-messages,release-script,docs-refresh}.md; internal/cli/testdata/stores/format-{1..4}/issues/parser-rewrite.md; internal/cli/format_fixture_test.go and internal/cli/upgrade_test.go only if they pin a changed body
**Tests:** none new; the existing fixture tests (format_fixture_test.go, upgrade_test.go) stay green.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
**Commit:** `test(cli): give fixture issues an Acceptance section`

## 1b. Give the in-test fixture stores' open issues an Acceptance section — ✅ DONE (2026-12-14)

NOTES (2026-12-14): fixture sites found by running the whole internal/cli package against a throwaway check warning for open, non-standing issues without `## Acceptance` (reverted, not part of the diff); every site it flagged now carries one, and the package passes with and without it.
NOTES (2026-12-14): new shared constant acceptanceSection (read_test.go) beside readIssue; validIssue (reindex_test.go) now ends in it. readIssue itself is unchanged: the per-fixture sites pass acceptanceSection as the body, because folding it into readIssue would change the many bodies other tests pin.
NOTES (2026-12-14): fixtures given an Acceptance section: newKnowStore's release-flow issue (know_test.go), newWriteStore's login-flow and renamed-issue plus the self-alias test's issue and its `create good-one` (now `--acceptance`) (write_test.go), newMisplacedStore's back and the two open-task stores (check_test.go), the rejoin parent login.md (check_rejoin_test.go), and newGoldenStore's refresh-retry and login-copy creates via `--acceptance` (golden_test.go).
NOTES (2026-12-14): know_test.go and write_test.go are outside the plan's Files list: they hold the fixture builders newKnowStore and newWriteStore that check runs on. Four write_test.go tests pinning newWriteStore's login-flow body (BodyReplace, BodyAppend, BodyAppendFile, Log_CreatesSection) now expect the Acceptance section in the suffix.
NOTES (2026-12-14): no change needed in closed_root_test.go (newClosedRootStore writes the caller's maps), rejoinIssueFiles (its open copy is merged into the closed root before check looks) or any golden file (`go test -run Golden -update` rewrote none; no golden pins the two changed bodies).

**What:** Added at the regression check (2026-12-14): the rest of item 2's fixture fallout. Test-only; no production change.
**Regression guard.** Writer decision on item 2: every open, non-standing issue in the internal/cli test fixture stores gets an Acceptance section, through the shared fixture/issue-writing helper where one exists, otherwise per fixture, with no production change, so the whole internal/cli package stays green on its own.
**Goal:** every open, non-standing issue a fixture builder below writes into a store that `capcom check` then runs on carries an `## Acceptance` section; the whole internal/cli package passes.
**Approach (assumed at the header base):** shared helpers first — `validIssue` (reindex_test.go) and `readIssue` / `writeIssueFiles` (read_test.go), used by `newIssueStore`, `newClosedRootStore`, `newWriteStore`, `newKnowStore`, `newMisplacedStore` and the rejoin stores; then per fixture: `rejoinIssueFiles` (check_rejoin_test.go) and the creates in `newGoldenStore` (golden_test.go; pass `--acceptance`, regenerate goldens with `-update`). Adjust tests that pin a fixture body. A candidate whose store has no open issue, or whose check output no test pins, needs no change; the whole-package run is the arbiter.
**Files:** internal/cli/reindex_test.go; internal/cli/read_test.go; internal/cli/closed_root_test.go; internal/cli/check_test.go; internal/cli/check_rejoin_test.go; internal/cli/golden_test.go; internal/cli/testdata/json/*.golden.json and internal/cli/testdata/kv/*.golden as regenerated; any other internal/cli test that pins a changed fixture body
**Tests:** none new; existing tests stay green.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
**Commit:** `test(cli): give in-test fixture issues an Acceptance section`

## 2. Report an issue body without an Acceptance section in capcom check — ✅ DONE (2026-12-14)

NOTES (2026-12-14): re-derived from the assumed exported `check.AcceptanceWarnings` beside `check.SeedWarnings`: a standalone exported function would have to re-read the issue tree, so the warnings are decided by the unexported `checker.acceptanceWarnings` (internal/check/acceptance.go) from the entries `checker.issues` already parsed, and exposed through the new `check.RunWithWarnings(s) ([]Problem, []string, error)`; `check.Run` keeps its signature and delegates to it, so internal/ui/editor.go is untouched.

NOTES (2026-12-14): the shared decision is `issue.NeedsAcceptanceWarning(issue, cfg)` (internal/issue/acceptance.go) beside the predicate `issue.HasAcceptance(body)`; a status the config does not declare counts as open (Validate already reports it); doing and waiting categories warn like todo.

NOTES (2026-12-14): the JSON goldens (check.golden.json, check-problems.golden.json) needed no regeneration: after items 1a and 1b no golden store holds an open issue without an Acceptance section, and the whole internal/cli package passes unchanged.

NOTES (2026-12-14): docs/site/concepts/issues.md ("The body") gains one sentence on the new check warning, as user-facing documentation of the changed behaviour.

**What:** Recast at the regression check (2026-12-14). Part of `warn-missing-acceptance`. Depends on items 1a and 1b.
**Regression guard.** Acceptance runs the whole internal/cli package (`GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`), not a -run filter, because goldens, fixture stores and exact-stdout tests there can change. The item defines ONE shared decision in internal/issue — whether an issue needs an Acceptance warning: open status category, not standing, and no Acceptance section per issue.HasAcceptance, an empty body included (so `capcom check` warns about an empty-bodied open issue too) — and check, create/update (item 3) and apply (item 4) all call it; no caller restates the status/standing test. The one exception is a caller rule in items 3 and 4, not in the shared decision: a create or apply create that already gives the no-body warning gives no Acceptance warning as well. Re-check (writer decision): the fixture fallout is split out into items 1a and 1b (every open, non-standing fixture issue gets an Acceptance section, test-only); item 2 Depends on them and only adjusts tests that assert the new warning. The warnings are decided from the issues `checker.issues` (internal/check/issues.go) already parses — one read gives both the problems and these warnings — not from a second loadTree over `.capcom/issues/`, so BenchmarkCheck (bench.yml, 25% gate) does not regress. Acceptance also runs `./internal/clidoc/` (checkLong changes; TestReferenceUpToDate pins capcom_check.md).
**Goal:** `capcom check` prints one `warning:` line per open, non-standing issue whose body has no Acceptance section, naming the file and the command that adds one; the exit code is unchanged; standing and closed issues never warn. One exported predicate decides "has an Acceptance section".
**Approach (assumed at the header base):** add `issue.HasAcceptance(body string) bool` in `internal/issue`, built on `issue.Sections(body, []string{"Acceptance"})` so it agrees with `capcom show --section acceptance` (any heading level, case-insensitive, fenced code ignored), reused by items 3 and 4. Add `check.AcceptanceWarnings` beside `check.SeedWarnings`, decided from the issues `checker.issues` already parsed (no second read of the issue tree), open issues under `.capcom/issues/` only; `app.checkStore` in `internal/cli/check.go` appends its warnings after the seed warnings. Warning text, one constant: `<path>: issue <id> has no ## Acceptance section: add one with capcom update <id> --body-append <text>`. Extend `checkLong` to say so; regenerate the CLI reference.
**Files:** internal/issue/acceptance.go; internal/issue/acceptance_test.go; internal/check/acceptance.go; internal/check/acceptance_test.go; internal/cli/check.go; internal/cli/check_test.go; docs/site/reference/cli/capcom_check.md; internal/cli/testdata/json/check.golden.json; internal/cli/testdata/json/check-problems.golden.json (regenerate with `go test ./internal/cli/ -run Golden -update`); any other internal/cli test that asserts the new warning (fixture fallout is items 1a and 1b)
**Read first:** internal/cli/check.go — app.checkStore, checked, checkLong; internal/check/seed.go — SeedWarnings, outdatedSeedWarning; internal/check/issues.go — checker.issues; internal/issue/mutate.go — Sections, headingLevel; internal/config/config.go — Category.IsClosed, Config.CategoryOf;
  internal/cli/check_test.go — TestCheck_CleanStore_ExitsZeroWithNoOutput, TestWrites_BodyWithConflictMarkers_WriteAndWarnLikeCheck; internal/cli/golden_read_test.go — TestGolden_ReadKinds, TestGolden_CheckProblems_PinsTheProblemList; internal/clidoc/reference_test.go — TestReferenceUpToDate
**Tests:** predicate: `## Acceptance` present, `### acceptance` present, `## Rules` instead, heading only inside a fence. shared decision: open issue with a body lacking Acceptance (warn), empty body (warn), standing (none), closed-category status (none). check: body with Acceptance (no warning), `## Rules` instead (warning), standing issue without one (none), closed issue without one (none), a closed issue under `.capcom/issues/` on a format-6 store (copyFixtureStore) without one (none), exit code 0 with only this warning.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/issue/ ./internal/check/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc/`
- `go run ./cmd/capcom check` exits 0 on this repository with no Acceptance warning
**Commit:** `feat(check): warn about an open issue without an Acceptance section`

## 3. Warn on create and update when the written body has no Acceptance section — ✅ DONE (2026-12-14)

NOTES (2026-12-14): the decision reads the written issue file back and parses it (new `app.acceptanceWarnings(read, id, path, warning)` in internal/cli/create.go, calling `issue.NeedsAcceptanceWarning`), since ops.CreateResult and nodestore.Written carry no issue; its `read` parameter mirrors app.conflictMarkerWarnings so item 4 can pass a batch's staged content. A file that cannot be read or parsed gives no Acceptance warning.

NOTES (2026-12-14): the JSON and KV create goldens were regenerated with -update, so they now pin the new create warning; four existing creates in write_test.go and check_test.go gained `--acceptance A` (or an Acceptance-bearing body) so their exact-warning assertions stay about what they test.

NOTES (2026-12-14): consequential edit — internal/cli/testdata/help/create.txt: made necessary by the createLong help sentence on the new warning (TestHelp_NodeVerbs_MatchGolden pins create --help).

NOTES (2026-12-14): consequential edit — docs/site/concepts/issues.md: made necessary by the new write-time warning ("The body" now says create and body-editing updates warn as check does).

**What:** Part of `warn-missing-acceptance`. Depends on item 2.
**Regression guard.** Acceptance runs the whole internal/cli package (`GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`), not a -run filter. The warning decision calls item 2's shared internal/issue decision on the written issue; no local restatement of the open/standing/HasAcceptance test. Caller rule: a create that already gives the no-body warning gives no Acceptance warning as well.
**Goal:** `capcom create` with a non-empty body lacking an Acceptance section, and `capcom update` with a body flag leaving an open, non-standing issue without one, each print one warning in the no-body warning's style naming the flag that adds one; an update without a body flag, a standing or closed issue, and a body with Acceptance give none. An empty body gives only the existing no-body warning.
**Approach (assumed at the header base):** new constant beside `emptyBodyWarning` in `internal/cli/create.go`: `%s has no ## Acceptance section: add one with capcom update %s --body-append <text>; create takes --acceptance` (update's wording drops the create clause — a second constant). Decide with `issue.HasAcceptance` in the create result path (after the `emptyBodyWarning` branch, `else`) and in `internal/cli/update.go` where the update result is built, only when a `--body-append`, `--body-append-file` or `--body-replace-*` flag was given.
**Files:** internal/cli/create.go; internal/cli/update.go; internal/cli/create_acceptance_test.go; docs/site/reference/cli/capcom_create.md; docs/site/reference/cli/capcom_update.md; internal/cli/write_test.go; internal/cli/check_test.go; internal/cli/testdata/json/issue-write.golden.json; internal/cli/testdata/kv/create.golden (regenerate with -update, or give those golden creates an --acceptance)
**Read first:** internal/cli/create.go — app.create, emptyBodyWarning, newIssue; internal/cli/update.go — newUpdateCommand, updateIssue, issueUpdate; internal/ops/create.go — CreateIssue, CreateResult; internal/cli/write_test.go — newWriteStore, TestCreateAndUpdate_MissingPlan_WritesAndWarnsLikeCheck, TestCreate_KV_BesideUnparseableFile_PrintsWarningBeforeRecord; internal/cli/check_test.go — TestWrites_BodyWithConflictMarkers_WriteAndWarnLikeCheck, TestWrites_BodyWithoutConflictMarkers_DoNotWarn; internal/cli/golden_write_test.go — TestGolden_WriteKinds; internal/cli/golden_kv_test.go — create case
**Tests:** through `runCLI`: create with `--acceptance` (none), create with `--body "## Rules ..."` (warning), create `--standing` without (none), create with no body (no-body warning only), update `--body-append` on an issue left without (warning), update `--priority` on such an issue (none), create with `--body-file` lacking Acceptance (warning, decided on the written file); existing tests in write_test.go and check_test.go that pin warnings or stdout updated.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
**Commit:** `feat(cli): warn when create or update leaves an issue without Acceptance`

## 4. Warn in apply when a create or update op leaves no Acceptance section — ✅ DONE (2026-12-14)

NOTES (2026-12-14): the body-written ids are collected by a new helper `bodyWrites(operations, outcome)` in internal/cli/apply.go, called from `app.batchWarnings` (which now takes the operations) after its per-result loop; each warning goes through item 3's `app.acceptanceWarnings` with `overlay.ReadRegularFile` at `finalPaths[id]`. An id whose create gave the no-body warning is left out even when a later update op of the batch appends a body.

NOTES (2026-12-14): existing apply fixtures gained `acceptance:` keys (threeCreates, the labels create, closeAndCreate, both conflict-marker apply files in check_test.go) so their exact-output assertions stay about what they test; threeCreates growing three lines moves TestApply_FailingOperation's "unknown op last" expected line from :15 to :18. internal/cli/testdata/kv/apply.golden did not change.

NOTES (2026-12-14): consequential edit — docs/site/concepts/issues.md: made necessary by apply's new Acceptance warning ("The body" now says apply's create and update ops warn too).

**What:** Recast at the regression check (2026-12-14). Completes `warn-missing-acceptance`. Depends on items 2 and 3.
**Regression guard.** Acceptance runs the whole internal/cli package (`GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`), not a -run filter. No batch result flag: `app.batchWarnings` decides from each touched issue's FINAL staged file after the whole batch (`overlay.ReadRegularFile` at `finalPaths[id]`, as `conflictMarkerWarnings` does), so create-then-update or create-then-close in one batch is judged on the end state; it calls item 2's shared internal/issue decision, only for issues whose body a create or update op in the batch wrote, with no local restatement of the open/standing/HasAcceptance test. Caller rule: an apply create that already gives the no-body warning gives no Acceptance warning as well. Re-check guards (writer decision): the applyLong Acceptance fix is unconditional — give the parse-config create in `applyLong` an Acceptance section, regenerate capcom_apply.md, and run `./internal/clidoc/` in Acceptance, so TestApply_HelpExample_Applies stays green. Pass the operations to `batchWarnings`: a body is written by KindCreate, or by KindUpdate with `len(Update.Appends)+len(Update.Replacements) > 0`; key the set by `outcome.Results[i].ID` (the resolved id), aligned by index as `applyResult` does. The warning uses create's constant when a create op of the batch made the id, update's otherwise. TestApply_DryRunText_ReportsTheRealOutcomeAndWritesNothing keeps its `dryRun == dryRunLine+"\n"+real` structure: `closeAndCreate`'s create op carries an Acceptance section, so no warning precedes the dry-run line.
**Goal:** `capcom apply` warns, once per issue and in item 3's wording (create's constant when a create op of the batch made the id, update's otherwise), for each create op with a non-empty body and each update op that sets the body, that leaves an open, non-standing issue without an Acceptance section; other ops stay quiet, and an id that got the no-body warning gets no Acceptance warning.
**Approach (assumed at the header base):** in `app.batchWarnings` (`internal/cli/apply.go`), collect the ids whose body a create or update op wrote; after the batch, read each one's final staged file from `finalPaths`, call item 2's shared decision on it and add item 3's warning through `addOnce`, after the conflict-marker warnings, skipping an id that already got the `emptyBodyWarning`.
**Files:** internal/cli/apply.go; internal/cli/apply_test.go; internal/cli/check_test.go; docs/site/reference/cli/capcom_apply.md (the applyLong parse-config create gains an Acceptance section); internal/cli/testdata/kv/apply.golden (if it changes)
**Read first:** internal/cli/apply.go — app.batchWarnings, app.apply, applyResult, applyLong; internal/cli/node_edit.go — app.conflictMarkerWarnings; internal/batch/run.go — Result, runner.create, runner.update; internal/batch/parse.go — Op, operationReader.update, newIssue; internal/nodestore/read.go — IssueReader;
  internal/cli/apply_test.go — TestApply_HelpExample_Applies, TestApply_DryRunText_ReportsTheRealOutcomeAndWritesNothing, closeAndCreate; internal/cli/check_test.go — TestApply_DryRunWithConflictMarkers_WarnsAndWritesNothing, TestWrites_BodyWithConflictMarkers_WriteAndWarnLikeCheck; internal/cli/testdata/kv/apply.golden
**Closes:** warn-missing-acceptance
**Tests:** apply file with a create op lacking Acceptance (warning), one with it (none), an update op changing only priority on such an issue (none), a standing create (none), a create without Acceptance then an update appending one in the same batch (none), a create without Acceptance then a close in the same batch (none), a create with an empty body (no-body warning only), a create with a body lacking Acceptance then an update appending `## Rules` to it in the same batch (one warning, create's constant), an update op setting a body without Acceptance on an existing issue (update's constant), TestApply_HelpExample_Applies green with no warning, TestApply_DryRunText keeping its dry-run-line structure; existing apply tests in apply_test.go and check_test.go that pin stdout or warnings updated.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc/`
**Commit:** `feat(apply): warn when an op leaves an issue without Acceptance`

## 5. Report backticked near-miss item ids in capcom check — ✅ DONE (2026-12-14)

NOTES (2026-12-14): consequential edit — internal/check/check.go: made necessary by the new check.MentionWarnings (the package doc enumerates the warning sources beside SeedWarnings and RunWithWarnings).

NOTES (2026-12-14): consequential edit — docs/site/concepts/issues.md: made necessary by the new check warning (the page already documents check's Acceptance warning; one paragraph added for mention warnings).

NOTES (2026-12-14): a mention is an inline code span whose whole text is id-shaped (backtick runs paired by length, per line); a span holding more than an id, such as `capcom show <id>`, is not a mention. Retired Notes are scanned like any Note. A tie between candidates goes to the first by name.

NOTES (2026-12-14): the checkLong text is split into two paragraphs to stay within TestHelpText_EveryCommand_PrintsExamplesBeforeShortRules's four-line limit at 100 columns.

**What:** Implements `check-body-id-mentions` under the ratified mention rule and scope. Depends on item 2 (shares `internal/cli/check.go`).
**Regression guard.** Acceptance runs the whole internal/cli package (`GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`), not a -run filter. Skip a candidate whose rune length differs from the token's by more than `nearest.SuggestionDistance` before calling `EditDistance`, and score each distinct token once. As `SeedWarnings` does, a file that does not parse gives no warning and no error (only an unreadable file fails); candidate ids come from every node's file name, Aliases via `rawfm.Aliases` when unparsed. Open means a status not in a closed category per the parsed frontmatter, whichever root holds the file. Acceptance also runs `./internal/clidoc/`.
**Goal:** `capcom check` prints `<path>:<line>: \`<token>\` names no issue or Note; closest: <id>` as a `warning:` line for every mention matching the ratified rule in an open issue or Note body, without changing the exit code; this repository's store gives no such warning; the issue body records the rule.
**Approach (assumed at the header base):** `check.MentionWarnings(s *store.Store) ([]string, error)` in a new `internal/check/mentions.go`, beside `SeedWarnings`: candidate set = every issue id (both roots), Note id and Alias; scan open issue and Note bodies, skipping lines `rawfm.ClosedCodeLines` marks; extract backticked tokens matching the id shape; a token in the set is valid; otherwise the closest candidate by `nearest.EditDistance` ≤ `nearest.SuggestionDistance`, excluding digit-only differences, makes a warning. Not `nearest.IsNear` (its shared-word rule floods). `app.checkStore` appends these after item 2's warnings; extend `checkLong`; regenerate the CLI reference. Append a `## Rule` section to `.capcom/issues/check-body-id-mentions.md` stating the ratified rule and scope, via `capcom update check-body-id-mentions --body-append`.
**Files:** internal/check/mentions.go; internal/check/mentions_test.go; internal/cli/check.go; internal/cli/check_test.go; docs/site/reference/cli/capcom_check.md; .capcom/issues/check-body-id-mentions.md
**Read first:** internal/cli/check.go — app.checkStore, checked, checkLong; internal/check/seed.go — SeedWarnings, checker.loadTree, retiredSubtrees; internal/nearest/nearest.go — EditDistance, SuggestionDistance; internal/rawfm/fence.go — ClosedCodeLines; internal/check/check_test.go — newRepo, writeFiles, issueFile, doneIssueFile, noteFile, openStore; internal/cli/check_test.go — TestCheck_SeededStore_ExitsZeroWithNoOutput, TestCheck_Help_SaysWritesAreValidatedAndWhenToRunIt, TestCheck_LogMergeConflict_ReportsEachMarkerAndExitsOne; internal/clidoc/reference_test.go — TestReferenceUpToDate
**Closes:** check-body-id-mentions
**Tests:** dangling `d2-desktop-frst` beside Note `d2-desktop-first` (warning with closest and line), valid `d2-desktop-first` (none), ordinary backticked `tag-on-version-bump` far from every id (none), `adr-0076` beside `adr-0016` (none), a near miss inside a fenced block (none), a near miss in a closed issue (none), a near miss in a done issue under `.capcom/issues/` on a format-6 store (none), a store with a file that does not parse still lists its problems and exits 1 with no mention error.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/check/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc/`
- `go run ./cmd/capcom check` on this repository prints no `names no issue or Note` line and exits 0
- `capcom show check-body-id-mentions --section rule` prints the rule
**Commit:** `feat(check): warn about a backticked near-miss of an item id`
