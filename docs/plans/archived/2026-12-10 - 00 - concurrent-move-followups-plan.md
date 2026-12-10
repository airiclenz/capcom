# Concurrent-move follow-ups

**Goal:** Close the five follow-ups filed after `concurrent-move-lstat`: a walk sees a reopen that creates its directory, check reports a retried problem once, export survives a moved body, a stopped move is visible to every command and `capcom rm` removes both of its names, and the fix's untested paths are pinned.
**Date:** 2026-12-10
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** 738bc9d

**Sources:**
- `.capcom/issues/{walk-reopen-new-dir,concurrent-move-test-gaps,check-retry-double-problems,export-moved-body,linked-copy-visibility}.md` (each `## Acceptance` is binding)
- Commit b36f987 (the `concurrent-move-lstat` fix); Notes `adr-0021-decision`, `adr-0021-amend-1209`, `error-messages`, `cli-test-harness`, `coding-conventions`

**Ratified design calls (Airic, 2026-12-10):**
- **rm on a linked pair:** `capcom rm` removes both names of the file; output unchanged.
- **Linked-pair warning:** the index refresh warns about a pair once the file's change time is ≥ 5 s old; a platform with no change time (`changeStamp` returns 0) warns at once.

**Writer's calls (2026-12-10):**
- **Retry signal:** the tree load tells its caller a second pass is starting; check rewinds what its callback recorded. No dedupe by text.
- **Walk API:** `tree.Walk` keeps its signature; the index uses a sibling entry point that also returns the linked copies.
- **Mirroring:** export reuses nodestore's mirroring helper (exported for it); no second copy of mirror logic.

**Standing requirements:**
- skills: coding-standards
- Tests on the Pi: one package at a time, `GOMEMLIMIT=2GiB`; `-race` only on single packages.
- CLI tests go through `runCLI`, never parallel. Error messages and warnings name the file (Note `error-messages`).
- No change to the store format, ADR 0021's move order (link, then remove) or check's healing rules.

