# Embed capcom as another Go program's datastore

**Goal:** A Go program outside this module opens a capcom store at a path and reads and writes
Issues and Notes through one public package, safely from many goroutines, with per-write authors,
an `ext` map capcom keeps but never interprets, and a report of outside changes; measured at 10,000 Issues.
**Date:** 2026-12-10
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** 967509d

**Sources:**
- `.capcom/issues/embed-as-datastore.md` and its 8 children (each `## Acceptance` is binding)
- Notes `adr-0002`, `adr-0004`, `adr-0005`, `adr-0009`, `adr-0012`, `adr-0017`, `adr-0019`, `coding-conventions`, `cli-test-harness`
- `docs/site/reference/file-format.md`, `docs/site/reference/compatibility.md`

**Ratified design calls (Airic, 2026-12-10):**
- **Package:** one facade `github.com/airiclenz/capcom/store`; every other package stays under `internal/`; `cmd/capcom` never imports it.
- **Types:** the facade defines its own types, converted from internal ones; no exported signature names an `internal/` type; never rendered text.
- **Stability:** experimental until a v1 the user names; every break is a CHANGELOG entry starting `Go API (breaking):`.
- **Write path:** the writes still in `internal/cli` move into `internal/ops`; CLI and facade both call ops.
- **Tree lock:** off by default; the Open option `WithLockCheck()` makes every write result carry the lock warning as data.
- **Git:** the library writes files only; the program commits. No auto-commit.
- **Author:** ops and facade take an optional author; no CLI `--author` flag.
- **Ext key:** `ext`, Issues only; flat `map[string]string`; keys `[a-z0-9][a-z0-9_-]*`, ≤ 64 keys, value ≤ 1 KiB; sorted, block style, one key per line; value plain when a plain scalar reads back the same text, else double-quoted; next store format.
- **Ext in CLI:** `show`, `--json`, `--kv` and `capcom ui` show it; `create`/`update --ext key=value`, `--ext key=` unsets; apply `create`/`update` ops accept `ext`; `search` ignores it.
- **Ext merge:** git's line merge; no merge-driver change.
- **Concurrency:** one in-process mutex per working tree root, shared by every handle of that root; no cross-process lock.
- **Open:** `Open(ctx, root)` takes the exact working tree root holding `.capcom/`; no walk up. `Init` writes a bare store: no hooks, AGENTS.md, gitattributes or seed Notes.
- **Git env:** git subprocesses in a process that opened a store through the facade drop the location variables; the CLI is unchanged.
- **Refresh:** every read refreshes the index first; `Refresh(ctx)` refreshes and returns the outside changes found since the last call.
- **Change report:** baseline at Open; the facade's own writes are never reported; close, reopen, reparent = changed; rename = removed + added.
- **AGENTS.md:** facade Note writes never touch it.
- **Batch:** typed ops matching `capcom apply`: create, update, dep add, close, log.
- **Context:** every public call takes `context.Context`, honoured while waiting on the mutex and between steps.
- **Budgets (Pi 5):** cold index build ≤ 10 s; warm refresh ≤ 300 ms; ready, show, search ≤ 200 ms; create, close ≤ 300 ms.

