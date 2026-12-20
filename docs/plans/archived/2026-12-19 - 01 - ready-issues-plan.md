# Plan: fix the ready issues before the next release

**Goal:** All seven ready issues are fixed and closed: seeded Notes are never downgraded, the UI shows a foreign-lock warning and whole board messages, `board open --listen` prints usable addresses, and the docs match.
**Date:** 2026-12-19
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** 4068ae7

**Sources:** the issue files under `.capcom/issues/`; Notes `adr-0020-decision`, `adr-0013`, `adr-0015-decision`, `adr-0026-decision`; `docs/test-checklists/2026-12-19 - 00 - since-v0.19.5.md`

**Ratified design calls (owner, 2026-12-19; the last three are defaults shown to the owner, who did not object):**
- **Seed age:** the binary embeds the hash of every text ever shipped; an unedited Note with an unknown hash counts as newer.
- **Lock warning:** the write report starts with the warning and goes ahead of the lock text until the next key press, then returns to its old place at the end.
- **Listen address:** a board on an unspecified address prints `<this-host>` as its host, plus a line saying what to put there.
- **Tab argument:** a tab opened by argument is remembered.
- **Listen JSON:** `--json` keeps the bound address in `address`; the hint about the host goes in `warnings`.
- **Board wrap:** the Board tab wraps at words and breaks a word only when it is wider than the pane.
- **Web tab:** a tab given to `capcom ui --web` is remembered too, since browser sessions share the same state file.

**Standing requirements:**
- skills: coding-standards
- Test one package at a time with `GOMEMLIMIT=2GiB`; never two test commands at once, never `./...` with `-race`.
- After a help text change run `go run ./cmd/gendocs`.
- Board text is untrusted: every rendering escapes it through `internal/termsafe`.
- A deviation from item text leaves a dated NOTES line under the item.

**Out of scope:**
- Binaries already released: they will still downgrade a newer Note.
- Invisible Unicode format characters in board text (U+202E, U+200B). The issue mentions them, but its acceptance does not ask for them.
- The eight manual tests of the checklist; T-07, T-17, T-19 and T-20 are best run after this plan.
- Any version bump or release.

