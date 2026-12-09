# Pre-release fixes: closed-issues-dir follow-ups

**Goal:** Close the three follow-ups the closed-issues-dir plan left open before the next release:
a missing eval-harness test, an apply warning that names a path the batch moved away from, and a
relocation that skips Notes and leaves directories without saying so.
**Date:** 2026-12-09
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** 9ecfb7b
**Closes:** apply-moved-warning-indirect (closed as unreachable at the base: no apply op rewrites a file other than its own target and the only sync hook is on Notes, which never move)

**Sources:**
- `.capcom/issues/agenteval-both-roots-test.md`, `.capcom/issues/apply-moved-warning-indirect.md`,
  `.capcom/issues/relocation-silent-skips.md` (each issue's `## Acceptance` is binding)
- Notes `adr-0021-decision`, `adr-0001-amend-1209`, `coding-conventions`, `cli-test-harness`, `agent-eval`

**Ratified design calls:**
- **Unchecked-Note warning:** reuses `capcom mv`'s wording, `<note>: refs not checked for <id>: <reason>` (`unreadWarning`), with `unwalkedDirReason` when the Knowledge directory itself could not be walked. (Airic, 2026-12-09)
- **Left-directory warning:** `<dir>: emptied directory not removed: <error>`, dir relative to the working tree root; only for a directory that was empty and failed to be removed — one still holding an entry stays silent, as today. (Airic, 2026-12-09)
- **apply-moved-warning-indirect:** dropped as unreachable at the base: no apply op rewrites a file other than its own target and the only sync hook is on Notes, which never move; the plan closes the issue with that reason. (Airic, 2026-12-09)

**Standing requirements:**
- skills: coding-standards
- A user-visible change gets a CHANGELOG entry under `## [Unreleased]` (in the item's sidecar).
- Tests on the Pi: one package at a time, `GOMEMLIMIT=2GiB`, never `./...` with `-race`.
- CLI tests go through `runCLI` and are never parallel (Note `cli-test-harness`).

**Out of scope:**
- The rollback paths of `Kind.relocate` (a failed write) — their directory cleanup stays silent.
- Overlay plan cleanup warnings (`*tree.CleanupError`) — already reported by Apply.
- Any change to `capcom mv`'s own unchecked-Note warnings.
- Any change to how `app.batchWarnings` (internal/cli/apply.go) maps dropped-comments paths:
  `warnDroppedCommentsAt` keeps today's per-result `movedTo` mapping, renamed with the rest (item 3).

**Regression check (2026-12-09, 9ecfb7b):**
- 1: guard folded
- former 2 (apply-moved-warning-indirect): dropped by decision — closed as unreachable; items 3 and 4 renumbered 2 and 3
- 2 (was 3): guard folded (decision: Overlay deferral never recorded, emptiness by `k.fsys.ReadDir`, error via `k.relativeText`)
- 3 (was 4): guard folded (decision: CHANGELOG notes one warning per moved issue)

## 1. Test agenteval's move-under-parent check across both issue roots — ✅ DONE (2026-12-09)

**What:** Test-only. Cover `checkMoveUnderParent` (cmd/agenteval/scenario_shape.go) reading both
roots: it passes when invoice-pdf was moved under billing and closed, so the file sits at
`.capcom/issues-closed/billing/invoice-pdf.md`; it fails with `invoice-pdf.md still exists` when a
copy of invoice-pdf is left at the top level of `.capcom/issues/` and when one is left at the top
level of `.capcom/issues-closed/`. Extend `TestMoveUnderParentScenario_JudgesWhatTheAgentLeft`
with a case scripting `mv invoice-pdf --parent billing` then `close invoice-pdf`, and extend
`TestMoveUnderParentScenario_AFileLeftAtTheTopFails` into a table over both roots.
**Regression guard.** Script the close as `{"close", "invoice-pdf", "--reason", "<text>"}` (a bare close is a usage
error the fake agent ignores, leaving the file in `.capcom/issues/`); cutting `findInRoots` to `roots[0]` must turn
that case red. In the issues-closed row, remove `.capcom/issues/invoice-pdf.md` after copying it below billing and
`MkdirAll` `.capcom/issues-closed` (the seed never creates it); pin each row's want to its root's path:
`.capcom/issues/invoice-pdf.md still exists` and `.capcom/issues-closed/invoice-pdf.md still exists`.
**Closes:** agenteval-both-roots-test
**Files:** cmd/agenteval/scenarios_test.go
**Read first:** cmd/agenteval/scenario_shape.go — checkMoveUnderParent, findInRoots; cmd/agenteval/scenarios_test.go —
TestMoveUnderParentScenario_JudgesWhatTheAgentLeft, TestMoveUnderParentScenario_AFileLeftAtTheTopFails, seedScenario;
cmd/agenteval/main_test.go — runScriptedCall; internal/store/store.go — IssueRoots, IssuesClosedDir
**Tests:** the two tests above; the close case scripts `--reason` and goes red with `findInRoots` cut to the first
root; each table row pins the `still exists` path of its own root.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 -run 'TestMoveUnderParentScenario' ./cmd/agenteval/`
- `go vet ./cmd/agenteval/`
**Commit:** `test(agenteval): cover move-under-parent across both issue roots`

## 2. A relocation records the Notes it could not check and the directories it left — ✅ DONE (2026-12-09)

NOTES (2026-12-09): the Overlay-staged close of a sole child is tested in internal/stage/staged_test.go (TestStaged_CloseOfASoleChild_NamesNoLeftDirectory), not closed_root_test.go: internal/stage imports internal/nodestore, so nodestore's internal tests cannot import stage; closed_root_test.go covers the deferral with an FS double whose RemoveEmptyDir wraps nodefile.ErrRemovalDeferred.

NOTES (2026-12-09): new API for item 3: Effects.UncheckedNotes (type NoteSkips, Paths()) and Effects.LeftDirs (type DirsLeft, Dirs() []LeftDir{Path, Reason}); Reason is k.relativeText(err.Error()) on one line. The sentinel is nodefile.ErrRemovalDeferred, wrapped by stage's errDirOnDisk (its message now reads "removal deferred: a directory on disk is removed only when the staged writes land").

NOTES (2026-12-09): a directory whose removal failed and that the Kind's FS cannot list is not reported (guard (b): record only when the listing shows no entry); the rollback calls of removeEmptiedDirs ignore its result, as planned.

NOTES (2026-12-09): no CHANGELOG entry for this item: nothing user-visible changes until item 3 renders the warnings.

**What:** First half of relocation-silent-skips (the CLI half is item 3): `Kind.relocate`
(internal/nodestore/edit.go) discards the unread Notes `planRefRewrites` returns, and
`removeEmptiedDirs` swallows a failed removal.
**Regression guard.** (a) A `RemoveEmptyDir` failure wrapping the `stage.Overlay`'s deferral of a disk directory
(export the sentinel, or have it wrap a nodefile sentinel such as `nodefile.ErrRemovalDeferred`) is a deferral, never
recorded. (b) After a failed `RemoveEmptyDir`, list the directory through the Kind's FS (`k.fsys.ReadDir`) and record
only when it lists no entry, as stage/plan.go `removeEmptiedDirs` does; never match an errno. (c) Record the error text
via `k.relativeText(err.Error())`, as `cleanupFailure` does, so no absolute path reaches the warning.
**Goal:** a `nodestore.Written` from a write that relocated a node (an `Edit` crossing roots, and
`Kind.Relocate`) carries in its `Effects` the Note files whose Refs could not be checked (the
Knowledge directory when it could not be walked) and each emptied directory that could not be
removed with the error, both relative to the working tree root; `Effects` stays comparable with `==`.
**Approach (assumed at the header base):** keep `planRefRewrites`'s second result in `relocate`;
make `removeEmptiedDirs` return the directory it failed on and the error when the directory held
no entry (a directory still holding an entry stops the walk silently, as today); add two `Effects`
fields in the newline-joined string shape `CommentDrops` uses (the left-directory field also keeps
each error's text). `relocate` returns them up through `Edit` and `Relocate` onto `Written.Effects`.
The rollback calls of `removeEmptiedDirs` ignore the new result.
**Files:** internal/nodestore/edit.go, internal/nodestore/kind.go, internal/nodestore/closed_root_test.go, internal/stage/overlay.go (and the internal/nodefile file holding the sentinel, when it lives there)
**Read first:** internal/nodestore/edit.go — relocate, removeEmptiedDirs; internal/nodestore/kind.go — Effects;
internal/nodestore/refs.go — planRefRewrites; internal/stage/overlay.go — Overlay.RemoveEmptyDir, errDirOnDisk;
internal/stage/plan.go — removeEmptiedDirs; internal/nodestore/remove.go — cleanupFailure
**Tests:** in closed_root_test.go: a close whose relocation meets a Note that does not parse
reports it; a relocation whose emptied directory cannot be removed (an FS double whose
`RemoveEmptyDir` fails on an empty directory) reports the directory and error; a directory still
holding a sibling is not reported; an Overlay-staged close of a sole child records no left directory.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/nodestore/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/stage/`
- `go vet ./internal/nodestore/`
**Commit:** `fix(nodestore): report the Notes a relocation could not check and the directories it left`

## 3. Commands that relocate an issue warn of unchecked Notes and left directories — ✅ DONE (2026-12-09)

NOTES (2026-12-09): warnEffects/warnEffectsAt take the node id as a new first argument (the Effects carry none); every call site passes its Written/Moved/Removed ID. The Knowledge-directory test moved into a shared unreadNoteReason helper in node_verbs.go, now used by both movedUnreadWarnings and warnEffectsAt, so the unwalked-directory rule is not copied.

NOTES (2026-12-09): docs/site/reference/file-format.md (Closed issues) now names both warnings; a doc update for the user-visible change, not in the item's Files list.

NOTES (2026-12-09): apply's close op was smoke-tested by hand (an unparseable Note gives the refs-not-checked warning) rather than with a new test in apply_test.go, which the item's Files does not list.

**What:** Second half of relocation-silent-skips. Depends on item 2.
**Regression guard.** Its CHANGELOG sidecar entry notes that `capcom upgrade` or `capcom check` moving several issues
past one unreadable Note warns once per moved issue.
**Goal:** `capcom close`, `finish`, `reopen`, a `close` op of `capcom apply`, `capcom check` and
`capcom upgrade` warn once per Note a relocation could not check, as
`<note>: refs not checked for <id>: <reason>` (`unreadWarning`; `unwalkedDirReason` for the
Knowledge directory), and once per emptied directory it could not remove, as
`<dir>: emptied directory not removed: <error>`; text and `--json` envelope warnings alike.
**Approach (assumed at the header base):** extend `app.warnDroppedComments` /
`warnDroppedCommentsAt` (internal/cli/node_edit.go) into one function rendering every `Effects`
warning, renamed to match (e.g. `warnEffects`), so every call site (node_edit.go, node_verbs.go,
check.go, apply.go) gets the new warnings; reuse `unreadWarning` from node_verbs.go, never a copy.
In apply.go, `warnDroppedCommentsAt` keeps today's per-result `movedTo` mapping, renamed with the rest.
Add the left-directory format beside `droppedCommentsWarning`. The id in the unchecked-Note warning
is the relocated issue's id (`Written.ID`).
**Closes:** relocation-silent-skips
**Files:** internal/cli/node_edit.go, internal/cli/node_verbs.go, internal/cli/check.go, internal/cli/apply.go, internal/cli/close_test.go, internal/cli/check_test.go
**Read first:** internal/cli/node_edit.go — warnDroppedComments, warnDroppedCommentsAt, droppedCommentsWarning;
internal/cli/node_verbs.go — unreadWarning, unwalkedDirReason, movedUnreadWarnings; internal/cli/check.go —
healIssueRoots; internal/cli/apply.go — batchWarnings
**Tests:** `capcom close` of an issue with a Note that does not parse in the Knowledge tree prints
the exact unchecked-Note warning; `capcom check` healing a misplaced issue prints it too; the
left-directory warning is covered at the CLI with a directory made unremovable (skip on Windows
and as root where permissions do not bite).
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 -run 'Close|Check|Reopen|Finish|Apply' ./internal/cli/`
- `go vet ./internal/cli/`
**Commit:** `fix(cli): warn of the Notes and directories an issue's relocation left unchecked`