**Standing requirements:**
- skills: coding-standards
- A user-visible change gets a CHANGELOG entry under `## [Unreleased]` (in the item's sidecar).
- Tests on the Pi: one package at a time, `GOMEMLIMIT=2GiB`, never `./...` with `-race`.
- CLI tests go through `runCLI` and are never parallel (Note `cli-test-harness`).
- A changed command, flag or help text: run `go run ./cmd/gendocs` in the same item.

**Out of scope:**
- A cross-process write lock; auto-commit; an `Upgrade` in the facade; widening `capcom apply`'s ops.
- `ext` on Notes; per-key merge of `ext`; first-class `due`/`start`/`recur` keys.
- Serving capcom over MCP or HTTP (ADR 0018).

**Regression check (2026-12-10, 967509d):** the draft's item 8 was split into items 8 and 9; its items 9-21 are now 10-22, and every item reference below uses the new numbers.
- 1: guard folded (decision; plus the `--body-file` and format-refusal guards)
- 2: guard folded (decision; the glossary Note is `ext-map`)
- 3: guard folded
- 4: guard folded (decision)
- 5: guard folded (decision)
- 6: guard folded (decision)
- 7: guard folded
- 8: recast (first half of the split: parse, write, validate); guard folded (decision: item 8 adds `ExtLine`; plus the `!!null` quoting and repeated-ext-key guards)
- 9: recast (second half of the split: the store format); guard folded (the gate calls item 8's `ExtLine`; the two pinned format-set tests; the format Notes)
- 10: guard folded
- 11: guard folded (decision); supersedes the `KVPair` doc comment "Keys are upper-case" (internal/cli/output/output.go) and json-output.md's "every key present in this order" for `show --kv`
- 12: recast (decision: the registry re-reads a changed config.yaml); guard folded; guard folded (decision: the config.yaml reload test goes through a second Open); supersedes AGENTS.md:6 "everything else is in `internal/`" and version.go:1-2 "the program itself lives under cmd/ and internal/"
- 14: guard folded (decision)
- 15: guard folded (decision)
- 16: guard folded (decision)
- 17: guard folded (decision)
- 18: guard folded (decision)
- 19: guard folded
- 20: guard folded (decision)
- 22: guard folded

## 1. Record ADR 0022: the public Go API — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the children's bodies were updated with one `capcom apply` file of update ops (body-replace-old "## Why" -> a new "## Scope after ADR 0022" section before it), per the regression guard; issue `update` has no --body-file.
NOTES (2026-12-10): besides the five children the Approach names, concurrent-api-use (the mutex/no cross-process lock/context calls) and extension-field (the facade reads and sets ext; format refusal as a typed error; its questions answered in their own record) also got a scope section, since the Goal covers each embed-as-datastore child.
NOTES (2026-12-10): ADR 0022 refers to the ext map's record without a number ("has its own decision record"), since adr-0023 does not exist until item 2; item 2 may add the citation.

**What:**
**Goal:** a decision record Note `adr-0022` under `decisions` (with `adr-0022-decision` and `adr-0022-rejected` children, shaped like `adr-0021`) answers every question in `public-api-decision`'s body from the ratified calls above, and each `embed-as-datastore` child's body names the calls that change its scope.
**Approach (assumed at the header base):** write the three Notes with `capcom know add`; record the rejected options (several packages, aliases of internal types, semver now, CLI importing the facade, always/never lock check, library auto-commit, `--author`, walk-up Open, refresh only on demand). State that ADR 0004's "capcom commits its own writes" stays open and the library does not need it. Update the bodies of `explicit-log-author` (no CLI flag), `public-write-api` (batch = apply's ops; lock opt-in), `public-read-api` (exact root; refresh before read), `report-external-changes` (baseline, own writes, rename/reparent) and `scale-benchmark` (budgets) with `capcom update <id> --body-file`.
**Regression guard.** Add .capcom/knowledge/decisions.md to Files and append adr-0022 to its records list as commit a247ced did. Issue `update` has no `--body-file` (internal/cli/update.go): rewrite the five bodies with `--body-replace-old`/`--body-replace-new` pairs or `--body-append-file`, or one `capcom apply` file of `update` ops carrying `body`. State that a facade write returns the CLI's format refusal (`*store.FormatError`, internal/store/store.go) as a typed error and never raises the format (no `Upgrade`, out of scope): no ratified call answers `public-api-decision`'s store-format question otherwise.
**Closes:** public-api-decision
**Files:** .capcom/knowledge/decisions.md, .capcom/knowledge/decisions/adr-0022.md, .capcom/knowledge/decisions/adr-0022/, .capcom/issues/embed-as-datastore/
**Read first:** .capcom/knowledge/decisions.md — records list; .capcom/knowledge/decisions/adr-0021.md — Status line; .capcom/knowledge/decisions/adr-0021/adr-0021-decision.md, adr-0021-rejected.md;
.capcom/issues/embed-as-datastore/public-api-decision.md — questions; internal/cli/update.go — flagBodyReplaceOld; internal/store/store.go — FormatError
**Tests:** `capcom check`
**Acceptance:** `capcom know show adr-0022 adr-0022-decision adr-0022-rejected`; `capcom check` reports no problems.
**Commit:** `docs(decisions): record ADR 0022, the public Go API`

## 2. Record ADR 0023: the ext map — ✅ DONE (2026-12-10)

**What:**
**Goal:** a decision record `adr-0023` (with `-decision` and `-rejected` children) answers every question in `extension-field`'s body from the ratified ext calls, and a glossary Note `ext-map` under `glossary-structure` defines the term "ext map".
**Approach (assumed at the header base):** `capcom know add`; rejected: other key names, Notes too, typed scalars, nested values, quoting non-strings, read-only CLI, per-key merge, first-class due/start/recur. Name the store format by role ("the format after `FormatClosedDir`"), never by number. Depends on item 1.
**Regression guard.** Add .capcom/knowledge/decisions.md to Files, append adr-0023 to its records list the same way, and "Depends on item 1" (same file). Name the glossary Note `ext-map`, not `glossary-ext`: term Notes under `glossary-structure` carry the bare term (`alias`, `format-version`, `id`, `parent`, `tree`), only section Notes the `glossary-` prefix; `capcom list ext-map` reports the id free.
**Files:** .capcom/knowledge/decisions.md, .capcom/knowledge/decisions/adr-0023.md, .capcom/knowledge/decisions/adr-0023/, .capcom/knowledge/glossary/glossary-structure/ext-map.md
**Read first:** .capcom/knowledge/glossary/glossary-structure/format-version.md — format list, _Avoid_ line; .capcom/knowledge/glossary/glossary-structure.md; .capcom/issues/embed-as-datastore/extension-field.md — questions, Acceptance;
internal/mergedriver/mergedriver.go — Merge; .gitattributes — merge=capcom-log; .capcom/knowledge/decisions.md — records list
**Tests:** `capcom check`
**Acceptance:** `capcom know show adr-0023 adr-0023-decision ext-map`; `capcom check` reports no problems.
**Commit:** `docs(decisions): record ADR 0023, the ext map`

## 3. ops writes take an explicit author — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the author parameter sits just before `at` in both signatures: `AppendLog(ref, ifMatch, text, author, at)` and `Reopen(ref, ifMatch, status, reason, author, at)`; the author check runs after the existing blank text/reason check, both before anything is read.
NOTES (2026-12-10): `""` is the only blank author that falls back to gitx.AuthorName; a whitespace-only one is refused as a *ValueError (Field `author`, new FieldAuthor and ErrLogAuthor in values.go). A leading space is judged with unicode.IsSpace, slightly stricter than the RE2 ASCII `\S` of logEntryPattern.
NOTES (2026-12-10): the reopen-with-author test closes the issue first and reopens through a fresh index (new test helper reindexedOps), since an Ops's index does not see the move a close makes.

**What:**
**Goal:** every `internal/ops` write that records an author (`Ops.AppendLog`, `Ops.Reopen`) takes an author; a blank one keeps `gitx.AuthorName`'s lookup, a given one is written verbatim into the Log entry, and one the Log entry format cannot hold (empty after trim, a leading space, `:`, a line break) is a `*ValueError` before anything is read.
**Approach (assumed at the header base):** add an `author string` parameter to both; pass `""` from every caller (grep `\.AppendLog(` and `\.Reopen(` in `internal/cli`, `internal/batch`, `internal/ui`). The check reuses `logEntryPattern`'s rule in `internal/issue/merge.go` (an author is `\S[^:]*`); put it in `internal/ops/values.go` beside `CheckPriority`.
**Regression guard.** internal/stage/staged_test.go calls `o.AppendLog("bet", "", "started", loggedAt)`; the new parameter breaks the compile of package `stage_test`: pass `""` there too and run `./internal/stage`.
**Closes:** explicit-log-author
**Files:** internal/ops/ops.go, internal/ops/values.go, internal/ops/ops_test.go, internal/batch/run.go, internal/cli/log.go, internal/cli/reopen.go, internal/ui/, internal/stage/staged_test.go
**Read first:** internal/ops/ops.go — Ops.Reopen, Ops.AppendLog; internal/issue/merge.go — logEntryPattern; internal/ops/values.go — CheckPriority; internal/ui/write.go — run closures for reopen and log;
internal/batch/run.go — AppendLog op; internal/stage/staged_test.go — the staged write sequence; internal/ops/ops_test.go — newOps
**Tests:** a Log entry and a reopen with an author record it; without one they record `GIT_AUTHOR_NAME`; a colon author is refused writing nothing.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/ops ./internal/batch ./internal/cli ./internal/ui ./internal/stage`
**Commit:** `feat(ops): let a write name its author`

## 4. Move related-link writes into ops — ✅ DONE (2026-12-10)

NOTES (2026-12-10): consequential edit — internal/cli/dep.go: made necessary by related add/rm now typing their result through depWritten (its doc comment named dep add and dep rm only)
NOTES (2026-12-10): consequential edit — internal/index/depgraph.go: made necessary by related add/rm no longer reading EntryGraph (its doc comment listed related among its readers)
NOTES (2026-12-10): AddRelated also re-checks the file in the edit before appending, as AddDep does, so a stale Catalog cannot write a duplicate entry; with a fresh index the outcome is unchanged.
NOTES (2026-12-10): RemoveRelated returns a link neither issue holds as a bare NotFound *reflist.Refusal (Holder = other issue, ID = first) beside the first issue's located Written, and an edit-time drop as a *ChangeError at the holder; the CLI's relatedRmWritten words the two pinned not-found messages from these, re-resolving args[0] through the index only on the edit-time path, where the holder may be the other issue.

**What:**
**Goal:** `internal/ops` has `AddRelated` and `RemoveRelated` (ref, ifMatch, other ref → `nodestore.Written`); `capcom related add/rm` call them and behave byte-for-byte as before.
**Approach (assumed at the header base):** lift the logic of `newRelatedAddCommand`, `newRelatedRmCommand` and `linkHolder` (`internal/cli/related.go`) into `internal/ops/related.go`, beside `AddDep`/`RemoveDep`; the CLI keeps flag parsing and rendering only. Extends ops; no new package.
**Regression guard.** Acceptance runs whole packages, `GOMEMLIMIT=2GiB go test -count=1 ./internal/ops ./internal/cli` (no -run filter); ops.Catalog keeps exactly Resolve and List. `AddRelated`/`RemoveRelated` follow `AddDep`/`RemoveDep`: an argument refusal comes back as a bare `*reflist.Refusal` beside the first Issue's located `Written`, an edit-time drop as a `*ChangeError`, so both pinned `related rm` not-found wordings stay; the CLI types the result through `a.written`, as `depWritten` (internal/cli/dep.go) does, keeping the Tree lock warning.
**Files:** internal/ops/related.go, internal/ops/related_test.go, internal/cli/related.go
**Read first:** internal/cli/related.go — newRelatedRmCommand, linkHolder; internal/ops/deps.go — AddDep; internal/cli/dep.go — depWritten; internal/cli/errors.go — refusalFailure; internal/cli/node_edit.go — app.written;
internal/index/depgraph.go — EntryGraph (built only on *Index, not on ops.Catalog); internal/cli/related_test.go — TestRelatedRm_NotRelated_FailsNotFound
**Tests:** ops tests for add, remove, self-link, unknown ref, stale etag; existing `internal/cli/related_test.go` unchanged and green.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/ops ./internal/cli`
**Commit:** `refactor(ops): move related-link writes into ops`

## 5. Move issue move, rename and remove into ops — ✅ DONE (2026-12-10)

NOTES (2026-12-10): consequential edit — internal/ops/ops.go: made necessary by MoveIssue/RemoveIssue (the package doc said every write resolves through the Catalog and returns a located Written on failure; it now names move and removal as the exception)
NOTES (2026-12-10): consequential edit — internal/cli/doc.go: made necessary by mv.go and rm.go now holding each kind's move and removal (moveIssue/moveNote, removeIssue/removeNote)
NOTES (2026-12-10): nodeVerbs gains moveNode and removeNode; issueVerbs no longer sets kind (nil: createNode, its only other reader, runs for know add only), while noteVerbs keeps kind and moves/removes through a.notes(nil) until item 6.
NOTES (2026-12-10): MoveIssue and RemoveIssue go through Ops.issues(), which is nodestore.Issues with the Catalog resolver; Move and Remove never call the resolver, so behaviour matches the CLI's former nodestore.Issues(a.store, nil). Like nodestore.Kind.Move/Remove they write the disk whatever FS the Ops holds, so their doc restricts them to an Ops from New (not Staged).

**What:**
**Goal:** `internal/ops` has `MoveIssue` (new id and/or new parent, ifMatch) and `RemoveIssue` (ifMatch), returning typed results; `capcom mv` and `capcom rm` on Issues call them with unchanged output.
**Approach (assumed at the header base):** the CLI's generic `move`/`remove` (`internal/cli/node_verbs.go`) and `moveDestination` (`internal/cli/mv.go`) call `nodestore.Kind.Move`/`Remove`; move the destination building and the Issue half into `internal/ops/move.go`, leaving the CLI generic only over rendering. Note moves stay in the CLI until item 6.
**Regression guard.** Acceptance runs whole packages, `GOMEMLIMIT=2GiB go test -count=1 ./internal/ops ./internal/cli` (no -run filter); ops.Catalog keeps exactly Resolve and List. `RemoveIssue` takes (ref, ifMatch, dropDeps), so `capcom rm --drop-deps` keeps dropping deps; `MoveIssue` and `RemoveIssue` return `nodestore.Moved`/`nodestore.Removed` together with the `tree.Errors` problems, which the CLI turns into warnings. The CLI keeps the `"."` mapping and the empty-`--parent` usage error (`moveDestination`, exit 2) and passes ops a `nodestore.Destination`.
**Files:** internal/ops/move.go, internal/ops/move_test.go, internal/cli/node_verbs.go, internal/cli/mv.go, internal/cli/rm.go
**Read first:** internal/cli/node_verbs.go — move, remove; internal/cli/mv.go — moveDestination, movedWarnings; internal/cli/rm.go — issueRemovalFailure; internal/nodestore/kind.go — Issues;
internal/cli/rm_test.go — the --drop-deps cases; internal/cli/lock_warn_test.go — TestLockWarn_WriteUnderAForeignLock_WarnsAndWrites
**Tests:** ops tests: rename keeps an alias, reparent, closed-root move, remove with dependents refused as today, remove with dropDeps drops them; `internal/cli/mv_test.go`, `rm_test.go` green unchanged.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/ops ./internal/cli`
**Commit:** `refactor(ops): move issue move and remove into ops`

## 6. Move Note writes into ops — ✅ DONE (2026-12-10)

NOTES (2026-12-10): re-derived from the Note half of move/remove living in internal/cli/node_verbs.go: item 5 put it in moveNote (internal/cli/mv.go) and removeNote (internal/cli/rm.go), which now call ops.Notes.Move/Remove.
NOTES (2026-12-10): consequential edit — internal/ops/ops.go: made necessary by ops.Notes (the package doc stated the write contract and its move/remove exception for issues only; it now names the Note writes and their NoteCatalog).
NOTES (2026-12-10): consequential edit — internal/cli/doc.go: made necessary by know add/update now writing through internal/ops and createNode's removal (the map named node_verbs.go as "the write path of create and know add").
NOTES (2026-12-10): ops.NewNotes(store, NoteCatalog, sync) — NoteCatalog is ResolveNote + Notes(isRetiredIncluded), both *index.Index methods; ops.Catalog is unchanged. Add(NewNote{ID, Parent, Title, Labels, Refs, Body func}) and Update(ref, ifMatch, NoteUpdate) return NoteWritten (Written + Problems + Unresolved Ref Findings); Move(ref, to, ifMatch) and Remove(ref, ifMatch) return the nodestore results with tree.Errors (Remove takes no dropDeps: Notes have none).
NOTES (2026-12-10): a new --ref/--add-ref inside the git directory is now the typed *ops.GitDirRefError (same "ref %q <message>" text, invalid via output.AsError); successor refusals come back as *ChangeError wrapping *reflist.Refusal and the CLI's successorFailure words them through refusalFailure as before. NoteUpdate takes Body as a string (the CLI still reads --body-file/--body-append-file before resolving, the append-file text becoming the last Appends entry) and refuses no empty update, so know update --retire=false still rewrites the file unchanged.
NOTES (2026-12-10): createNode and nodeVerbs.kind were deleted (no caller once know add went through ops); noteBody, newNote, checkNewRefs, applyNoteUpdate, successorList and resolveNoteID moved into ops (noteBody/checkNewRefs/editRefs/successorList/resolveID); app.notes and noteResolver stay for know seed.

**What:**
**Goal:** `internal/ops` has a `Notes` type with `Add`, `Update` (retire and unretire included), `Move` and `Remove`, each taking an ifMatch and returning typed results; `capcom know add/update/mv/rm` call it with unchanged output.
**Approach (assumed at the header base):** `ops.NewNotes(store, noteCatalog, sync)` where `sync` is the AGENTS.md hook (`nodestore.Notes(...).WithSync`) — the CLI passes `app.syncAgents`, a nil sync writes no AGENTS.md. Lift `addNote`/`checkNewRefs` (`internal/cli/know_add.go`), `updateNote`/`applyNoteUpdate` (`internal/cli/know_update.go`) and the Note half of `move`/`remove` into `internal/ops/notes.go` (extends the file holding `EditSuccessors`). Depends on item 5.
**Regression guard.** Acceptance runs whole packages, `GOMEMLIMIT=2GiB go test -count=1 ./internal/ops ./internal/cli` (no -run filter); the Note lookup is a separate `ops.NoteCatalog` interface taken by `ops.NewNotes`, never methods added to `ops.Catalog` (fakeCatalog in internal/ops/ops_test.go and stage's overlay Catalog stay unchanged). `Update`, `Move` and `Remove` take an ifMatch; `Add` takes id and parent (a new Note has no etag) and its body lazily, as `ops.NewIssue`'s `Body func` (internal/ops/create.go) does, so `know add --id <taken> --body-file <missing>` still reports the taken id.
**Files:** internal/ops/notes.go, internal/ops/notes_test.go, internal/cli/know_add.go, internal/cli/know_update.go, internal/cli/node_verbs.go
**Read first:** internal/cli/know_add.go — addNote, checkNewRefs, newNote; internal/cli/know_update.go — updateNote, applyNoteUpdate; internal/cli/node_verbs.go — createNode; internal/nodestore/kind.go — WithSync;
internal/cli/create.go — newIssue (lazy Body precedent)
**Tests:** ops tests for each write with and without a sync; nil sync leaves AGENTS.md untouched; a taken id with a missing body file reports the taken id; `internal/cli/know_*_test.go` green unchanged.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/ops ./internal/cli`
**Commit:** `refactor(ops): move Note writes into ops`

## 7. gitx can isolate git from location variables — ✅ DONE (2026-12-10)

**What:**
**Goal:** after `gitx.IsolateLocation()` is called, every git subprocess the process starts runs without `GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE`, `GIT_COMMON_DIR`, `GIT_OBJECT_DIRECTORY`, `GIT_ALTERNATE_OBJECT_DIRECTORIES` and `GIT_NAMESPACE`; without the call the environment passes as today.
**Approach (assumed at the header base):** an unexported `atomic.Bool`; one helper builds the environment for the three `exec.Command` sites (`gitx.go` run, `blobs.go` `ReadBlobs`, `merge.go` `MergeFile`), each keeping `optionalLocksOff`.
**Regression guard.** Assert on `Paths.GitDir` (the other repo's `.git` without the switch, the temp repo's with it): under `GIT_DIR`, `--show-toplevel` prints the cwd either way. Reset the flag in `t.Cleanup` through the unexported variable, and create both repos before `t.Setenv("GIT_DIR", ...)`, since the `git`/`newRepo` test helpers inherit it.
**Files:** internal/gitx/gitx.go, internal/gitx/blobs.go, internal/gitx/merge.go, internal/gitx/gitx_test.go
**Read first:** internal/gitx/gitx.go — runWithInput, optionalLocksOff, Discover, Paths; internal/gitx/blobs.go — readBatch; internal/gitx/merge.go — MergeFile;
internal/gitx/gitx_test.go — setHermeticGitEnv, newRepo
**Tests:** with `GIT_DIR` pointing at another repo, `Discover` on a temp repo returns the temp repo's `GitDir` after `IsolateLocation` and the other's without it (t.Setenv; flag reset in t.Cleanup; not parallel).
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/gitx`
**Commit:** `feat(gitx): add a switch that isolates git from location variables`

## 8. Issue files parse and write an ext map — ✅ DONE (2026-12-10)

NOTES (2026-12-10): frontmatter gains Field.Map (returns []MapEntry with per-key lines and an Errorf citing the key line) and Encoder.Map; isPlainSafe's probe is extracted into plainProbe so the map's own plain rule (any tag except !!null) shares it. Keys go through the same plain-or-quoted rule as values, so an unvalidated in-memory key never writes broken YAML.
NOTES (2026-12-10): Parse refuses every ext rule (shape in Field.Map; key pattern, > 64 keys at the 65th key's line, > 1 KiB value in issue.ext); Validate re-checks key pattern, count and value size for an Issue built in memory, citing the ext line; exported bounds issue.MaxExtKeys and issue.MaxExtValueBytes.
NOTES (2026-12-10): consequential edit — internal/issue/validate_test.go: made necessary by the new ext checks in Validate (internal/issue/validate.go), which need tests.
NOTES (2026-12-10): an empty `ext:` or `ext: {}` reads as nil and is dropped on write; `key: ""` is a legal empty value, written `""`.

**What:**
Recast at the regression check (2026-12-10).
**Goal:** an Issue file may hold an `ext` key per ADR 0023; it parses into `issue.Issue.Ext`, serializes canonically (byte-for-byte round trip), fails validation on a bad key, nested value, null, a repeated ext key, > 64 keys or > 1 KiB value naming file and line. No format gate yet (item 9).
**Approach (assumed at the header base):** add the key to `issueSchema` (`internal/issue/file.go`) after `reason`; add the map read and block write `internal/frontmatter` lacks (`Field`'s value is unexported; `Encoder.Raw` writes one line).
**Regression guard.** First half of the draft's item 8: ext parse/serialize/validate in internal/frontmatter (the map support the report names) and internal/issue, no format gate yet, frontmatter and issue tests only. An ext value takes its own plain rule, not `isPlainSafe`'s `!!str` test: plain when the plain scalar's text reads back unchanged whatever its tag (`due: 2026-12-24` stays `due: 2026-12-24`), else double-quoted, and always double-quoted when the plain probe resolves to `!!null` (empty, `~`, `null`, `Null`, `NULL`), which `isNull` would refuse on the next read. Adding `ext` to `issueSchema` changes the unknown-key hint ("... closed, reason and ext") pinned in internal/index/index_test.go, internal/nodestore/read_test.go and internal/check/check_test.go: update that wording here (no new tests there) and run those packages.
A repeated key inside `ext` is refused, cited at the second key's line like the top-level `duplicate key %q` (yaml.v3 accepts it in a nested mapping read as a node).
item 8 adds the issue file's ext line accessor (`ExtLine`, alongside the existing key-line accessors the format gate reads) and tests it; item 9's gate only calls it
**Files:** internal/frontmatter/decode.go, internal/frontmatter/encode.go, internal/frontmatter/decode_test.go, internal/frontmatter/encode_test.go, internal/issue/file.go, internal/issue/issue.go, internal/issue/validate.go, internal/issue/file_test.go, internal/issue/fuzz_test.go, internal/index/index_test.go, internal/nodestore/read_test.go, internal/check/check_test.go
**Read first:** internal/issue/file.go — issueSchema, Parse, Serialize; internal/frontmatter/encode.go — Encoder.Raw, isPlainSafe, doubleQuoted, needsEscape; internal/frontmatter/decode.go — Field, Field.Scalar, isNull, decoder.decode; internal/frontmatter/schema.go — Raw;
internal/issue/issue.go — Issue, StandingLine; internal/issue/validate.go — validator.add; internal/issue/fuzz_test.go — FuzzParseIssue, parseSeeds
**Tests:** round trip incl. `due: 2026-12-24` (unquoted both ways), a value needing quotes, a newline value, `Null` and `NULL` values (double-quoted, read back unchanged) plus a `parseSeeds` entry holding them; each refusal, a repeated ext key included; `ExtLine` returns the ext key's line (0 without one).
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/frontmatter ./internal/issue ./internal/index ./internal/nodestore ./internal/check`
**Commit:** `feat(issue): parse and write an issue's ext map`

## 9. A new store format admits ext — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the format-8 fixture is the format-7 one with `format: 8` and an ext map on error-messages (the open issue the close test moves); the keep-ext test renames it with mv, then closes and reopens it.
NOTES (2026-12-10): consequential edit — docs/site/getting-started/faq.md: made necessary by `capcom init` now writing format 8 (its line said format 7 is the one init creates).
NOTES (2026-12-10): README.md, docs/site/concepts/issues.md and faq.md say closed issues live apart "from store format 7 on", no longer that init creates format 7; file-format.md gains the ext row, an ext paragraph and a canonical-form bullet, but no CLI (`--ext`) wording, which is item 10's. This repo's own .capcom/config.yaml stays at its format (raising it is the user's call).

**What:**
Recast at the regression check (2026-12-10).
**Goal:** `ext` is allowed only from a new format after `FormatClosedDir`, which `capcom upgrade` raises to, `capcom init` writes, and below which `capcom check` reports `format-too-old` and writes refuse naming `capcom upgrade`.
**Approach (assumed at the header base):** a new `config.FormatExt` with a `formatAdditions` entry, `FormatVersion` raised to it; gate it the way `FormatStanding` is gated (grep `FormatStanding` in `internal/nodestore/descriptor.go`, `internal/config`). Update `docs/site/reference/file-format.md` (Fields table, canonical form, format table). Depends on item 8.
**Regression guard.** Second half of the draft's item 8: the new store format after FormatClosedDir, its gate, check `format-too-old`, `capcom upgrade`, `capcom init`, plus every internal/cli fixture, golden file and generated docs/site/reference/cli page that raising FormatVersion reaches (regenerate with `go run ./cmd/gendocs`), and docs/site/reference/file-format.md. That includes a `testdata/stores/format-8/` fixture holding an ext, `--format 7` in `TestUpgrade_StoreAtFormatSeven_MovesNothing`, `testdata/json/upgrade.golden.json` (`-update`), and every line naming the format init writes or listing each format's additions (`grep -rn 'format 7' README.md docs/site .capcom/knowledge`; the Notes `store-config` and `format-version` updated with `capcom know` commands). The keep-ext write tests live in internal/cli.
The gate's `KeyFormat` row reads its line through item 8's `issue.Issue.ExtLine`; item 9 adds no accessor. Two tests pin the format set: add an ext row (with an ext line in the test content) to `TestDescriptor_PerKind_DescribesNounRefKeysAndFormats` and append `FormatExt` to `named` in `TestFormatVersion_IsTheNewestNamedFormat`.
**Files:** internal/config/config.go, internal/config/format.go, internal/config/config_test.go, internal/nodestore/descriptor.go, internal/nodestore/descriptor_test.go, internal/cli/testdata/stores/format-8/, internal/cli/upgrade_test.go, internal/cli/testdata/json/upgrade.golden.json, internal/cli/, docs/site/reference/cli/, docs/site/reference/file-format.md, docs/site/reference/compatibility.md, docs/site/concepts/issues.md, README.md, .capcom/knowledge/store-layout/store-config.md, .capcom/knowledge/glossary/glossary-structure/format-version.md
**Read first:** internal/config/config.go — FormatVersion, FormatClosedDir, DefaultFile (literal `format: 7`); internal/config/format.go — formatAdditions; internal/nodestore/descriptor.go — IssueDescriptor, keyStanding; internal/nodestore/kind.go — gateFormat; internal/check/problem.go — addKeysFormatTooOld;
internal/cli/format_fixture_test.go — TestFormatFixture_Reads, TestFormatFixture_Close_LandsInTheRootOfTheFormat, assertFormatRefused, fixtureReadyIssue, fixtureOpenIssue; internal/cli/upgrade_test.go — TestUpgrade_StoreAtFormatSeven_MovesNothing; internal/nodestore/descriptor_test.go — TestDescriptor_PerKind_DescribesNounRefKeysAndFormats
**Tests:** a format-7 store: check reports, upgrade raises, write refused; every write that does not touch ext keeps it (update, close, reopen, log, mv), in internal/cli; the descriptor test's ext row; `FormatExt` last in `named`.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/config ./internal/nodestore ./internal/check ./internal/cli ./internal/clidoc`
**Commit:** `feat(config): admit an issue's ext map at a new store format`

## 10. Set ext from ops, the CLI and apply — ✅ DONE (2026-12-10)

NOTES (2026-12-10): ops.IssueUpdate carries the change as SetExt (map) and UnsetExt (keys, applied after); ops.NewIssue carries only Ext (the keys set), since a new issue has nothing to unset: create's `--ext key=` and an apply create's empty value leave the key out (last flag for a key wins). A map an update leaves empty is dropped.
NOTES (2026-12-10): ops.CheckExt (internal/ops/values.go, beside the other value checks) refuses a bad set/unset key or an over-1-KiB value as an unwrapped *ValueError{Field: "ext", Value: <key>} before anything is read, so the CLI and apply word it `--ext "<key>": ...` via valueFailure; the 64-key bound stays with issue.Validate at write time. It needs the key pattern, so internal/issue/validate.go exports IsExtKey (extEntryProblem now calls it) rather than duplicating the regexp.
NOTES (2026-12-10): CLI tests live in a new internal/cli/ext_test.go; the ops create tests in internal/ops/create_test.go, where the CreateIssue tests live.
NOTES (2026-12-10): consequential edit — internal/cli/testdata/help/create.txt: made necessary by the new --ext flag, help paragraph and example of capcom create (TestHelp_NodeVerbs_MatchGolden pins the whole help).
NOTES (2026-12-10): consequential edit — docs/site/reference/file-format.md: made necessary by --ext and apply's ext (item 9 left the CLI wording of the ext paragraph to this item).

**What:**
**Goal:** `ops.NewIssue` and `ops.IssueUpdate` carry ext sets and unsets; `capcom create --ext key=value` and `capcom update --ext key=value` (repeatable; `key=` unsets) set them; apply `create`/`update` ops accept an `ext:` map, an empty value unsetting.
**Approach (assumed at the header base):** extend `IssueUpdate` (`internal/ops/update.go`) and `NewIssue` (`internal/ops/create.go`); flags in `internal/cli/create.go`, `internal/cli/update` command file; parse in `internal/batch/parse.go`; docs in `docs/site/reference/apply-file.md`; `go run ./cmd/gendocs`. Depends on item 9.
**Regression guard.** Add `flagExt` to `hasAnyFlag` and to `issueUpdate` (internal/cli/update.go), include ext in `IssueUpdate.IsEmpty` and batch `changingKeys`, and add a mapping `valueKind`, so an ext-only update or apply op is not refused as no change. Register `--ext` with `StringArrayVar`: `StringSliceVar` splits a value at commas.
**Files:** internal/ops/update.go, internal/ops/create.go, internal/ops/update_test.go, internal/cli/create.go, internal/cli/update.go, internal/cli/flags.go, internal/batch/parse.go, internal/batch/parse_test.go, docs/site/reference/apply-file.md, docs/site/reference/cli/
**Read first:** internal/ops/update.go — IssueUpdate, IsEmpty; internal/ops/create.go — NewIssue; internal/cli/update.go — hasAnyFlag, issueUpdate; internal/cli/create.go — newCreateCommand;
internal/batch/parse.go — changingKeys, valueKind
**Tests:** CLI: set, overwrite, unset, bad key, a value holding a comma, an ext-only update; apply set/unset and an ext-only update op; a format-7 store refuses naming `capcom upgrade`.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/ops ./internal/batch ./internal/cli -run 'Ext|Apply|Create|Update'`
**Commit:** `feat(cli): set an issue's ext map with --ext and in apply files`

## 11. Show ext in show, --json, --kv and capcom ui — ✅ DONE (2026-12-10)

NOTES (2026-12-10): index.Entry.Ext is set only from file reads (issueFromFile in internal/cli/show.go, issueSource in internal/ui/detail.go); the index never stores it, so list, ready, prime, search and dep list carry no ext. next, start and context go through showResult and so carry it as show does.
NOTES (2026-12-10): the show text and ui lines use `ext.<key>: <value>` (the --kv key shape), one per key after reason, sorted; a key with an empty value prints as `ext.<key>:` in show text, keeping it visible where other empty fields are left out.
NOTES (2026-12-10): the show text and search tests (TestShow_Ext_PrintsOneLinePerKeyAfterTheOtherFields, TestShow_NoExt_PrintsNoExtLine, TestSearch_ExtValue_FindsNothing) live in internal/cli/ext_test.go, beside item 10's ext CLI tests; that file is not in the item's Files list.
NOTES (2026-12-10): consequential edit — docs/site/reference/file-format.md: made necessary by show's new ext lines (the text line order list and the ext section's list of what shows the map).

**What:**
**Goal:** `capcom show` prints the ext map after the other fields, `--json` carries an `ext` object (omitted when empty), `--kv` one `ext.<key>=<value>` line per key, and `capcom ui`'s detail pane lists it; `search` does not match ext values.
**Approach (assumed at the header base):** `internal/cli/issue_render.go`, the JSON envelope in `internal/cli/output.go`, `internal/ui/detail.go`; update golden files and `docs/site/reference/json-output.md`. Depends on item 10.
**Regression guard.** Add to Files the internal/index files the report names for carrying ext to the renderers. `index.Entry` gets `Ext`, filled only from file reads (`issueFromFile` in internal/cli/show.go, `issueSource` in internal/ui/detail.go); the index never stores it, so `--json` means `show --json` (list, ready, prime, search, dep list render index entries). `issueData` lives in issue_render.go, not internal/cli/output.go. The lower-case, per-issue `ext.<key>=` lines supersede the `KVPair` comment "Keys are upper-case" (internal/cli/output/output.go) and json-output.md's "every key present in this order" for `show --kv`: reword both.
**Files:** internal/cli/issue_render.go, internal/cli/show.go, internal/index/index.go, internal/cli/output/output.go, internal/cli/golden_read_test.go, internal/cli/golden_kv_test.go, internal/cli/testdata/json/, internal/cli/testdata/kv/, internal/ui/detail.go, internal/ui/detail_test.go, docs/site/reference/json-output.md
**Read first:** internal/cli/issue_render.go — issueData, issueText, issueKV; internal/cli/show.go — issueFromFile; internal/index/index.go — Entry; internal/ui/detail.go — issueSource;
internal/ui/detail_test.go — TestIssueHeader_RendersEachSetKeyInOrder; internal/cli/output/output.go — KVPair
**Tests:** golden show/json/kv with and without ext (new golden files under testdata/json/ and testdata/kv/); ui detail test; search for an ext value finds nothing.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli -run 'Golden|Search'`; `GOMEMLIMIT=2GiB go test -count=1 ./internal/ui -run Detail`
**Commit:** `feat(cli): show an issue's ext map`

## 12. The public store package opens, creates and closes stores — ✅ DONE (2026-12-10)

NOTES (2026-12-10): item 12 exports no handle method besides Close, so the "a call on the first handle fails with ErrFormatTooNew" half of the reload test goes through export_test's `Check`, which runs `(*Store).call`, the gate every later public method uses; the second-Open half goes through the public surface as the plan asks. Later items can switch it to their first read method.
NOTES (2026-12-10): the registry reloads config.yaml by reading its bytes (guarded reader), comparing them with the last load, and on a change re-running internal store.Open and replacing the shared *istore.Store's Config in place (the index holds the same pointer); the first load of a root therefore runs store.Open twice (locate, then load after the byte read), so a change between the read and the load is caught by the next call. A failed reload keeps the old config and retries on every call.
NOTES (2026-12-10): Open maps internal ErrNotInitialized, ErrNotGitRepository and gitx.ErrNotWorkTree to ErrNotStoreRoot (an unresolvable path wraps the fs error too); Init checks the exact root with gitx.Discover before istore.Init, under the root's mutex. The index opens with ModeRefresh; a corrupt index fails Open with index.ErrCorrupt's error (no automatic rebuild). export_test.go exposes HoldRoot, RootHandles, SharedIndex and Check.
NOTES (2026-12-10): `make lint` fails on internal/cli/node_edit.go:208 (bodyEdits.apply unused, U1000), left by item 6's commit 588a80d; store/ itself is clean.

**What:**
Recast at the regression check (2026-12-10).
**Goal:** package `github.com/airiclenz/capcom/store` exports `Open(ctx, root, ...Option)`, `Init(ctx, root, ...Option)`, `(*Store).Close`, `WithLockCheck()`, and typed errors (`ErrNotStoreRoot`, `ErrFormatTooNew`, `ErrClosed`, plus those later items add); `Open` refuses a path that is not the exact working tree root holding `.capcom/`; its package doc states the experimental label and the concurrency rule; `go doc -all ./store` names no `internal/` type.
**Approach (assumed at the header base):** import `internal/store` as `istore`. A package-level registry keyed by `filepath.EvalSymlinks` of the root holds, per root, a 1-slot semaphore (ctx-aware acquire), one shared `*index.Index` and a handle count; `Close` drops the count and closes the index at zero. `Open`/`Init` call `gitx.IsolateLocation()`. Every public method acquires the root's semaphore. Depends on item 7.
**Regression guard.** The per-root registry re-reads config.yaml whenever its bytes changed since the last load (checked before every call, under the root's mutex) and replaces the shared istore.Store config, so Config(), status checks and the format gate see an outside change such as `capcom upgrade`. `ErrFormatTooNew` is a sentinel (`config.ErrFormatTooNew`) that `parser.format`'s `*config.Error` wraps through an `Err` field and `Unwrap`, mapped in store/errors.go; never match message text. Key the registry by `filepath.Abs` then `EvalSymlinks`, compare with istore's `WorktreeRoot`, and give `Init` the same exact-root check (istore.Init walks up through `locate`). store/export_test.go (package store) exposes a hook that holds a root's semaphore and reports the registry's handle count and index pointer.
the "config.yaml changed after Open" test observes the reload through the public surface: with a first handle still open, raise config.yaml's format past FormatVersion and assert a second Open of the same root fails with ErrFormatTooNew (and a call on the first handle fails with it too); no export_test hook
Reword AGENTS.md:6 ("everything else is in `internal/`") and the version.go package doc (lines 1-2, "the program itself lives under cmd/ and internal/") to name `store/` as the public Go package; this supersedes both statements, and item 22 touches neither.
**Files:** store/doc.go, store/store.go, store/registry.go, store/errors.go, store/export_test.go, store/store_test.go, internal/config/parse.go, internal/config/config.go, AGENTS.md, version.go
**Read first:** internal/store/store.go — Open, Init, locate, loadConfig, RequireFormat; internal/config/parse.go — parser.format; internal/config/config.go — Error; internal/gitx/gitx.go — Discover; internal/index/index.go — Index (holds *store.Store), Open, Close;
internal/index/refresh.go — configHash(x.store.Config); internal/cli/output/errors.go — StoreFailure; internal/store/store_test.go — newRepo, setHermeticGitEnv, resolved
**Tests:** external `store_test`: Init in a temp git repo then Open; Open from a subdirectory refused; `Open(ctx, ".")` from the root accepted; Init from a subdirectory refused; two handles share one root; ctx cancelled while another holds the mutex returns `ctx.Err()`; a store newer than `FormatVersion` refused (`errors.Is(err, ErrFormatTooNew)`); with a first handle open, config.yaml's format raised past `FormatVersion` makes a second Open of the same root fail with `ErrFormatTooNew`, and a call on the first handle fails with it too.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./store`; `go doc -all ./store | grep -c internal/` prints 0.
**Commit:** `feat(store): add the public store package with open, init and close`

## 13. The public package reads one Issue or Note and resolves names — ✅ DONE (2026-12-10)

NOTES (2026-12-10): IDTaken needs an exact-name claim lookup over both kinds that the index did not export (Resolve also matches prefixes, and its refusal errors cannot tell an exact claim from a prefix one), so internal/index/query.go gains `(*Index).IsNameClaimed`, built on the existing snapshotNames.Match; covered through the store tests (closed alias, Note alias, unparsable file).
NOTES (2026-12-10): ValidID is a package-level function `store.ValidID(text) error`, not a `(*Store)` method: it needs no store and takes no context.
NOTES (2026-12-10): Resolve resolves an Issue name (the kind the CLI's id arguments name); a Note is resolved by `Note(ctx, ref)`, which also matches by title as `capcom know show` does (index.ResolveNoteByTitle); a title several Notes share is an *AmbiguousError. Config(ctx) reloads config.yaml but does not refresh the index (it reads no index); Issue, Note, Resolve and IDTaken refresh first.
NOTES (2026-12-10): consequential edit — store/doc.go: made necessary by the new read errors and reads (its sentinel list named only ErrNotStoreRoot, ErrFormatTooNew and ErrClosed).

**What:**
**Goal:** `(*Store)` exports `Issue(ctx, ref)` and `Note(ctx, ref)` returning facade types with every field (ext included) and the etag, `Config(ctx)` (statuses with categories, types), `Resolve(ctx, name)` (id, alias, prefix as the CLI), `ValidID(text) error` and `IDTaken(ctx, id) (bool, error)` covering open and closed Issues, Notes and aliases.
**Approach (assumed at the header base):** each read refreshes the shared index first, then reads through `index.Index` and `nodestore`; conversions in `store/convert.go`; errors map to `ErrNotFound` and `*AmbiguousError`. Depends on items 9 and 12.
**Files:** store/types.go, store/convert.go, store/read.go, store/errors.go, store/read_test.go
**Read first:** internal/cli/show.go — issue show read path; internal/cli/know_show.go — ResolveNoteByTitle; internal/index/query.go — Resolve, ResolvePrefix, IssueNames, NoteNames;
internal/index/notes.go — ResolveNote; internal/tree/ids.go — ValidateID
**Tests:** external: read an Issue with ext and a Note; a hand edit is seen by the next read; prefix resolve; ambiguous prefix; `IDTaken` true for a closed Issue's alias.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./store`; `go doc -all ./store | grep -c internal/` prints 0.
**Commit:** `feat(store): read issues and notes and resolve names`

## 14. The public package reads lists, trees and search — ✅ DONE (2026-12-10)

NOTES (2026-12-10): lists, trees, dep walks and search hits carry new `IssueSummary`/`NoteSummary` types (the index's fields; no body, ext or etag, which only a file read gives) so the reads never open a file per Issue; `Next` alone reads its Issue in full and returns `(Issue, bool, error)`, false when nothing is Ready. Next takes `ReadyOptions` and ignores its Limit and IsNotReadyIncluded.
NOTES (2026-12-10): `Search` runs both kinds in one call and returns `SearchResult` with each kind's hits and an every-word flag per kind (the commands' all/any match); excerpts are always included, every body read in one query. `Deps` mirrors `capcom dep list`'s deps section: the start's deps in file order, a dep naming no Issue as an `IsMissing` step, a second naming of one Issue as a repeat step. A negative `ReadyOptions.Limit` lists all (no error); an unknown `PlanFilter` fails.
NOTES (2026-12-10): the "ready order matches capcom ready" test runs `cli.Run` (`ready --json --no-elsewhere`) in the store root with t.Chdir, not through internal/cli's runCLI harness, which an external store test cannot reach.
NOTES (2026-12-10): consequential edit — store/doc.go: made necessary by the new reads (the package doc now names every read and points at the package example).

**What:**
**Goal:** `(*Store)` exports `Tree`, `Ready`, `Next`, `Deps`, `Dependents`, `Search` (Issues and Notes, with excerpts) and `KnowledgeTree`, each typed; the package doc carries a complete open-and-read example as a runnable `Example`.
**Approach (assumed at the header base):** wrap `index.Index` queries (`internal/index/query.go`, `notes.go`, `search.go`) and `issue` ready logic the way `internal/cli/ready.go`/`next.go` call them. Depends on item 13.
**Regression guard.** Every exported method gets at least one external test (CI's COVERAGE_FLOOR of 90%, .github/workflows/ci.yml), Tree, Next, Deps, Dependents and KnowledgeTree included.
**Closes:** public-read-api
**Files:** store/list.go, store/types.go, store/convert.go, store/example_test.go, store/list_test.go
**Read first:** internal/briefing/ready.go — ReadyList, ReadyListJudged, ReadyOptions; internal/cli/ready.go — readyOptions.listOptions; internal/index/notes.go — SearchNotes;
internal/index/depgraph.go — EntryGraph, DepBranches; internal/outline/outline.go — Issues
**Tests:** external: `ready` order matches `capcom ready` on the same store; search finds an Issue and a Note; `Tree`, `Next`, `Deps`, `Dependents` and `KnowledgeTree` each tested; `Example` passes.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./store`
**Commit:** `feat(store): read the issue tree, ready, deps, search and knowledge`

## 15. The public package writes Issues: create, update, claim, close, reopen, log — ✅ DONE (2026-12-10)

NOTES (2026-12-10): re-derived from the assumption that `(*Store)` can export a write named `Close`: the handle's own `Close() error` (item 12) already holds the name, so the Issue close is `CloseIssue(ctx, ref, reason, CloseOptions)`; Create, Update, Claim, Reopen and AppendLog keep the plan's names.
NOTES (2026-12-10): the lock warning does not call `lock.Worktree.CheckWrites`, which renews the holder's heartbeat when the caller descends from the holder process; ADR 0022 says the facade never takes, renews or breaks a lock. store/write.go's lockWarning mirrors CheckWrites's silent cases (lock free or orphaned, write of the lock's purpose, caller descending from the holder process via proc.Ancestry) without the renewal. An unreadable record comes back as a `LockWarning` with `Err` set.
NOTES (2026-12-10): beyond the plan's ErrConflict/*ConflictError and *FormatError, the write errors map to new sentinels ErrExists (taken id), ErrInvalidValue (ops.ValueError, blank reason or Log text, empty update) and ErrRefused (ops.ChangeError, issue.StatusError, no doing status) plus the existing ErrInvalidID and ErrNotFound/*AmbiguousError, each keeping the internal error's text, so no write failure reaches a program as an unmatchable internal type.
NOTES (2026-12-10): per-call options are typed structs (IfMatch inside IssueUpdate; ClaimOptions, CloseOptions, ReopenOptions, LogOptions); NewIssue takes Body as a string and leaves out the CLI's --why/--acceptance helpers; a zero NewIssue.Created takes now. CloseIssue and Reopen default to the first done / todo status and check a given status is declared (ErrInvalidValue) before ops judges its category (ErrRefused). Log and reopen entries are dated with local time.Now() as capcom log and reopen date them; close and create times are UTC to the second.
NOTES (2026-12-10): consequential edit — store/doc.go: made necessary by the new writes and errors (the package doc listed only the reads and five sentinels).

**What:**
**Goal:** `(*Store)` exports `Create`, `Update` (all fields incl. plan, standing, ext), `Claim`, `Close` (returns newly-Ready ids), `Reopen`, `AppendLog`, each with an optional `IfMatch` and `Author` and a typed result holding the new etag and, under `WithLockCheck`, the lock warning; a stale etag fails with an error matching `errors.Is(err, store.ErrConflict)` and `errors.As(err, **store.ConflictError)`.
**Approach (assumed at the header base):** thin wrappers over `ops.New(istore, index)`; lock warning from `lock.ForWorktree(...).CheckWrites` as `app.lockWarning` (`internal/cli/root.go`) does, honouring ADR 0017's silent cases. Depends on items 3, 10, 14.
**Regression guard.** Every facade write goes through one private helper in store/write.go that acquires the root mutex, refreshes the shared index (the ops Catalog is read, never refreshed), runs the op and returns the written node; every exported method gets at least one external test. `IfMatch` goes on every write but `Create` (`ops.CreateIssue` takes none), `Author` on `AppendLog` and `Reopen` only (item 3). The format test sets ext on a format-7 store and expects `*store.FormatError`'s text; a write without ext there succeeds (the gate is per key line). The lock test acquires with `lock.ForWorktree(istore).Acquire(lock.Claim{Purpose: "<other id>", Process: nil}, ...)` and writes an Issue other than the purpose.
**Closes:** extension-field
**Files:** store/write.go, store/types.go, store/errors.go, store/write_test.go
**Read first:** internal/ops/ops.go — New, NewCloser, Closer.Close; internal/ops/create.go — CreateIssue; internal/cli/root.go — app.lockWarning; internal/lock/write.go — Worktree.CheckWrites, writesOnly;
internal/cli/lock_warn_test.go — newLockWarnStore
**Tests:** external: create/update/close/reopen; create B depending on A then close A lists B as newly Ready; create then update the same Issue; author in the Log; stale etag; ext set and unset; lock warning only with the option; an ext set on a format-7 store fails naming `capcom upgrade`; every exported method tested.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./store`
**Commit:** `feat(store): create, update, claim, close, reopen and log issues`

## 16. The public package writes deps, related links, moves and removes — ✅ DONE (2026-12-10)

NOTES (2026-12-10): store/write.go's write helper gains `writeNaming`, which `write` now calls, so Move can name both `moved.OldID` and `moved.ID` for the lock check as the guard asks; `lockWarning` takes the ids a write names and stays silent when the lock's purpose is any of them (the same rule as lock.writesOnly for one write). Item 15's writes still pass one id.
NOTES (2026-12-10): re-derived from the assumption that internal/cli/related.go has `linkHolder`: item 4 moved it into ops.RemoveRelated, whose Written names the link's holder, so RemoveRelated's IfMatch and result name the holder (the first Issue, else the other).
NOTES (2026-12-10): the new option and result types (LinkOptions, Destination, MoveOptions, MoveResult, RemoveOptions, RemoveResult) live in store/write_links.go beside the methods, keeping to the item's Files list rather than store/types.go. `*RefusalError` matches ErrNotFound for RefusalNotFound and ErrRefused for RefusalSelf/RefusalCycle; `*DependentsError` matches ErrRefused (ErrRefused's doc says so). A refusal of an ambiguous or duplicate name is left to fromResolve (an *AmbiguousError through the wrapped resolver error), not a RefusalError reason.
NOTES (2026-12-10): Move refuses up front with ErrInvalidValue a Destination naming neither a new id nor a new parent, and checks a new id with ValidID (ErrInvalidID), since nodestore reports an invalid id only as a flat *FileError. The removal of an Issue with children, a parent inside the Issue's own subtree and the tree problems beside a move or removal still come back as nodestore's own *FileError/tree errors (no discriminator to map them on); MoveResult/RemoveResult leave out the tree problems and the comment-drop/left-in-place effects.
NOTES (2026-12-10): consequential edit — store/doc.go: made necessary by the new writes and errors (the package doc listed only item 15's writes and its error types).

**What:**
**Goal:** `(*Store)` exports `AddDep`, `RemoveDep`, `AddRelated`, `RemoveRelated`, `Move` (rename and/or reparent) and `Remove` for Issues, with the same IfMatch/result/error contract as item 15.
**Approach (assumed at the header base):** wrappers over the ops functions from items 4 and 5 and `Ops.AddDep`/`RemoveDep`. Depends on items 4, 5, 15.
**Regression guard.** Writes go through item 15's private write helper; every exported method gets at least one external test. store/errors.go maps `*reflist.Refusal` (self, cycle, not found) and `*nodestore.DependentsError` to facade errors (a `*RefusalError` with a Reason, a `*DependentsError` with the ids), asserted with `errors.As`. `Move` passes `moved.OldID` and `moved.ID` to `CheckWrites`, as the CLI's `move` does; `Remove` passes the removed id.
**Files:** store/write_links.go, store/errors.go, store/write_links_test.go
**Read first:** internal/ops/deps.go — AddDep, RemoveDep; internal/cli/related.go — linkHolder; internal/cli/node_verbs.go — move, remove; internal/cli/rm.go — issueRemovalFailure;
internal/nodestore/move.go — Moved; internal/nodestore/remove.go — DependentsError
**Tests:** external: each write; a rename keeps the old id resolvable; a dep cycle refused as a `*RefusalError`; a remove with dependents refused as a `*DependentsError`.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./store`
**Commit:** `feat(store): write deps, related links, moves and removes`

## 17. The public package writes Notes — ✅ DONE (2026-12-10)

NOTES (2026-12-10): store/write.go's writeNaming now delegates to a new private writeShared, which takes the root's store and index, so the Note writes (writeNote in store/notes.go, over ops.NewNotes(store, index, nil)) go through the same write helper as item 15's Issue writes; write.go was not on the item's Files list.
NOTES (2026-12-10): MoveNote reuses item 16's Destination, MoveOptions and MoveResult rather than new Note types; Move's up-front checks and result building moved into checkDestination and movedResult (store/notes.go), which Move and MoveNote both call, behaviour unchanged. RemoveNote gets its own NoteRemoveOptions/NoteRemoveResult, as RemoveOptions carries IsDroppingDeps, which has no Note meaning.
NOTES (2026-12-10): store/errors.go (not on the Files list) maps *ops.GitDirRefError onto ErrInvalidValue in writeSentinel; a Ref of the wrong form is checked in the facade before the write (checkRefs), since knowledge.ValidateRef's error has no type to map. A superseded-by refusal maps through item 16's fromLinkRefusal to a *RefusalError, whose docs now name a Note's superseded-by list. UpdateNote refuses an update that changes nothing with ErrInvalidValue, as Update does for an Issue; ops.Notes.Update itself does not refuse one.
NOTES (2026-12-10): consequential edit — store/write_links.go: made necessary by MoveNote reusing Destination/MoveOptions/MoveResult (their docs named Issues only).
NOTES (2026-12-10): consequential edit — store/types.go: made necessary by UpdateNote reusing Replacement (its doc named an Issue's body only).
NOTES (2026-12-10): consequential edit — store/doc.go: made necessary by the Note writes (the package doc listed only the Issue writes).
NOTES (2026-12-10): consequential edit — store/errors.go: ErrExists, ErrInvalidValue, ErrRefused and RefusalError/RefusalReason docs made incomplete by the Note writes. A Note id an Issue already has is not refused (the claim check is per tree), so AddNote's ErrExists covers other Notes only.
NOTES (2026-12-10): pre-existing: ErrExists's doc says an Issue Create is refused for an id a Note already has; nodestore's claim check is per tree, so that sentence may be inaccurate (not checked here).

**What:**
**Goal:** `(*Store)` exports `AddNote`, `UpdateNote` (retire and unretire included), `MoveNote`, `RemoveNote` with the item-15 contract; none of them writes AGENTS.md.
**Approach (assumed at the header base):** wrappers over `ops.NewNotes(istore, index, nil)` (item 6). Depends on items 6, 15.
**Regression guard.** Writes go through item 15's private write helper; every exported method gets at least one external test. The AGENTS.md test seeds the block first (`agents.Sync(root, "AGENTS.md", knowledgeDir, shape, agents.ModeWrite)`), then adds a top-level Note and compares bytes: `Init` writes no AGENTS.md, and `ModeRefresh` leaves a missing file or one without the block untouched, so an unseeded test cannot fail.
**Files:** store/notes.go, store/notes_test.go
**Read first:** internal/cli/know_add.go — addNote, syncAgents; internal/cli/know_update.go — updateNote; internal/ops/notes.go — EditSuccessors; internal/cli/node_verbs.go — noteVerbs;
internal/agents/block.go — Sync, ModeRefresh, ModeWrite
**Tests:** external: each write; a top-level Note add leaves a seeded AGENTS.md byte-identical.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./store`
**Commit:** `feat(store): write notes`

## 18. The public package runs a batch, all or none — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the ops are a sealed interface `Op` (marker method `isOp`) with value types CreateOp{Issue NewIssue}, UpdateOp{Ref, Change IssueUpdate}, DepAddOp{Ref, Dep, Options LinkOptions}, CloseOp{Ref, Reason, Options CloseOptions} and LogOp{Ref, Text, Options LogOptions}, reusing the single writes' option types so IfMatch and Author each live in one place; Apply takes no options (no dry run). A pointer op, a nil op or an UpdateOp that changes nothing fails with a *BatchError matching ErrInvalidValue before any op runs (the batch runner itself rewrites an empty update unchanged, as capcom apply does). An empty ops slice writes nothing and succeeds.
NOTES (2026-12-10): store/write.go (not on the Files list): writeShared now runs through a new private writeOnRoot (mutex, index refresh, lock warning; the op maps its own failure), which Apply also calls, so the batch goes through the same write helper without fromWrite re-mapping its *BatchError; lockWarning now takes one id list per write and stays silent only when every write names the lock's purpose (namesOnly, the rule of lock.writesOnly), so a batch warns unless every op names the purpose, as capcom apply's commitBatch does. Single writes pass one list, behaviour unchanged.
NOTES (2026-12-10): internal/batch/run.go's runner.create keeps an Op.Create.Created that is already set instead of always overwriting it with the batch's time, so a CreateOp keeps NewIssue's documented Created contract; Parse never sets it, so capcom apply is unchanged. Tested in internal/batch and store.
NOTES (2026-12-10): BatchError.Index counts from 0 (the ops slice index), unlike batch.OpError's position from 1; errors map as the single writes' (fromWrite) plus batch.ErrIfMatchCreated onto ErrInvalidValue and *batch.CategoryError onto ErrRefused. A commit refusal (file changed outside the process between staging and landing) is not a *BatchError: it comes back as fromWrite maps nodestore's CommitFailure. The plan's cleanup warnings after a landed batch are not reported, as the single writes drop their Effects. A context that ended after the ops ran writes nothing.
NOTES (2026-12-10): consequential edit — store/doc.go: made necessary by Apply and *BatchError (the package doc listed only the single writes and their error types).

**What:**
**Goal:** `(*Store).Apply(ctx, []Op, ...)` takes typed create, update (ext included), dep add, close and log ops with optional IfMatch and Author, and writes all or nothing, returning per-op results.
**Approach (assumed at the header base):** build `[]batch` ops and run `batch.Run` over `stage.New` + `ops.Staged` and commit with the overlay plan as `internal/cli/apply.go` (`apply`, `commitBatch`) does; any Author threads into log ops. Depends on items 15, 17.
**Regression guard.** The batch goes through item 15's private write helper (refresh before staging). `batch.Op` gets an `Author` field, set by the facade only and never parsed from YAML (apply's ops stay as they are), which `runner.write` passes to `AppendLog` (internal/batch/run.go).
**Closes:** public-write-api
**Files:** store/batch.go, store/batch_test.go, internal/batch/parse.go, internal/batch/run.go, internal/batch/run_test.go
**Read first:** internal/cli/apply.go — apply, commitBatch; internal/batch/run.go — Run, runner.write; internal/batch/parse.go — Op; internal/stage/overlay.go — New; internal/stage/plan.go — Overlay.Plan;
internal/nodestore — Kind.CommitFailure
**Tests:** external: a batch that fails on its third op writes nothing (tree byte-identical); a batch log op records its author; internal/batch: an `Op` with an Author records it.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./store ./internal/batch`
**Commit:** `feat(store): run a batch of issue writes, all or none`

## 19. Prove the public package safe for concurrent use — ✅ DONE (2026-12-10)

NOTES (2026-12-10): no race found and no facade fix needed; the mixed test fails ("id not found") when writeOnRoot skips the refresh before a write, so it guards item 15/18's write-path refresh.
NOTES (2026-12-10): the conflict test races an Update and an AppendLog with one etag over two handles, 10 rounds, rather than two Updates.
NOTES (2026-12-10): the mixed test takes about 57 s under -race on the Pi 5 (3.4 s without).

**What:**
**Goal:** the package doc's concurrency section names what is safe (every `*Store` method, many handles per root) and what is not (a CLI process writing the same store keeps today's guarantees); a test running parallel reads and writes on one root under `-race` finds no race and no lost write, and two writes with the same etag end in one success and one `ErrConflict`.
**Approach (assumed at the header base):** the mutex from item 12 carries the guarantee; fix any race the test finds in the facade, not by locking inside `internal/`. Depends on item 18.
**Regression guard.** Every facade write refreshes the shared index under the root's mutex before resolving (item 15's write helper, item 18's batch path), since ops never refreshes its Catalog; the doc's concurrency section says so. The mixed test includes a Close or Move by one goroutine followed by an AppendLog or Update on the same Issue by another with no read between.
**Closes:** concurrent-api-use
**Files:** store/doc.go, store/concurrent_test.go
**Read first:** store/registry.go — root semaphore, shared index (item 12); internal/ops/ops.go — New, Catalog; internal/nodestore/edit.go — Kind.Edit, recheck; internal/index/refresh.go — Index.Refresh;
internal/index/index_test.go — TestRefresh_ConcurrentIndexesAndAnEdit_NeitherFailsAndBothSeeTheSameRows
**Tests:** 8 goroutines × 50 mixed ops over two handles, a close or move then a log on the same Issue among them; final Log holds every appended entry.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 -race ./store -run Concurrent`
**Commit:** `test(store): prove the store package safe for concurrent use`

## 20. Refresh reports outside changes — ✅ DONE (2026-12-10)

NOTES (2026-12-10): re-derived from the assumption that every own write needs its snapshot updated in item 15's helper and the batch path separately: every write, Note writes and Apply included, now runs through writeOnRoot (store/write.go), so the post-write refresh and re-baseline sit there once; store/batch.go, store/write_links.go and store/notes.go needed no change.
NOTES (2026-12-10): store/store.go is not in Files: it holds the Store struct (the per-handle change tracker field) and open (the baseline taken at Open, refreshing first when another handle already opened the root's index).
NOTES (2026-12-10): consequential edit — store/doc.go: made necessary by the new Refresh method; the package doc enumerates the reads and now names Refresh and Changes.
NOTES (2026-12-10): the index stamp is the files row's path plus a new stored content etag (files.etag), not the stat fields, so a same-size edit inside one mtime tick is still reported and a touch is not; this raises the index schema version from 13 to 14 (one rebuild). The cheap check is a meta `generation` token every writing refresh renews, so a read whose refresh wrote nothing skips the stamp diff.
NOTES (2026-12-10): ownership is per handle (DECISION): a write through another handle on the same root is reported to this handle. Every facade write now runs one extra index refresh after it lands (to re-baseline), worth watching in item 21's create and close budgets. If that post-write refresh fails, the write still succeeds and the next call takes the baseline without accumulating, so outside changes in that window go unreported.

**What:**
**Goal:** `(*Store).Refresh(ctx)` returns `Changes{Added, Changed, Removed}` for Issues and Notes, holding exactly the outside changes since Open or the previous call — found by every refresh, including those reads make, and by a CLI process that refreshed the index in between; the facade's own writes never appear.
**Approach (assumed at the header base):** each handle keeps a snapshot id → (etag, path) of Issues and Notes taken at Open; after every refresh it diffs the index's entries against it and accumulates; each own write updates the snapshot directly. A differing etag or path is changed; an id present only on one side is added or removed. Depends on items 15 and 17.
**Regression guard.** The snapshot is updated in item 15's private write helper and in the batch path, so every own write (items 15-18) is suppressed; add store/batch.go and store/write_links.go to Files as needed. Per write: refresh and accumulate, write, refresh again and re-baseline without accumulating (a rename rewrites dependents and moves a subtree; a remove drops others' deps). `index.Entry`/`NoteEntry` hold no etag: add an internal/index accessor returning path → stamp (the files row) or a stored content etag, diff on it, and compare a cheap index generation first to hold item 21's budgets. The `git mv` test git-adds the store and creates `.capcom/issues/<parent>/` first; the item states whether another handle's write on the same root counts as own.
**Closes:** report-external-changes
**Files:** store/changes.go, store/read.go, store/write.go, store/write_links.go, store/notes.go, store/batch.go, internal/index/, store/changes_test.go
**Read first:** internal/index/schema.go — schemaStatements (files table); internal/index/index.go — Entry, loadAllIssues; internal/index/notes.go — NoteEntry; internal/index/refresh.go — Refresh, readRefresh;
internal/nodestore/move.go — Moved; internal/nodestore/remove.go — Removed
**Tests:** external: edit, add and remove a file behind the package, plus a reparent by `git mv`; one `Refresh` reports exactly those; an own write (a rename and a remove with dependents included) reports nothing; a change consumed by a read still appears once.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 ./store -run Changes`; `GOMEMLIMIT=2GiB go test -count=1 ./internal/index`
**Commit:** `feat(store): report outside changes on refresh`

## 21. Benchmark the public package at 10,000 Issues — ✅ DONE (2026-12-10)

NOTES (2026-12-10): measured on the Pi 5 at f1325ed, two runs: cold build 6.38/3.59 s (within 10 s); warm refresh 621/332 ms, ready 868/616 ms, show 290/288 ms, search 354/343 ms, create 2.28/2.24 s, close 1.59/1.42 s, all over budget; six Issues filed under embed-as-datastore, one per operation over budget (scale-*-budget).
NOTES (2026-12-10): every read refreshes first, so the ~330 ms warm refresh alone exceeds the 200 ms read budget; a CPU profile of create puts about half of a write in nodestore's whole-tree load and parse (tree.LoadContentFS) and most of the rest in the post-write index refresh; recorded in the Note and the filed Issues.
NOTES (2026-12-10): the generator writes files only (never commits), as the library leaves them; b.TempDir is tmpfs on this host, recorded in the Note; the store's numbers vary run to run (cold build 3.6 to 6.4 s), so the Note keeps both runs.

**What:**
**Goal:** a benchmark generates 10,000 Issues (9,000 in `issues-closed/`) and 300 Notes and measures cold index build, warm refresh, ready, show, search, create and close; the numbers, budgets and machine are recorded in Note `store-layout-scale`; one Issue under `embed-as-datastore` is filed per operation over budget.
**Approach (assumed at the header base):** generator writes files directly in a temp git repo once per benchmark run; `b.Run` per operation; cold build removes the index file before Open. Depends on items 14, 15, 20.
**Closes:** scale-benchmark
**Files:** store/bench_test.go, .capcom/knowledge/store-layout/store-layout-scale.md, .capcom/issues/embed-as-datastore/
**Read first:** .capcom/issues/embed-as-datastore/scale-benchmark.md — Acceptance; internal/index/index.go — Open, Path, removeIndexFiles; internal/store/store.go — Open, Init;
internal/store/store_test.go — git init helper; .capcom/knowledge/store-layout.md
**Tests:** the benchmark itself.
**Acceptance:** `GOMEMLIMIT=2GiB go test -count=1 -run '^$' -bench . -benchtime 5x ./store`; `capcom know show store-layout-scale`
**Commit:** `test(store): benchmark the store package at 10,000 issues`

## 22. Document the Go API for users — ✅ DONE (2026-12-10)

NOTES (2026-12-10): the site sidebar is driven by page frontmatter, so go-api.md takes `sidebar: { order: 6 }` after Compatibility (5); index.md's Next steps gains the page as its last entry. compatibility.md's Deprecation section now says the Go API is not covered while experimental. The page's two Go snippets were compiled with go vet in a throwaway package inside the module, then removed.

**What:**
**Goal:** `docs/site/reference/go-api.md` describes the package (open/init, reads, writes, batch, change report, errors, concurrency, the experimental label and the `Go API (breaking):` CHANGELOG rule) and `docs/site/reference/compatibility.md` states its stability promise; the site navigation lists the page.
**Approach (assumed at the header base):** follow the frontmatter and nav of the existing reference pages. Depends on item 20.
**Regression guard.** compatibility.md says every promise names its test and only two are policy, and its Deprecation section warns a minor release before any removal: put the Go API under "What may change in any release", mark its CHANGELOG rule as policy, and update the intro's count of untested promises and the frontmatter `description`.
**Files:** docs/site/reference/go-api.md, docs/site/reference/compatibility.md, docs/site/index.md
**Read first:** docs/site/reference/compatibility.md — intro, What may change in any release, Deprecation; docs/site/reference/apply-file.md — frontmatter, sidebar order; docs/site/index.md — Next steps list;
.capcom/knowledge/docs-layout.md — page frontmatter rule
**Tests:** none (docs).
**Acceptance:** `test -f docs/site/reference/go-api.md`; `grep -n 'Go API (breaking)' docs/site/reference/go-api.md docs/site/reference/compatibility.md`
**Commit:** `docs: document the Go store package`