**Regression check (2026-12-19, 4068ae7):**
- 1: recast; yields to `adr-0020-decision` (no Go file names a Note); also builds the test seam item 2 uses; round 2: guard folded (the seam is exported, `LoadFS` unchanged)
- 3: recast; amends ADR 0013 "Always visible" with a short exception (owner's call); round 2: guard folded (wider grep), the closeout rewrites the existing CHANGELOG entry
- 4: recast; the top line stays on top after a resize, rows over the limit are hard-wrapped, widths from `Measure`; round 2: guards folded (a mode report follows the resize rule; a message's header stays one row)
- 5: recast; the flush replaces only `tab`; supersedes for this case "Write only on quit" in `adr-0015-rejected`; round 2: guards folded (start state of the tests; the save reads the file again, amending "reads the file once" in `adr-0015-decision`)
- 2, 6, 7, 8: guard folded (2: the seam comes from item 1)
- Items 3, 4 and 5 share `internal/ui/model.go` and one test package: run them in sequence.

## 1. seed: embed the hash of every text ever shipped — ✅ DONE (2026-12-19)

**What:**
Recast at the regression check (2026-12-19).
**Goal:** `internal/seed` can say whether a hash is a text capcom has shipped for a given Note id, and a test fails when a Note of the embedded set has a text that is not on the list.
**Approach (assumed at the header base):** add `internal/seed/known-texts.txt`, embedded, one `<id> <hash>` per line, and have `Load` put it in `Set`. Fill it with `Hash` of every version of every file under `internal/seed/notes` in git history, the current ones included. A malformed line fails `Load`, naming the file and line. No behaviour changes yet. `internal/seed/doc.go` says that changing a Note's text means adding a line and never removing one.
**Regression guard.** Yields to `adr-0020-decision`: no Go file, tests included, names a Note's id, title or text, so there is no Go test on the `baseline-untrusted-text` hash. The list has 14 lines: the 12 current texts plus `baseline 5a0e74ef41a0` and `baseline-untrusted-text 01cf850e5b29`. `doc.go` and `adr-0020-decision.md` say that a new or changed Note file also needs its line in `known-texts.txt`, and that a line stays when its file is deleted. This item also builds the test seam item 2 needs: a test can build a `Set` with its own known hashes, since `known-texts.txt` holds hashes and no earlier texts. The seam is an exported function in a non-test file of `internal/seed` that takes the made-up files and their known hashes, so `internal/cli` and `internal/check` tests can call it; `LoadFS` keeps its signature and its refusal of non-.md files.
**Files:** internal/seed/known-texts.txt; internal/seed/seed.go; internal/seed/mark.go; internal/seed/doc.go; internal/seed/seed_test.go; internal/seed/mark_test.go; .capcom/knowledge/decisions/adr-0020/adr-0020-decision.md
**Read first:** internal/seed/seed.go — embeddedNotes, Load, LoadFS, Set; internal/seed/mark.go — Hash, comparableText, Set.State; internal/seed/doc.go — package comment; internal/seed/seed_test.go — madeUpFiles, TestLoad_EmbeddedSet_EveryNoteHasTitleAndBody, TestLoadFS_BrokenSet_FailsNamingTheFile; internal/seed/mark_test.go — loadMadeUpSet; internal/cli/know_seed_test.go — loadMadeUpSeed, runSeedCLI; .capcom/knowledge/decisions/adr-0020/adr-0020-decision.md — "The base set is markdown files embedded in the binary"
**Tests:** every Note of the set is listed; the failure prints the line to add; a malformed line fails; a made-up `Set` built through the seam answers for its own known hashes.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/seed`; `GOMEMLIMIT=2GiB go vet ./internal/cli ./internal/check`; `grep -qx 'baseline 5a0e74ef41a0' internal/seed/known-texts.txt`; `grep -qx 'baseline-untrusted-text 01cf850e5b29' internal/seed/known-texts.txt`
**Commit:** `feat(seed): list the hash of every Note text capcom has shipped`

## 2. seed: never replace a newer Note with older text — ✅ DONE (2026-12-19)

Depends on item 1.

**What:**
**Goal:** An unedited seeded Note whose text this binary does not know is left as it is by `capcom know seed`, with and without `--update`, and reported as `skipped (newer)`. `capcom check` gives no warning for it. A Note holding a known earlier text is still `outdated` and still updated.
**Approach (assumed at the header base):** add the state `Newer` to `Set.State`: the Note's own seed-text hash matches its text, but that hash is not listed for its id. `seedOutcome` maps it to `skipped (newer)`; `SeedWarnings` warns only on `Outdated`. The version in the Label is not compared, so a release and a source build with the same number are told apart too. State this in the command's help, the manual and `adr-0020-decision`.
**Regression guard.** Build every outdated fixture on a made-up set with known hashes, through item 1's seam (`runSeedCLI` in `internal/cli`); `check.SeedWarnings` takes the `Set`, passed from `app.seedSet()` in `internal/cli/check.go`. Move every user of `outdateSeededNote`, `earlierText` and `earlierSeededNote` (grep for the three names) to it, the two retired cases of `TestSeedWarnings_NoOutdatedNote_WarnsOfNothing` and `TestKnowSeed_UpdateOfARetiredOutdatedNote_LeavesItAsItIs` included.
Every sentence that defines outdated, or what `--update` replaces, gains the known-text condition; find them with `grep -rniE 'outdated|still (the|what|as it was)' internal/seed internal/check internal/cli docs/site .capcom/knowledge`, then run gendocs.
**Files:** internal/seed/mark.go; internal/seed/mark_test.go; internal/seed/doc.go; internal/cli/know_seed.go; internal/cli/know_seed_test.go; internal/check/seed_test.go; docs/site/concepts/knowledge.md; docs/site/reference/json-output.md; docs/site/reference/cli/capcom_know_seed.md; .capcom/knowledge/decisions/adr-0020/adr-0020-decision.md; internal/check/seed.go; internal/cli/check.go; internal/cli/check_test.go; docs/site/reference/file-format.md; docs/site/reference/cli/capcom_check.md; .capcom/knowledge/decisions/adr-0020.md
**Read first:** internal/seed/mark.go — State, Set.State, seededHashes; internal/cli/know_seed.go — seedOutcome, knowSeedLong, newKnowSeedCommand, seedSet; internal/check/seed.go — SeedWarnings; internal/cli/check.go — checkStore; internal/cli/know_seed_test.go — outdateSeededNote, seedChildren, runSeedCLI, loadMadeUpSeed; internal/cli/check_test.go — outdatedSeedStore; internal/check/seed_test.go — childOf, earlierText, runSeedWarnings; internal/seed/mark_test.go — earlierSeededNote, TestSet_State_TellsSameOutdatedAndDiffersApart
**Tests:** newer text under a newer version and under the same version: kept, `skipped (newer)`, no check warning; known older text: updated; edited text: still `differs`. Existing tests that invent an "earlier" text use a made-up set that knows its hash, the retired cases included.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/seed`, then `./internal/check`, `./internal/cli -run 'Seed|Check'`, `./internal/clidoc`
**Closes:** seed-update-downgrades
**Commit:** `fix(seed): keep a seeded Note that holds a newer text`

## 3. ui: put the foreign-lock warning where it can be read — ✅ DONE (2026-12-19)

NOTES (2026-12-19): `board.go`, `prompt.go`, `statuspick.go` and `board_test.go` are not in the item's Files: every place that set `writeNotice` now calls `withReport`, which also marks the report as new, and the refused-post test sits with the other board tests.
NOTES (2026-12-19): every text in `writeNotice` leads until the next key press, refusals such as the read-only notice included, since they share the field; only writes and edits that landed carry the lock warning.

**What:**
Recast at the regression check (2026-12-19).
**Goal:** At 80 and 120 columns, after a write or an `e` edit that landed under another session's lock, the status bar shows `under another session's lock` until the next key press, also with a 40-character issue id.
**Approach (assumed at the header base):** until the next key press `statusBar` draws `writeNotice` ahead of the lock text, with `flash` ahead of it; then the report returns to its old place at the end. The other notices keep their order. The suffix formats in `write.go` become formats around the report: `under another session's lock: <report> (<purpose>)` and `despite an unreadable lock record: <report>`, used by the key writes and the editor alike. A board refusal gains the same place. Every comment, test name and doc line that says the warning ends the report or gives the bar's order changes with it; find them with `grep -rniE "suffix|ends (its|the) (notice|check report)|first notice|written (under|despite)|report of the last write|always shows" internal/ui docs/design/tui.md docs/site`.
**Regression guard.** The write report starts with the warning and goes ahead of the lock text until the next key press, then returns to its old place at the end; a poll or tick alone does not move it. This amends ADR 0013 "Always visible": `adr-0013-decision` gains one sentence for this short exception, and `terminal-ui.md` and `docs/design/tui.md` say the same. Draw `flash` ahead of `writeNotice`, so `TestClipboard_CopyNotice_LeadsTheNotices` stays as it is. Drop the leading ` · ` expectation in `write_close_test.go`.
The Unreleased section of CHANGELOG.md already announces the `<notice>; written under…` wording this item replaces before any release. The item's sidecar CHANGELOG text says that the closeout rewrites that existing entry and adds no second one.
**Files:** internal/ui/statusbar.go; internal/ui/write.go; internal/ui/editor.go; internal/ui/statusbar_test.go; internal/ui/foreign_write_test.go; internal/ui/editor_test.go; docs/site/getting-started/terminal-ui.md; internal/ui/write_close_test.go; internal/ui/model.go; docs/design/tui.md; .capcom/knowledge/decisions/adr-0013/adr-0013-decision.md
**Read first:** internal/ui/statusbar.go — statusBar, paintedLock; internal/ui/write.go — heldLockSuffixFormat, lockSuffix, pendingWrite.land, applyWritten, withRefreshFailure; internal/ui/editor.go — landedSuffix, checkEdit, applyChecked; internal/ui/board.go — applyBoardPosted; internal/ui/model.go — update (tea.KeyPressMsg), writeNotice; internal/ui/foreign_write_test.go — foreignSessions, TestForeignWrite_ConflictRerun_KeepsTheSuffix; internal/ui/write_close_test.go — submitPrompt, TestWriteClose_C_ClosesAsCloseDoes; internal/ui/clipboard_test.go — TestClipboard_CopyNotice_LeadsTheNotices
**Tests:** render the bar at 80 and 120 columns with a foreign lock, a landed write and a long id; the same for the editor, an unreadable record and a refused post; with no report the bar is unchanged; a key press returns the report to its old place, and a poll or tick alone does not move it; the "no warning after n" tests in `foreign_write_test.go` and `editor_test.go` assert the absence of `under another session's lock`.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/ui`
**Closes:** ui-lock-warning-cut
**Commit:** `fix(ui): show the foreign-lock warning first in the status bar`

## 4. ui: show whole message lines on the Board tab — ✅ DONE (2026-12-20)

NOTES (2026-12-19): rows are wrapped by `wrapWords` in `board.go`, not by `Measure.Wrap` plus `Measure.Hardwrap`: `Measure.Wrap` also breaks at every hyphen (`--json` would part from its dashes), against the ratified "breaks a word only when it is wider than the pane", and `Hardwrap` can return a row over the limit for keycap emoji once mode 2027 is on. Widths still come from `m.markdownTheme.Measure`, and no row is wider than the limit.
NOTES (2026-12-19): `internal/ui/scrollbar.go` is not in the item's Files: `squareRow` now cuts a row only when it is too wide in the painter's measure, because `Measure.Truncate` first tests the width in the grapheme measure and cut full rows holding emoji such as a warning sign, hiding a character. The function is shared by every pane.
NOTES (2026-12-19): a pane under 20 columns wraps the text at 14 columns and cuts the rows, so a size not known yet never makes a row per character.
NOTES (2026-12-19): consequential edit — docs/design/tui.md: made necessary by the wrapping in internal/ui/board.go
NOTES (2026-12-20): the user approved adding `internal/ui/scrollbar.go` (`squareRow`) to this item's scope; the path was added to item 4's **Files:** line in the plan document, the one plan edit allowed here. No code was changed.

**What:**
Recast at the regression check (2026-12-19).
**Goal:** Every character of a board message's text can be read on the Board tab at any pane width of 20 columns or more, each row of text starts with `  | `, and a TAB shows as space.
**Approach (assumed at the header base):** `messageLines` takes the width from `boardWidth`, escapes a line, expands its TABs, then wraps it at words with the prefix on every row. Widths come from the painter's `m.markdownTheme.Measure`, not `ansi.StringWidth`, so it does not share `terminalRows` in `internal/cli`, which counts wider on purpose. The wrapped rows are kept in the model and rebuilt only when the messages, the width or the measure change: a board holds up to 1000 messages of 64 KiB. `lastBoardOffset` counts wrapped rows; a view at the bottom stays there after a resize.
**Regression guard.** On a width change the message and text line on the pane's top row stays on top; "at the bottom" is read before the size changes, and a view at the bottom stays there. Every wrapped row still over the limit is hard-wrapped, as `wrapText` in the markdown package does for the same upstream defect. Widths come from `m.markdownTheme.Measure`, and a `tea.ModeReportMsg` that changes it rebuilds the rows under the same rule as a resize: "at the bottom" is read before the rebuild and the view stays there, otherwise the top row's message line stays on top. The header `#<seq> <from> <hh:mm>` stays one row, cut as today.
**Files:** internal/ui/board.go; internal/ui/model.go; internal/ui/board_test.go; docs/site/getting-started/terminal-ui.md; internal/ui/scrollbar.go
**Read first:** internal/ui/board.go — boardLines, messageLines, lastBoardOffset, scrollBoard, followBoard, applyBoard, applyBoardHistory; internal/ui/model.go — update (tea.WindowSizeMsg, tea.ModeReportMsg), relayout; internal/ui/scrollbar.go — scrolledPaneRows, squareRow; internal/ui/markdown/wrap.go — wrapText, expandTabs; internal/ui/markdown/width.go — Measure, Observe; internal/termsafe/termsafe.go — Escape; internal/ui/board_test.go — boardModel, boardMessage, stubBoard, TestBoardTab_ManyMessages_FollowTheNewestUnlessScrolledUp
**Tests:** a line wider than the pane; a word wider than the pane; a run of 200 hyphens after a word; a TAB; wide characters; a padded forged header; an escape sequence; a resize at the bottom stays there; a resize while scrolled up keeps the same message line on top; a `tea.ModeReportMsg` that changes the measure, and with it the row count, rebuilds the rows, and a view at the bottom stays there while a scrolled one keeps its top line; the same rows reused when nothing changed.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/ui`
**Closes:** board-tab-long-lines
**Commit:** `fix(ui): wrap long message lines and show TABs on the Board tab`

## 5. ui: remember a tab opened by argument — ✅ DONE (2026-12-20)

NOTES (2026-12-20): when the state file cannot be read at quit, the save of the given tab leaves the file as it is and its error goes unreported, as for every failed save at quit.
NOTES (2026-12-20): consequential edit — internal/ui/ui.go: made necessary by the save of the given tab in internal/ui/uistate.go (the doc comment of Run lists what quitting writes)
NOTES (2026-12-20): consequential edit — docs/design/tui.md: made necessary by the save of the given tab in internal/ui/uistate.go (it lists what quitting saves)

**What:**
Recast at the regression check (2026-12-19).
**Goal:** After `capcom ui <tab>` and `q`, plain `capcom ui` opens on that tab, and each tab's stored selection is kept.
**Approach (assumed at the header base):** when `Options.IsTabGiven` names a tab other than the stored one, the model starts with a save pending, so `flushWorktreeState` writes it on quit. Nothing is written at start, as `adr-0015-decision` requires. A tab whose first read has not arrived keeps its stored id. The manual already promises this; `adr-0015-decision` gains one sentence.
**Regression guard.** When only the tab given as an argument is pending, the flush loads the state file again and replaces only `tab`; the full snapshot is written only after a selection change of this session. The new sentence in `adr-0015-decision` says that a tab given as an argument is saved on quit only and that a killed terminal loses it, superseding for this case the "Write only on quit" rejection in `adr-0015-rejected`. It also says that this save reads the file again and replaces only `tab`, superseding for this case "It reads the file once, when it starts" in `adr-0015-decision`; `file-format.md` says the same.
**Files:** internal/ui/model.go; internal/ui/uistate.go; internal/ui/uistate_test.go; .capcom/knowledge/decisions/adr-0015/adr-0015-decision.md; docs/site/reference/file-format.md
**Read first:** internal/ui/uistate.go — worktreeTracking, worktreeStateSaver, worktreeSnapshot, trackWorktreeState, applySelectionSave, flushWorktreeState; internal/ui/model.go — newModel, openedTab, loadWorktreeState; internal/ui/ui.go — Run; internal/userconfig/worktree_state.go — LoadWorktreeState, SaveWorktreeState; internal/uiweb/session.go — runProgram; internal/ui/uistate_test.go — startWithWorktreeState, readWorktreeState, captureSaveTicks, TestWorktreeState_QuitWithAPendingSelection_FlushWritesIt
**Tests:** open by argument and quit, for each tab including Board; quit before the first read keeps the stored ids; two models on one state file: the flush of the one opened by argument keeps the selection the other saved; the per-tab test and the two-model test start from a stored state whose tab differs from the argument and whose ids match what the start selects, since otherwise the first reads leave a full save pending; a start with no argument, on a stored state whose tab and ids match what the start selects, leaves the file's bytes unchanged after the flush.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/ui`
**Closes:** ui-tab-argument-forgotten
**Commit:** `fix(ui): remember a tab opened by argument`

## 6. board: print addresses another machine can use — ✅ DONE (2026-12-20)

**What:**
**Goal:** `capcom board open` on an unspecified address (`0.0.0.0`, `[::]`, or no host) prints `<this-host>` as the host in the `board:` and `join:` lines, with a warning that says to put this machine's name or address there. The `ssh -L` line always names a target the board listens on.
**Approach (assumed at the header base):** `emitBoard` derives all of it from `instance.Addr`, so a second `open`, which prints the live board, says the same. `tunnelLine` takes the target host: the bound address when one was given, else `127.0.0.1`; `capcom ui --web` output does not change. The join record, the server record and the `--json` `address` keep the bound address, which works on this machine. The manual says the warnings go to stdout.
**Regression guard.** For a board on a non-loopback address the ssh line ends with the address to join through the tunnel, `http://127.0.0.1:<port>/?t=<token>`; the wording stays as it is for a loopback board and for `capcom ui --web`. Build the ssh target with `net.JoinHostPort`, so IPv6 keeps its brackets.
The warning fits text and `--json` output: the board listens on every address; use this machine's name or address as the host from another machine, 127.0.0.1 on this one. `file-format.md` says the host's join record keeps the bound address, which `capcom prime` prints too.
`awaitLiveBoard` accepts the printed `<this-host>` form, and `withFakeServeBoard` takes the `Instance` (or the text builder is tested directly), so no test needs a host with IPv6.
**Files:** internal/cli/board.go; internal/cli/uiweb.go; internal/cli/board_test.go; internal/cli/board_e2e_test.go; docs/site/concepts/boards.md; docs/site/reference/cli/capcom_board_open.md; internal/cli/golden_test.go; docs/site/reference/file-format.md
**Read first:** internal/cli/board.go — emitBoard, runBoardOpen, listenWarnings, boardOpenLong; internal/cli/uiweb.go — tunnelLine, webTunnelLine, emitWebUI; internal/websrv/record.go — Instance.URL; internal/websrv/call.go — ParseAddress; internal/cli/board_test.go — withFakeServeBoard, fakeBoardOutput, TestBoardOpen_Listen_WarnsOfPlainHTTP, TestBoardOpen_JSON_PrintsOneEnvelopeAndTheExitLineOnStderr; internal/cli/board_e2e_test.go — startBoardOpen, awaitLiveBoard; docs/site/concepts/boards.md — "Another machine"
**Tests:** a real server on `0.0.0.0:0`: the printed address with `<this-host>` replaced by `127.0.0.1` joins; a specific address, IPv6 included (`ssh -L P:[::1]:P`), appears in the ssh line; the ssh line ends with the 127.0.0.1 address for a non-loopback board and keeps its wording for a loopback one; second open; `--json`; default output unchanged.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli -run 'Board|Web'`, then `./internal/clidoc`
**Closes:** board-listen-addresses
**Commit:** `fix(board): print a usable address and ssh target for --listen`

## 7. lock: retry removing a Lock token file on Windows — ✅ DONE (2026-12-20)

**What:**
**Goal:** Removing a Lock token file goes through `nodefile.RemoveFile`, so a release on Windows survives another capcom reading the file at that moment.
**Approach (assumed at the header base):** `removeFile` in `internal/lock/token.go` calls `nodefile.RemoveFile`. It is the only removal in `internal/lock`; check that again, and leave removals in other packages alone.
**Regression guard.** The Linux test run and the Windows vet both pass with `os.Remove` left in place, so Acceptance also greps for the change itself.
**Files:** internal/lock/token.go; internal/lock/token_windows_test.go
**Read first:** internal/lock/token.go — removeFile, removeTokenFiles, removeAllTokenFiles; internal/lock/lock.go — Locks.remove, Release, Break; internal/nodefile/remove_windows.go — RemoveFile; internal/nodefile/rename_windows.go — heldOpenBackoff, isHeldOpen; internal/nodefile/atomic_windows_test.go — openReader, TestRemoveFile_ReaderHoldsFile_RetriesUntilItCloses; internal/lock/token_test.go — TestRelease_DeletesOnlyTheReleasedTokensFiles; internal/lock/lock_test.go — openTest, mustAcquire
**Tests:** Windows only: a token file held open for a moment is removed by a release. It runs in CI, not on this machine.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/lock`; `GOOS=windows go vet ./internal/lock`; `grep -rn 'os\.Remove(' internal/lock --include=*.go --exclude=*_test.go` prints nothing; `grep -n 'nodefile.RemoveFile' internal/lock/token.go` prints the call
**Closes:** lock-token-remove-windows
**Commit:** `fix(lock): retry removing a token file another process reads on Windows`

## 8. docs: catch up with the board and the web UI — ✅ DONE (2026-12-20)

**What:**
**Goal:** `docs/design/websrv.md` says the server is built; `json-output.md` lists `capcom board` among the command groups that refuse `--json`; the briefing line in `llms.txt` names the web UI and the board, as `docs/site/agents/briefing.md` already does.
**Approach (assumed at the header base):** text edits only. The changelog part of the issue is already done (`4068ae7`).
**Regression guard.** In `llms.txt` the lines of `briefing.md`, `terminal-ui.md`, `boards.md` and `compatibility.md` are set to their page's `description`; the README, CLI reference and CHANGELOG lines differ on purpose and stay. `docs/site/agents/briefing.md` is only the source and needs no edit.
**Files:** docs/design/websrv.md; docs/site/reference/json-output.md; llms.txt
**Read first:** docs/design/websrv.md — Status line; docs/site/reference/json-output.md — opening paragraph on command groups; llms.txt — briefing.md, terminal-ui.md, boards.md, compatibility.md lines; docs/site/agents/briefing.md — description; internal/cli/root.go — withSubcommandDispatch; internal/cli/cli_test.go — "does not support --json" test
**Tests:** none new.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc`; `grep -c 'not built' docs/design/websrv.md` prints 0; ``tr '\n' ' ' < docs/site/reference/json-output.md | grep -o '(`capcom`,[^)]*)' | grep 'capcom board'``; `grep 'agents/briefing.md' llms.txt | grep 'web UI' | grep board`
**Closes:** board-docs-gaps
**Commit:** `docs: name the board and the web UI where they were missing`
