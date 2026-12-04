# Code audit 2026-12-04: the confirmed findings

**Goal:** Fix the nine findings of the 2026-12-04 code audit that independent triage confirmed: two
`cmd/release` defects, three `cmd/agenteval` defects and four `cmd/agenteval` test gaps. No change
to the shipped `capcom` binary.
**Date:** 2026-12-04
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** 61220d8

**Sources:**
- `docs/reviews/code-audit-2026-12-04.md`
- `.capcom/issues/<id>.md` for every id on a `**Closes:**` line (each issue's body; where an item's
  text and the issue's Acceptance differ, the item is binding, see the calls below)
- `docs/agent-eval.md`; Notes `agent-eval`, `coding-conventions`, `release-process`

**Ratified design calls:**
- **Closed without a fix:** shared-buffer-race, gh-noninteractive, publish-refusal-gate, heading-trim (false); keep-results, client-timeout, stdin-bound, thread-store, lock-note-match (declined) (the user, 2026-12-04).
- **Informational exits:** only (`lock check`, 3) and (`next`, 4) stop counting as failed calls (the user, 2026-12-04).
- **Atomic report:** the only overstated finding fixed (the user, 2026-12-04).
- **Ledger rule:** last event per pgid wins, replacing the issue's "earliest preceding line" rule, which mis-sweeps `P,P,-P` (writer, from triage).
- **Seed helper exit:** a child's non-zero exit passes through unchanged; the issue's Acceptance (c) "exit 1" is wrong (writer, from the code's documented contract).
- **Tag wait:** three consecutive probe errors fail the wait; a cancelled context returns at once (writer).

**Standing requirements:**
- skills: coding-standards
- Tests on this host: `GOMEMLIMIT=2GiB`, one package at a time, never `./...` with `-race`.
- An authorized deviation from item text lands as a dated NOTES line under the item.

**Out of scope:**
- Symlinked `--out` paths in `release dist`.
- Any change under `internal/` or to the `capcom` binary's behaviour.
- The doubled `read <dir>:` prefix in `walkMarkdown`'s error text.

**Regression check (2026-12-04, 61220d8):**
- 1: guard folded (writer decision: Acceptance runs the whole package)
- 2: guard folded (fail-next-N hook on `memPublish`; cancelled-context and timeout-message cases; whole-package Acceptance)
- 3: guard folded (`P,P → [P]` case; every sweep comment in agent_unix.go; whole-package Acceptance)
- 4: guard folded (every "any non-zero exit" comment or doc line; doc grep in Acceptance; whole-package Acceptance); supersedes CHANGELOG.md 0.13.0 "failed calls (any non-zero exit)"
- 5: guard folded (Goal's file mode restated; mode asserted off Windows; `write <path>:` errors; `TestWriteReport_*` tests; whole-package Acceptance)
- 6: guard folded (writer decision: Acceptance runs the whole package)
- 7: guard folded (writer decision: Acceptance runs the whole package)
- 8: guard folded (own `TestFileWithDepScenario_*` func, not a `scenarioCase` row; whole-package Acceptance)

## 1. Refuse a dist output directory inside the source tree — ✅ DONE (2026-12-04)

NOTES (2026-12-04): the two-direction check sits in a new helper `overlapsSourceTree(outDir, sourceDir)` beside `isWithin` in cmd/release/dist.go, called from `runDist`; `isWithin` itself is unchanged.

**What:**
**Goal:** `release dist` refuses an `--out` that equals, contains or lies inside the source tree, except
the default `<src>/dist` (however spelled), and deletes nothing when it refuses.
**Approach (assumed at the header base):** in `cmd/release/dist.go` `runDist`, the guard calls
`isWithin(sourceDir, outDir)` only, so `--out docs` or `--out .git` passes and `os.RemoveAll(outDir)`
deletes that part of the checkout. Also refuse when `isWithin(outDir, sourceDir)` and the cleaned
absolute `outDir` differs from `filepath.Join(sourceDir, defaultOutDir)`. Reword the refusal message to
cover both directions. Fixes release-dist-containment (data loss on a mistyped `--out`).
**Regression guard.** Acceptance runs the whole touched package with no -run filter: `GOMEMLIMIT=2GiB go test -count=1 ./cmd/release/` (keep the vet line) (writer, 2026-12-04: Go's -run is unanchored and the drafted patterns skipped tests of touched code; one package is still a targeted run).
**Files:** cmd/release/dist.go, cmd/release/dist_test.go
**Read first:** cmd/release/dist.go — runDist, isWithin, defaultOutDir; cmd/release/dist_test.go —
TestDistRefusesAnOutputThatHoldsTheSource, TestDistDefaultsToAnEmptiedDistDirectory, testSourceTree;
cmd/release/githubrelease.go — buildReleaseAssets (src and dist are siblings under workDir, must stay accepted)
**Closes:** release-dist-containment
**Tests:** extend `TestDistRefusesAnOutputThatHoldsTheSource` with `--out <src>/docs` and `<src>/.git`
cases, each asserting the refusal and that the directory and a file in it still exist; keep a case
showing the default `<src>/dist` and an explicit `--out` resolving to it still build.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/release/`
- `go vet ./cmd/release/`
**Commit:** `fix(release): refuse a dist output directory inside the source tree`

## 2. Keep polling for the tag through a transient probe error — ✅ DONE (2026-12-04)

NOTES (2026-12-04): the threshold is a named constant `maxTagProbeFailures = 3` in cmd/release/tag.go; the cancelled-context return wraps the context's error as `wait for tag <version>: <ctx err>`, the same text the sleep path already uses. The hook is `memPublish.failTagPolls` with `failTagPoll()`; the new cases sit in two sibling tests, `TestPublishTagWaitRidesOutProbeErrors` (one, two and three failures through runTestPublish) and `TestWaitForTagWithAFailingProbe` (direct `waitForTag`: cancelled context, `tagTimeout` of one poll interval), not in `TestPublishTagStepFailures`.

**What:**
**Goal:** the publish tag wait survives fewer than three consecutive `RemoteHasTag` errors, fails on the
third with the last error in its message, returns at once when the context is cancelled, and names the
last probe error in its timeout message when one occurred.
**Approach (assumed at the header base):** `cmd/release/tag.go` `waitForTag` returns on the first
`RemoteHasTag` error. Keep `lastErr` and a consecutive-failure count; reset the count on a successful
probe; on `ctx.Err() != nil` return immediately; otherwise fall through to the timeout check and the
`sleepContext` wait. Fixes release-tag-poll-tolerance.
**Regression guard.** Acceptance runs the whole touched package with no -run filter: `GOMEMLIMIT=2GiB go test -count=1 ./cmd/release/` (keep the vet line) (writer, 2026-12-04: Go's -run is unanchored and the drafted patterns skipped tests of touched code; one package is still a targeted run). The fail-next-N hook lives on `memPublish`
(shared pointer, guarded by `mu`, gated on `isPushed` like `pollTag`), checked in `memRepo.RemoteHasTag`
before `pollTag`: `memRepo`'s value receivers never count down a plain `memRepo` field. Leave `failing`
(probes_test.go "tag listing fails") as is. Two more cases pin the Goal's other clauses: a direct
`waitForTag` call (hand-built `publishRun` with a `memRepo`, cancelled ctx, `RemoteHasTag` erroring)
returns without a pause; a run with `tagTimeout` under three polls fails with a timeout error naming
the probe error.
**Files:** cmd/release/tag.go, cmd/release/memrepo_test.go, cmd/release/publish_test.go
**Read first:** cmd/release/tag.go — waitForTag, convergeTag; cmd/release/memrepo_test.go —
memRepo.RemoteHasTag, memPublish, memPublish.pollTag; cmd/release/publish_test.go —
TestPublishTagStepFailures, runTestPublishWith; cmd/release/publish.go — publishRun
**Closes:** release-tag-poll-tolerance
**Tests:** give `memPublish` a fail-the-next-N-`RemoteHasTag`-calls hook, checked in
`memRepo.RemoteHasTag` before `pollTag`, that only fires after the push (`memRepo`'s `failing` switch
fails every call, which makes the run refuse before converging); cases in `TestPublishTagStepFailures`
or a sibling in `cmd/release/publish_test.go`: one failure then the tag appears → step succeeds; three
failures in a row → step fails naming the error; a direct `waitForTag` call with a cancelled context
and an erroring probe → returns without a pause; a `tagTimeout` under three polls with an erroring
probe → the timeout error names the probe error.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/release/`
- `go vet ./cmd/release/`
**Commit:** `fix(release): keep polling for the tag through a transient probe error`

## 3. Let the last ledger event decide whether a process group is live — ✅ DONE (2026-12-04)

NOTES (2026-12-04): liveGroups now applies its skips (non-number, pgid <= 1, own group) per line before tracking state, so a `-<pgid>` line for a skipped pgid is ignored too; docs/agent-eval.md, agent.go, workspace.go and agent_other.go state no ledger rule and needed no change.

**What:**
**Goal:** the agent sweep treats a pgid as live exactly when its last ledger event is a start line: a
ledger `P,-P,P` sweeps `P`, `P,P,-P` sweeps nothing, and no pgid is listed twice.
**Approach (assumed at the header base):** `cmd/agenteval/agent_unix.go`
`processGroupLedger.liveGroups` collects every `-P` into an `ended` set and drops every `P` in it,
regardless of order, so a reused pgid's second, live group escapes the sweep. Walk the lines in order
with a live map (start sets, end clears) and return the live pgids in first-seen order; keep the
existing skips (torn line, 0, 1, own pgid, non-numbers). Update the doc comments of `liveGroups` and
`isolateAgentProcessGroup` that state the old rule. Fixes agenteval-pgid-reuse-sweep.
**Regression guard.** Acceptance runs `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/` with no -run filter (keep the vet line) (writer, 2026-12-04: Go's -run is unanchored and the drafted patterns skipped tests of touched code; one package is still a targeted run). Add a `P,P → [P]` case (it fails at the base,
which returns `[P P]`). The doc-comment update covers every comment saying which ledger lines the sweep
skips or kills (`grep -n 'ended\|sweep' cmd/agenteval/agent_unix.go`), `recordEnded`'s and the
`processGroupLedger` type's included, not only those of `liveGroups` and `isolateAgentProcessGroup`.
**Files:** cmd/agenteval/agent_unix.go, cmd/agenteval/workspace_unix_test.go
**Read first:** cmd/agenteval/agent_unix.go — processGroupLedger.liveGroups, isolateAgentProcessGroup,
recordEnded, processGroupLedger; cmd/agenteval/workspace_unix_test.go — TestProcessGroupLedger_LiveGroupsSkipsWhatTheSweepMustNotKill,
TestRunAgent_KillsTheShellGroupsTheLedgerLists; cmd/agenteval/agent.go — runShellCommand; cmd/agenteval/workspace.go — workspace.runAgent
**Closes:** agenteval-pgid-reuse-sweep
**Tests:** add `P,-P,P → [P]`, `P,P,-P → []` and `P,P → [P]` cases to
`TestProcessGroupLedger_LiveGroupsSkipsWhatTheSweepMustNotKill`; existing cases unchanged.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/`
- `go vet ./cmd/agenteval/`
**Commit:** `fix(agenteval): let the last ledger event decide whether a process group is live`

## 4. Stop scoring informational capcom exits as failed calls — ✅ DONE (2026-12-04)

NOTES (2026-12-04): the two exit codes are named through `output.ExitNotFound` and `output.ExitNothingReady` (internal/cli/output) rather than literals; beside the four planned test rows, two more pin the edges: `--json lock check` exit 3 (not failed) and `lock check` exit 1 (failed).

**What:**
**Goal:** `score` counts neither `capcom lock check` exiting 3 nor `capcom next` exiting 4 as a failed or
repeated-failed call; every other non-zero exit, including `lock release`/`lock touch`/`start` exiting
3, still counts; `docs/agent-eval.md` states the two exceptions.
**Approach (assumed at the header base):** in `cmd/agenteval/score.go` `score`, skip those two
(command words, exit) pairs before `Failed++` and the repeat tracking. Extract the non-flag command words
the way `isLockBreak` (`cmd/agenteval/scenario_work.go`) does, through one shared helper both call —
one reason to change, one place. Update `score`'s doc comment and the "Failed" bullet of
`docs/agent-eval.md`. Fixes agenteval-score-exit-codes.
**Regression guard.** Acceptance runs `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/` with no -run filter (keep the vet line) (writer, 2026-12-04: Go's -run is unanchored and the drafted patterns skipped tests of touched code; one package is still a targeted run). The prose update covers every live comment or doc
line saying a failed call is any non-zero exit (`grep -rn -i 'non-zero\|whatever the code' cmd/agenteval
docs/agent-eval.md`), not only `score`'s comment and the Failed bullet. This supersedes CHANGELOG.md's
0.13.0 entry "failed calls (any non-zero exit)": leave that released entry alone; the item's
Changelog entry (sidecar, landed at closeout) names the change. Acceptance also reads the doc's Failed bullet.
**Files:** cmd/agenteval/score.go, cmd/agenteval/scenario_work.go, cmd/agenteval/score_test.go,
docs/agent-eval.md
**Read first:** cmd/agenteval/score.go — score, failureKey; cmd/agenteval/scenario_work.go — isLockBreak;
cmd/agenteval/score_test.go — TestScore_CountsCallsFailuresAndRepeatedFailures; cmd/agenteval/scenarios_test.go —
TestIsLockBreak_FindsTheVerbPastFlags; docs/agent-eval.md — the call-log counts list; internal/cli/output/errors.go — ExitNotFound, ExitNothingReady
**Closes:** agenteval-score-exit-codes
**Tests:** rows in `TestScore_CountsCallsFailuresAndRepeatedFailures`: `lock check` exit 3 twice →
Failed 0, Repeated 0; `lock release` exit 3 → Failed 1; `next` exit 4 → Failed 0; `next` exit 1 →
Failed 1.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/`
- `go vet ./cmd/agenteval/`
- `grep -n 'lock check' docs/agent-eval.md` and `grep -n 'next' docs/agent-eval.md` each hit the Failed bullet
**Commit:** `fix(agenteval): stop scoring informational capcom exits as failed calls`

## 5. Replace the report file only once it is fully written — ✅ DONE (2026-12-04)

NOTES (2026-12-04): the seam is a parameter: `writeReport(path, render func(io.Writer) error)`, with `runRun` passing a closure over `renderReport`; the temp-write-chmod-rename steps sit in a new helper `replaceFile`, and `existingFileMode` picks the mode (the earlier report's, else `runFileMode`). Every failure is wrapped once as `write <path>: %w`.
NOTES (2026-12-04): beside the planned tests, `TestWriteReport_AMissingDirectoryNamesTheReport` pins that a non-render failure names the `--out` path, and `TestWriteReport_AnEarlierReportKeepsItsMode` compares against the mode Stat reported before the write (runs on every OS); the new-report mode check is skipped on Windows.

**What:**
**Goal:** a failed report write leaves the previous report byte-identical and no temporary file beside
it; a successful write produces the same content and file mode as before.
**Approach (assumed at the header base):** `cmd/agenteval/run.go` `writeReport` `os.Create`-truncates
the report before rendering. Write to `os.CreateTemp` in the report's directory, `Chmod` it to the mode
the report had before (`runFileMode` if that is the run-file constant), close it, `os.Rename` over the
target, and remove the temp file on every failure path. Add the narrowest seam that lets a test make the
render or write fail. Fixes agenteval-atomic-report.
**Regression guard.** Acceptance runs `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/` with no -run filter (keep the vet line) (writer, 2026-12-04: Go's -run is unanchored and the drafted patterns skipped tests of touched code; one package is still a targeted run). The Goal's "same file mode as before" reads: an
existing report keeps its mode; a new one gets `runFileMode` (today a new one is 0666 less the umask).
Assert the mode only off Windows (Stat reports 0o666 there), or against the mode Stat reported before
the write. Wrap every failure path as `write <path>: %w`, as the render failure already is, so the error
names the `--out` path, not the temporary file.
**Files:** cmd/agenteval/run.go, cmd/agenteval/run_test.go
**Read first:** cmd/agenteval/run.go — writeReport, runRun, runFileMode; cmd/agenteval/report.go — renderReport;
cmd/agenteval/report_test.go — TestRenderReport_ReturnsTheWriteError; cmd/agenteval/run_test.go —
TestRun_ASecondRunWithTheSameOutCountsTheSame, runNextClaimClose; cmd/agenteval/main_unix_test.go — TestMainSignal_StopsTheAgentAndWritesNoReport
**Closes:** agenteval-atomic-report
**Tests:** `TestWriteReport_*` tests calling `writeReport` directly in a `t.TempDir()` (through `runRun`
the directory also holds `<out>.transcripts`): a failing render through the seam leaves a pre-existing
report unchanged and the directory holding only that file, and its error names the report's path; a
successful write has the expected mode (off Windows, or the mode Stat reported before the write).
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/`
- `go vet ./cmd/agenteval/`
**Commit:** `fix(agenteval): replace the report file only once it is fully written`

## 6. Test runAgent's ledger creation failure and its environment wiring — ✅ DONE (2026-12-04)

**What:** test only. (a) `runAgent` with a workspace whose `root` is a missing directory returns an
error containing `create the process group ledger` and never starts the agent (a marker file the agent
script would touch stays absent); use a missing directory, not `chmod`, so it holds when run as root.
(b) An `sh -c` agent prints `$PATH` and `$AGENTEVAL_PROCESS_GROUPS`; assert the first PATH entry is the
workspace `binDir` and the ledger value is `filepath.Join(root, workspaceProcessGroupsFile)`. Depends
on item 3 (same file).
**Regression guard.** Acceptance runs `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/` with no -run filter (keep the vet line) (writer, 2026-12-04: Go's -run is unanchored and the drafted patterns skipped tests of touched code; one package is still a targeted run).
**Files:** cmd/agenteval/workspace_unix_test.go
**Read first:** cmd/agenteval/workspace.go — workspace.runAgent, workspaceProcessGroupsFile, processGroupsFileMode;
cmd/agenteval/workspace_unix_test.go — TestRunAgent_AnAgentThatCannotStartIsAnError, TestRunAgent_KillsTheShellGroupsTheLedgerLists;
cmd/agenteval/shim.go — processGroupsVariable; cmd/agenteval/agent_unix.go — processGroupLedger
**Closes:** agenteval-ledger-failure-test; agenteval-env-assertion
**Tests:** the two tests above.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/`
**Commit:** `test(agenteval): cover runAgent's ledger failure and environment wiring`

## 7. Test the seed helper and installShim directly — ✅ DONE (2026-12-04)

NOTES (2026-12-04): the exit-5 and success children use the package's own shellArgv (sh -c on Unix, cmd /C on Windows, picked by build tags) rather than a runtime.GOOS switch in the test; the Unix-only signal case is gated by runtime.GOOS as written.

**What:** test only, in a new `cmd/agenteval/seed_helper_test.go`. A table over `runSeedHelper`:
helper argument only → 1 and stderr naming "no capcom build named"; a missing build path → 1 and stderr
naming the path; a child exiting 5 → 5 with empty stderr (pass-through, the documented contract);
Unix only, a child killed by a signal (`sh -c 'kill -9 $$'`) → 1 with a stderr line; success → 0 with
the child's stdout passed through. `installShim` to `filepath.Join(t.TempDir(),
executableName(shimName))`: the file exists with the size of `os.Executable()` and, on Unix,
`mode&0o111 != 0`. Platform-specific child commands are chosen by `runtime.GOOS` inside the test.
**Regression guard.** Acceptance runs `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/` with no -run filter (keep the vet line) (writer, 2026-12-04: Go's -run is unanchored and the drafted patterns skipped tests of touched code; one package is still a targeted run).
**Files:** cmd/agenteval/seed_helper_test.go
**Read first:** cmd/agenteval/workspace.go — runSeedHelper, installShim, executableName, seedHelperArg, shimFileMode;
cmd/agenteval/main.go — exitRunFailed; cmd/agenteval/main_test.go — TestMain; cmd/agenteval/doc_test.go — TestDocFileMap_MatchesDirectory
**Closes:** agenteval-seed-helper-tests
**Tests:** the table and the shim test above.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/`
**Commit:** `test(agenteval): cover the seed helper's exits and installShim`

## 8. Test that a corrupt issue file fails the task and is named — ✅ DONE (2026-12-04)

**What:** test only. A `scenarios_test.go` case runs `file-with-dep` with its correct script, then
writes `.capcom/issues/bad.md` with broken frontmatter into the workspace before judging; assert the
outcome is not passed and its Why contains `bad.md`. Guards the judge against a future "skip bad files"
change silently passing a broken store.
**Regression guard.** Acceptance runs `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/` with no -run filter (keep the vet line) (writer, 2026-12-04: Go's -run is unanchored and the drafted patterns skipped tests of touched code; one package is still a targeted run). The case cannot be a `scenarioCase` row: `runScenario`
runs `runAgent` and `task.check` back to back. Write it as its own func named `TestFileWithDepScenario_*`:
`seedScenario`, set the script and run the agent as `runScenario` does, write
`<seeded.repo>/.capcom/issues/bad.md`, then `task.check`.
**Files:** cmd/agenteval/scenarios_test.go
**Read first:** cmd/agenteval/scenarios_test.go — runScenario, seedScenario, writeScript, assertVerdict,
TestFileWithDepScenario_JudgesWhatTheAgentLeft; cmd/agenteval/scenario_shape.go — checkFileWithDep;
cmd/agenteval/store.go — loadIssues; internal/frontmatter/frontmatter.go — Error.Error
**Closes:** agenteval-judge-corrupt-file
**Tests:** the case above, as its own `TestFileWithDepScenario_*` func.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/`
**Commit:** `test(agenteval): fail and name a corrupt issue file left by the agent`
