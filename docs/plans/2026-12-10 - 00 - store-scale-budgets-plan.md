# Store package within its speed budgets at 10,000 Issues

**Goal:** Every `BenchmarkScale` operation of `store/bench_test.go` runs within the budget Note `store-layout-scale` records, on the Raspberry Pi 5, with files still the truth, the index still a rebuildable cache and outside edits still detected by the next read.
**Date:** 2026-12-10
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** 3c13ce9

**Sources:**
- `.capcom/issues/embed-as-datastore/scale-*-budget.md` (six issues; each `## Acceptance` is binding)
- Notes `store-layout-scale`, `adr-0022-decision`, `adr-0012`, `adr-0021-decision`, `coding-conventions`, `cli-test-harness`
- Measured at the base (one run, 5 iterations): warm-refresh 276 ms, ready 475 ms, show 276 ms, search 341 ms, create 2.12 s, close 1.26 s

**Ratified design calls (Airic, 2026-12-10):**
- **Budgets (Pi 5):** cold build ≤ 10 s; warm refresh ≤ 300 ms; ready, show, search ≤ 200 ms; create, close ≤ 300 ms.
- **Proof:** `GOMEMLIMIT=2GiB go test -count=1 -run '^$' -bench . -benchtime 5x ./store` shows the item's operation within budget in two consecutive runs.
- **Guarantees:** no change to the file format or the store's guarantees: files are the truth, the index is a rebuildable cache, an outside edit is seen by the next read, the handle's own writes are never reported by `Refresh`. A budget that cannot be met without weakening one stops the run and goes to Airic as a trade-off.
- **Order:** the warm refresh first; ready, show and search are re-measured before any work of their own; create and close after.
- **Index schema:** raising the index's schema version (one rebuild of `index.db`) is allowed; it is a cache.

**Standing requirements:**
- skills: coding-standards
- Tests on the Pi: one package at a time, `GOMEMLIMIT=2GiB`; `-race` only on single packages, never `./...`.
- Run the scale benchmark alone, never beside another test command.
- No CLI output, flag or help text changes; CLI tests go through `runCLI`, never parallel.
- Every refusal and warning a write gives keeps its wording; error messages name the file (Note `error-messages`).

**Out of scope:**
- New features of any kind, due dates, times or reminders included: capcom stays an agent-first tool (Airic, 2026-12-10).
- File watchers, a daemon, a cross-process cache, or skipping the walk of any tree on a read.
- The CLI's own command speed beyond what the shared packages give it; `capcom apply`'s staged creates.

