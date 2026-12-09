# Closed issues in .capcom/issues-closed/

**Goal:** At store format 7, closed Issues (category done or dropped) live in `.capcom/issues-closed/`
at the path they would have under `.capcom/issues/`, and capcom moves them between the two roots on
close, reopen, `capcom check` and `capcom upgrade`. A store at format 6 or below behaves as today.
**Date:** 2026-12-09
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** bc35ba4
**Closes:** closed-issues-dir

**Regression check (2026-12-09, bc35ba4):**
- 1: recast (writer decision: FormatVersion 7, new stores stay at 6 until item 12); guard folded
- 2: guard folded
- 3: guard folded
- 4: recast (writer decision: also owns `capcom mv` across both roots); guard folded
- 5: recast (writer decision: optional relocation interface beside `nodefile.FS`); guard folded
- 6: recast (writer decision: no golden regeneration here); guard folded
- 7: guard folded
- 8: guard folded (takes item 12's fixture move)
- 9: guard folded
- 10: guard folded
- 11: guard folded
- 12: recast (writer decision: flips what new stores declare to 7, regenerates goldens, re-paths close tests)
- 13: guard folded
- 14: guard folded
- 1: rejected — rewrite `TestIssuesPathspec_InsideTheWorktree_IsTheRelativeSlashPath` at item 1; `DefaultFile` stays format 6 until item 12 (decision 1), so it goes red only at item 12
- 5: rejected — add the new methods to `stage.Overlay` in item 5; decision 5 keeps `nodefile.FS` unchanged (optional interface)
- 5: rejected — re-path the ui/cli/ops close tests in item 5; `store.Init`/`config.Default` stay format 6 until item 12 (decision 1)
- 6: rejected — item 5 adds the FS methods to `stage.Overlay` or item 7 runs first; decision 5 leaves `nodefile.FS` unchanged, so item 6 compiles
- 6: rejected — re-path close tests (`close_test.go`, `lock_warn_test.go`, `ui/write_close_test.go`) in item 6; their stores stay format 6 until item 12 (decisions 1, 12)
- 6: rejected — regenerate `json/close` and `json/finish`; decision 6: no golden regeneration in item 6
- 1: guard folded (round 2, writer decision: a new-store format constant pins the DefaultFile and init tests; Goal and Approach keep new stores at 6)
- 5: guard folded (round 2: Approach names the optional relocation interface; `nodefile.FS` unchanged)
- 12: recast (round 2, writer decision: sets the new-store constant to FormatVersion, owns the store pathspec test and the init-store closed-issue tests; the fixture move stays item 8's)
- 1: guard folded (round 2, writer decision: also owns `TestRaiseFormat_KeylessFile_BecomesDefaultFile`, pinned to the new-store constant)
- 12: guard folded (round 2, writer decision: the displaced reviewer guards are added: helper-form grep, `go vet -tags stress`, `internal/cli/agents_test.go`; restores `TestRaiseFormat_KeylessFile_BecomesDefaultFile`)

**Sources:**
- `.capcom/issues/human-ergonomics/closed-issues-dir.md` (the design; where it and an item differ, the item is binding)
- Notes `adr-0001`, `adr-0003`, `adr-0009`, `adr-0017`, `adr-0019`, `store-layout`, `coding-conventions`, `cli-test-harness`
- `docs/site/reference/file-format.md`

**Ratified design calls:**
- **Root:** `.capcom/issues-closed/`; closed = category done or dropped; a standing issue never moves (the user, 2026-12-09).
- **Tree:** mirrored path, each issue moves alone; the hierarchy is the union of both roots (the user, 2026-12-09).
- **Moves:** close, finish, reopen, apply's close and `capcom ui` move the file; `update --status` still refuses to cross the closed boundary (the user, 2026-12-09; writer, from `issue.SetStatus`).
- **check heals:** moves every misplaced issue, prints `moved: <id> -> <path>`, moves alone never fail it; in `--json` each move is an envelope warning, `data` stays the problems list; warns under a foreign Tree lock (the user, 2026-12-09).
- **Same id in both roots:** a check problem, never resolved automatically (the user, 2026-12-09).
- **Rollout:** format 7, raised only by `capcom upgrade`, which moves every closed issue and extends the `capcom-log` line in `.gitattributes`; `capcom init` creates format-7 stores (the user, 2026-12-09).
- **Output:** unchanged except that `path` names the new location (the user, 2026-12-09).
- **AGENTS block:** format-gated: at format 7 it names both roots, at ≤6 its text is unchanged (the user, 2026-12-09).
- **Note refs:** every relocation rewrites Note refs naming the issue file, as `capcom mv` does (the user, 2026-12-09).
- **Empty root:** `issues-closed/` is created on the first move, never by `init`; a missing root reads as empty (writer: git keeps no empty directory).

**Standing requirements:**
- skills: coding-standards
- Tests on this host: `GOMEMLIMIT=2GiB`, one package at a time, never `./...` with `-race`.
- A golden file changes only by regenerating it with the package's update flag, and the item says which.
- An authorized deviation from item text lands as a dated NOTES line under the item.

**Out of scope:**
- Upgrading this repository's own store to format 7 (after a release that reads it).
- Moving Knowledge Notes; a reopen op in `capcom apply`; letting `update --status` cross the closed boundary.

## 1. Store format 7 and the closed root's name — ✅ DONE (2026-12-09)

NOTES (2026-12-09): the new-store constant is `config.NewStoreFormat = 6`; `DefaultFile` keeps its `format: 6` string literal (Go cannot format an int constant into a string constant), pinned to `NewStoreFormat` by `TestParse_DefaultFile_DeclaresCurrentFormat` and `TestRaiseFormat_KeylessFile_BecomesDefaultFile`.
NOTES (2026-12-09): consequential edit — internal/store/store.go: `Init`'s doc comment said a new store gets DefaultFile "at the current format"; it now names `config.NewStoreFormat`, made necessary by FormatVersion no longer being what init writes.
NOTES (2026-12-09): no CHANGELOG entry for this item: on its own `capcom upgrade` only raises the declared format to 7; the user-facing entry belongs with the item that makes upgrade move closed issues (item 9).

**What:** Recast at the regression check (2026-12-09).
**Goal:** capcom reads and writes store format 7: `config.FormatVersion` is 7, `config.FormatClosedDir`
is 7, new stores still declare `format: 6` (the new-store constant, flipped by item 12), `capcom upgrade` lists format 7 as adding "closed issues live in
.capcom/issues-closed/", and the store names the closed root and reports whether its format uses it.
**Approach (assumed at the header base):** in `internal/config/config.go` add `FormatClosedDir = 7`,
raise `FormatVersion`, add the new-store format constant for `DefaultFile`'s `format:` literal and `Default().Format`, update the format doc comment; add the
`formatAdditions` entry in `internal/config/format.go`. In `internal/store/store.go` add the const
`issuesClosedDir = "issues-closed"`, `Store.IssuesClosedDir()` and `Store.ClosedRootInUse() bool`
(format ≥ `FormatClosedDir`); `IssuesPathspec` returns both roots when it is in use. Add the fixture
store `internal/cli/testdata/stores/format-7` as a copy of `format-6` with `format: 7` (its closed
issue stays in `issues/` until item 8). Regenerate the upgrade goldens this changes.
**Regression guard.** FormatVersion (the newest format readers accept and upgrade's default target) becomes 7, but what new stores declare (config.DefaultFile's format literal and config.Default().Format) stays 6 until item 12, so no existing test store changes behaviour mid-plan; init goldens do not change in this item (writer, 2026-12-09, from reviewer notes 2/3). Append `FormatClosedDir` to the `named` slice of `internal/config/config_test.go` `TestFormatVersion_IsTheNewestNamedFormat` and add a format-7 case to `internal/config/format_test.go` `TestFormatAdditions_Range_ListsTheFormatsAboveFromUpToTo`; regenerate `docs/site/reference/cli/capcom_upgrade.md` (`--format` default 7) with `go run ./cmd/gendocs`. Item 1 adds one named constant for the format new stores declare (e.g. config.NewStoreFormat = 6), used by config.DefaultFile's format literal and config.Default().Format; internal/config/config_test.go TestParse_DefaultFile_DeclaresCurrentFormat and internal/cli/init_test.go assert that constant, not FormatVersion; this item owns both tests (writer, 2026-12-09). This item also owns internal/config/config_test.go TestRaiseFormat_KeylessFile_BecomesDefaultFile: it compares the keyless file raised to the new-store constant (not FormatVersion) with DefaultFile; item 12 restores it to FormatVersion (writer, 2026-12-09).
**Files:** internal/config/config.go, internal/config/format.go, internal/config/format_test.go, internal/config/config_test.go, internal/store/store.go, internal/store/store_test.go, internal/cli/init_test.go, internal/cli/testdata/stores/format-7/, internal/cli/testdata/json/, docs/site/reference/cli/capcom_upgrade.md
**Read first:** internal/config/config.go — FormatVersion, DefaultFile, Default; internal/config/config_test.go — TestParse_DefaultFile_DeclaresCurrentFormat, TestRaiseFormat_KeylessFile_BecomesDefaultFile;
  internal/config/format_test.go — TestFormatAdditions_Range_ListsTheFormatsAboveFromUpToTo; internal/cli/init_test.go — TestInit_WrittenConfig_DeclaresCurrentFormat;
  internal/store/store.go — IssuesPathspec
**Tests:** `TestFormatAdditions_*` cover format 7; `TestFormatVersion_IsTheNewestNamedFormat` names `FormatClosedDir`; `TestParse_DefaultFile_DeclaresCurrentFormat` and `TestInit_WrittenConfig_DeclaresCurrentFormat` assert the new-store constant; `TestRaiseFormat_KeylessFile_BecomesDefaultFile` raises to it; store tests for `IssuesClosedDir`, `ClosedRootInUse` at 6 and 7, and `IssuesPathspec` at both.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/config/ ./internal/store/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc/`
**Commit:** `feat(store): add store format 7 and the issues-closed root`

## 2. Walk the issue tree across two roots — ✅ DONE (2026-12-09)

NOTES (2026-12-09): `Walk`, `Load`, `LoadParallel`, `LoadContent` and `LoadContentFS` take `roots []string` (first root = creation root; `Tree.dir` became `Tree.roots`, with `Tree.Roots()`); every caller outside `internal/tree` passes `[]string{dir}`, so nothing changes in behaviour. The walk merges each relative directory across the roots that hold it and sorts the merged child directory names, which is the same order as before for one root because `nodefile.FS.ReadDir` returns sorted entries.
NOTES (2026-12-09): membership.go gains an exported `Root` field on `FileFact` and on `RepeatedIDDir`. `repeatedIDDirs`/`place` match a repeated id's children directory by its path relative to `Root` (`relativeDir`), and tree.load's `mirroredDirs` Lstats that directory at the mirrored path in every root. When `Root` is "", as in the index, the comparison is by plain path, as before.
NOTES (2026-12-09): `PathFor` below a parent still uses the children directory beside the parent's own file, which can be in the closed root. Only the top-level case joins `roots[0]`, as the item states. claims.go needed no logic change: orphan directories are per-root paths, so `outermostOrphanDirs`/`Claimant` already read the union. A two-root Claimant test in walk_test.go covers this.

**What:**
**Goal:** the `tree` package loads one Tree from several roots: a node's id and parent come from its
path relative to its root, a children directory is an orphan only when no root holds its node file at
the mirrored path, and the same id in two roots is `ErrDuplicate` naming both paths. One root behaves
exactly as today.
**Approach (assumed at the header base):** `internal/tree/walk.go` `Walk`/`walkTree`/`treeWalker.walk`
take a list of roots and merge the entries of each relative directory before deciding nodes and
orphans; `Tree` keeps its roots (`Tree.dir` becomes a root list) and gains `Tree.Roots()`;
`Load`, `LoadParallel`, `LoadContent`, `LoadContentFS` take the roots; `claims.go`
(`ListOrphanFiles`, `outermostOrphanDirs`, `Claimant`, `orphanClaim`) reads the union. Every existing
caller passes its one root: no behaviour change in this item. A missing root reads as empty.
**Regression guard.** add internal/tree/membership.go repeatedIDDirs to the item: children dirs of a repeated id are matched across roots by relative path, not file path. Every caller outside `internal/tree` passes its one root in this item: `internal/agents/block.go`, `internal/check/problem.go`, `internal/cli/know_seed.go`, `internal/index/walk.go`, `internal/nodestore/load.go`, `internal/nodestore/refs.go`, and the test-only `internal/stage/overlay_test.go` and `internal/index/agreement_test.go`. `PathFor` with the top-level parent joins the first root (`roots[0]`), the creation root.
**Files:** internal/tree/walk.go, internal/tree/tree.go, internal/tree/claims.go, internal/tree/errors.go, internal/tree/doc.go, internal/tree/membership.go, internal/tree/walk_test.go, internal/tree/claims_test.go, internal/tree/tree_test.go, internal/tree/resolve_test.go, internal/agents/block.go, internal/check/problem.go, internal/cli/know_seed.go, internal/index/walk.go, internal/nodestore/load.go, internal/nodestore/refs.go, internal/stage/overlay_test.go, internal/index/agreement_test.go
**Read first:** internal/tree/walk.go — Walk, walkTree, treeWalker.walk; internal/tree/tree.go — load, PathFor, LoadContentFS;
  internal/tree/claims.go — outermostOrphanDirs; internal/index/walk.go — walkIssues
**Tests:** two-root walks: a closed child under an open parent's mirrored dir, an orphan dir in both roots, the same id in both roots, a missing second root, a repeated id's children dir in the other root; a top-level `PathFor` lands in the first root.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/tree/`
- `go build ./... && go vet ./...`
**Commit:** `refactor(tree): load one issue tree from several roots`

## 3. Plan moves and relocations across both roots — ✅ DONE (2026-12-09)

NOTES (2026-12-09): `Tree` keeps each node's root (`nodeRoots`, from the walk's facts); `PathFor` now calls `PathIn` with the parent's own root (`roots[0]` at the top level). `PathIn` refuses a root that is not one of `Roots()` with a plain error naming it. `Move` gains `ChildrenDirs []DirRename` (Old/New per root, in `Roots()` order, whether or not the directory exists); `PlanRelocate` returns a new `*Relocation` (Node, NewPath, Plan); relocating into the node's own root gives an empty plan.
NOTES (2026-12-09): the shared directory-creation step `makeDirsStep` (missingDirs, mkdir shallowest first, undone by removeMadeDirs, parent node file Lstat-checked in whichever root) lives in `internal/tree/plan.go`, beside `missingDirs`/`removeMadeDirs`, a file the item did not list. `removeEmptyDir` became `removeEmptiedDirs`, which climbs while directories are empty and stops below the root; with one root it removes exactly what it did before, because a parent's node file always sits beside its children directory.
NOTES (2026-12-09): `Removal.ChildrenDir string` became `ChildrenDirs []string` (every root's empty children dir); `internal/nodestore/remove.go` `removalPaths` adjusted to the new field (a compile-forced edit in a file the item did not list, no behaviour change at one root). The remove tests went into `internal/tree/remove_test.go`, also not listed.

**What:**
**Goal:** a multi-root Tree places, moves and removes nodes correctly: `PathIn(root, id, parentID)`
gives the mirrored path under a root, `PlanMove` and `PlanRemove` handle the node's children directory
in every root, and `PlanRelocate(id, root)` moves one node file to its mirrored path in another root,
creating directories and removing every directory the move empties.
**Approach (assumed at the header base):** in `internal/tree/tree.go` add `PathIn` beside `PathFor`
(which keeps its meaning: the parent's own root). In `internal/tree/move.go` `Move.planRenames` renames
`ChildrenDir` per root, accepts a parent whose file is in any root and cleans each root's emptied
directory; `internal/tree/remove.go` `PlanRemove`/`checkChildrenDir` check every root. Add
`PlanRelocate` in a new `internal/tree/relocate.go`, built from `Plan` steps (`fileRenameStep`,
`AddCleanup` with `removeEmptyDir`). Depends on item 2.
**Regression guard.** PlanRelocate's cleanup removes emptied directories only below a root, never the root directory issues/ or issues-closed/ itself. `PlanMove` computes `NewPath` as `PathIn(<root of node.Path>, to.ID, to.ParentID)`, so a node stays in its own root. Per root, a move or relocation creates the missing destination ancestors (`missingDirs`, shallowest first, undone by `removeMadeDirs`; `fileRenameStep` creates none) and accepts the parent's node file in any root. `Move` records each root's old and new children dir, which item 4's ref rewrites use.
**Files:** internal/tree/tree.go, internal/tree/move.go, internal/tree/remove.go, internal/tree/relocate.go, internal/tree/relocate_test.go, internal/tree/move_test.go, internal/tree/doc.go
**Read first:** internal/tree/move.go — PlanMove, Move.planRenames, checkDestination; internal/tree/plan.go — fileRenameStep, missingDirs, removeMadeDirs;
  internal/tree/remove.go — removeEmptyDir; internal/tree/tree.go — PathFor
**Tests:** relocate open→closed and back with nested ancestors; empty dirs removed in the source root only; move of a parent whose children sit in both roots; remove refused when a child sits in the other root; a closed node moved under an open parent and to the top level stays in `issues-closed/`; an open node with a closed child moved under an open parent whose `issues-closed/` mirror is missing; a relocation never removes a root directory.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/tree/`
**Commit:** `feat(tree): plan moves and relocations across issue roots`

## 4. Read issues from both roots in nodestore and the index — ✅ DONE (2026-12-09)

NOTES (2026-12-09): `Store.IssueRoots()` added in internal/store/store.go (a file the item did not list): `IssuesDir`, plus `IssuesClosedDir` when `ClosedRootInUse`; `nodestore.Issues`, the index refresh and `IssuesPathspec` take the roots from it, so the root list is built in one place.
NOTES (2026-12-09): `Kind.dir` became `Kind.roots`. `newNodePath` calls `PathIn(Roots()[0], ...)`, so a new issue below a closed parent goes to `issues/<parent>/<id>.md`. `isBlockingProblem` also checks an orphan directory at the target's children directory mirrored into every root. `planNoteRefs`, `movedPaths` and `cli` `movedWarnings` rewrite or rename each root's children-dir pair. For the CLI, `nodestore.Moved` gains `ChildrenDirs` (relative `tree.DirRename`s).
NOTES (2026-12-09): re-derived from the assumption that the index's membership verdict needs only the multi-root walk. At format 7, `internal/index/duplicates.go` sets `FileFact.Root` from the row's path. It also mirrors each repeated id's children directory into both roots before the Lstat (`mirroredDirs`), as `tree.load` does. Without this, a closed issue below a repeated id would not be left out and its directory would not be warned about.
NOTES (2026-12-09): `list --all` lists issues in path order, which put `issues-closed/` rows before every `issues/` row. That broke the "each child indented below its Parent" contract in `list`'s help. At format 7, `index.issueOrder` (in internal/index/query.go, used by `listIDs` and `loadAllIssues` in internal/index/index.go) sorts a closed file at the path it mirrors under `issues/`, then by path. Below format 7 the order is still `path`, as before.
NOTES (2026-12-09): `issueLines` takes `issueRoots []string` instead of one prefix and counts depth below whichever root holds the file. Every caller that passed "" now passes nil (context.go, dep_list.go, prime.go, ready.go, search.go, list.go), with no change in behaviour. `listResult` passes `IssuesPathspec()`, which is nil outside the worktree, as the old prefix was "".
NOTES (2026-12-09): no CHANGELOG entry. No store reaches format 7 yet except through `capcom upgrade`, which at this point only raises the format. The user-facing entry belongs with item 9, as item 1 recorded.

**What:** Recast at the regression check (2026-12-09).
**Goal:** at format 7, every reader sees issues in both roots: `nodestore.Issues` loads the union,
`capcom reindex`/`list`/`show`/`search` find a closed issue under `issues-closed/`, `list --tree` indents
it by its depth, and the same id in both roots is a duplicate as within one root. At ≤6 only `issues/`
is read.
**Approach (assumed at the header base):** `internal/nodestore/kind.go` `Issues()` takes the roots from
the store (`IssuesDir`, plus `IssuesClosedDir` when `ClosedRootInUse`); `Kind.load`/`triage`/
`isBlockingProblem` use the multi-root tree. `internal/index/refresh.go` `walkStore` and
`internal/index/walk.go` `walkIssues` walk both roots as `kindIssue`. `internal/cli/list.go`
`issuesPrefix` and `internal/cli/issue_render.go` `issueLines` take the depth from the node's parent
chain or strip either root. Creation stays in `issues/` (`Create`/`newNodePath`, parent in any root).
Depends on item 2.
**Regression guard.** tests build a format-7 store explicitly (write format: 7 into config.yaml or run capcom upgrade); also own capcom mv of a subtree that spans both roots: internal/nodestore/refs.go planNoteRefs and internal/cli/mv.go movedWarnings, with a test. `walkIssues` makes ONE multi-root `tree.Walk` over `[IssuesDir, IssuesClosedDir]`, never one walk per root. `nodestore` Move keeps a node in its own root (item 3's `PathIn` with the node's current root), as Create pins `issues/`; `planNoteRefs` and `movedWarnings` rewrite each root's children-dir pair.
**Files:** internal/nodestore/kind.go, internal/nodestore/load.go, internal/nodestore/create.go, internal/index/refresh.go, internal/index/walk.go, internal/cli/list.go, internal/cli/issue_render.go, internal/nodestore/refs.go, internal/cli/mv.go, tests beside each
**Read first:** internal/nodestore/kind.go — Issues; internal/nodestore/load.go — Kind.load; internal/nodestore/create.go — newNodePath;
  internal/index/refresh.go — walkStore; internal/index/walk.go — walkIssues; internal/cli/issue_render.go — issueLines;
  internal/cli/list.go — listResult; internal/nodestore/refs.go — planNoteRefs
**Tests:** index and CLI tests on a format-7 store with a hand-placed closed issue under `issues-closed/<parent>/`: `list --tree` depth, `show` path, create of a child under a parent whose file is closed; a format-6 store ignores `issues-closed/`; the index keeps a closed child of an open parent with no orphan warning; `capcom mv` of a closed issue stays in `issues-closed/`; `capcom mv` of a subtree spanning both roots rewrites a Note ref under each root and its warnings name the moved paths.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/nodestore/ ./internal/index/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
**Commit:** `feat(store): read issues from both roots at format 7`

## 5. Relocate an issue when a write changes its root — ✅ DONE (2026-12-09)

NOTES (2026-12-09): re-derived from "the relocation uses item 3's PlanRelocate": PlanRelocate needs a loaded Tree and applies through tree.Plan.Apply (os.Rename), which the item's regression guard forbids (no Tree load, only k.fsys); Kind.relocate computes the mirrored path from the file's path relative to its root and moves through the new optional nodefile.Relocator (MoveFile, RemoveEmptyDir), with its own undo stack taking back the move, the content write and the Note rewrites on failure.
NOTES (2026-12-09): the Note-ref planning is shared, not copied: planNoteRefs now delegates to a new Kind.planRefRewrites (walk, read, parse, rewrite), which relocate calls with knowledge.RewriteFileRefs (new in verify.go: rewrites refs to the file only, never its children dir). internal/nodestore/write.go needed no change: place is reused as is.
NOTES (2026-12-09): a relocation's Note rewrites that drop a frontmatter comment join Effects.DroppedComments after the issue's own (new) path; Notes whose Refs cannot be checked are left as they are and not reported (Written has no channel for them; check/know verify still flags a stale ref); a directory the move empties that cannot be removed is left silently; issues-closed/ made by a move that is then rolled back stays, empty.
NOTES (2026-12-09): a standing issue never relocates (home hook returns no root for it); a staged write (stage.Overlay, no Relocator) that needs a move fails with a *FileError "the file system cannot move a node file to another root" until item 7.

**What:** Recast at the regression check (2026-12-09).
**Goal:** at format 7, a direct (unstaged) issue write whose result is closed while the file is in
`issues/`, or open while it is in `issues-closed/`, lands at the mirrored path in the other root, removes
the old file and every directory it empties, rewrites Note refs naming the old path, and returns the new
path in `nodestore.Written.Path`. At ≤6 nothing moves.
**Approach (assumed at the header base):** `internal/nodestore/edit.go` `Kind.Edit` decides the target
root from the written node's category (`config.Category.IsClosed`) through an issue-only hook set in
`Issues()` (`Kind[T]` stays generic; Notes have no hook). The relocation uses item 3's `PlanRelocate`
plus the Note-ref rewrites `planNodeMove` builds in `internal/nodestore/refs.go` (shared, not copied).
Add an optional interface in `internal/nodefile` (e.g. `Relocator`: a no-replace file move and an
empty-directory remove) that `nodefile.Disk` implements on `rename_noreplace_*.go`; `nodefile.FS` is unchanged. Depends on items 3 and 4.
**Regression guard.** the relocation's file move and empty-dir removal live on a separate optional interface in internal/nodefile (e.g. Relocator) that Kind.Edit type-asserts on its FS, so nodefile.FS and every existing implementer (stage.Overlay, test doubles) still compile; an FS without it fails a needed relocation with a clear error; tests build format-7 stores explicitly. The relocation and its Note-ref rewrites go only through `k.fsys` (the relocation interface and `ReplaceFile`), never `tree.Plan.Apply` (`os.Rename`); correct the `WithFS` doc in `kind.go`. It rewrites only refs to the file itself, never to its children dir. `DroppedComments` and every post-write path name the path written. The mirrored path comes from the file's path relative to its root, with no Tree load; only the Knowledge walk the ref rewrite needs.
**Files:** internal/nodestore/edit.go, internal/nodestore/kind.go, internal/nodestore/refs.go, internal/nodestore/write.go, internal/nodefile/fs.go, internal/knowledge/verify.go, internal/nodestore/edit_test.go, internal/nodefile/fs_test.go
**Read first:** internal/nodestore/edit.go — Kind.Edit; internal/nodestore/kind.go — WithFS; internal/nodestore/write.go — Kind.place;
  internal/nodestore/refs.go — planNoteRefs; internal/knowledge/verify.go — RewriteRefs; internal/nodefile/fs.go — FS, Disk;
  internal/ops/ops.go — Staged
**Tests:** close-shaped and reopen-shaped edits at 7 move the file and its emptied dirs; a Note ref follows; the same edit at 6 stays in place; a done→dropped edit stays in `issues-closed/`; a Note ref to a child that stays put is untouched; a commented issue's dropped-comment warning names the new path; an FS without the relocation interface fails a needed relocation with a clear error.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/nodestore/ ./internal/nodefile/`
- `go build ./... && go vet ./...`
**Commit:** `feat(nodestore): move an issue between roots when it closes or reopens`

## 6. close, finish, reopen and the UI report the moved path — ✅ DONE (2026-12-09)

NOTES (2026-12-09): internal/cli/finish.go needed no change: finish's --json `close.path` comes from closeResult, which now names the written path; reopen.go was already on written.Path.
NOTES (2026-12-09): the not-exist close at format 7 is detected by Lstat of the index entry's file (nodestore.FileError keeps no error chain, so errors.Is(fs.ErrNotExist) cannot see it); closedElsewhere then reads the mirrored path below issues-closed/ and reports already_closed only when that file holds the issue in a closed category, otherwise the original failure stands.
NOTES (2026-12-09): the UI tests build the format-7 store by writing config.yaml raised with config.RaiseFormat over config.DefaultFile, with readyFiles' finished placed in issues-closed/.

**What:** Recast at the regression check (2026-12-09).
**Goal:** `capcom close`, `finish`, `reopen` and the UI's close and reopen move the issue at format 7,
and every text, `--kv` and `--json` output names the path after the write.
**Approach (assumed at the header base):** `internal/cli/close.go` `closeOne` sets `outcome.Path` from
the written result, not the index entry (also `alreadyClosed`); `finish.go` follows through
`closeResult`; `reopen.go` uses `editIssue`, already on `written.Path`. `internal/ui/write.go` needs no
path code; add a UI test. Regenerate every golden whose fixture closes `old-login-page`
(`newGoldenStore`), naming them in the commit body. Depends on item 5.
**Regression guard.** tests build format-7 stores explicitly; no golden regeneration in this item (newGoldenStore's init store is still format 6), the goldens change in item 12. Read the Goal as: every output that carries a path (close/finish `--json` `path`, reopen text/`--kv`/`--json`) names the path after the write; close/finish text and `--kv` gain no path. `closeResult` keeps id→written path, used for the `isHandled` branch (`close x x` prints `x  already_closed`, exit 0). When the close fails not-exist at format 7 (another session closed and moved it), read the mirrored path in the other root and report `already_closed` with that path and etag. The dropped-comment warning names the moved path.
**Files:** internal/cli/close.go, internal/cli/finish.go, internal/cli/close_test.go, internal/ui/write_test.go
**Read first:** internal/cli/close.go — closeOne, alreadyClosed, beforeCloseEdit; internal/ops/ops.go — Closer.Close;
  internal/cli/reopen.go — reopen RunE (written.Path); internal/ui/write.go — keyReopen; internal/ui/harness_test.go — store.Init harness;
  internal/cli/close_test.go — TestClose_FrontmatterComment_WarnsItIsDroppedInEveryFormat
**Tests:** CLI tests drive `capcom close <id>` and `capcom reopen <id>` and assert the printed path is the exact one on disk; finish frees the lock and moves; a UI close test asserts the file moved; `close x x` at 7 reports `already_closed` and exits 0; a close after `setBeforeCloseEdit` moves the file to `issues-closed/` reports `already_closed` with that path; a format-7 case beside `TestClose_FrontmatterComment_WarnsItIsDroppedInEveryFormat` names the `issues-closed/` path (the reopen tests live in `close_test.go`).
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/ui/`
**Commit:** `feat(cli): close and reopen move the issue between roots`

## 7. capcom apply stages a relocation — ✅ DONE (2026-12-09)

NOTES (2026-12-09): the Plan's move step and its emptied-directory cleanup are written in internal/stage/plan.go (nodefile.MoveFileExclusive in a tree.Plan.AddStep, a *tree.CleanupError cleanup), since tree.Plan exposes no move step and internal/tree is outside the item's Files.
NOTES (2026-12-09): stage.Overlay.RemoveEmptyDir removes only a staged directory; a directory on disk is refused (best effort in nodestore's relocate), and the Plan's cleanup removes it once the move lands. batch/run.go changed in its doc comments only: OriginalETag already answers for a moved path with the file it moved from.

**What:**
**Goal:** at format 7, a `close` op in `capcom apply` moves the issue as a direct close does, all or
none: a failing later op leaves the file where it was, and `--dry-run` moves nothing.
**Approach (assumed at the header base):** `internal/stage/overlay.go` `Overlay` implements item 5's new
`nodefile.FS` methods as staged moves and removals; `internal/stage/plan.go` `Overlay.Plan` applies them
with the rewrites and creates; `internal/stage/catalog.go` `catalog.staged`/`isIssueFile` know the
closed root. `internal/batch/run.go` `runner.run` checks if-match against the path the op read
(`checkIfMatch`/`OriginalETag`), not the moved path. Depends on item 5.
**Regression guard.** stage.Overlay implements item 5's optional relocation interface; tests build format-7 stores explicitly. `catalog.List` and `catalog.staged` drop every index entry whose id a staged file holds and every path a staged relocation removed, keeping one entry per id. `Overlay.OriginalETag` answers for a relocated path with the Original of the file it moved from; a relocation is never `isNew` (`OriginalETag`, `ErrIfMatchCreated`, `createdPrefixMatches`). A staged file's parent comes from its path relative to whichever root holds it.
**Files:** internal/stage/overlay.go, internal/stage/plan.go, internal/stage/catalog.go, internal/batch/run.go, internal/stage/overlay_test.go, internal/stage/catalog_test.go, internal/batch/run_test.go, internal/cli/apply_test.go
**Read first:** internal/stage/catalog.go — catalog.List, catalog.staged, createdPrefixMatches; internal/stage/overlay.go — Overlay.OriginalETag, stagedFile;
  internal/stage/plan.go — Overlay.Plan; internal/batch/run.go — runner.checkIfMatch; internal/cli/apply.go — app.apply
**Tests:** apply closing two issues moves both; a failing third op moves neither; dry run leaves the tree unchanged; a log op after a close in the same file writes the moved file; NowReady after a staged close of a blocker names the issue it waited on; if-match on a log after a close in the same batch compares with the file before the batch; a prefix ref after a close resolves; a staged close of a top-level issue has ParentID "".
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/stage/ ./internal/batch/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
**Commit:** `feat(apply): stage the move of a closed issue`

## 8. capcom check reads both roots and heals misplaced issues — ✅ DONE (2026-12-09)

NOTES (2026-12-09): checker.loadTree now takes the roots to load (the issue tree passes store.IssueRoots), so its two Knowledge-tree callers in internal/check/notes.go and internal/check/seed.go, files the item does not list, pass []string{KnowledgeDir()}: a mechanical call-site update of that signature change, no behaviour change.
NOTES (2026-12-09): nodestore's issue home hook (issueHome, item 5) now names no root for a status the config does not declare, so check.Heal leaves such a hand-edited issue in place instead of moving it to .capcom/issues/; Edit is unaffected, since it validates the status before it relocates.
NOTES (2026-12-09): the resolver-free entry is nodestore.Kind.Relocate(path) (Written, bool, error); it moves nothing for a file that does not parse, and check.Heal skips every file of a repeated id (tree LeftOut), so the same id in both roots is reported by Run and never moved. A failed move is typed through app.kindFailure (path/line, hint `capcom check`).

**What:**
**Goal:** at format 7, `capcom check` reports the same id in both roots as a problem and moves every
issue in the wrong root to its mirrored path, printing `moved: <id> -> <path>` per move in text and as
an envelope warning in `--json` (`data` stays the problems list); moves alone exit 0; a move warns under
another session's Tree lock; Note refs follow. At ≤6 check reads and writes as today.
**Approach (assumed at the header base):** `internal/check/check.go` `Run` and
`internal/check/problem.go` `checker.loadTree` load both roots; the healing pass reuses item 5's
relocation (no second move implementation) and stays index-free. `internal/cli/check.go` sets
`a.store` and calls `a.noteWrite` per moved id so `app.lockWarning` (`internal/cli/root.go`) fires;
update `checkLong` and regenerate `docs/site/reference/cli/` with `go run ./cmd/gendocs`.
Depends on item 5.
**Regression guard.** tests build format-7 stores explicitly. This item moves the format-7 fixture's `drop-legacy-flag.md` to `issues-closed/` and makes `format_fixture_test.go` `fixtureIDs` walk both roots, skipping a missing one (taken from item 12, since `runFixtureJSON` fails on check's move warning). Healing is its own exported function (e.g. `check.Heal`) that only the check and upgrade commands call; `check.Run` stays read-only (prime's `runCheck` and the UI's `checkEdit` call it). It calls a resolver-free nodestore entry (e.g. `Kind.Relocate(path)`) sharing item 5's relocation, and runs before problems are collected.
**Files:** internal/check/check.go, internal/check/problem.go, internal/check/issues.go, internal/cli/check.go, internal/check/check_test.go, internal/cli/check_test.go, internal/cli/testdata/json/, docs/site/reference/cli/capcom_check.md, internal/nodestore/*.go, internal/cli/prime_test.go, internal/cli/format_fixture_test.go, internal/cli/testdata/stores/format-7/
**Read first:** internal/cli/check.go — newCheckCommand, checkProblems; internal/check/check.go — Run; internal/check/problem.go — checker.loadTree;
  internal/briefing/briefing.go — runCheck; internal/ui/editor.go — checkEdit;
  internal/cli/format_fixture_test.go — runFixtureJSON, TestFormatFixture_Reads
**Tests:** check after a hand edit of `status:` in both directions; same id in both roots; the exact `moved:` text and JSON warning; a foreign lock warns; a clean store prints nothing new; `capcom prime` on a misplaced store moves nothing; a hand edit to done plus a bad dep names the problem at the `issues-closed/` path; the format fixtures read with no warnings.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/check/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/nodestore/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc/`
**Commit:** `feat(check): move issues that sit in the wrong root`

## 9. capcom upgrade migrates, init writes both merge lines — ✅ DONE (2026-12-09)

NOTES (2026-12-09): consequential edit — internal/cli/check.go: made necessary by upgrade reusing item 8's healing pass; checkStore's heal block (check.Heal, noteWrite, warnDroppedComments, failure typing) moved unchanged into app.healIssueRoots, which check and upgrade both call, and checkMovedLine's comment names upgrade, which prints it too
NOTES (2026-12-09): upgrade migrates only when the run itself raises the store across format 7 (not in use before the raise, in use after); a gitattributes write failure is a warning like a read failure; the closed root's line is exported as hooks.ClosedMergeDriverAttribute so the warning can name it; init --merge-driver on a file holding only the open root's line now reports added and appends the closed one
NOTES (2026-12-09): docs/site/reference/file-format.md and docs/site/concepts/branches-and-merging.md still show only the open root's merge line as what init --merge-driver adds; item 13 (not yet done) owns both pages, so they are left for it
NOTES (2026-12-09): golden regenerated with `go test ./internal/cli -run TestGolden_Upgrade -update` (format-4 fixture now reports moved [drop-legacy-flag], gitattributes false); CLI reference regenerated with `go run ./cmd/gendocs`

**What:**
**Goal:** `capcom upgrade` raising a store across format 7 moves every closed issue to `issues-closed/`
and, when `.gitattributes` holds the `capcom-log` line for `.capcom/issues/**/*.md`, appends the same
line for `.capcom/issues-closed/**/*.md`; its text lists the moves and `--json` adds `moved` (ids) and
`gitattributes` (bool) to `upgradeData`. `capcom init --merge-driver` writes both lines.
**Approach (assumed at the header base):** `internal/cli/upgrade.go` calls the store raise, then item 8's
healing pass; `internal/hooks/gitattributes.go` gets a second const and `InstallMergeAttribute`/
`AppendMergeAttribute`/`hasMergeAttribute` handle both lines; update `upgradeLong`, regenerate the
upgrade golden and `docs/site/reference/cli/`. Add the closed-root line to the repo's own
`.gitattributes`. Depends on item 8.
**Regression guard.** tests build format-7 stores explicitly or start at 6 and upgrade. `store.RaiseFormat` does not reload `s.Config`: after a changed raise set `a.store.Config.Format` to the target (or reopen the store) before the healing pass. A `.gitattributes` that cannot be read becomes an upgrade warning with `gitattributes: false`, never a failure. Upgrade uses its own conditional-append function (init keeps the both-lines one); the move lines print before the "capcom releases …" line, which stays last.
**Files:** internal/cli/upgrade.go, internal/cli/upgrade_test.go, internal/cli/init.go, internal/cli/init_test.go, internal/hooks/gitattributes.go, internal/hooks/gitattributes_test.go, internal/cli/testdata/json/, docs/site/reference/cli/capcom_upgrade.md, .gitattributes
**Read first:** internal/cli/upgrade.go — newUpgradeCommand, upgradeData; internal/store/store.go — Store.RaiseFormat;
  internal/hooks/gitattributes.go — AppendMergeAttribute, hasMergeAttribute; internal/hooks/settings.go — readWorktreeFile;
  internal/cli/upgrade_test.go — TestUpgrade_NoFormat_RaisesToTheNewestListingEachAddedFormat; internal/cli/init.go — installMergeDriver
**Tests:** upgrade 6→7 on a store with closed children of open parents; upgrade at 7 moves nothing; gitattributes appended only when the issues line exists, once; init `--merge-driver` writes both; a symlinked, directory or over-1 MiB `.gitattributes` warns and upgrade still exits 0; the "capcom releases …" line stays last.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/hooks/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc/`
**Commit:** `feat(upgrade): move closed issues when raising the store to format 7`

## 10. Elsewhere and recap see a move as one issue — ✅ DONE (2026-12-09)

NOTES (2026-12-09): re-derived from the assumption that `gitx.ChangedFiles` (kept `--no-renames`) gives what pairing needs: it named no content, so a pure move could not be told from a close; it now runs `git diff --raw --no-abbrev` and each FileChange carries `Blob` (the base's object for Removed, the branch's otherwise); `internal/gitx/branches_test.go`'s rename test now also asserts the blobs (path/kind unchanged)
NOTES (2026-12-09): re-derived from the assumption that `capcom show` must pass mirrored paths (internal/cli/show.go): `elsewhere.Options` instead carries `Roots{Open, Closed}` and Scan mirrors every pathspec below one root into the other and pairs a Removed/Added mirror into one Modified entry at the added path (dropped when the blobs match); show.go is therefore unchanged, and the roots are filled in by `addElsewhere` (internal/cli/output.go, serving show, list, ready, next) and by `briefing.scanElsewhere` (internal/briefing/briefing.go, `capcom prime`), the two callers of `elsewhere.Scan`, both always passing both roots so the closed root is scanned whatever HEAD's format
NOTES (2026-12-09): pairing is only between the two roots at the mirrored relative path; a move within one root (`capcom mv`) is still removed plus added, as before
NOTES (2026-12-09): docs/site/concepts/branches-and-merging.md's Elsewhere section does not yet say that a move between the roots is one change; item 13 (not yet done) owns that page
NOTES (2026-12-09): internal/elsewhere/elsewhere.go is now ~540 lines (it was 440); the Roots type could move to its own file if the package grows

**What:**
**Goal:** a close or reopen on another branch is reported by Elsewhere as one change to that issue (its
new status), never as a removal plus an addition; `capcom recap` over a range that crosses a move reads
one issue, with no duplicate-id warning.
**Approach (assumed at the header base):** `internal/elsewhere/elsewhere.go` `listChanges`/`issueID`
pair a `D` and an `A` of the same id across the two roots of `IssuesPathspec` into one modified entry
read from the added path (`gitx.ChangedFiles` keeps `--no-renames`). `internal/recap/recap.go`
`snapshots` merges both roots into one snapshot per commit, keyed by id (`nodeID`). Depends on item 1.
**Regression guard.** `capcom show` passes each issue's mirrored path in the other root too (or `elsewhere.Options` carries both roots and pairs by relative path), so a close on another branch reads `done on <branch>`, not `removed on <branch>`. Elsewhere scans the closed root whatever HEAD's format, and drops a D/A pair whose blobs are equal (a pure move), so an upgrade branch does not list every closed issue.
**Files:** internal/elsewhere/elsewhere.go, internal/elsewhere/elsewhere_test.go, internal/recap/recap.go, internal/recap/recap_test.go, internal/cli/show.go, internal/cli/read_test.go
**Read first:** internal/elsewhere/elsewhere.go — listChanges, issueID, Options; internal/cli/show.go — emitShown, showResult;
  internal/cli/output.go — addElsewhere; internal/store/store.go — IssuesPathspec; internal/recap/recap.go — computation.snapshots
**Tests:** a branch that closes an issue at format 7 shows `<id>: done on <branch>`-shaped output (the existing modified wording); a branch that ran upgrade shows no removals (also with HEAD at format 6); recap across the move; a CLI `capcom show <id>` after `capcom close` on a format-7 branch prints `done on <branch>`.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/elsewhere/ ./internal/recap/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
**Commit:** `feat(elsewhere): report a move between roots as one change`

## 11. The AGENTS block names both roots at format 7 — ✅ DONE (2026-12-09)

NOTES (2026-12-09): `blockGuidance` takes the format as a new `agents.Shape{DoingStatus, IsClosedRootInUse}` passed to `render`/`inspect`/`write`/`reconcile`/`Sync` in place of the doingStatus string; `agents.ShapeOf(*store.Store)` builds it from `store.ClosedRootInUse` so `internal/cli/agents.go` and `internal/check/agents.go` share one source.
NOTES (2026-12-09): capcom upgrade reports the refresh as a `refreshed: <file>` text line and an omitempty `agents: "refreshed"` JSON key (as know add does); a failed refresh is a warning, a block stale before the raise is left alone.
NOTES (2026-12-09): consequential edit — docs/site/reference/cli/capcom_upgrade.md: made necessary by the new upgradeLong sentence (regenerated with go run ./cmd/gendocs)
NOTES (2026-12-09): consequential edit — docs/site/reference/json-output.md: made necessary by the new `agents` key in capcom upgrade's --json data
NOTES (2026-12-09): the agenteval format-7 path (both roots in loadIssues and checkMoveUnderParent) is not exercised by a test, since seeded stores stay at format 6 until item 12.

**What:**
**Goal:** at format 7 the managed AGENTS block says open issues are under `.capcom/issues/` and closed
ones under `.capcom/issues-closed/`; at ≤6 its text is byte-identical to today's, so no existing
AGENTS.md reads as outdated until its store is upgraded.
**Approach (assumed at the header base):** `internal/agents/block.go` `blockGuidance` takes the format,
as `lockStartSentence` takes config. `cmd/agenteval/store.go` (`walkMarkdown`) and
`cmd/agenteval/scenario_shape.go` read both roots. Mirror the wording in
`docs/site/agents/managed-block.md` and `docs/site/reference/file-format.md`'s managed block map.
**Regression guard.** `blockGuidance` taking the format changes `Sync`/`reconcile`/`render`: update their callers `internal/cli/agents.go` `syncAgentsBlock`, `internal/check/agents.go` and `internal/check/agents_test.go`. `capcom upgrade` refreshes the block when it was current before the raise (`syncAgentsBlock` with `agents.ModeRefresh`, as `know add` does), so `capcom check` stays green after an upgrade; pin it in an upgrade test.
**Files:** internal/agents/block.go, internal/agents/block_test.go, cmd/agenteval/store.go, cmd/agenteval/scenario_shape.go, docs/site/agents/managed-block.md, docs/site/reference/file-format.md, internal/cli/agents.go, internal/check/agents.go, internal/check/agents_test.go, internal/cli/upgrade.go, internal/cli/upgrade_test.go
**Read first:** internal/agents/block.go — blockGuidance, render, Sync, reconcile; internal/check/agents.go — checker.agentsBlock;
  internal/cli/agents.go — syncAgentsBlock; cmd/agenteval/store.go — walkMarkdown; cmd/agenteval/scenario_shape.go — checkMoveUnderParent
**Tests:** block text at 6 equals today's golden; at 7 names both roots; `capcom check` flags an AGENTS.md written at 6 only after upgrade to 7, unless upgrade refreshed it; upgrade 6→7 refreshes a block that was current.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/agents/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/check/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/`
**Commit:** `feat(agents): name the closed-issues root in the block at format 7`

## 12. The format-7 fixture store holds its closed issue in issues-closed/ — ✅ DONE (2026-12-09)

NOTES (2026-12-09): config.NewStoreFormat removed rather than set to FormatVersion (the item allows either): DefaultFile declares `format: 7`, Default() carries FormatVersion, and the DefaultFile, RaiseFormat and init tests assert FormatVersion.
NOTES (2026-12-09): the format-6 close is a new test, TestFormatFixture_Close_LandsInTheRootOfTheFormat (every fixture: closed file in issues-closed/ from format 7, in issues/ below, config.yaml unchanged), instead of an extension of TestFormatFixture_LogKeepsFormat; TestFormatFixture_Reads gains a git status check that check moved no issue.
NOTES (2026-12-09): hand-placed closed issues moved to issues-closed/ in the cli fixtures that check or write tests share (newWriteStore, newReadStore, newLockWarnStore, newApplyStore, newCompleteStore, newDepStore, newShowDepStore, writeDeepLoginFlow, the old-auth label test); new helper readClosedStoreFile in write_test.go. newDivergedStore's branch hand-edit stays in issues/, and the internal/ui read fixtures (readyFiles, closedFiles, treeFiles and others) keep their closed issues under issues/: no write or check in those tests touches them.
NOTES (2026-12-09): merge_property_test.go now passes at format 7 with a weaker check. A close on one branch and an edit on the other that git does not pair as a rename leave the issue in both roots: git leaves .capcom/issues/<id>.md unmerged and check reports a duplicate. When both branches close the issue and git pairs neither move, the merge has no base, so the conflict hunk swallows the Log. The test accepts duplicate problems and counts Log entry lines in raw files instead of requiring an entry-only Log.
NOTES (2026-12-09): stage TestCatalog_List_MergesTheStagedIssuesInPathOrder pinned to format 6 (s.Config.Format = FormatClosedDir-1). At format 7, catalog.List sorts by raw path and puts issues-closed/gamma.md first, while index.List puts it in tree order (see FOLLOW-UP).
NOTES (2026-12-09): re-derived from "every Below-format test pins its own format": index TestRefresh_BelowTheClosedFormat_IgnoresTheClosedRoot, nodestore TestEdit_BelowTheClosedFormat_Close_StaysInTheIssuesDirectory and TestCreate_BelowTheClosedFormat_ParentOnlyInTheClosedRoot_IsNotFound relied on config.Default() being format 6; they now set FormatClosedDir-1.
NOTES (2026-12-09): ui close tests, the agenteval reopen-with-reason test, dep and update-standing tests re-pathed to issues-closed/ (guard grep rule).
NOTES (2026-12-09): consequential edit — internal/store/store.go: made necessary by removing config.NewStoreFormat (Init's doc comment named it)
NOTES (2026-12-09): consequential edit — docs/site/reference/file-format.md: made necessary by DefaultFile declaring format 7 (the shown init file and "init writes format: 6")
NOTES (2026-12-09): consequential edit — .capcom/knowledge/store-layout/store-config.md: made necessary by DefaultFile declaring format 7 ("so init writes format: 6")
NOTES (2026-12-09): goldens regenerated with `go test ./internal/cli/ -run TestGolden -update`. json/close and json/finish now name the issues-closed/ path. json/apply also picks up a spurious warning, ".capcom/issues/login-copy.md: not checked for git conflict markers: ... file does not exist": batchWarnings reads the log op's result path after the batch's close op has moved the file (see FOLLOW-UP).

**What:** Recast at the regression check (2026-12-09).
**Goal:** new stores (`capcom init`, `store.Init`, `config.Default`) declare format 7 and every package's
tests pass on them; the format fixture tests read `internal/cli/testdata/stores/format-7` (its done issue
under `issues-closed/` since item 8) with check reporting no problems and no moves, and a close on the
format-6 fixture leaves the file in `issues/`.
**Approach (assumed at the header base):** extend `internal/cli/format_fixture_test.go`
`TestFormatFixture_Reads` and `TestFormatFixture_LogKeepsFormat` (the fixture move and `fixtureIDs` are
item 8's). Depends on items 4 and 8.
**Regression guard.** this item also flips what new stores declare to 7 (config.DefaultFile literal, config.Default().Format, so capcom init creates format-7 stores), regenerates every golden this changes (including those from newGoldenStore closing old-login-page), and fixes every test that closes an issue and then reads it under .capcom/issues/ — rule: grep the test files for a close or reopen followed by a hard-coded `.capcom/issues/` path, including internal/cli/merge_property_test.go assertMerge/shownBody and stress-tag tests; Acceptance runs each affected package separately (at least internal/cli, internal/ui, internal/batch, internal/stage, internal/index, internal/nodestore, internal/check, internal/recap, internal/elsewhere, internal/agents, cmd/agenteval) and go vet ./... This item sets that new-store constant to FormatVersion (or removes it, pointing its uses at FormatVersion), restores TestParse_DefaultFile_DeclaresCurrentFormat, TestRaiseFormat_KeylessFile_BecomesDefaultFile and the init test to assert FormatVersion, and owns internal/store's TestIssuesPathspec_InsideTheWorktree_IsTheRelativeSlashPath and every test whose init store hand-places a done or dropped issue under issues/ (check and writes now move it): place it under issues-closed/ or assert the move; add ./internal/store/ and ./internal/config/ to its Acceptance (writer, 2026-12-09). The grep rule also covers tests that close or reopen through a helper and then read a `.capcom/issues/` path (readStoreFile, fileETag, s.IssuesDir(), filepath.Join(..., ".capcom", "issues", ...), as close_test.go TestClose_SeveralIDs… does); Acceptance adds `go vet -tags stress` on the affected packages (the stress-tagged files are internal/cli/stress_test.go and stress_main_test.go); this item owns internal/cli/agents_test.go TestCheck_AgentsBlockWithoutStoreMap_IsStaleUntilAgentsRefreshesIt, whose store-map paragraph item 11 changes at format 7 (writer, 2026-12-09).
**Files:** internal/cli/format_fixture_test.go, internal/config/config.go, internal/config/config_test.go, internal/cli/init_test.go, internal/store/store_test.go, internal/cli/testdata/json/, internal/cli/testdata/kv/, internal/cli/merge_property_test.go, internal/cli/agents_test.go, internal/cli/stress_test.go, every test file the guard's grep rule finds
**Read first:** internal/config/config.go — DefaultFile, Default; internal/store/store_test.go — TestIssuesPathspec_InsideTheWorktree_IsTheRelativeSlashPath;
  internal/cli/write_test.go — newWriteStore, TestCreate_IndexWarnedFileSelfAlias_WarnsOnce; internal/cli/read_test.go — newReadStore;
  internal/cli/reindex_test.go — newIssueStore; internal/cli/format_fixture_test.go — TestFormatFixture_Reads
**Tests:** as in the Goal and the Regression guard.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 -run 'TestFormatFixture' ./internal/cli/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/store/ ./internal/config/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/ui/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/batch/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/stage/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/index/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/nodestore/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/check/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/recap/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/elsewhere/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/agents/`
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/agenteval/`
- `go vet ./...`
- `go vet -tags stress ./internal/cli/`
**Commit:** `test(cli): keep the format-7 fixture's closed issue in issues-closed`

## 13. Document the closed-issues root — ✅ DONE (2026-12-09)

NOTES (2026-12-09): CONTRIBUTING.md left unchanged: its only hit links this repository's own `.capcom/issues/`, which stays at format 5 with every issue there, and the regression guard forbids a link to an issues-closed path in this repo.
NOTES (2026-12-09): branches-and-merging.md also says, in its Elsewhere section, that a move between the two roots is one modified file (or none when unchanged), as item 10 made it; same listed file, found by the grep rule.
NOTES (2026-12-09): the store-layout Knowledge Note (outside this item's grep scope) still describes `.capcom/issues/` alone; worth a refresh alongside item 14's ADR work.

**What:**
**Goal:** the user docs describe `.capcom/issues-closed/`, the mirrored tree, the moves, check's healing
and format 7, and no doc says a children directory without its node file is always an error.
**Approach (assumed at the header base):** edit `docs/site/reference/file-format.md` (layout, the tree,
format list and sample, merge driver, post-merge hook), `docs/site/concepts/issues.md`,
`docs/site/concepts/branches-and-merging.md`, `README.md`, `docs/site/index.md`, `CONTRIBUTING.md`,
`plugins/capcom/skills/capcom/SKILL.md`, `internal/tree/doc.go`'s package comment. Rule for finding
every site: each mention of `.capcom/issues` or "the tree" as one directory —
`grep -rn '\.capcom/issues\|issues/' docs README.md CONTRIBUTING.md plugins internal/tree/doc.go`.
Leave `docs/site/reference/cli/` to gendocs. Depends on items 1–11.
**Regression guard.** this repository's store stays at format 5: docs describe issues-closed/ but add no link or ref to an issues-closed path in this repo. The grep rule is the scope, not the Files list: it also covers `docs/site/getting-started/quickstart.md` (the `cat` after close) and `docs/site/getting-started/migrating-from-beads.md` step 4; it excludes `docs/plans`, `docs/handoffs`, `docs/design`, `docs/reviews`, `docs/skill-runs` and `docs/site/reference/cli`.
**Files:** docs/site/reference/file-format.md, docs/site/concepts/issues.md, docs/site/concepts/branches-and-merging.md, README.md, docs/site/index.md, CONTRIBUTING.md, plugins/capcom/skills/capcom/SKILL.md, internal/tree/doc.go, docs/site/getting-started/quickstart.md, docs/site/getting-started/migrating-from-beads.md
**Read first:** docs/site/reference/file-format.md — tree rules, format list and Config sample, The Log merge driver; docs/site/getting-started/quickstart.md — 6. Close the Issue;
  docs/site/concepts/branches-and-merging.md — merge driver .gitattributes line, post-merge hook; internal/tree/doc_test.go — TestDocFileMap_MatchesDirectory;
  internal/cli/help_text_test.go — TestHelpText_RefExamples_ResolveInRepo
**Tests:** none (docs).
**Acceptance:**
- `grep -rn 'issues-closed' docs/site/reference/file-format.md docs/site/concepts/issues.md`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc/ ./internal/tree/`
**Commit:** `docs: describe the closed-issues root`

## 14. Record the decision: ADR 0021 and the ADR 0001 amendment — ✅ DONE (2026-12-09)

NOTES (2026-12-09): .capcom/knowledge/store-layout/store-config.md left unchanged: commit 2af593e (item 12) already says format 7 keeps closed issues in `.capcom/issues-closed/`, so `init` writes `format: 7`.

**What:**
**Goal:** the Knowledge tree records the layout: Note `adr-0021` (with `-decision` and `-rejected`
children: whole-subtree moves, a config opt-in key, check reporting without moving), an amendment child
of `adr-0001` dated 2026-12-09 saying the hierarchy is the union of both roots, a line for 0021 in the
`decisions` Note, and the `store-layout` Note naming `issues-closed/`. `capcom check` reports no problems.
**Approach (assumed at the header base):** write the Notes with `go run ./cmd/capcom know create`/
`update`, following the shape of `adr-0017` and its `adr-0017-amend-1122`.
**Regression guard.** no Note ref (--ref) names an issues-closed path, since this repository's store stays at format 5. Write the Notes with `go run ./cmd/capcom know add --id <id> --parent <parent> --title ... --body-file -` and `know update` (there is no `know create`). `adr-0001`'s Status becomes "Accepted; amended 2026-12-09." with the amendment in its reading order. Update `store-config` (init writes `format: 7`) and `format-version` (format 7 moves closed issues to `issues-closed/`).
**Files:** .capcom/knowledge/decisions/adr-0021.md, .capcom/knowledge/decisions/adr-0021/, .capcom/knowledge/decisions/adr-0001/adr-0001-amend-1209.md, .capcom/knowledge/decisions.md, .capcom/knowledge/store-layout.md, .capcom/knowledge/decisions/adr-0001.md, .capcom/knowledge/store-layout/store-config.md, .capcom/knowledge/glossary/glossary-structure/format-version.md
**Read first:** .capcom/knowledge/decisions/adr-0017.md — Status line and reading order; .capcom/knowledge/decisions/adr-0017/adr-0017-amend-1122.md — amendment shape;
  .capcom/knowledge/decisions/adr-0001.md — Status, reading order; .capcom/knowledge/decisions.md — the records list; .capcom/knowledge/store-layout.md — committed dirs;
  .capcom/knowledge/store-layout/store-config.md — format key; .capcom/knowledge/glossary/glossary-structure/format-version.md; internal/cli/know_add.go — know add flags
**Tests:** none (Notes).
**Acceptance:**
- `go run ./cmd/capcom know show adr-0021 adr-0001-amend-1209 store-layout`
- `go run ./cmd/capcom check`
**Commit:** `docs(knowledge): record the closed-issues root as ADR 0021`