**Out of scope:**
- `capcom check --fix` resolving a linked pair (its root stays the user's to choose).
- Any retry beyond the existing single start-over of walk and load.
- Notes' export path (one root, cannot move).
- An index warning for a Note pair left by a stopped `capcom know mv` (item 5 warns about Issues only).

**Regression check (2026-12-10, 738bc9d):**
- 1: guard folded; yields to Note `store-layout-scale` (rerun `BenchmarkScale` when the walk changes)
- 2: guard folded (decision: "a move stopped after its link"; site docs and the Unreleased CHANGELOG line; widened comment rule)
- 3: guard folded
- 4: guard folded
- 5: guard folded (decision: warning text, Issues only); supersedes the `LinkedCopies` and `Walk` doc comments that only check reads the linked copies
- 6: recast (Notes in scope: `capcom know rm`); guard folded
- 6 (re-check): guard folded (a copy's own children directories, one cleanup per copy directory, copy paths on `Removal`; the failed-apply test moves to `internal/tree/remove_test.go`)

## 1. A walk starts over when a reopen creates the directory in an earlier root — ✅ DONE (2026-12-10)

NOTES (2026-12-10): a probe copy (rootDir.isProbe) is never listed by walk itself, only by gainsNodeFile, so a closed-only directory costs one failing listing (any error there, ENOTDIR included, gains nothing); the padded list reaches walkChild, which skips probes when it reports orphan and left-out directory problems.
NOTES (2026-12-10): BenchmarkScale puts search at its 200 ms budget (198 to 203 ms over five runs, against 190 to 201 ms at e1ec795); a baseline run at 7ece481 in the same session measured 208 and 272 ms on a busier machine. The Note records the pair and calls search "at the budget".

**What:**
**Goal:** `tree.Walk` and every `tree.Load*` find a child issue reopened into an earlier root's copy of a directory that did not exist when that root was listed (closed parent `p` with no `issues/p/`, child `c` moved to `issues/p/c.md` between the listing of `issues/` and of `issues-closed/p`): the walk starts over once and returns `c` at its open path. The `Walk` doc no longer states the limit.
**Approach (assumed at the header base):** in `internal/tree/walk.go`, `walk(dirs, parentID)` passes a child only the roots that held the child directory, so `gainsNodeFile` never re-lists the earlier root's missing copy. Pass the child's walk every present root's mirrored copy (a missing one leaves `listed[index] == nil`, which `gainsNodeFile` already treats as all-new), or otherwise check after the child's listings whether an earlier root's copy now exists with a node file; set `isChanged`. Keep the root-level `ErrNotExist` rule and handle several new levels (a grandchild's reopen). Widen the `Walk` doc and the `treeWalker.isChanged` comment to a new directory; drop the sentence "Only a directory some earlier root already held is listed again…".
**Regression guard.** Probe an earlier root's mirrored copy only for a root whose listing held no entry of that name, and only when a later root's copy was listed (a closed-only directory costs one failing probe, an open-only one none); treat ENOTDIR on such a copy as absent, as `ErrNotExist` is at `walk`'s `ReadDir`. Pass the padded list only to `walk`: orphan and left-out directory problems stay keyed on the roots that listed the directory (one problem per root that holds it). The item yields to Note `store-layout-scale` (last paragraph): rerun `BenchmarkScale` and update the Note's table.
**Files:** internal/tree/walk.go, internal/tree/walk_test.go, .capcom/knowledge/store-layout/store-layout-scale.md
**Read first:** internal/tree/walk.go — walk, walkChild, gainsNodeFile, Walk; internal/tree/walk_test.go — TestWalk_TwoRoots_ReopenBetweenTheRootListings_StartsOverAndFindsIt, twoRoots;
internal/tree/export_test.go — SetReadDir; store/bench_test.go — BenchmarkScale
**Tests:** `TestWalk_TwoRoots_ReopenCreatesTheDirectoryInTheOpenRoot_StartsOverAndFindsIt` via `tree.SetReadDir`: on the listing of `closedRoot/p`, `MkdirAll(openRoot/p)` and rename `closedRoot/p/c.md` there; assert `c` at the open path, no problem. Same through `tree.Load`. A non-directory `p` in the open root (a file without `.md`, and a symlink) beside `issues-closed/p.md` and `p/`: the walk succeeds as today. An orphan directory held only in `issues-closed/`: one problem, at its closed path.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/tree/`
- `GOMEMLIMIT=2GiB go test -count=1 -race -run 'TestWalk|TestLoad' ./internal/tree/`
- `grep -n "can still be missed" internal/tree/walk.go` prints nothing.
- `GOMEMLIMIT=2GiB go test -count=1 -run '^$' -bench . -benchtime 5x ./store`: every operation within its budget, and the Note's table updated.
**Closes:** walk-reopen-new-dir
**Commit:** `fix(tree): start the walk over when a reopen creates the directory in an earlier root`

## 2. Pin the concurrent-move fix's untested paths and word the linked pair for one root — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the CHANGELOG text above REPLACES the existing Unreleased line that begins "On a format 7 store, a command no longer fails when another session closes" (only "the hint to remove the name in the wrong folder" changes); it is not a new entry.
NOTES (2026-12-10): linkedNameMessage takes the kind's noun, so the hint reads "the issue's own path" for issues (the plan's text) and "the Note's own path" for a Note pair, which check words with the same function.
NOTES (2026-12-10): internal/cli/check_test.go listed in Files needed no change: no CLI test pins the old hint; the existing check test asserts only "the same file as".

**What:**
**Goal:** reverting `removal.rewritten = append(..., rewrite.Path)` in `planNodeRemoval` (`internal/nodestore/refs.go`) to the pre-move path fails a nodestore test; `TestLoad_TwoRoots_FileGoneFromTheOldRootBeforeItsRead_IsFoundInTheNewRoot` fails with `load`'s second `loadOnce` removed; every comment and message about a linked copy holds for two names within one root.
**Approach (assumed at the header base):** nodestore: from `dependentMovedAfterTheLoad(t, "fix-parser", false)` (`closed_root_test.go`), make `issues.applyRemoval` return `&fs.PathError{Op: "write", Path: <moved absolute path>, Err: fs.ErrPermission}` (pattern of `TestRemove_ApplyFails_NamesTheFailedFileRelativeToTheWorktree`), call `Remove`, assert `*FileError.Path == ".capcom/issues-closed/session-work.md"`; not `tree.ErrChanged`. tree: recast the gone test so the new-root file (distinct bytes) is written inside the old path's read hook, after the walk listed the closed root, and the old file removed; only the retry finds it. Texts: `linkedNameMessage` (`internal/check/problem.go`) ends `remove the name that is not at the issue's own path` in place of the root advice, and says "a move stopped after its link" for "a move between roots". Rule: every comment or message that ties a linked copy to two roots — `grep -rn "between roots\|other root\|wrong root" internal/tree internal/check`, leaving out `rejoin.go`'s merge copies — also admits a pair in one root (Heal doc and body comment in `internal/check/issues.go`, `linkedNameMessage` doc in `internal/check/problem.go`, `LinkedCopy` doc in `internal/tree/tree.go`, `dropLinkedCopies` and `Walk` docs in `internal/tree/walk.go`).
**Regression guard.** linkedNameMessage and the reworded comments say "a move stopped after its link" (a close, reopen or mv, of an Issue or a Note) in place of "a move between roots", never "a close or reopen", since check gives the same message for Note pairs; item 2 edits the Walk doc as item 1 leaves it (Depends on item 1 already). The new hint makes check's advice quoted in `docs/site/concepts/issues.md` and `docs/site/reference/file-format.md` stale, and the Unreleased `CHANGELOG.md` entry's "the hint to remove the name in the wrong folder": update both site docs (rule `grep -rn "does not belong in\|wrong folder" docs/site CHANGELOG.md`) and amend the CHANGELOG line through the item's sidecar.
**Files:** internal/nodestore/closed_root_test.go, internal/tree/walk_test.go, internal/tree/tree.go, internal/tree/walk.go, internal/check/problem.go, internal/check/issues.go, internal/check/check_test.go, internal/cli/check_test.go, docs/site/concepts/issues.md, docs/site/reference/file-format.md
**Read first:** internal/nodestore/refs.go — planNodeRemoval; internal/nodestore/closed_root_test.go — dependentMovedAfterTheLoad; internal/nodestore/remove_test.go — TestRemove_ApplyFails_NamesTheFailedFileRelativeToTheWorktree;
internal/tree/walk_test.go — TestLoad_TwoRoots_FileGoneFromTheOldRootBeforeItsRead_IsFoundInTheNewRoot; internal/tree/tree.go — load; internal/check/problem.go — linkedNameMessage;
internal/check/check_test.go — linkFile; internal/check/issues.go — Heal
**Tests:** the two new or recast tests; a check test with two hard-linked names in one root asserting the new message; update tests pinning the old message.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/nodestore/`, then `./internal/tree/`, then `./internal/check/`, then `./internal/cli/ -run Check`
- `grep -rn "does not belong in\|wrong folder" docs/site` prints nothing.
- Bite: with the refs.go line reverted, the nodestore test fails; with the second `loadOnce` removed, the tree test fails (verifier reverts each, runs, restores).
**Closes:** concurrent-move-test-gaps
**Commit:** `test(nodestore,tree): pin the concurrent-move paths no test held`
Depends on item 1.

## 3. check reports a problem once when its load retries — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the hook is `tree.LoadParallelOnRetry(roots, noun, aliases, onRetry func())`, a LoadParallel sibling (LoadParallel now calls it with nil); `load` takes the hook as a new last parameter, nil from Load and LoadContentFS.
NOTES (2026-12-10): consequential edit — internal/tree/doc.go: made necessary by adding LoadParallelOnRetry to tree.go (the package map lists tree.go's entry points)
NOTES (2026-12-10): consequential edit — internal/check/check.go: made necessary by check.loadTree now calling tree.LoadParallelOnRetry (the checker.mu comment named tree.LoadParallel)
NOTES (2026-12-10): the moved-file check test creates .capcom/issues-closed/ first: a rename into a missing root fails ENOENT, which the load reads as the file gone and the bite never fires. Both new check tests fail without the rewind (two bad.md problems; one at each path).
NOTES (2026-12-10): both test reads that remove a file once (retryingRead in check_test.go, removingRead in TestLoadParallelOnRetry_CallsTheHookOnceOnlyWhenTheLoadStartsOver) keep os.Remove's error from inside the sync.Once and return it from the read, so a failed removal fails the test.

**What:**
**Goal:** a `capcom check` whose tree load retried reports each problem once, and none at a path the final pass did not read.
**Approach (assumed at the header base):** the defect is left by b36f987: the load's second pass re-runs check's alias callback and its conflict-marker, parse-failure and not-regular problems are recorded again. `internal/tree/tree.go` `load` drops its first `loadOnce` result and runs a second when `isGoneMet`, with no signal. Add a caller hook, called before the second pass (an option or a `LoadParallel` sibling; `LoadParallel`'s signature and other callers unchanged). `check.loadTree` (`internal/check/problem.go`) passes one that rewinds `c.problems` to its length at the load's start; passes never overlap, so no extra locking. Test seam: a package variable for check's read (`nodefile.ReadRegularFile` in `c.readFile`) swapped by a new `internal/check/export_test.go`.
**Regression guard.** Keep `check.loadTree`'s signature (its third caller is `SeedWarnings`, `internal/check/seed.go`) and rewind only `c.problems` there: the `parsed`/`fields` maps are locals of `issues()`/`notes()`, and their stale keys at an old path are never read, since every lookup goes by a final node path. The second test's swapped read returns `bad.md`'s bytes and only then moves it to the other root (a read that fails ENOENT records nothing, so the bite could not fire), and a second file removed on its own read forces the retry.
**Files:** internal/tree/tree.go, internal/tree/tree_test.go, internal/check/problem.go, internal/check/export_test.go, internal/check/check_test.go
**Read first:** internal/check/problem.go — loadTree, readFile; internal/tree/tree.go — load, loadOnce, LoadParallel; internal/tree/claims.go — readContentFacts (isGoneMet);
internal/check/seed.go — SeedWarnings; internal/check/check_test.go — closedRootConfig
**Tests:** check, closed root in use: `bad.md` with invalid YAML plus a file removed on its first read (forces the retry): one `bad.md` problem. Second case: the swapped read returns `bad.md`'s bytes, then moves it to the other root, and a second file removed on its own read forces the retry: no problem at the old path, one at the new. A tree test that the hook runs once, only on a retry.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/tree/`, then `./internal/check/`
- `GOMEMLIMIT=2GiB go test -count=1 -race ./internal/check/`
**Closes:** check-retry-double-problems
**Commit:** `fix(check): report a problem once when the load retries`
Depends on item 2.

## 4. export reads a body moved since the index refresh — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the CLI test asserts the text-mode warning on stdout, not stderr as the item's Tests line says: capcom's text renderer writes every `warning:` line to stdout (internal/cli/output/output.go textRenderer.Render); the --json case asserts the envelope's warnings.
NOTES (2026-12-10): `capcom export --help` text left unchanged (it does not describe failure cases); the new warning is documented on WriteHTML's and exportHTML's doc comments.

**What:**
**Goal:** `capcom export --html` on a store whose closed root is in use succeeds when an issue's file moved between roots after the index refresh (its page carries the body read from the other root), and when the file is in neither root the issue is left out of the issue pages and every page list, with one warning `<path>: gone since the index refresh, left out of the export`; exit 0.
**Approach (assumed at the header base):** `internal/export/issues.go` `readBody` joins `entry.Path` onto `st.WorktreeRoot` and fails on ENOENT. On an error wrapping `fs.ErrNotExist`, try each mirrored path over the store's issue roots (relative slash form) through `nodestore.mirroredPaths` (`internal/nodestore/load.go`), exported for this; no copy of it in export. `WriteHTML` returns the warnings beside its page count; `internal/cli/export.go` `exportHTML` puts them on `output.Result.Warnings`. Producers/consumers of `WriteHTML`'s result: `internal/cli/export.go`, `internal/export/export_test.go`.
**Regression guard.** `issuePages` renders `index.html` and `issues.html` from `briefing.ReadyList` and `outline.Issues`, and builds the `DepGraph` from every entry, before the body loop reads a file: read every body first, drop the gone entries from the entries, the ready rows and the `DepGraph` input, then render the lists and pages. `prepareIndex` refreshes the index inside the same `runCLI` call, so the CLI test removes the file through a new `internal/cli/export.go` test hook run just before `export.WriteHTML`, as `beforeCloseEdit` is in `close.go`.
**Files:** internal/export/issues.go, internal/export/export.go, internal/export/export_test.go, internal/nodestore/load.go, internal/cli/export.go, internal/cli/export_test.go
**Read first:** internal/export/issues.go — issuePages, readBody, newIssueData; internal/export/export.go — WriteHTML; internal/nodestore/load.go — mirroredPaths;
internal/cli/export.go — exportHTML; internal/cli/close.go — beforeCloseEdit; internal/export/export_test.go — TestWriteHTML_EveryLinkResolves
**Tests:** export package, format ≥ `config.FormatClosedDir`: after `index.Open(..., ModeRefresh)` move an open issue's file to `issues-closed/`, then `WriteHTML`: page present with the body; remove another: no page, no link to it on any page (the `TestWriteHTML_EveryLinkResolves` pattern), one warning naming its path. CLI: the same removal through the test hook before `export.WriteHTML`, the warning in stderr and in `--json` warnings.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/export/`, then `./internal/nodestore/`, then `./internal/cli/ -run Export`
**Closes:** export-moved-body
**Commit:** `fix(export): read an issue moved during the export from its other root`

## 5. The index refresh warns about a linked pair that outlived its move — ✅ DONE (2026-12-10)

NOTES (2026-12-10): re-derived from the assumption that walkIssues walks the Issues only: walkStore (internal/index/refresh.go) calls it for the issue tree and the Knowledge tree alike, so walkIssues now returns the walk's linked copies and walkStore warns about them (warnLinkedPairs) for the issue tree only.
NOTES (2026-12-10): consequential edit — internal/index/index_test.go: made necessary by walkIssues returning the linked copies (TestWalkIssues_StatWorkers_OneOrEight_FindTheSame's two calls take the new value as _).
NOTES (2026-12-10): consequential edit — docs/site/concepts/issues.md: made necessary by the new warning, which the passage saying capcom check reports a stopped move now names.
NOTES (2026-12-10): consequential edit — docs/site/reference/file-format.md: made necessary by the new warning, which the passage saying capcom check reports a stopped move now names.
NOTES (2026-12-10): the CLI test asserts the warning on stdout, not stderr as the item's Tests line says: capcom renders index warnings as `warning: ` lines on stdout in text mode, as every other index warning.
NOTES (2026-12-10): the 5 s threshold is the named constant linkedPairAge in internal/index/walk.go; the CLI test sleeps linkedPairWait (6 s) past it, adding about 6 s to the cli package's run. Added TestRefresh_NoteMoveStoppedAfterItsLink_GivesNoWarning to pin the Issues-only guard.

**What:**
**Goal:** every index refresh warns about each Issue file found under two names whose change time is ≥ 5 s old (or unknown), naming both paths: `<path>: the same file as <other>, under a second name, as a move stopped after its link leaves it; run capcom check`. A pair younger than 5 s gives no warning. Part of `linked-copy-visibility` (item 6 closes it).
**Approach (assumed at the header base):** `tree.Walk` (`internal/tree/walk.go`) drops the walker's `linkedCopies`; add a sibling entry point returning them, `Walk` unchanged. `walkIssues` (`internal/index/walk.go`) calls it and, per pair, reads the change time with `changeStamp` (`internal/index/filestat_*.go`) against the refresh start (`refresher.refreshed`), warning through `refresher.warn` with the kind check gives the pair. A warning makes `Index.isCleanIn` false while the pair stands: intended.
**Regression guard.** the warning text is `<path>: the same file as <other>, under a second name, as a move stopped after its link leaves it; run capcom check`; it covers Issues only (walkIssues); a Note pair left by a stopped `capcom know mv` gives no index warning, and the header's Out of scope gains that line. No new clock: the age is measured against `refresher.refreshed` (from `x.now`, swappable by `withClock`), so no `internal/index/export_test.go`; the CLI case sleeps past 5 s, as `stress_test.go` sleeps `racyCleanWait`. This supersedes the doc comments saying only check reads the linked copies: widen the `LinkedCopies` doc (`internal/tree/tree.go`) and the `Walk` doc's linked-copy sentences (rule `grep -rn "LinkedCopies\|second name" internal/tree internal/index`).
**Files:** internal/tree/walk.go, internal/tree/walk_test.go, internal/tree/tree.go, internal/index/walk.go, internal/index/closed_root_test.go, internal/cli/check_test.go
**Read first:** internal/index/walk.go — walkIssues; internal/tree/walk.go — Walk, dropLinkedCopies; internal/tree/tree.go — LinkedCopies;
internal/index/refresh.go — newRefresher, refresher.warn; internal/index/index.go — withClock; internal/index/filestat_linux.go — changeStamp
**Tests:** index: a hard-linked pair across the roots, `withClock` at now: no warning; `withClock` +10 s: the warning with both paths and `capcom check`. CLI: `capcom list` on a pair aged past 5 s by a sleep prints the warning on stderr.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/tree/`, then `./internal/index/`, then `./internal/cli/ -run 'Check|List'`
**Commit:** `feat(index): warn about a move stopped after its link`
Depends on item 1.

## 6. capcom rm removes both names of a linked pair — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the linked copies are removed before the node file (after the node's empty children directories), so a removal stopped part-way leaves the node under its kept name; a copy at the node's own place in another root shares the node's children directories, one at another place has its own planned (refused when non-empty) and its directory cleaned up in each root it emptied, one cleanup per directory. The copy's children directories join Removal.ChildrenDirs; the copy paths are on the new exported field Removal.LinkedCopies.
NOTES (2026-12-10): consequential edit — internal/tree/tree.go: made necessary by PlanRemove now reading LinkedCopies (the LinkedCopies doc comment named only check and the index refresh as callers that must not hide them).
NOTES (2026-12-10): consequential edit — docs/site/concepts/issues.md: made necessary by capcom rm removing both names of a pair, which the passage on a stopped move now says.
NOTES (2026-12-10): consequential edit — docs/site/reference/file-format.md: made necessary by capcom rm removing both names of a pair, which the capcom rm paragraph now says.
NOTES (2026-12-10): internal/tree/tree_test.go (on the item's Files line) needed no change: the new tree tests all sit in remove_test.go. Added TestRemove_ClosedRootInUse_ApplyFailsOnTheSecondName_NamesIt to pin removalPaths naming the copy.

**What:**
Recast at the regression check (2026-12-10).
**Goal:** `capcom rm <id>` and `capcom know rm <id>` (and every remove through `ops.RemoveIssue`) on an issue or Note whose file is held under two names removes both, so the id does not reappear from the other name; output unchanged.
**Approach (assumed at the header base):** the load keeps the earliest name and lists the other in `(*Tree).LinkedCopies()`. `tree.(*Tree).PlanRemove` (`internal/tree/remove.go`) adds a `removeFileStep` for each linked copy whose `Of` is the node's path; `nodestore` `removalPaths` (`internal/nodestore/remove.go`) includes it so an apply failure names it. Children directories in both roots as today.
**Regression guard.** Notes are in scope: the PlanRemove change also makes `capcom know rm` remove both names of a Note held under two, and the item adds a test for it (nodestore or CLI), with its Goal naming `capcom know rm` beside `capcom rm`. A copy gone (`fs.ErrNotExist`) at apply time, as a reopen in flight removes the closed name, counts as already removed, with nothing to undo. Undo either name's removal by re-linking it from the surviving name (`nodefile.Link`) when that still exists, writing the bytes only when it does not, so a failed rm leaves one file under both names. For each copy, derive its root from `t.roots` (`isBelowRoot`; `LinkedCopy` carries none); when its directory is the node's parent directory mirrored into that root, add that root to `emptiedRoots`, and add a `removeEmptiedDirs` cleanup only for a copy directory no cleanup covers already, so no second cleanup meets a removed directory and warns. Carry the copy paths on `Removal` in an exported field for `removalPaths`.
A copy at another relative path (a Note pair left by a stopped `capcom know mv`): plan its own children directories (`mirroredPaths(ChildrenDir(copy.Path), copyRoot)`) as the node's are: refused if non-empty (`checkChildrenDir`), else a `removeDirStep` before the copy's file step.
The failed-apply test lives in `internal/tree/remove_test.go`, injecting through `tree.SetRemovalRemove` with a full-path match (`failRemoveOf` matches the base name, which both names share); nodestore swaps only the whole Apply (`applyRemoval`).
**Files:** internal/tree/remove.go, internal/tree/tree_test.go, internal/tree/remove_test.go, internal/nodestore/remove.go, internal/nodestore/closed_root_test.go, internal/cli/rm_test.go, internal/cli/know_rm_test.go
**Read first:** internal/tree/remove.go — PlanRemove, removeFileStep, removeEmptiedDirs, checkChildrenDir; internal/tree/tree.go — LinkedCopies, mirroredPaths;
internal/nodestore/remove.go — removalPaths; internal/tree/export_test.go — SetRemovalRemove
**Tests:** nodestore: closed root in use, `os.Link` the open file into `issues-closed/`, `Remove`: both names gone, a fresh load has no node, and no directory the copy emptied is left in its root. The copy removed before apply: the remove succeeds. A closed-root pair with an empty `issues-closed/p/x/`: removed with no left-in-place warning. tree (`remove_test.go`, through `SetRemovalRemove` matching the full path): an apply that fails after removing a name: both names again one file (same inode), and the id still loads once; a copy at another relative path with an empty children directory: both names and that directory gone; with a non-empty one: refused with a `*ChildrenDirError`. CLI: `capcom rm x` on such a pair, then `capcom show x` fails not found; `capcom know rm` on a Note hard-linked under a second name in the Knowledge tree: both names gone.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/tree/`, then `./internal/nodestore/`, then `./internal/cli/ -run Rm`
**Closes:** linked-copy-visibility
**Commit:** `fix(nodestore): remove both names of an issue held under two`
Depends on item 5.