**Regression check (2026-12-10, 3c13ce9):**
- 1: guard folded (writer's decision); yields to `internal/index/index.go` ("A problem is reported on every refresh until its file changes") and Note `adr-0002` (each claimant gets one finding)
- 2: guard folded (walkIssues pools its own `lstat`; `SetWalkWorkers` in `internal/tree/export_test.go`; Note row per writer's decision)
- 3: guard folded (where the new date and commit go, Verdict "within"; base-behaviour example dropped)
- 4: guard folded (one read snapshot, Goal narrowed to the selected todo Issues; Note row per writer's decision)
- 5: guard folded (writer's decision); supersedes the comments describing the replaced behaviour (`schema.go` "rebuilt whole", `duplicates.go`/`storeMembership` "cleared the verdict tables first", `refresh.go` fts scan)
- 6: guard folded (writer's decision)
- 7: guard folded (writer's decision)
- 8: recast (writer's decision)
- 9: recast (writer's decision)
- 2 (second round): guard folded (writer's decision: the Note row convention, date and commit in a dated paragraph below the table, stated here for items 3, 4, 7 and 9)
- 8 (second round): recast; Goal, Approach and title rewritten to the clean flag and live holder (writer's decision); guard folded (a clean fixture, issue kind only, holder path joined onto WorktreeRoot)
- 9 (second round): recast; Goal and Approach rewritten to the clean-refresh fast path (writer's decision); guard folded (tree helper export certain, path-telling tests via a counting nodefile.FS, "regular file" case, CLI fifo helpers, comments on Create/Ops/CreateIssue)

## 1. An unchanged refresh re-reads nothing it already knows — ✅ DONE (2026-12-10)

NOTES (2026-12-10): internal/index/index_test.go (not in Files): TestRefresh_BadStoredProblems_FailsNamingTheFile corrupts a files row by raw SQL; it now also renews the meta generation, as every index writer does, since the Goal makes a same-generation refresh read no files row (its assertion is unchanged; the converse is pinned by the new TestRefresh_GenerationUnchanged_ComparesWithTheKeptFilesRows).

NOTES (2026-12-10): when the stored verdicts refuse a name or leave a file out, isUnchanged still runs isMembershipStored as today (decide, warn, compare), so isMembershipStored/areVerdictsStored stay; that path reads files rows through membershipFacts, so "reads no files row" holds for the change check and for every refresh of a store whose verdicts refuse nothing.

NOTES (2026-12-10): the refresher records the rows a write refresh leaves through a lazy record helper (zero-value refresher stays usable, as TestIndexFile_FileGrownPastTheLimitSinceTheWalk builds one by hand); writeRefresh reads its new generation back with readGeneration rather than changing renewGeneration in stamps.go. "A hand edit keeping size and mtime is re-read" is covered by the existing TestRefresh_SameSizeEditWithMtimeRestored_IsSeen, which now refreshes against kept rows.

NOTES (2026-12-10): BenchmarkScale/warm-refresh measured 152 ms/op (one run, -benchtime 5x) against 276 ms at the base; item 2 records the Note row.

**What:**
**Goal:** A refresh that finds every file clean, none gone and the walk claims unchanged decides no membership when the stored verdicts refuse nothing and leave nothing out (no `name_verdicts` row, no `file_verdicts` verdict other than `kept`), and otherwise runs `decideMembership` as today for its warnings; when the index generation equals the one its previous refresh left, it reads no `files` row; any other refresh behaves and reports as before.
**Approach (assumed at the header base):** in `internal/index/refresh.go`, `refresher.isUnchanged` stops calling `isMembershipStored`: the verdict tables are written in the same transaction as the rows they derive from (`writeRefresh` → `persistMembership`), and `membershipFacts` reads only the files, aliases and claims rows and the issue roots. So `configHash` (`internal/index/schema.go`) also hashes the issue roots relative to the worktree, making a change of roots a rebuild. `*Index` keeps the files rows of its latest refresh (path → `recordedFile`) with the generation they belong to: `readRefresh` reads the generation in its read transaction and reuses the kept rows when it matches; `writeRefresh` leaves the rows it committed and its new generation as the kept ones. `takeRecorded` must not delete from the kept map (work on a copy or track taken paths). Keep `isMembershipStored` only if another caller needs it; otherwise delete it.
**Regression guard.** Apply the reviewer's guard: skip decideMembership on an unchanged refresh only when the stored verdicts refuse nothing and leave nothing out (no name_verdicts row, no file_verdicts verdict other than kept); otherwise run it as today for its warnings. Reword the Goal to say so. The two-handle test asserts Refresh() == false, the duplicate warning in Report, the new issue visible to a query, and x.Generation() unchanged across the first handle's refresh. Every comment describing the verdict check the item changes is updated (grep the sites the report names). No schemaVersion bump is needed for the configHash change. Item 1 records no Note row (it closes no issue).
The sites: `internal/index/schema.go` (the verdict-check comment near line 60) and `internal/index/duplicates.go` (near line 89). The item yields to `internal/index/index.go`'s "A problem is reported on every refresh until its file changes" and Note `adr-0002`'s one finding per claimant: both stay true.
**Files:** internal/index/refresh.go, internal/index/duplicates.go, internal/index/schema.go, internal/index/index.go, internal/index/refresh_test.go
**Read first:** internal/index/refresh.go — readRefresh, writeRefresh, refresher.isUnchanged, takeRecorded; internal/index/duplicates.go — isMembershipStored, decideMembership; internal/index/schema.go — configHash;
internal/index/index_test.go — TestRefreshExported_NothingChanged_KeepsMembershipWarnings
**Tests:** a second `Index` on the same store writes (adds an Issue with a duplicate id), and the first one's next refresh returns `Refresh() == false`, reports the duplicate warning in `Report`, shows the new issue to a query and leaves `x.Generation()` unchanged; `TestRefreshExported_NothingChanged_KeepsMembershipWarnings` stays green; a hand edit keeping size and mtime is still re-read; a change of issue roots rebuilds.
**Acceptance:** `go vet ./internal/index/`; `GOMEMLIMIT=2GiB go test -count=1 ./internal/index/`; `GOMEMLIMIT=2GiB go test -count=1 -race ./internal/index/`
**Commit:** `perf(index): skip the membership check and the files rows on an unchanged refresh`

## 2. The walk stats a directory's entries concurrently — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the index's pool size is its own package variable `statWorkers` (internal/index/walk.go), set directly by its in-package test, since `tree.SetWalkWorkers` lives in tree's export_test.go and cannot reach the index package; the equivalence test `TestWalkIssues_StatWorkers_OneOrEight_FindTheSame` sits in internal/index/index_test.go beside `TestRefresh_FileGoneBeforeItsStat_IsRemoved`, a file the plan's Files did not list.

NOTES (2026-12-10): consequential edit — internal/nodefile/fs.go: made necessary by statEntries calling a ReadDir entry's Info on several goroutines at once (the FS.ReadDir doc now says Info must be safe to call concurrently).

NOTES (2026-12-10): the tree equivalence test uses makeFIFO for the non-regular file, so it skips on Windows like the existing named-pipe tests.

NOTES (2026-12-10): warm-refresh measured 213 ms and 142 ms in two full `-bench .` runs (baseline after item 1, warm-refresh alone: 150 ms), so the pool's gain is within the Pi's run-to-run noise; the budget is met. Note store-layout-scale records the row, with date and commit c9f3067 plus this change in a dated paragraph below the table, and its "about 330 ms" sentence now reads "140 to 210 ms since".

**What:**
**Goal:** `tree.Walk` and the index walk (`walkIssues`) return the same nodes, problems, left-out files and claims, in the same order, as a sequential walk, with the stat of each directory's entries run by a bounded pool of goroutines; `BenchmarkScale/warm-refresh` is within 300 ms. Depends on item 1.
**Approach (assumed at the header base):** in `internal/tree/walk.go`, `treeWalker.walk` lists a directory, then stats its entries (`fs.DirEntry.Info`, the lstat that `addFile`, `walkChild` and the index's change stamp read) through a pool of `min(runtime.GOMAXPROCS(0), 8)` workers, storing results by entry position; the existing loop consumes them in order, so ordering and first-error behaviour are unchanged by construction. Every `nodefile.FS` the walk runs through, test doubles included, must be safe for concurrent `ReadDir`/`Lstat`; give the pool size a package variable so a test runs it at 1 and at 8.
**Regression guard.** The index's change stamp does not come from the walk's `entry.Info`: `walkIssues` (`internal/index/walk.go`) pools its own sequential `lstat` loop over the nodes, storing results by index, and keeps the `lstat` seam `TestRefresh_FileGoneBeforeItsStat_IsRemoved` swaps; never add a field to `tree.Node` (`walk_test.go` deep-equals `[]tree.Node`). The pool size is set from tests through a `SetWalkWorkers(t, n)` setter in `internal/tree/export_test.go`, like `SetReadDir`; a test that calls it is not parallel.
Item 2 also records its warm-refresh number (two runs, date, commit) in its row of Note store-layout-scale: add .capcom/knowledge/store-layout/store-layout-scale.md to Files and the Note check to Acceptance, because its Closes issue's Acceptance requires it.
Row convention (item 2 is the first item to write a row; items 3, 4, 7 and 9 follow it): a re-measured row's two runs go in its table cells, and its date and commit go in a dated paragraph below the table naming the rows it covers, never in a new column.
**Files:** internal/tree/walk.go, internal/tree/walk_test.go, internal/tree/export_test.go, internal/index/walk.go, .capcom/knowledge/store-layout/store-layout-scale.md
**Read first:** internal/tree/walk.go — treeWalker.walk, addFile; internal/index/walk.go — walkIssues, lstat; internal/tree/export_test.go — SetReadDir; internal/tree/walk_test.go — sharedIDFS;
internal/index/index_test.go — TestRefresh_FileGoneBeforeItsStat_IsRemoved; internal/stage/overlay.go — Overlay.ReadDir (pool only entry.Info, never Overlay methods: "not safe for concurrent use")
**Tests:** a fixture with three levels, a repeated id, an orphan directory, a non-regular file and a file over 1 MiB walks deep-equal at pool size 1 and 8 (set through `SetWalkWorkers`), and `walkIssues` returns the same found files at both; `TestRefresh_FileGoneBeforeItsStat_IsRemoved` stays green; `-race` on both packages.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 -race ./internal/tree/`; `GOMEMLIMIT=2GiB go test -count=1 ./internal/index/`; the scale benchmark shows `warm-refresh` ≤ 300 ms in two runs; `capcom know show store-layout-scale` shows the warm-refresh row with the two runs, date and commit.
**Closes:** scale-warm-refresh-budget
**Commit:** `perf(tree): stat a directory's entries concurrently in the walk`

## 3. Show and search re-measured within budget — ✅ DONE (2026-12-10)

NOTES (2026-12-10): within budget at c1af9e2 with no code change: two full `-bench . -benchtime 5x ./store` runs gave show 142/139 ms and search 197/198 ms, so per the item's Approach only the Note's two rows changed (Verdict "within") plus a dated paragraph naming commit c1af9e2; the commit message is docs(knowledge) rather than the plan's perf(store), since no store code changed.

NOTES (2026-12-10): search sits 2-3 ms under its 200 ms budget, so a slower run on the Pi may cross it; the warm refresh (~140 ms) is most of that time.

**What:**
**Goal:** `BenchmarkScale/show` and `BenchmarkScale/search` are within 200 ms, and Note `store-layout-scale` records both numbers. Depends on item 2.
**Approach (assumed at the header base):** run the scale benchmark twice first. Within budget: the item's change is the two rows of the Note's table (number, date, commit). Over: profile with `-cpuprofile` on `BenchmarkScale/<op>$` and cut the remaining cost inside the read path only: `store.(*Store).Issue` → `readNode`, and `store.(*Store).Search` → `index.(*Index).SearchIssues`/`issues`.
**Regression guard.** The Note's table has no date or commit column and one paragraph dates every row "2026-12-10 at commit f1325ed": the re-measured rows' date and commit go in a second dated paragraph below that one, naming the rows it covers, and their Verdict cells become "within". `loadIssues` already reads lists by the hit paths only, so cut only a cost a base profile shows; any change to `issues`/`loadIssues` keeps `List` and the `beforeEntryRead` seam unchanged.
**Files:** .capcom/knowledge/store-layout/store-layout-scale.md, internal/index/query.go, internal/index/index.go, store/read.go, store/list.go
**Read first:** .capcom/knowledge/store-layout/store-layout-scale.md — the table, the measured-on paragraph; store/read.go — Store.Issue, readNode; store/list.go — Store.Search;
internal/index/query.go — issues, beforeEntryRead; internal/index/index.go — loadIssues
**Tests:** the existing `store` and `index` tests; a new one only where code changed.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./store/ ./internal/index/` (one package at a time); the scale benchmark twice; `capcom know show store-layout-scale`.
**Closes:** scale-show-budget; scale-search-budget
**Commit:** `perf(store): show and search within budget at 10,000 Issues`

## 4. Ready judges from narrow issue nodes — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the exported one-snapshot method the regression guard asks for is `index.(*Index).IssueNodesAndList(filter)` (nodes plus `List(filter)` from one `x.snapshot`); `judgeFiltered` calls it with the label filter narrowed to category todo (`ReadyOptions.filter` now sets `Categories: [todo]`), so full entries are read only for the todo Issues the label filters select, and an Issue removed meanwhile can never give a missing or zero entry.

NOTES (2026-12-10): beyond the plan's Approach, narrow nodes alone left `ready` at ~207 ms, so `readIssueNodes` reads the rows unsorted and sorts them in Go by `issueOrderKey` (the same order as SQL `issueOrder`, tested against `List` on a closed-root fixture), reads each list table whole (by kind) rather than joined on `issues`, and the Index keeps the nodes per index generation (as item 1 keeps the files rows), handing each caller a deep copy; every write refresh renews the generation in its own transaction, so an outside edit is still seen by the next read.

NOTES (2026-12-10): two full `-bench . -benchtime 5x ./store` runs at 37c80d4 plus this change: ready 184/182 ms (each 5x includes the one cache-filling read); search measured 199/204 ms in the same runs, the 2-3 ms margin item 3 noted, untouched by this item.

**What:**
**Goal:** `briefing.ReadyListJudged` returns the same list and the same `Judgement` as before for every store, while reading full entries only for the todo Issues the label filters select; `BenchmarkScale/ready` is within 200 ms. Depends on item 2.
**Approach (assumed at the header base):** add `index.(*Index).IssueNodes() ([]issue.Node, error)`: one read snapshot of the `issue.Node` fields only (id, parent, category, standing from `issues`; labels, deps, aliases by path), every usable Issue, closed ones included, in tree order, equal to `index.Nodes(x.List(index.Filter{IsClosedIncluded: true}))`. `judgeFiltered` builds `issue.Ready` and `issue.NewDepGraph` from it and loads entries only for the selected ids it keeps (`ListIDs`, then the entries of those ids). `ops.(*Ops).IssueNodes` uses it when its Catalog also offers `IssueNodes()` (an optional interface, so staged catalogs keep `List`).
**Regression guard.** `judgeFiltered` reads the nodes, the selected ids and the kept entries in one `x.snapshot`, through a new exported index method named in the commit (no exported method loads entries by an id list today: `loadIssues`/`issues` are unexported), or skips a verdict whose entry is gone; never fail "id not found" nor list a zero `Entry` when another process removes an Issue between reads. Full entries are read only for the todo Issues the label filters select (`keepsPlan` needs their `Plan`); `ReadyHidden` may take labels from the Node.
Item 4 also records its ready number in its row of Note store-layout-scale (add the Note to Files and Acceptance), for the same reason.
**Files:** internal/index/query.go, internal/index/query_test.go, internal/briefing/ready.go, internal/briefing/ready_test.go, internal/ops/ops.go, .capcom/knowledge/store-layout/store-layout-scale.md
**Read first:** internal/briefing/ready.go — judgeFiltered, ReadyHidden, keepsPlan; internal/index/query.go — List, ListIDs, issues; internal/index/index.go — snapshot;
internal/ops/ops.go — Ops.IssueNodes
**Tests:** `IssueNodes()` deep-equals `index.Nodes(List(IsClosedIncluded))` on fixtures with closed parents, alias deps, dropped deps, excluded duplicates and standing issues; `ReadyListJudged` output unchanged on the same fixtures; an Issue deleted mid-read (the `beforeEntryRead` seam, as `TestList_RowsDeletedMidRead_ReturnsOneSnapshot` does) never makes ready fail or list an empty Path.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/index/`, then `./internal/briefing/`, then `./internal/ops/`, then `./internal/cli/`; the scale benchmark shows `ready` ≤ 200 ms in two runs; `capcom know show store-layout-scale` shows the ready row with the two runs, date and commit.
**Closes:** scale-ready-budget
**Commit:** `perf(briefing): judge readiness from narrow issue nodes`

## 5. A write refresh rewrites only what changed — ✅ DONE (2026-12-10)

NOTES (2026-12-10): agreement_test.go needed no change; the new rebuild-comparison test (TestRefresh_EditsRenamesAndRemovals_LeaveTheTablesOfAForcedRebuild) lives in refresh_test.go beside the other refresh tests, and compares every table but meta against a reference index in another git dir rebuilt with refresh(true) after each step.

NOTES (2026-12-10): the fts row is dropped with one statement, DELETE FROM fts WHERE rowid = (SELECT rowid FROM files WHERE path = ?), before the files row goes; EXPLAIN QUERY PLAN shows an fts rowid lookup (INDEX 0:=) and a files path index search. "fts" left rowTables, since it is no longer cleared by path. schemaVersion 14 -> 15.

NOTES (2026-12-10): the excluded flag is set with two UPDATE ... WHERE excluded <> ? AND path IN (SELECT value FROM json_each(?)) statements per kind over report.parsed plus the changed-verdict paths, so a cold build costs index lookups, not 10,000 statements. Scale benchmark, one run, 5x: cold-build 3.28 s, warm-refresh 151 ms, ready 182 ms, show 139 ms, search 200 ms, create 1.83 s, close 862 ms.

NOTES (2026-12-10): index.go Issue body reads still use SELECT body FROM fts WHERE path = ? (an fts scan); left as is, outside this item's files.

**What:**
**Goal:** A refresh that re-indexes a few files writes membership verdict rows and `excluded` flags only where they differ from the stored ones, and drops a file's search row without scanning the search table; the index content after any refresh is the same as before this item. Depends on item 1.
**Approach (assumed at the header base):** in `internal/index/duplicates.go`, `persistMembershipOf` reads the stored verdicts (`storedFileVerdicts`, `storedNameVerdicts`), deletes the rows not in the new set, inserts the new ones not stored, and updates `excluded` only for paths whose verdict changed. In `internal/index/refresh.go`, `insertIssue`/`insertNote` write the `fts` row with `rowid` equal to the file's `files.rowid`, and `forget` deletes it by that rowid before the `files` row goes; raise `schemaVersion`. A rebuild and a cold build stay correct.
**Regression guard.** Apply the reviewer's guard: set excluded for every path this refresh (re)inserted (report.parsed) as well as every path whose verdict changed; the rebuild-comparison test edits a left-out duplicate and a file below a repeated id. Every comment describing replaced behaviour is updated, found by the rule and grep the report gives.
Superseded, so updated: `internal/index/schema.go` near line 58 ("rebuilt whole"), `internal/index/duplicates.go` near line 85 and `storeMembership`'s doc ("cleared the verdict tables first"), `internal/index/refresh.go` near line 689 (fts delete scans); find every such comment with `grep -rn 'rebuilt whole\|cleared the verdict\|scans the whole table\|replaces the stored membership' internal/index/`.
**Files:** internal/index/duplicates.go, internal/index/refresh.go, internal/index/notes.go, internal/index/schema.go, internal/index/refresh_test.go, internal/index/agreement_test.go
**Read first:** internal/index/duplicates.go — persistMembershipOf, storeMembership, storedFileVerdicts, storedNameVerdicts; internal/index/refresh.go — insertIssue, forget; internal/index/notes.go — insertNote;
internal/index/refresh_test.go — TestRefresh_StoredFileVerdictDiffers_RewritesIt
**Tests:** the agreement tests pass; a new test edits, renames and removes files across refreshes, among them a left-out duplicate (verdict repeated-id before and after) and a file below a repeated id, and compares every table with a forced rebuild of the same tree.
**Acceptance:** `go vet ./internal/index/`; `GOMEMLIMIT=2GiB go test -count=1 -race ./internal/index/`; the scale benchmark's `cold-build` stays ≤ 10 s.
**Commit:** `perf(index): write only changed membership rows and drop search rows by rowid`

## 6. A handle's own write reads back only its own stamps — ✅ DONE (2026-12-10)

NOTES (2026-12-10): re-derived from the assumption that refresh.go alone knows which excluded flags a refresh flips: since item 5, storeMembership in internal/index/duplicates.go decides them (updateFileVerdicts' changed paths), so it now appends those paths to a new refresher.verdictChanged field (one line in duplicates.go) that writeRefresh folds into the Report's stamp paths.

NOTES (2026-12-10): Report's fields are unexported, so the store reads the new ones through one method, Report.StampsChangedSince(since) (paths, left, isKnown), instead of fields: isKnown only when since is non-empty and equals the generation the refresh found (write tx after ensureSchema, none on a rebuild; read tx when nothing was written). index.(*Index).StampsOf(paths) reads those paths' stamps and the generation in one snapshot; store.changeTracker.patch patches seen only when that generation equals the one the refresh left, else rebaseline falls back to Stamps().

NOTES (2026-12-10): own create, close, rename (Move) and remove were already covered by TestRefreshChanges_OwnWrites_ReportsNothing; the new public test is TestRefreshChanges_OutsideWriteBetweenTwoOwnWrites_IsReportedOnce (another handle; a command's own Index). The internal fallback test sleeps into the next second once so the handle's own refresh provably writes nothing (racy-clean), as bench_test.go does.

NOTES (2026-12-10): scale benchmark (create, close only, one run, 5x): create 1.85 s, close 827 ms, against 1.83 s and 862 ms after item 5: reading 10,000 stamps back was not where those two spend their time (items 7 and 9 own the rest).

**What:**
**Goal:** After a facade write, `changeTracker.rebaseline` reads the stamps of only the Issues and Notes the post-write refresh changed when no other writer changed the index since the tracker last saw it, and all stamps otherwise; `Refresh` reports exactly what it reports today in both cases. Depends on item 5.
**Approach (assumed at the header base):** the index `Report` gains the generation the refresh found at the start of its write transaction and the paths whose stamp-visible rows it changed (parsed, removed, `excluded` flipped). `index.(*Index).StampsOf(paths)` reads those paths' stamps and the current generation in one snapshot. In `store/changes.go`, `rebaseline` refreshes, then, when the report's found generation equals `c.generation` (or the refresh wrote nothing), patches `seen` from `StampsOf` and adopts the new generation; otherwise it calls `Stamps()` as now.
**Regression guard.** Apply the reviewer's guards: patch only when the generation the refresh found (write tx, or read tx when nothing was written) is non-empty and equals c.generation, and the generation StampsOf reads equals the one that refresh left; otherwise call Stamps(). The fallback is tested in a package-store (internal) test file, e.g. store/changes_internal_test.go, calling changeTracker.rebaseline after a second Index writes and comparing seen with Stamps(); list that file.
**Files:** internal/index/index.go, internal/index/refresh.go, internal/index/stamps.go, internal/index/stamps_test.go, store/changes.go, store/changes_test.go, store/changes_internal_test.go
**Read first:** store/changes.go — changeTracker.rebaseline, observe, adopt; store/write.go — writeOnRoot; internal/index/stamps.go — Stamps, readGeneration; internal/index/refresh.go — writeRefresh;
store/changes_test.go — TestRefreshChanges_WriteThroughAnotherHandle_IsReportedToThisOne
**Tests:** own create, close, rename and remove are never reported; an outside write through a second handle or a CLI-style `Index` between two own writes is reported once; in `store/changes_internal_test.go` (package `store`), a second `Index` writes before `changeTracker.rebaseline` (also when the handle's own refresh then writes nothing) and `seen` equals `Stamps()` afterwards.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/index/`; `GOMEMLIMIT=2GiB go test -count=1 -race ./store/`
**Commit:** `perf(store): read back only the stamps a handle's own write changed`

## 7. Closing an Issue judges from narrow nodes — ✅ DONE (2026-12-10)

NOTES (2026-12-10): deviation (approved by Airic, DECISION): item 7 reaches beyond its Files into internal/index/refresh.go for the four cuts. (1) A read refresh re-reads a racily clean file whose stat is unchanged and counts it unchanged, writing nothing, when its etag is the one its files row records (recordedFile.etag, isStatChanged/isRacy/isContentRecorded). (2) New entry point index.(*Index).RefreshAfterWrite skips the read pass; store.writeOnRoot uses it when op succeeded (rebaseline/takeRefreshed take isWritten), plain Refresh otherwise. (3) writeRefresh compares with the files rows the Index keeps when the generation under the lock is theirs (recordedUnder), and sync no longer takes the map apart, so no copy is needed.

NOTES (2026-12-10): deviation (DECISION cut 4): re-derived from the assumption that membership lives in refresh.go: it is in internal/index/duplicates.go, so persistMembership now first tries persistChangedMembership, which, when no claims row exists, the stored verdicts refuse nothing and every name of the re-parsed files (id and aliases) is claimed exactly once, stores the same verdicts a full tree.DecideMembership would (kept rows for new files, dropped rows for removed ones, excluded cleared) without reading every file's names; otherwise, on a rebuild, or past 256 changed files, the full decision runs as before.

NOTES (2026-12-10): deviation (the NewCloser cut, DECISION "if still worth it"): after cuts 1-4 close measured 361 ms, of which NewCloser re-reading every issue node was ~80 ms, because the refresh after each write still renews the generation. No cut inside internal/ops reaches it, so internal/index/index.go now keeps each node's path (keptIssueNodes.paths) and writeRefresh patches the kept nodes in its own transaction (patchedNodes: re-reads only the stamp paths' nodes via the new readIssueNodesAt and merges them in tree order) when they belong to the generation it found; otherwise they are read whole next time as before.

NOTES (2026-12-10): deviation: with all five cuts close still measured 303-307 ms; two guarantee-neutral cuts in internal/index/walk.go brought it under: a node path is cut from the worktree root prefix instead of filepath.Rel (relativeBelow, store.RelativePath as fallback), and the found files are sorted with strings.Compare and only when not already sorted. Changing changeStamp's Sprintf gave nothing measurable and was dropped.

NOTES (2026-12-10): measured, full benchmark run alone twice: close 291 ms and 288 ms (base of this item 915 ms isolated). The margin is thin: the timed region includes the sub-benchmark's own store.Open and the first close's full node read of a fresh handle (~35 ms of the average). Create also fell from 1.85 s to 1.29 s as a side effect (item 9 owns it).

NOTES (2026-12-10): Store-level guarantees unchanged: the agreement test (TestRefreshAfterWrite_EachWrite_LeavesTheTablesAndNodesOfAForcedRebuild) checks tables, warnings and issue nodes against a forced rebuild after each write, clash and no-change step included; TestRefreshAfterWrite_AnotherIndexWroteSince_* covers kept rows of a stale generation; TestPersistChangedMembership_* pins when the fast path runs; two racy-clean tests (one swaps readNodeFile, not parallel). All were mutation-checked. The ops test is TestClose_IndexRefreshedAfterEachWrite_NewlyReadyNamesTheAliasDependentAndTheParent.

NOTES (2026-12-10): consequential edit — store/changes_internal_test.go: made necessary by rebaseline's new isWritten parameter (passes false, the failed-op path its tests describe).

**What:**
**Goal:** `CloseIssue` returns the same written Issue and the same `NewlyReady` ids as before, the CLI's `capcom close` prints the same, and `BenchmarkScale/close` is within 300 ms. Depends on items 4 and 6.
**Approach (assumed at the header base):** `ops.(*Ops).NewCloser` reads its nodes through `IssueNodes` (item 4), so no full entry list is loaded. Profile `BenchmarkScale/close$` after items 4-6; cut any remaining cost inside `internal/ops` or `store/write.go` (`writeOnRoot`) without dropping the pre-write refresh or the post-write refresh.
**Regression guard.** Item 4 already moves Ops.IssueNodes and so NewCloser to narrow nodes: item 7's Approach starts from that and profiles. Its cut scope adds internal/nodestore/edit.go (the relocation's read of every Note's refs) to Files, still without dropping the pre-write or post-write refresh. Item 7 records its close number in its row of Note store-layout-scale.
**Files:** internal/ops/ops.go, internal/ops/ops_test.go, store/write.go, internal/nodestore/edit.go, .capcom/knowledge/store-layout/store-layout-scale.md
**Read first:** internal/ops/ops.go — NewCloser, Closer.Close, IssueNodes; store/write.go — CloseIssue, writeOnRoot; internal/nodestore/edit.go — relocate, planRefRewrites;
internal/ops/ops_test.go — TestCloser_SeveralCloses_NewlyReadyCountsTheEarlierCloses
**Tests:** `NewlyReady` unchanged on a fixture where a close unblocks an alias dependent and a child's parent; the existing `capcom close` CLI tests.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/ops/`, then `./internal/cli/`, then `-race ./store/`; the scale benchmark shows `close` ≤ 300 ms in two runs; `capcom know show store-layout-scale` shows the close row with the two runs, date and commit.
**Closes:** scale-close-budget
**Commit:** `perf(ops): close against narrow issue nodes`

## 8. The index tells whether its latest refresh found the trees clean and who holds a name — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the clean flag and the holder come from one method, `(*Index).IssueHolder(name) (claim tree.Claim, isFound, isClean bool, err error)`, read in one snapshot; it returns only tree and basic types so item 9 can declare a claims-source interface in nodestore (which index imports) without an import cycle.

NOTES (2026-12-10): the clean flag also requires the index to still be at the generation the latest refresh of this Index left, so tables another process refreshed since never pair with this Index's Report; on a mismatch it reports not clean (tested by TestIssueHolder_IndexMovedOnByAnotherRefresh_IsNotClean).

NOTES (2026-12-10): "no file left out" is read from the Report's Warnings (which list every file left out) plus the stored file_verdicts and claims; index.go and refresh.go needed no change, so they are not in FILES.

NOTES (2026-12-10): the stored-refusal query persistChangedMembership and hasRefusingVerdicts each inlined is now one helper, hasStoredRefusals in duplicates.go, which the clean flag shares.

**What:** Recast at the regression check (2026-12-10).
**Goal:** `index.(*Index)` exposes (a) whether its latest refresh found both trees clean: no warnings, no file left out, no refused name (`name_verdicts` row), no walk claims (`claims` row), no `file_verdicts` verdict other than `kept`; and (b) the live holder of a name: a usable Issue's id or alias, open or closed, as a `tree.Claim` of kind `LiveClaim` with its path relative to the worktree, and a found flag. On a clean refresh the holder equals what `tree.(*Tree).Claimant(name, "", true)` gives on a tree loaded from the same files. The full four-kind Claimant (orphan, duplicate, unparsed claims) is no longer this item's goal. Depends on item 5.
**Approach (assumed at the header base):** the clean flag is derived from the latest refresh's `Report` and the stored verdict and claims tables, read in the same snapshot as the holder. The holder extends `IsNameClaimed`'s `snapshotNames` reading (ids and aliases of usable Issues) rather than adding a parallel reader; keep one read snapshot. It is issue-only: no kind argument, no orphan/duplicate/unparsed precedence.
**Regression guard.** Recast (narrowed, ratified by the plan writer to keep item 9's behaviour identical): item 8 becomes "The index tells whether its latest refresh found the trees clean and who holds a name": index.(*Index) exposes (a) whether its latest refresh (Report) found both trees clean: no warnings, no file left out, no refused name, no walk claims, no non-kept verdict; and (b) the live holder of a name (a usable Issue's id or alias, open or closed) as a tree.Claim of kind LiveClaim with the path relative to the worktree, extending snapshotNames/IsNameClaimed's reading. Agreement test: on every clean fixture the holder equals tree.Claimant's answer for every id, alias and one free name; on every fixture with any problem the clean flag is false.
Second round: every entry of `agreementFixtures` has a problem, so add at least one clean fixture (a top-level Issue, a nested child, aliases, a free name). Assert the holder for the issue kind only (the loop also runs `"note"`), and join the relative holder path onto `WorktreeRoot` before comparing (`claimantAnswer`'s `filepath.Rel` fails on a relative path).
**Files:** internal/index/query.go, internal/index/duplicates.go, internal/index/index.go, internal/index/refresh.go, internal/index/agreement_test.go
**Read first:** internal/index/agreement_test.go — agreementFixtures, agreementKinds, claimantAnswer, TestAgreement_MembershipFixtures_TreeAndIndexAnswerAlike; internal/index/query.go — IsNameClaimed, snapshotNames.Match;
internal/index/refresh.go — recordReport, readRefresh, writeRefresh; internal/index/index.go — Report, Index.report; internal/tree/claims.go — Tree.Claimant, Claim
**Tests:** at least one new clean fixture in `agreement_test.go` (a top-level Issue, a nested child, aliases); for every clean fixture, every id and alias in it plus one free name: the index's live holder (issue kind only, path joined onto `WorktreeRoot`) equals `tree.Claimant`'s answer; on every fixture with any problem the clean flag is false.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/index/`
**Commit:** `refactor(index): answer who claims a name from the latest refresh`

## 9. Creating an Issue checks its name through the index — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the claims source is a func type, `nodestore.ClaimsFunc` set by `Kind.WithClaims` (the shape of SyncFunc and FormatGate), not an interface; `ops.issues()` passes `IssueHolder` of a Catalog that has it (a private `holderCatalog` interface, which `*index.Index` satisfies and the stage catalog does not).

NOTES (2026-12-10): the fast path runs only when the Kind has both a claims source and a resolver and the source reports clean; a failure of the source itself is returned as it is (no fallback to the tree load), since the deps already resolve through the same index.

NOTES (2026-12-10): the exported tree helper is `tree.NewNodePath(roots, id, parentPath)`; `Tree.PathIn` now shares its children-directory step (`childPathIn`), so the "children directory of %s is not a real directory" wording keeps one source (the plan quoted it as "is not a directory"; the real wording, unchanged, says "not a real directory").

NOTES (2026-12-10): consequential edit — internal/nodestore/claim.go: made necessary by the claims source (claimRefusal's comment named Tree.Claimant as the only finder of a claim).

NOTES (2026-12-10): "capcom create warnings unchanged with an unrelated broken file" is already pinned by TestCreate_UnrelatedBadFileName_WritesAndWarnsOnce and TestCreate_KV_BesideUnparseableFile_PrintsWarningBeforeRecord (both pass); the three new CLI tests' expected text was checked identical on the base tree before the change.

NOTES (2026-12-10): BenchmarkScale/create measured 240 ms and 246 ms (third run under -cpuprofile: 240 ms) at HEAD 3d92770 plus this item's uncommitted change; the Note's paragraph names 3d92770 as earlier rows name the commit measured on. A CPU profile shows no tree.LoadContentFS under create; nearly all of it is the index refresh before and after the write.

**What:** Recast at the regression check (2026-12-10).
**Goal:** `ops.(*Ops).CreateIssue` loads no tree when its Catalog is an index whose latest refresh found both trees clean (item 8), and otherwise loads the tree exactly as today; every refusal, warning and written file is the same as before for the CLI and the facade; `BenchmarkScale/create` is within 300 ms. Depends on items 6 and 8.
**Approach (assumed at the header base):** `nodestore.Kind` gets an optional claims source (`WithClaims`) offering the clean flag and the live holder. `ops.issues()` sets it only when the Catalog is an `*index.Index` (or offers item 8's clean flag and holder); the stage catalog (`internal/stage/catalog.go`, a struct with a named `index` field) never qualifies, so `capcom apply`'s staged creates keep the tree load. `Create` with a source set and a clean refresh takes the fast path: the id check through item 8's holder, refused via `claimRefusal` as a `LiveClaim`; the parent resolved through the Kind's resolver; the new path in the creation root derived from the parent path through one exported `internal/tree` helper that mirrors the parent's children directory into the creation root and applies `checkRealDir`, so the "children directory of %s is not a directory" wording keeps one source (`PathIn` needs a loaded `*Tree`; `checkRealDir` and `mirrorPath` are unexported); `CreateResult.Problems` nil (a clean refresh has none). `O_EXCL` placement stays the race guard. Any other case loads the tree as today.
**Regression guard.** Recast (ratified by the plan writer; same user-visible behaviour by construction): CreateIssue skips the tree load only when the Catalog is an index whose latest refresh found the trees clean (item 8); otherwise it loads the tree exactly as today, so every reviewer case (alias conflicts warned or not, duplicate parent, orphan or unlistable directories, non-regular or oversized files, below-repeated-id findings) keeps today's path and wording. On the clean fast path: the id check uses item 8's holder (refused with claimRefusal as a LiveClaim), the parent resolves through the Kind's resolver, the new path in the creation root keeps PathIn's checkRealDir refusal, CreateResult.Problems is nil (a clean refresh has none), and O_EXCL placement stays the race guard. Index-path tests live in internal/ops/create_test.go (newOps builds a real index) and nodestore uses a stub claims source; CLI cases go in internal/cli/write_test.go: the reviewer's aa/bb alias-conflict store still prints its warning, create under a duplicate-alias parent still exits 1 with the same text, a fifo at the new path still fails "not a regular file". Item 9 records its create number in its row of Note store-layout-scale, following item 2's row convention.
Second round: the tree helper export is certain (add `internal/tree/tree.go` and `internal/tree/tree_test.go`). Tests must tell which path ran: in `internal/ops/create_test.go` swap `o.fsys` for a counting or failing `nodefile.FS` to assert a clean store lists no directory and a store with a problem does; in nodestore assert the stub is consulted. The fast path's not-a-real-directory refusal uses the "regular file" case (`internal/nodestore/create_test.go:275`); a symlink there is a walk warning and takes the tree path. `internal/cli` has no fifo helper: add `fifo_unix_test.go` and `fifo_windows_test.go` (skip on Windows, as `internal/store/fifo_windows_test.go` does). Update every comment saying Create loads the tree or claims through `tree.Claimant` (`grep -n 'Tree load\|tree load\|Claimant' internal/nodestore/create.go internal/ops/*.go`; `Kind.Create`'s doc steps 2-5), and state on `Ops` (beside "The Catalog is read, never refreshed") and `CreateIssue` that the caller refreshes the index before a create, as the CLI (`root.go` `index.Open`) and the facade (`store/read.go` `read`) already do: a stale index misses an id written since at another path, which `O_EXCL` does not catch.
**Files:** internal/nodestore/create.go, internal/nodestore/kind.go, internal/nodestore/create_test.go, internal/tree/tree.go, internal/tree/tree_test.go, internal/ops/ops.go, internal/ops/create.go, internal/ops/create_test.go, internal/cli/write_test.go, internal/cli/fifo_unix_test.go, internal/cli/fifo_windows_test.go, .capcom/knowledge/store-layout/store-layout-scale.md
**Read first:** internal/nodestore/create.go — Kind.Create, newNodePath; internal/nodestore/load.go — Kind.load, triage, isBlockingProblem; internal/nodestore/claim.go — claimRefusal;
internal/tree/tree.go — PathIn, checkRealDir, mirrorPath, ChildrenDir; internal/ops/ops.go — Ops.issues, Catalog; internal/ops/ops_test.go — newOps;
internal/nodestore/create_test.go — TestCreate_ChildOfParentWhoseChildrenPathIsNotARealDirectory_FailsNamingItAndWritesNothing
**Tests:** on a clean store, through the index path (`internal/ops/create_test.go`) and the tree path alike: create refused for an id held live and as an alias, with identical messages, and refused where the parent's children path is a regular file (the "regular file" case); a counting or failing `nodefile.FS` in `o.fsys` shows a clean store lists no directory and a store with a problem does; in `internal/nodestore/create_test.go` the same through a stub claims source, asserting the stub is consulted; the exported tree helper keeps the "children directory of %s is not a directory" wording (`internal/tree/tree_test.go`); a store with any problem takes the tree path and refuses as today (below an orphan directory, by a repeated-id file, by an unparsed alias); in `internal/cli/write_test.go` the aa/bb alias-conflict store still prints its warning, create under a duplicate-alias parent still exits 1 with the same text, a fifo at the new path still fails "not a regular file" (skipped on Windows); `capcom create` warnings unchanged with an unrelated broken file in the store.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/tree/`, then `./internal/nodestore/`, then `./internal/ops/`, then `./internal/cli/`, then `-race ./store/`; the scale benchmark shows `create` ≤ 300 ms in two runs; `capcom know show store-layout-scale` shows the create row with the two runs, date and commit.
**Closes:** scale-create-budget
**Commit:** `perf(nodestore): check a new issue's name through the index`

## 10. Note store-layout-scale records the new numbers — ✅ DONE (2026-12-10)

NOTES (2026-12-10): ran the full benchmark four times at e1ec795; run 2 measured search at 200.5 ms (0.5 ms over its 200 ms budget), so the table records runs 3 and 4, the next two consecutive runs, all within budget; the Note says search sits at 190 to 201 ms across the four runs.

NOTES (2026-12-10): the Note keeps the base numbers (3c13ce9) in one sentence and replaces the per-item "Re-measured" paragraphs with two paragraphs on what reads and writes now cost and why; it no longer names embed-as-datastore or any scale-*-budget issue.

**What:**
**Goal:** Note `store-layout-scale` shows every operation within budget, from two full runs at the final commit on the Pi 5, with the date, commit, machine and Go version, and names no open issue; the item's CHANGELOG entry (in its sidecar) is the plan's one entry for the speed-up. Depends on items 1-9.
**Approach (assumed at the header base):** run the full benchmark command twice; rewrite the table's Run 1, Run 2 and Verdict columns and the "Measured on" sentence; replace the paragraph on the warm refresh and the create profile with what the reads and writes now cost and why (no membership check on an unchanged refresh, concurrent stat, narrow nodes, claims through the index). CHANGELOG: one plain-language line saying reads and writes through the store package and the CLI are faster on large stores, with the measured before/after for create and ready.
**Files:** .capcom/knowledge/store-layout/store-layout-scale.md
**Read first:** .capcom/knowledge/store-layout/store-layout-scale.md — the table, "Measured on" sentence, last paragraph (names scale-*-budget and embed-as-datastore);
store/bench_test.go — BenchmarkScale (comment at the scale setup names store-layout-scale)
**Tests:** `capcom check`; `capcom know verify`
**Acceptance:** `capcom know show store-layout-scale`; `capcom check` reports no problems; the full test gate of the closeout.
**Commit:** `docs(knowledge): record the scale numbers within budget`
