# Plan: board follow-ups — name clash, unread on join, a Board tab in capcom ui

**Goal:** Two sessions that default to the same name can no longer silently merge into one board participant, `board join` names its unread backlog, and `capcom ui` and ui-web show a joined or hosted board on a fifth tab and let the user post to it as `user`.
**Date:** 2026-12-19
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** e988538

**Regression check (2026-12-19, e988538):**
- 1: guard folded (supersedes the package rule in internal/board/doc.go:5-8)
- 2: recast (writer's decision: empty key at the cli caller, record cursor as ack on join); guard folded
- 3: guard folded (supersedes the unreleased board-join line, CHANGELOG.md:15)
- 4: guard folded (writer's decision: unread matches the next read; restart rejoin pin named)
- 5: guard folded (writer's decision on the unread wording; know add, json-output unconditional)
- 6: guard folded
- 7: guard folded
- 8: recast (writer's decision: CLI side of the tab name, inert keys and clicks on Board); guard folded
- 9: guard folded
- 10: guard folded (supersedes the --allow-writes "write to issues" text in internal/cli/uiweb.go:69, internal/uiweb/routes.go:21, internal/cli/ui.go:47)
- 11: guard folded
- 2: guard folded (re-check: the join ack is the stored cursor only for a record at the same address)
- 8: guard folded (re-check: no id completion after `ui board`, `v` and the layout button inert on Board, no userconfig change)

**Sources (authoritative, in this order):**
- `.capcom/issues/board-name-collision.md`, `.capcom/issues/board-join-unread.md`, `.capcom/issues/board-ui.md`
- `.capcom/knowledge/decisions/adr-0026/adr-0026-decision.md`; `.capcom/knowledge/decisions/adr-0015/`
- `docs/design/websrv.md` ("Invariants", idle rule)

**Ratified design calls:**
- **Name clash:** a join carries a session key derived from the hostname and the absolute worktree root; a name already on the board under another non-empty key is refused (409, names `--as`); the same key resumes, also after `leave` or a restart (owner, 2026-12-19).
- **Key scope:** only `join` (and `open`'s own join) checks the key; `post`, `read` and `wait` stay implicit joins by name; an empty key on either side resumes as before (owner, 2026-12-19).
- **Unread line:** `board join` text prints `unread: <n>` after the participants line when n > 0 (issue text, 2026-12-19).
- **Placement:** a fifth tab `Board`, key `5`, always in the tab bar; with no join record it says how to open or join one (owner, 2026-12-19).
- **History:** the view shows every message on the board through a new `GET /history?after=<seq>` route that joins nobody and moves no read position (owner, 2026-12-19).
- **Idle:** a history request does not count as activity for the board's quiet timeout (owner, 2026-12-19).
- **Post key:** `p` on the Board tab opens a one-line prompt and posts as `user`; refused in a read-only (ui-web without `--allow-writes`) session (owner, 2026-12-19).

**Standing requirements:**
- skills: coding-standards
- Tests one package at a time with `GOMEMLIMIT=2GiB`; never `./...` with `-race`.
- After a command, flag or help text change run `go run ./cmd/gendocs`; commit only the pages the item changes.
- Board message text is untrusted: every rendering escapes it (`internal/termsafe`).
- A deviation from item text leaves a dated NOTES line under the item.

**Out of scope:**
- `ui-editor-lock-suffix` (not board-related).
- Authenticating names; per-participant tokens; TLS.
- A Board-tab unread count while the tab is not shown (it would need a network call).
- Any change to `capcom prime`.

## 1. board: a keyed join refuses a name held by another session — ✅ DONE (2026-12-19)

**What:**
**Goal:** `board.(*Board).Join(name, key string)` resumes a known name when its stored key is empty, the given key is empty, or both match; refuses with a new `board.ErrNameTaken` when both are non-empty and differ; a new name stores its key; a name first created by an implicit join (post, read, wait) adopts the key of its first keyed join.
**Approach (assumed at the header base):** in `internal/board/board.go` add a `keys map[string]string` beside `positions`, set in `Join` after `admitLocked`; `ErrNameTaken`'s message names the name and says another session holds it. `Post`, `Unread`, `Wait` and `poll` are unchanged. Update the two callers to compile with an empty key: `handleJoin` in `internal/boardlink/routes.go` and `runBoardOpen` in `internal/cli/board.go` (item 2 and 3 pass the real key).
**Regression guard.** The package rule in `internal/board/doc.go:5-8` ("a known name resumes with its read position kept") is superseded: restate it there — a keyed join under a name held under another non-empty key is refused; an empty key on either side resumes.
**Files:** internal/board/board.go; internal/board/board_test.go; internal/board/doc.go; internal/boardlink/routes.go; internal/cli/board.go
**Read first:** internal/board/board.go — Board.Join, admitLocked, joinLocked, positions; internal/boardlink/routes.go — handleJoin;
internal/cli/board.go — runBoardOpen (hosted.Join); internal/board/board_test.go — every b.Join call site (~15); internal/board/doc.go — package rule
**Tests:** table test in `board_test.go`: new name; same key resumes with position kept; different key refused and changes nothing; empty stored or given key resumes; implicit post-join then keyed join adopts.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/board/`
- `go build ./... && GOMEMLIMIT=2GiB go test -count=1 ./internal/boardlink/`
**Commit:** `feat(board): refuse a join under a name another session holds`

## 2. boardlink: the session key on the wire and in the session — ✅ DONE (2026-12-19)

NOTES (2026-12-19): `(*Client).Join` takes both a `key` and an `ack` argument (`Join(ctx, name, key string, ack uint64)`), because the regression guard has the join send the stored cursor as ack; the cli test caller passes `"", 0`. handleJoin parses the ack before `b.Join`, so a malformed ack is refused and a refused join applies no ack.
NOTES (2026-12-19): `SessionKey` runs the root through `filepath.Abs` (keeping it as given if that fails) so the hashed root is always absolute, as the Goal states; the key is never written to the join record.

**What:** Recast at the regression check (2026-12-19).
**Goal:** `boardlink.SessionKey(worktreeRoot string) string` returns a stable key (first 16 hex digits of SHA-256 over the hostname, a NUL and the absolute worktree root; the root alone when the hostname is unreadable); `POST /join` carries it as `key`; a name-taken refusal travels as a new code `name_taken` (409) and comes back from the client as a `*RefusalError` with that code; `(*Session).Join` takes the key and sends it.
**Approach (assumed at the header base):** add `paramKey` and `CodeNameTaken` in `routes.go`, map `board.ErrNameTaken` in `refusal`, pass `request.Query.Get(paramKey)` to `b.Join` in `handleJoin`; `(*Client).Join` in `client.go` gains a `key` argument; `(*Session).Join` in `session.go` gains one and passes it. The key is never written to the join record (it is recomputed each time).
**Regression guard.** so the tree builds after this item, it also updates the internal/cli caller of Session.Join (runBoardJoin in internal/cli/board_messages.go) to pass an empty key, as item 1 does for its callers; add that file to Files. Also (Session).Join sends the name's stored record cursor as the ack parameter on POST /join, and handleJoin applies that ack (b.Unread(name, ack)) before counting, so the join reply's unread equals what a following read returns on a rejoin; test it with a rejoin after a read whose ack the board has not yet applied. The cli test caller of `(*Client).Join` (`internal/cli/board_messages_test.go:79`) passes `""` too. `internal/boardlink/doc.go` documents `POST /join?name=&key=&ack=` and "409 full, participants or name_taken"; the `RefusalError` comment in `client.go` names `CodeNameTaken`. Re-check: the join sends `Names[name].Cursor` as ack only when `ReadRecord` finds a record whose `Address` equals the join's address, and 0 otherwise; `handleJoin` keeps `b.Join(name, key)` ahead of `b.Unread(name, ack)`, so a refused join moves no read position.
**Depends on item 1.**
**Files:** internal/boardlink/routes.go; internal/boardlink/client.go; internal/boardlink/session.go; internal/boardlink/doc.go; internal/boardlink/wire_test.go; internal/boardlink/session_test.go; internal/cli/board_messages.go; internal/cli/board_messages_test.go
**Read first:** internal/boardlink/session.go — Session.Join, save; internal/boardlink/routes.go — handleJoin, parseAck; internal/boardlink/client.go — Client.Join, RefusalError;
internal/boardlink/session_test.go — TestSessionJoin_OtherAddress_ReplacesTheRecord; internal/cli/board_messages.go — runBoardJoin
**Tests:** `SessionKey` is stable for one root and differs for two roots with the same base name; over `serveBoard`, two joins under one name with different keys: the second fails with `CodeNameTaken`; the same key resumes; a rejoin after a read whose ack the board has not yet applied: the join reply's unread equals what the following read returns; a join at another address after a read sends ack 0.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/boardlink/`
- `go build ./... && go vet ./internal/cli/`
**Commit:** `feat(boardlink): send a session key on join and carry name-taken refusals`

## 3. cli: join and open send the session key; a clash fails with a hint — ✅ DONE (2026-12-19)

NOTES (2026-12-19): the hint is `join under another name: capcom board join <address> --as <name>` (a boardNameTakenHint constant); the message is the board's refusal text, which names the name and says it "is held by another session", so the plan's example sentence is split across message and hint.
NOTES (2026-12-19): the --as help of open and join is one shared constant, boardAsUsage, now ending "; refused when another session holds it".
NOTES (2026-12-19): internal/cli/board_test.go (not in Files) gains a name-taken case in TestBoardFailure_TypesEachBoardError, the existing table test of boardFailure; internal/cli/board_messages_test.go (in Files) needed no change, item 2 already updated its caller.
NOTES (2026-12-19): the e2e test TestBoard_EndToEnd_NameClash checks the read position on a plain rejoin only; after `board leave` it checks that the join resumes silently. Pre-existing: leave removes the join record and with it the read cursor not yet sent as an ack, so after leave and join the last read batch comes back unread once.

**What:**
**Goal:** `capcom board join` and `capcom board open` join with `boardlink.SessionKey(a.store.WorktreeRoot)`; a name-taken refusal exits with `output.CodeConflict` and a hint naming `--as` (e.g. `the name capcom is in use by another session; join under another name with --as <name>`); rejoining from the same worktree, also after `board leave`, resumes silently; the `--as` flag help and `boardJoinLong`/`boardOpenLong` say a name held by another session is refused.
**Approach (assumed at the header base):** `runBoardJoin` in `internal/cli/board_messages.go` passes the key to `Session.Join`; `runBoardOpen` in `internal/cli/board.go` passes it to `hosted.Join`; `boardFailure` maps `CodeNameTaken` to conflict with the new hint. Regenerate the CLI reference.
**Regression guard.** The unreleased board-join line in `CHANGELOG.md:15` ("joining again under a name resumes it") is superseded: the item's CHANGELOG sidecar entry asks the closeout to amend that line instead of adding a contradicting one. The `boardFailure` comment in `internal/cli/board.go` names the name-taken conflict beside the refusal at the board's caps.
**Depends on item 2.**
**Files:** internal/cli/board_messages.go; internal/cli/board.go; internal/cli/board_messages_test.go; internal/cli/board_e2e_test.go; docs/site/reference/cli/capcom_board_join.md; docs/site/reference/cli/capcom_board_open.md
**Read first:** internal/cli/board_messages.go — runBoardJoin, boardJoinLong; internal/cli/board.go — runBoardOpen, boardFailure; internal/cli/board_e2e_test.go — TestBoard_EndToEnd_TwoRepositories;
internal/cli/init_test.go — outsideGitDir (no helper takes a chosen base name: git init at <outsideGitDir>/a/proj and /b/proj); internal/cli/board_test.go — TestBoardFailure_TypesEachBoardError;
internal/gitx/gitx.go — Discover (WorktreeRoot is EvalSymlinks-resolved, so the key is stable)
**Tests:** e2e: two repositories whose roots share a base name in different parent dirs, both `board join` without `--as` → the second exits non-zero with `conflict` and the `--as` hint on stderr; the first joining again prints no warning and keeps its read position; join after `leave` from the same worktree resumes.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 -run 'Board' ./internal/cli/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc/`
**Commit:** `fix(board): refuse a default name another session already joined under`

## 4. cli: board join prints its unread count — ✅ DONE (2026-12-19)

NOTES (2026-12-19): consequential edit — internal/cli/board_messages.go (boardJoinLong help text) and docs/site/reference/cli/capcom_board_join.md (regenerated with go run ./cmd/gendocs): made necessary by the new unread line, which the help text's "print the name joined under and the names on the board" no longer described.

**What:**
**Goal:** the text output of `capcom board join` prints `unread: <n>` as its last line whenever the join reply's unread count is above zero, and nothing extra at zero; `--json` is unchanged. Fixes the defect filed as `board-join-unread` (join hid the backlog, so the first `wait` looked like a reply).
**Approach (assumed at the header base):** add a `boardUnreadLine = "unread: %d\n"` constant beside `boardJoinedLine`/`boardParticipantsLine` in `internal/cli/board_messages.go`, written by `runBoardJoin` from `boardJoinData.Unread`.
**Regression guard.** the printed unread is the join reply's count, which after item 2 runs from the record cursor, so it matches what the next read returns; pin that with a rejoin test. The restart rejoin pin in `TestBoard_EndToEnd_TwoRepositories` (`internal/cli/board_e2e_test.go`, the `second join stdout` check) changes to `joined: peer\nparticipants: lead, peer, user\nunread: 1\n`; the zero-unread pins (the first join in that test, `board_messages_test.go:70,74`) stay byte-identical.
**Depends on item 3.**
**Files:** internal/cli/board_messages.go; internal/cli/board_messages_test.go; internal/cli/board_e2e_test.go
**Read first:** internal/cli/board_messages.go — runBoardJoin, boardJoinedLine, boardParticipantsLine, boardJoinData; internal/boardlink/routes.go — handleJoin;
internal/boardlink/session.go — Session.Join, receive; internal/cli/board_e2e_test.go — TestBoard_EndToEnd_TwoRepositories (restart rejoin)
**Tests:** pin the exact join text with one message posted before the join (`joined: …\nparticipants: …\nunread: 1\n`); the existing zero-unread pins stay byte-identical; the e2e restart rejoin pins `unread: 1`, and the following read prints only #5.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 -run 'Board' ./internal/cli/`
**Commit:** `fix(board): name the unread backlog when joining`

## 5. docs: name clash and unread on join — ✅ DONE (2026-12-19)

**What:**
**Goal:** `docs/site/concepts/boards.md` says that the same worktree rejoining resumes its name, that a join under a name another session holds is refused and how to pick another with `--as`, that a name new to a board starts with its whole history unread and `join` prints `unread: <n>`, and that `read` clears it before a `wait`; a new Note `adr-0026-amend-1219` under `.capcom/knowledge/decisions/adr-0026/` records the session-key rule and amends "A join under a name already on the board resumes"; `docs/site/reference/json-output.md` names the `name_taken` refusal if it lists board refusal codes.
**Approach (assumed at the header base):** edit the Join, Names and Leave sections of `boards.md`; write the Note with `capcom know add` in the shape of `adr-0015-amend-1026`.
**Regression guard.** boards.md states that join's unread count is what the next read returns, and that read clears it before a wait. Write the Note with `capcom know add --id adr-0026-amend-1219 --parent adr-0026 --title "ADR 0026 amendment of 2026-12-19: ..." --body-file -` (there is no `capcom know create`). The json-output edit is unconditional: the `### board` paragraph and the error-code table's `conflict` row of `docs/site/reference/json-output.md` also name a name held by another session (conflict, hint `--as`).
**Depends on item 4.**
**Closes:** board-name-collision; board-join-unread
**Files:** docs/site/concepts/boards.md; docs/site/reference/json-output.md; .capcom/knowledge/decisions/adr-0026/adr-0026-amend-1219.md
**Read first:** docs/site/concepts/boards.md — Join, Leave and Names sections; docs/site/reference/json-output.md — "### board" paragraph, error-code table conflict row;
.capcom/knowledge/decisions/adr-0026/adr-0026-decision.md — "Names are labels on one token" paragraph; .capcom/knowledge/decisions/adr-0015/adr-0015-amend-1026.md — amendment shape
**Tests:** none (docs).
**Acceptance:**
- `grep -n 'unread:' docs/site/concepts/boards.md && grep -n -- '--as' docs/site/concepts/boards.md`
- `capcom know show adr-0026-amend-1219 && capcom check`
**Commit:** `docs(board): describe the session key and the unread line on join`

## 6. websrv: a route whose requests are not activity — ✅ DONE (2026-12-19)

NOTES (2026-12-19): consequential edit — internal/websrv/lifecycle.go: made necessary by IsQuiet (the inFlight doc comment states what is counted; it now names the quiet-route exception)
NOTES (2026-12-19): IsQuiet also covers a Session route's sessions (an uncounted session has no finish, so countUntilHandlerReturns already leaves it alone); documented on Route.IsQuiet and in the design, not refused by validateRoutes
NOTES (2026-12-19): guard.answer now resolves the route before g.work.begin() and passes route/allowed into answerAuthenticated, so a quiet request is never begun-then-ended (which would bump settled and re-arm the clock)

**What:**
**Goal:** `websrv.Route` has a field `IsQuiet bool`; an authenticated request on a quiet route is answered as any other but does not hold off or re-arm the server's idle clock, so a server whose only traffic is quiet requests still ends with `Idle` after `Config.Idle`.
**Approach (assumed at the header base):** the guard's `work` counter (`guard.go`) is what `lifecycle.follow` watches; skip counting for a route with `IsQuiet`. State the rule in `docs/design/websrv.md` beside the idle invariant.
**Regression guard.** Every comment or doc line stating the idle rule names the quiet-route exception (`grep -n 'in flight' internal/websrv/*.go docs/design/websrv.md`), Serve's doc in `serve.go`, `doc.go` and the `Idle` reason in `config.go` among them; the design's Route block gains `IsQuiet`. Resolve the route right after the token guard and call `g.work.begin()` only for a route that is not quiet (a begin-then-end still bumps `settled` and re-arms the clock); 404, 405 and the `?t=` redirect stay counted, as `TestServe_AuthenticatedRequest_RestartsTheClock` pins.
**Files:** internal/websrv/config.go; internal/websrv/guard.go; internal/websrv/serve.go; internal/websrv/doc.go; internal/websrv/lifecycle_test.go; docs/design/websrv.md
**Read first:** internal/websrv/guard.go — guard.answer, guard.answerAuthenticated; internal/websrv/lifecycle.go — inFlight.begin, lifecycle.follow; internal/websrv/config.go — Route;
internal/websrv/serve.go — Serve (doc comment); internal/websrv/lifecycle_test.go — TestServe_AuthenticatedRequest_RestartsTheClock, assertExit
**Tests:** with the fake clock, a server receiving only quiet requests ends `Idle` on time; a normal request still re-arms it; 404, 405 and the `?t=` redirect stay counted.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/websrv/`
**Commit:** `feat(websrv): let a route serve requests that do not count as activity`

## 7. board and boardlink: a history read — ✅ DONE (2026-12-19)

NOTES (2026-12-19): consequential edit — docs/site/concepts/boards.md: made necessary by the idle wording change in internal/cli/board.go ("no request" became "no join, post, read or wait"; a history read is a request that does not count)
NOTES (2026-12-19): parseAck now delegates to a new parseSeq(query, param) shared with the history route's after; a malformed after is refused as invalid naming "after"
NOTES (2026-12-19): the unreleased CHANGELOG line for `capcom board open` (CHANGELOG.md:13) still says "after --idle ... with no request"; the closeout may want to align it with the new wording (not edited here: shared record)

**What:**
**Goal:** `board.(*Board).History(after uint64) ([]Message, error)` returns every message above `after` from every sender, oldest first, joining nobody and moving no position (`ErrClosed` after Close); `GET /history?after=<seq>` serves it on a quiet route as a `MessagesReply` capped like read (its `Unread` counts the messages left out); `(*Client).History` and `(*Session).History(ctx, after)` call it with the join record's address, never touching any name's cursor, and remove the record on `ErrGone` as other calls do.
**Approach (assumed at the header base):** `pathHistory`, `paramAfter` and `handleHistory` in `routes.go` with `IsQuiet: true`, reusing `fitReply`; `History` methods in `client.go` and `session.go` beside `Read`.
**Regression guard.** `capcom board open` names the activity as "no join, post, read or wait" in `boardOpenLong` and the `--idle` usage (`internal/cli/board.go`), then `go run ./cmd/gendocs` and commit `capcom_board_open.md`. The wire map in `internal/boardlink/doc.go` and the routes line of "Board specifics" in `docs/design/websrv.md` list `GET /history?after=` -> as GET /messages, joins nobody, moves no position, not activity.
**Depends on item 6.**
**Files:** internal/board/board.go; internal/board/board_test.go; internal/boardlink/routes.go; internal/boardlink/client.go; internal/boardlink/session.go; internal/boardlink/wire_test.go; internal/boardlink/session_test.go; internal/boardlink/doc.go; internal/cli/board.go; docs/site/reference/cli/capcom_board_open.md; docs/design/websrv.md
**Read first:** internal/board/board.go — Board.Unread, unseenLocked; internal/boardlink/routes.go — Routes, handleRead, fitReply; internal/boardlink/client.go — Client.Read;
internal/boardlink/session.go — Session.receive, Session.dropIfGone
**Tests:** history includes the caller-less view of own posts, leaves `Unread` for every name unchanged, pages by `after`; over `serveBoard`, a history request leaves the join record's cursors unchanged.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/board/ && GOMEMLIMIT=2GiB go test -count=1 ./internal/boardlink/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc/`
**Commit:** `feat(board): read a board's history without joining or moving a cursor`

## 8. ui: a Board tab, key 5, with its empty state — ✅ DONE (2026-12-19)

NOTES (2026-12-19): the Board tab takes keys deny-by-default in a new boardKey (?, Tab, the tab digits and the scroll keys act; everything else is inert) instead of a closedInertKeys-style list; it covers every key the guard names (enter, a, c, R, L, s, e, /, d, <, >, v, esc, h l and the arrows left/right) plus any other sidebar key
NOTES (2026-12-19): d is kept off the Board tab in model.update (depViewKey is skipped there) rather than in depview.go, so depview.go stays untouched
NOTES (2026-12-19): uistate.go needed no change: worktreeSnapshot stores m.tab.String() and the Board tab keeps no selection
NOTES (2026-12-19): the address is shown as host:port from websrv.ParseAddress (the form `board close` prints); an address that does not parse shows ParseAddress's error, which never names the token
NOTES (2026-12-19): the join record is read by a tea.Cmd (loadBoard) on every switch to the Board tab and in Init when the UI opens on it; it is not re-read on the poll tick
NOTES (2026-12-19): consequential edit — internal/uiweb/session_test.go: made necessary by the fifth tab label: at 80 columns the tab bar no longer fits the version label, so the row is no longer 80 wide and TestSession_EveryLineFeedReachesTheBrowserAfterACarriageReturn waited forever; it now resizes to 88x24 (still one pane at a time, label fits). Falls under the item's "update the tests a fifth tab turns red" (a floor)
NOTES (2026-12-19): user-visible side effect of the fifth tab: below about 86 columns the tab bar drops its version label (by the existing rule that the tabs are never cut for it), visible in layout-80x24.golden

**What:** Recast at the regression check (2026-12-19).
**Goal:** `capcom ui` has a fifth tab `Board` (stored name `board`) after Closed, reached with `5` and by `tab`; with no join record under `<git-dir>/capcom/board-join.json` it shows `no board: capcom board open, or capcom board join <address>`; with one it shows the board's address without its token and the joined name; the tab is restored from `ui-state.yaml`; key and help lines list it. Reading the record makes no network call.
**Approach (assumed at the header base):** add `TabBoard` to `Tab`, `tabOrder`, `tabNames`, `tabLabels`, `ParseTab` in `internal/ui/ui.go` (the `[len(tabNames)]` arrays in `model.go` grow with it); `tabForKey`, `nextTab` in `keys.go`; `tabBar`/`tabCount` in `layout.go` (no count); `helpLines` in `help.go`; `worktreeSnapshot` in `uistate.go`. The tab paints a full-width pane in a new `internal/ui/board.go` (listed in `doc.go`'s file map) from `boardlink.ReadRecord(boardlink.JoinRecordPath(...))`. Regenerate the CLI reference if `ParseTab`'s names appear in help.
**Regression guard.** item 8 also owns the CLI side of the new tab name — the capcom ui help text and any tab-name flag completion in internal/cli/ui.go, and regenerating docs/site/reference/cli/capcom_ui.md with go run ./cmd/gendocs; add those to Files. On the Board tab, up/down/j/k, pgup/pgdown and ctrl+u/ctrl+d and the mouse wheel scroll the message pane; enter, the issue write keys (a, c, R, L), e and any filter or sidebar-only keys are inert there, following the closedInertKeys pattern; mouse clicks in the pane do nothing. The tab-name completion lives in `internal/cli/complete.go` (`uiTabs`, pinned by `complete_test.go`); `capcom ui board <id>` is a usage error (`uiTarget`). On the Board tab `mouse.go` gives no divider hit area (a double-click there would reset the stored ratio), and `s`, `/`, `d`, `<` and `>` are inert too. The item updates the tests a fifth tab turns red (`layout_test.go` "tab wraps" and the `strippedTabs` pins, `closed_test.go` `TestClosedTab_TabKeyOnClosed_WrapsToIssues`, `issues_test.go` `TestIssuesTab_TabSwitch_KeepsTheExpandedNodesAndTheSelection`) and regenerates every golden with `go test ./internal/ui/ -update`. Re-check: `completeUITarget` returns no candidates after `board` (`ui.TabBoard`), pinned in `complete_test.go` beside `TestComplete_UITab_ListsTabNamesInTabBarOrder`; on Board `v` is inert too and the status bar's layout button is hidden (`layoutButton` returns "") or its click is inert, since `mouseClick` takes that click before `isMouseIgnored`; no `userconfig` change is needed (`WorktreeState.Tab` is a free string; `worktreeSnapshot` stores `m.tab.String()`), and the `./internal/userconfig/` run stays as a check.
**Files:** internal/ui/ui.go; internal/ui/model.go; internal/ui/keys.go; internal/ui/layout.go; internal/ui/help.go; internal/ui/uistate.go; internal/ui/board.go; internal/ui/doc.go; internal/ui/mouse.go; internal/ui/statusbar.go; internal/ui/layout_test.go; internal/ui/closed_test.go; internal/ui/issues_test.go; internal/ui/testdata/golden/; internal/cli/ui.go; internal/cli/complete.go; internal/cli/complete_test.go; internal/cli/ui_test.go; docs/site/reference/cli/capcom_ui.md
**Read first:** internal/ui/ui.go — tabOrder, ParseTab; internal/ui/keys.go — handleKey, closedInertKeys; internal/ui/mouse.go — mouseClick, isOnLayoutButton;
internal/cli/complete.go — completeUITarget; internal/cli/ui.go — uiTarget
**Tests:** in a new `internal/ui/board_test.go`: `5` opens the tab; empty-state golden; a written join record shows its address without `t=`; a stored `board` tab reopens; on Board the write, filter and sidebar keys and `v` are inert and a click changes nothing, a click where the layout button sits included (the stored layout stays); `capcom ui board x` is a usage error and completion offers `board`, and nothing after `board`.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/ui/ ./internal/userconfig/ ./internal/clidoc/`
- `GOMEMLIMIT=2GiB go test -count=1 -run 'UI|Complete' ./internal/cli/`
**Commit:** `feat(ui): add a Board tab`

## 9. ui: the Board tab shows the board's messages and follows them — ✅ DONE (2026-12-19)

NOTES (2026-12-19): boardSource carries History only, as History(ctx, address, after): the reads go through a boardlink.Client at the join record's address (the regression guard), so the address is an argument; Post is left to item 10, which has its first caller
NOTES (2026-12-19): consequential edit — internal/ui/doc.go: made necessary by board.go now following the board's history (the file map's line for board.go)
NOTES (2026-12-19): beyond the item text: a reply that left messages out (Unread > 0) reads the rest at once; each read is bounded by a 10s timeout (boardFetchTimeout) besides the model's context, so a board that stops answering frees the one read in flight; each read of the join record (every switch to the tab) clears a gone board or a failed read and tries the board once more; a pane showing its last line follows new messages, one scrolled up stays put
NOTES (2026-12-19): the history read is started on the tick only while polling runs: once another capcom version's index stops polling (no more ticks), the Board tab stops following too

**What:**
**Goal:** while the Board tab is shown and a join record exists, the view fetches the board's history and then new messages about once per refresh tick, with at most one fetch in flight, cancelled when the program ends; it makes no board call while another tab is shown; each message renders as `#<seq> <from> <hh:mm>` then its text lines prefixed `  | `, escaped through `internal/termsafe`, newest at the bottom; a gone board shows `board closed` and stops fetching; a failed fetch shows its error on the tab.
**Approach (assumed at the header base):** a `boardSource` interface in `internal/ui/board.go` (`History(ctx, after)`, `Post(ctx, text)`) with a default adapter over `boardlink.NewSession`; a model field holding it, stubbed in `startModel` like `tick`; `tickUpdate` in `refresh.go` starts a fetch `tea.Cmd` only when `m.tab == TabBoard`; the result arrives as a new Msg handled in `Update`. One deep module: fetching and rendering live in `board.go`, the rest of the model only routes Msgs.
**Regression guard.** The UI reads through `(*Client).History` at the record's address, not through a `Session`: `dropIfGone` removes the join record on `ErrGone`, which includes nothing answering (one dropped `ssh -L` tunnel), and a read-only ui-web session must not write the git dir; the view only shows `board closed` and leaves record removal to the CLI's own calls. The fetch context is created in `newModel` and cancelled in `Run` (`internal/ui/ui.go`) once `program.Run` returns.
**Depends on items 7 and 8.**
**Files:** internal/ui/board.go; internal/ui/model.go; internal/ui/ui.go; internal/ui/refresh.go; internal/ui/harness_test.go; internal/ui/board_test.go
**Read first:** internal/ui/refresh.go — tickUpdate, scheduleTick; internal/ui/model.go — update, newModel; internal/ui/ui.go — Run;
internal/boardlink/client.go — ErrGone, Client.do; internal/boardlink/session.go — dropIfGone
**Tests:** a stub source counting calls: zero calls while Ready is shown, calls resume on `5`; messages render (golden) with an escape sequence in a message neutralised; gone → `board closed` with the join record left in place; one test against a real loopback board started as `internal/cli`'s `startTestBoard` does.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/ui/`
- `GOMEMLIMIT=2GiB go test -count=1 ./cmd/capcom/` (net/http stays unlinked)
**Commit:** `feat(ui): show and follow a board's messages on the Board tab`

## 10. ui and ui-web: post to the board as user with p — ✅ DONE (2026-12-19)

NOTES (2026-12-19): the board prompt reuses textPrompt with a new address field (the board it was opened over, "" for a write on an issue) instead of a separate prompt type, so the status bar, paste routing, resize and the mouse guards cover it unchanged; submitBoardPost drops a post whose board the join record no longer names, as the issue prompt drops one whose issue changed
NOTES (2026-12-19): beyond the item text: with no join record p does nothing; a post the board took clears the status-bar notice and starts a history read at once (the next tick reads it when one is in flight); a post is bounded by boardFetchTimeout and the model's board context; clientSource.Post sends ack 0, so the name user's read position is left as it was
NOTES (2026-12-19): consequential edit — internal/ui/harness_test.go: made necessary by boardSource gaining Post (emptyBoard implements it)
NOTES (2026-12-19): consequential edit — internal/ui/ui.go: made necessary by IsReadOnly now also refusing a board post (its Options doc)
NOTES (2026-12-19): consequential edit — internal/ui/doc.go: made necessary by board.go now posting to the board (the file map's line for board.go)
NOTES (2026-12-19): internal/ui/layout_test.go TestModel_View_HelpScreen_FitsTheSmallTerminal now opens the Board tab first: it asserts every helpLines row at 80x24, and the guard drops the post entry off every other tab; this is also the plan's "help at 80x24 still shows its last line on Board" test
NOTES (2026-12-19): goldens board-empty-120x30 and board-messages-120x30 regenerated: only their status-bar hints changed, to `p post · ? help · q quit`
NOTES (2026-12-19): docs/site/getting-started/terminal-ui.md is left for item 11 (docs: the Board tab)

**What:**
**Goal:** on the Board tab, `p` opens a one-line prompt `post as user: `; Enter posts the text as `user` off the update loop and the post appears on the next fetch; an empty text posts nothing; a refusal shows its message in the status bar; in a read-only session (ui-web without `--allow-writes`) `p` shows `read-only: restart capcom ui --web with --allow-writes to post to the board` and opens no prompt; help and key hints list `p` only on the Board tab and hide it when read-only.
**Approach (assumed at the header base):** a board variant of the status-bar prompt in `prompt.go`/`lineinput.go` with no issue id; `p` handled in `keys.go` only when `m.tab == TabBoard`; `helpRows`/`withoutHelpEntries` in `help.go`, `keyHints` in `statusbar.go`.
**Regression guard.** Join `post p` onto the one-entry `repaint  ctrl+l` row of `helpLines` (20 rows, the 80x24 body height); `helpRows` drops it off every tab but Board and when read-only, and `readonly_test.go` (`TestHelpRows_NoOptions_IsTheFullKeyMap`, the read-only cases) is updated to match. The board prompt has its own submit branch in `prompt.go` returning the post Cmd, with its keys and result Msg routed in `model.go` `update`; the adapter builds a fresh boardlink client per call (a `Session` is not safe for concurrent use). The `--allow-writes` text "write to issues" (`internal/cli/uiweb.go:69`, `internal/uiweb/routes.go:21`, `internal/cli/ui.go:47`) is superseded by the header's ratified Post key call: reword it to cover board posts and regenerate `capcom_ui.md`.
**Depends on item 9.**
**Files:** internal/ui/board.go; internal/ui/keys.go; internal/ui/model.go; internal/ui/prompt.go; internal/ui/help.go; internal/ui/statusbar.go; internal/ui/board_test.go; internal/ui/readonly_test.go; internal/uiweb/session_test.go; internal/uiweb/routes.go; internal/cli/uiweb.go; internal/cli/ui.go; docs/site/reference/cli/capcom_ui.md
**Read first:** internal/ui/prompt.go — textPromptKey; internal/ui/model.go — update; internal/ui/help.go — helpLines, helpRows, withoutHelpEntries; internal/ui/statusbar.go — keyHints;
internal/ui/readonly_test.go — TestHelpRows_NoOptions_IsTheFullKeyMap; internal/uiweb/session_test.go — TestSession_IssueBodyEscapes_NeverReachTheBrowser
**Tests:** stub source receives `user` and the text; read-only refuses with the exact text; help at 80x24 still shows its last line on Board; uiweb: `p` posts only with `AllowWrites`, and a message with an escape sequence never reaches the browser raw (as `TestSession_IssueBodyEscapes_NeverReachTheBrowser`).
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/ui/ && GOMEMLIMIT=2GiB go test -count=1 ./internal/uiweb/`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc/`
**Commit:** `feat(ui): post to the board as user from the Board tab`

## 11. docs: the Board tab — ✅ DONE (2026-12-19)

NOTES (2026-12-19): consequential edit — .capcom/knowledge/decisions/adr-0015.md: made necessary by the new Note adr-0015-amend-1219 (the ADR's index paragraph and Status line name its amendments)
NOTES (2026-12-19): consequential edit — .capcom/knowledge/decisions/adr-0026.md: made necessary by extending adr-0026-amend-1219 (Status line and reading order now name the amendment, which item 5 had left unlisted)
NOTES (2026-12-19): consequential edit — internal/uiweb/session_test.go: made necessary by the regression guard's tab-set grep (comment "the four tabs on the tab bar" now says the four issue and Note tabs, Board aside; comment only)
NOTES (2026-12-19): adr-0026-amend-1219 title widened to name the history read and the Board tab, since the Note now carries both; the ADR 0026 amendment was edited by hand, then capcom check (no problems)
NOTES (2026-12-19): the screen diagrams in terminal-ui.md and tui.md were widened by 10 columns to fit the Board label; terminal-ui.md also gained a "The Board tab" subsection, `capcom ui board` in Start it, `board` in the tab-name list, `p` in the keys block and the Board-pane wheel in Mouse

**What:**
**Goal:** `docs/site/getting-started/terminal-ui.md` documents the Board tab, `5`, `p` and the ui-web refusal; `docs/site/concepts/boards.md` says the user can follow and post from `capcom ui`, that the view reads history without moving any read position, and that viewing does not keep a board alive; `docs/design/tui.md` and `docs/site/reference/file-format.md` list `board` as a tab name; a Note `adr-0015-amend-1219` adds `board` to `ui.tab`; the Note `adr-0026-amend-1219` (item 5) gains the history route and replaces the "later issue (`board-ui`)" out-of-scope line.
**Approach (assumed at the header base):** write the ADR 0015 Note with `capcom know add` in the shape of `adr-0015-amend-1026`; edit the ADR 0026 amendment with `capcom know update` or by hand then `capcom check`.
**Regression guard.** Every line naming the tab set is updated, README.md's "Four tabs" line included: `grep -rniE 'four tabs|1 Issues|Knowledge and Closed|knowledge or closed' --include=*.md --include=*.go .`, excluding plans, handoffs and CHANGELOG; the ui-web read-only list in `terminal-ui.md` names the board post refusal. The ADR 0026 amendment quotes and supersedes the Out-of-scope paragraph of `adr-0026-decision` (both sentences: the user posts and reads through the CLI; the board view is a later issue `board-ui`).
**Depends on items 5 and 10.**
**Closes:** board-ui
**Files:** README.md; docs/site/getting-started/terminal-ui.md; docs/site/concepts/boards.md; docs/design/tui.md; docs/site/reference/file-format.md; .capcom/knowledge/decisions/adr-0015/adr-0015-amend-1219.md; .capcom/knowledge/decisions/adr-0026/adr-0026-amend-1219.md
**Read first:** docs/site/getting-started/terminal-ui.md — Tab bar, keys block, ui-web read-only list; docs/design/tui.md — Tab bar, keys block; docs/site/reference/file-format.md — ui.tab;
.capcom/knowledge/decisions/adr-0015/adr-0015-amend-1026.md; .capcom/knowledge/decisions/adr-0026/adr-0026-decision.md — Out of scope; README.md — Terminal UI;
docs/site/concepts/boards.md — idle list
**Tests:** none (docs).
**Acceptance:**
- `grep -n 'Board' docs/site/getting-started/terminal-ui.md && grep -n 'capcom ui' docs/site/concepts/boards.md`
- `capcom know show adr-0015-amend-1219 adr-0026-amend-1219 && capcom check`
**Commit:** `docs(ui): document the Board tab`
