# capcom skill: filing guidance, a Briefing hint and a guided setup skill

**Goal:** The capcom skill teaches filing and editing as well as the work loop; a repository whose
agents never get the capcom block is told so by the Briefing; and a `capcom-setup` skill walks the
user through every setup choice, backed by a new `capcom init --dry-run`.
**Date:** 2026-12-11
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** 16d2cc9
**Closes:** skill-filing-guidance; guided-setup-skill

**Sources:**
- `.capcom/issues/skill-filing-guidance.md`, `.capcom/issues/guided-setup-skill.md` (each `## Acceptance` is binding)
- Notes `issue-workflow`, `managed-block`, `briefing`, `store-config`, `docs-layout`, `coding-conventions`, `cli-test-harness`, `baseline-writing-notes`
- `plugins/capcom/skills/capcom/SKILL.md`, `docs/site/agents/agent-setup.md`, `docs/site/agents/briefing.md`

**Ratified design calls (Airic, 2026-12-11):**
- **Open questions:** type `task` + label `question` (or `decision`); acceptance ends "the answer is recorded as a Note"; on answer, add the Note and close with a `--reason` naming it. No new default types.
- **Store-only writes:** filing or editing Issues and Notes needs no Tree lock; a write that warns still means ask the user. Never commit unasked; at turn end name the uncommitted `.capcom/` files, unless the repository's guide says otherwise.
- **Reach without the plugin:** only the Briefing line (option a). No `capcom check` change, no skill export from the binary.
- **Prime line:** text `agent guide: no capcom block in <agents.file>; run capcom agents so every agent learns the commands, or install the capcom Claude Code plugin`; `--json` key `agents_block: "missing"`; silent when the block exists (current or stale).
- **Setup skill:** a separate `capcom-setup` skill in `plugins/capcom/skills/capcom-setup/`; the main skill's section 2 points to it.
- **Detection:** new `capcom init --dry-run`: reports only the facets whose flags are given, writes nothing; JSON hook values `present` / `would-add`, `created` lists the paths it would create, `dry_run: true`; text `would add …` / `already runs …`.
- **Outside link:** a block file linking outside the working tree gives no Briefing line.
- **Dry-run notes:** a dry run prints no follow-up notes and no git_config.

**Standing requirements:**
- skills: coding-standards
- After a command, flag or help-text change: `go run ./cmd/gendocs` and commit the result.
- Tests: single packages with `GOMEMLIMIT=2GiB`, never `./...` with `-race`, never two at once.
- Any deviation from item text lands as a dated NOTES line under the item.

**Out of scope:**
- `capcom check` reporting a missing block; exporting the skill from the binary (option b).
- New default issue types; seeded baseline Notes for the store-only rule.
- `--body-append` behaviour (only documented); agent-eval scenarios.

**Regression check (2026-12-11, 16d2cc9):**
- 1: guard folded (decision 1; `decisions` record list).
- 2: guard folded (decision 2; Tree lock carve-out; full Acceptance grep).
- 3: guard folded (decision 3; golden and pinned prime tests, line position, Sync errors, outside link, json-output.md); then decision 3: an outside link stays silent, internal/agents/block.go joins Files.
- 4: recast (decision 4); guard folded (no `dryRun` flag on `Init`; Status/Added doc comments); then guard folded (Stat for directories, Lstat for config.yaml; read and merge errors only; error tests over `unusableFiles`; doc-comment rule incl. wrapped sites and package doc) and decision 4 (config at MissingFormat without config.yaml).
- 5: guard folded (reuse const `flagDryRun`, `IsDryRun`; every dry-run text line stated; Goal wording); then decision 5: a dry run drops every follow-up note and JSON `git_config`.
- 6: guard folded (tree-built binary; Step 0 on a repo without `.capcom/`; `agents.file` before `capcom agents`; Recommended count); then decision 6: Recommended count ≥ 8, one per step.
- 7: guard folded (decision 7).

## 1. Record the two filing conventions as decision Notes — ✅ DONE (2026-12-11)

NOTES (2026-12-11): each record has a parent and a `-decision` child only, as the item's adr-0023 shape names; the options weighed against them (a question/decision type, a lock or auto-commit for store writes) sit in the decision bodies, not in a separate `-rejected` child.

**What:**
**Goal:** Knowledge holds two decision Notes under `decisions`: `adr-0024` (open questions and
decisions are filed as Issues labelled `question` / `decision`, answered by a Note) and `adr-0025`
(store-only writes need no Tree lock and are never committed unasked; the agent names uncommitted
`.capcom/` files at turn end unless the repository's guide says otherwise), each with its reason.
**Approach (assumed at the header base):** Follow the shape of `adr-0023` (`capcom know tree adr-0023`:
a parent Note plus a `-decision` child). Write with `capcom know add --parent decisions …`; add a Ref
to `plugins/capcom/skills/capcom/SKILL.md` on each. Text from the header's ratified calls; the lock
rule cites ADR 0017 (the lock is signalled, not enforced). Update `docs/adr/README.md` only if it
lists records by number.
**Regression guard.** adr-0025 frames the store-only rule as the scope of the existing lock advice, not an exception to it: "a multi-file change" in the Managed block and the Briefing means a change to the working tree's code or docs; filing or editing Issues and Notes through capcom is not one. No change to the Managed block text (internal/agents/block.go) or the Briefing lock lines (internal/cli/prime.go) or their goldens.
Append `adr-0024` and `adr-0025` lines to the record list in `.capcom/knowledge/decisions.md` (it ends at `adr-0023`; `capcom know show decisions` is the lookup `docs/adr/README.md` names); `docs/adr/README.md` lists no numbers and stays.
**Files:** .capcom/knowledge/decisions.md; .capcom/knowledge/decisions/adr-0024.md; .capcom/knowledge/decisions/adr-0024/; .capcom/knowledge/decisions/adr-0025.md; .capcom/knowledge/decisions/adr-0025/
**Read first:** .capcom/knowledge/decisions.md — record list; .capcom/knowledge/decisions/adr-0023.md — Status line, reading-order summary; .capcom/knowledge/decisions/adr-0023/adr-0023-decision.md; .capcom/knowledge/decisions/adr-0010/adr-0010-decision.md — Shape;
.capcom/knowledge/issue-workflow.md — "The lock is signalled, not enforced"; docs/adr/README.md
**Tests:** none (knowledge only).
**Acceptance:**
- `capcom know show adr-0024 adr-0025` prints both; `capcom check` reports no problems.
**Commit:** `docs(decisions): record the open-question and store-only-write conventions`

## 2. Add a "Filing and editing" section to the capcom skill — ✅ DONE (2026-12-11)

NOTES (2026-12-11): the `capcom create` and `capcom apply` bullets left the work loop for the new section; the Tree lock paragraph (now section 5) scopes its advice to code or docs and adds "filing or editing Issues and Notes needs none (adr-0025)".
NOTES (2026-12-11): skill-filing-guidance's third Acceptance bullet (Briefing tells a repo without the block how to get the guidance) is item 3's, so the ticket only closes once item 3 lands.

**What:**
**Goal:** `plugins/capcom/skills/capcom/SKILL.md` has a section "Filing and editing" that answers
gaps 1–7 of `skill-filing-guidance`, each in a bullet or a pointer to the command that answers it:
pick the record (Issue / Note / `capcom log`; "describe the repo" is a Note); search first
(`capcom search`, `capcom know search`, `capcom list <id>...`); the body (what, why,
`## Acceptance`; a fact neither the user nor the code gives is asked for or written as an `Open:`
line, never guessed); a linked set via one file, `capcom apply --dry-run`, then `capcom apply`;
grouping with `--standing` and `capcom mv <id> --parent <id>`; open questions per adr-0024;
editing (`--body-append` adds at the very end, after `## Acceptance`; use
`--body-replace-old` / `--body-replace-new` to change the description or a list); store-only
writes per adr-0025.
**Approach (assumed at the header base):** Insert as a new section between "3. Work loop" and
"4. Tree lock", renumbering the later section; keep it ≤ 25 lines, flags stay in `--help`. Remove
`create`/`apply` bullets from the work loop that the new section supersedes so nothing is said twice.
Name the Notes by id so an agent can `capcom know show` them. The closing "AGENTS.md wins" line stays.
**Regression guard.** The "Filing and editing" section states the store-only rule as that scoping (per adr-0025), so it agrees with the AGENTS.md block rather than differing from it, and the closing "AGENTS.md wins" line stays.
The "4. Tree lock" paragraph is edited, not only renumbered: its "a change that spans several files or commits outside an Issue" carves out store-only writes ("filing or editing Issues and Notes needs none, adr-0025"). The Acceptance grep checks every term the Goal names.
**Files:** plugins/capcom/skills/capcom/SKILL.md
**Read first:** plugins/capcom/skills/capcom/SKILL.md — "3. Work loop" create/apply bullets, "4. Tree lock", closing AGENTS.md line; .capcom/issues/skill-filing-guidance.md — gaps 1-7, Wanted A;
internal/agents/block.go — lockOpening; internal/cli/prime.go — worktreeLockFree
**Tests:** none (skill text).
**Acceptance:**
- `grep -n "Filing and editing\|body-replace-old\|question\|apply --dry-run\|uncommitted\|know search\|Open:\|--standing\|mv .*--parent\|adr-0024\|adr-0025\|capcom log" plugins/capcom/skills/capcom/SKILL.md` hits each.
- Every command named exists: run `capcom <cmd> --help` for each command the section names.
Depends on item 1.
**Commit:** `docs(plugin): teach filing and editing in the capcom skill`

## 3. Briefing names a missing capcom block — ✅ DONE (2026-12-11)

NOTES (2026-12-11): the Briefing field is `AgentsFileWithoutBlock string` (the configured block file name, empty otherwise) rather than the plan's example `IsAgentsBlockMissing bool`, so the CLI line can name `<agents.file>` from one field; `agents.Status` gains `IsOutside bool`, set by reconcile for a block file linking outside the working tree.
NOTES (2026-12-11): prime's `--help` long text (primeLong) does not mention the new line; it was left unchanged, so no gendocs run was needed.

**What:**
**Goal:** `capcom prime` prints `agent guide: no capcom block in <agents.file>; run capcom agents so
every agent learns the commands, or install the capcom Claude Code plugin` as its last line, and
`--json` carries `"agents_block": "missing"`, exactly when the configured block file holds no
Managed block (missing file or no markers); with a current or stale block neither appears. The
`--additional-context` (Copilot) output carries the same line.
**Approach (assumed at the header base):** `internal/briefing`: `Compose` gains a source reading
`agents.Sync(root, s.Config.Agents.File, s.KnowledgeDir(), agents.ShapeOf(s), agents.ModeInspect)`;
`StateAbsent` sets a new `Briefing` field (e.g. `IsAgentsBlockMissing bool`); an `*agents.Error`
(tangled markers) sets nothing, since check already reports it. Add it to `readSources` in source
order with its own `Section`. `internal/cli/prime.go`: render after the health lines; add the JSON
field to `primeData` (`omitempty`). Update `docs/site/agents/briefing.md` with the line.
**Regression guard.** The new Briefing field is copied in Briefing.absorb as well as set by its source in readSources; a test composes a Briefing through Compose (not only the source function) and asserts the field survives.
The line goes after the check line, before any `elsewhere:` lines (textRenderer.Render writes those after Text), not "as its last line"; briefing.md says the same. Any Sync error, `*agents.Error` or other, sets nothing and records no Failure (check reports or fails on the same call); no new `Section` constant.
A block file that links outside the working tree stays silent: the Briefing line appears only when the block file is missing or holds no markers; internal/agents exposes the distinction (e.g. a Status flag set by reconcile) and internal/agents/block.go joins Files.
The golden store never runs `capcom agents`: regenerate prime.golden.json (`go test ./internal/cli -run TestGolden_ReadKinds -update`); append the agent-guide line to the want of TestPrime_FixtureStore_PrintsTheBriefing and TestPrime_UnsharedRef_IsListedAfterTheBrokenRefs, not change newPrimeStore. json-output.md's prime member list, briefing.md's JSON table and its front-matter description name `agents_block`.
**Files:** internal/agents/block.go; internal/briefing/briefing.go; internal/briefing/briefing_test.go; internal/cli/prime.go; internal/cli/prime_test.go; internal/cli/testdata/json/prime.golden.json; docs/site/agents/briefing.md; docs/site/reference/json-output.md
**Read first:** internal/briefing/briefing.go — Compose, readSources, Briefing.absorb; internal/agents/block.go — Sync, reconcile, resolveGuide; internal/check/agents.go — checker.agentsBlock;
internal/cli/prime.go — renderBriefing, primeData; internal/cli/output/output.go — textRenderer.Render; internal/cli/prime_test.go — TestPrime_FixtureStore_PrintsTheBriefing, TestPrime_UnsharedRef_IsListedAfterTheBrokenRefs;
internal/cli/golden_read_test.go — TestGolden_ReadKinds
**Tests:** briefing: store without AGENTS.md → field set; with a current block → unset; `agents.file`
naming another file without block → set; a block file linking outside the working tree → unset; through Compose → the field survives absorb. CLI: prime text and `--json` with and without the block,
asserting the exact line above; `--additional-context` contains it; the two pinned prime tests' wants gain the line; the prime golden regenerated.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/briefing ./internal/cli -run 'Prime|Compose|Briefing|TestGolden'`
- `go vet ./internal/briefing ./internal/cli`
**Commit:** `feat(prime): name a missing capcom block in the Briefing`

## 4. Inspect variants of the init installers — ✅ DONE (2026-12-11)

NOTES (2026-12-11): names chosen: hooks.Inspect(root, target), InspectApogee, InspectCopilot, InspectMergeAttribute; store.InspectInit(cwd) returns (*Store, []string, error) like Init. All four installers now share one private read+merge step (planFile) and write step (installFile) in settings.go; Install/InstallMergeAttribute adapt via mergeTarget/mergeAttribute and statusOf.
NOTES (2026-12-11): InspectInit leaves Init untouched (own Stat for the three directories, Lstat for config.yaml); a Stat/Lstat failure other than not-exist is returned as "<rel>: <err>", where Init would instead attempt the Mkdir and report its error.
NOTES (2026-12-11): the shared inspect test helpers (inspector, assertInspectFreshTree, assertInspectAfterInstall, assertInspectFailsAsInstall, contentEntry) live in settings_test.go, since helpers_test.go is outside Files; Inspect's fresh-tree and after-install tests run for both Claude and Codex targets.

**What:** Recast at the regression check (2026-12-11).
**Goal:** `internal/hooks` offers, for each installer (`Install` per `Target`, `InstallApogee`,
`InstallCopilot`, `InstallMergeAttribute`), an inspect function returning the same `Status`
(`Added` meaning "would add", or present) and the same errors without writing any file; and
`internal/store` offers a function returning the paths `Init` would create, creating nothing.
**Approach (assumed at the header base):** Split each installer into a pure "compute merged content
and status" step and a write step; `Install*` calls both, `Inspect*` only the first — one code path,
no duplicated merge logic. In `store`, factor `Init`'s create loop so a `dryRun` flag (or a sibling
`InitPaths(cwd)`) reports what `createDir` / `createConfig` would create. Existing tests stay green.
**Regression guard.** The store dry function returns the located *Store with its config loaded (from config.yaml when present) together with the paths Init would create, so item 5 can build initData (Root, Agents.File for initText) in a fresh repo without creating anything. For an existing store without config.yaml, the store dry function's config is the one loadConfig's missing branch yields (Default() at MissingFormat), not Default(); for a fresh repo it is the config init would write.
No `dryRun` flag on `Init`: `Init(cwd)` keeps its signature (its callers store/store.go, internal/cli/init.go, internal/recap, internal/ui tests are outside Files). Keep os.Stat for the three directories and os.Lstat for config.yaml in the sibling (createDir uses Stat, createConfig Lstat; Lstat on directories would refuse a symlinked `.capcom`). Init's own stat calls and error wording (`<rel>: exists and is not a directory`, `<rel>: <err>`) stay as they are.
The Goal's "the same errors" reads: the same read and merge errors (readWorktreeFile, Merge/MergeApogee/MergeCopilot); a write failure surfaces only from the installer. Inspect = readWorktreeFile + the Merge step, no writability probe.
State the rule rather than a grep: every comment that defines Status, Added or Present, and the package doc's enumeration of pure/installing functions (settings.go:1-12), covers the inspect variants. Grep for `whether it$` as well as the single-line forms (copilot.go and gitattributes.go wrap "whether it / wrote").
**Files:** internal/hooks/settings.go; internal/hooks/apogee.go; internal/hooks/copilot.go; internal/hooks/gitattributes.go; internal/hooks/settings_test.go; internal/hooks/apogee_test.go; internal/hooks/copilot_test.go; internal/hooks/gitattributes_test.go; internal/store/store.go; internal/store/store_test.go
**Read first:** internal/hooks/settings.go — Install, readWorktreeFile, writeWorktreeFile, Merge, Status, Added, Present; internal/hooks/apogee.go — InstallApogee, MergeApogee; internal/hooks/copilot.go — InstallCopilot, MergeCopilot; internal/hooks/gitattributes.go — InstallMergeAttribute, AppendMergeAttribute;
internal/store/store.go — Init, locate, createDir, createConfig, loadConfig, relative; internal/store/store_test.go — newRepo, TestInit_NewRepository_CreatesStoreLayout, TestInit_StoreDirIsAFile_FailsNamingItAndCreatesNothing, TestInit_ExistingStoreWithoutConfig_WritesKeylessTemplateAtFormatOne;
internal/hooks/helpers_test.go — unusableFiles, entryMode; internal/cli/init.go — newInitCommand, installHooks, installMergeDriver (item 5's consumer of Root, WorktreeRoot, Config.Agents.File)
**Tests:** per installer: inspect on a fresh tree → `Added`, file absent afterwards; after install →
present; each of helpers_test.go `unusableFiles` (symlink, named pipe, >1 MiB) → same error as install, for every inspect variant; refused content → same error as install, only for the settings, apogee and Copilot variants. Store: fresh repo → `.capcom`, issues,
knowledge, config.yaml listed, the returned *Store's Root and default Config.Agents.File set, and nothing created; existing store → empty, config read from config.yaml; existing store without config.yaml → config.yaml listed, Config at MissingFormat; a `.capcom` file → the same error as TestInit_StoreDirIsAFile_FailsNamingItAndCreatesNothing.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/hooks ./internal/store`
**Commit:** `refactor(hooks): add inspect variants of the init installers`

## 5. capcom init --dry-run — ✅ DONE (2026-12-11)

NOTES (2026-12-11): the four install* helpers now share one private installOutcome that maps the Status (or the error, through hooksFailure) to the initData value and the "added …" / "would add …" / present line; the real-run text and JSON are unchanged.
NOTES (2026-12-11): a dry run on an existing store prints no "capcom store already initialized at <root>" line either: it opens with `dry run: nothing written`, then only the would create / would add / already lines, per the item's regression guard.

**What:**
**Goal:** `capcom init --dry-run [hook flags]` writes nothing and reports per the ratified
**Detection** call: `created` lists the paths `init` would create; each named facet is `present` or
`would-add`; JSON carries `"dry_run": true`; text says `would create <path>`, `would add the capcom
prime hooks to <path>` (wording mirrors the real lines) or the existing `already runs …` line; the
merge-driver git config text is not printed. The CLI reference is regenerated.
**Approach (assumed at the header base):** `internal/cli/init.go`: a `flagDryRun` bool; each
`install*` helper takes the mode and calls the item-4 inspect function; `initData` gains `DryRun bool
json:"dry_run,omitempty"`; add a `would-add` constant beside `claudeHooksAdded`/`claudeHooksPresent`.
Update `initLong`/`initExample`. Then `go run ./cmd/gendocs`.
**Regression guard.** Reuse the package's const `flagDryRun` (internal/cli/apply.go) with a local `isDryRun := false`; the field is `IsDryRun bool json:"dry_run,omitempty"` (precedent: know_seed.go), not `DryRun`. The Goal's "existing `already runs …` line" reads: a facet already present prints the same line the real run prints for it (`--merge-driver`: `.gitattributes already sets …`).
A dry run opens its text with `dryRunLine` (`dry run: nothing written`) in place of `initialized capcom store at <root>`. A dry run prints `dry run: nothing written` and then only the per-facet lines (would create / would add / already runs); it drops agentsHint, codexFeatureNote, the apogee and Copilot notes and the Claude snippet, and JSON leaves out git_config. The exact-text test asserts that no note appears.
**Files:** internal/cli/init.go; internal/cli/init_test.go; docs/site/reference/cli/capcom_init.md
**Read first:** internal/cli/init.go — newInitCommand, initData, installHooks, installMergeDriver, initText, claudeHooksSnippet; internal/cli/apply.go — flagDryRun, dryRunLine, applyData;
internal/cli/init_test.go — newGitRepo, TestInit_ReRun_IsNoOp, wantMergeDriverLines; internal/cli/know_seed.go — knowSeedData; internal/clidoc/reference_test.go — TestReferenceUpToDate;
docs/site/reference/cli/capcom_init.md
**Tests:** dry-run in a fresh repo with all five flags → no `.capcom/`, no settings files, JSON values
`would-add`; after a real init with the same flags → all `present`, `created` empty; text output
lines asserted exactly, the `dry run: nothing written` opening line included and no note present; JSON has no `git_config`.
**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli -run 'Init'`
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/clidoc`
Depends on item 4.
**Commit:** `feat(init): add --dry-run to report what init would do`

## 6. The capcom-setup skill — ✅ DONE (2026-12-11)

NOTES (2026-12-11): the skill cites the open-question and commit conventions as "capcom's ADR 0024" / "ADR 0025" rather than `capcom know show adr-0024`: those Notes exist only in capcom's own store, and the command exits 3 (not_found) in any other repository.
NOTES (2026-12-11): Step 1 marks one install way Recommended per platform (brew on macOS/Linux, winget on Windows); on a re-run Step 6 (config) is offered only when the user asks, and Step 8 only when files changed, since config.yaml is never "missing"; the plugin cannot be detected, so the skill says it is installed when the skill runs from it.

**What:**
**Goal:** `plugins/capcom/skills/capcom-setup/SKILL.md` exists, triggers on "set up capcom" and
walks the eight steps of `guided-setup-skill` (binary, store, agents in use, agent guide, merge
driver, config, knowledge, commit), each a question with one plain line per option and one
recommended choice, run only on the user's pick.
**Approach (assumed at the header base):** Frontmatter like the main skill (`name: capcom-setup`,
a description naming setup triggers, `license: MIT`). Step 0: detect with
`capcom init --dry-run --claude-hooks --codex-hooks --copilot-hooks --apogee-hooks --merge-driver
--json`, `capcom agents --check --json` and `capcom know seed --dry-run --json`, then offer only what
is missing; when `capcom init --help` lacks `--dry-run`, ask instead of detecting. Questions go
through the agent's question tool (Claude Code: `AskUserQuestion`), else numbered chat options a few
at a time. Config step: keep defaults, or change statuses, types, plans, `ready.hide`, `lock.ttl`;
mention the `question` label convention (adr-0024), not new types. Knowledge step: `know seed`, and
a first Note on what the repo is from the user's own words, never a guess. Commit step: show changed
files, ask whether and where to commit (adr-0025). Claude Code option names the plugin and
`--claude-hooks` for collaborators without it.
**Regression guard.** Step 0 runs `init --dry-run` first; when `.capcom/` is missing, the agent guide and knowledge count as missing and the `agents --check` and `know seed --dry-run` probes are skipped (both fail `not_initialized` there).
The agent-guide step writes `agents.file` / `agents.guides` into config.yaml before running `capcom agents`, and the config step leaves those two keys alone (`agents --check` fails on markers left in AGENTS.md while the block lives elsewhere).
The Recommended count is ≥ 8, one per step. Acceptance runs the tree's binary, not the one on PATH (0.19.0 has no `init --dry-run`).
**Files:** plugins/capcom/skills/capcom-setup/SKILL.md
**Read first:** .capcom/issues/guided-setup-skill.md — Proposed steps, Re-run, Acceptance; plugins/capcom/skills/capcom/SKILL.md — frontmatter, "1. Check the binary";
internal/cli/agents.go — blockAbsent, blockCurrent, blockStale; .capcom/knowledge/store-config.md — agents.file, agents.guides, ready.hide, lock.ttl
**Tests:** none (skill text).
**Acceptance:**
- Build the tree's binary (`go build -o "$TMP/capcom" ./cmd/capcom`) and use it for every check below.
- Every command the skill names runs: `capcom <cmd> --help` for each; the detect command runs in a temp git repo, with and without `.capcom/`.
- `grep -c "Recommended" plugins/capcom/skills/capcom-setup/SKILL.md` ≥ 8.
Depends on item 5.
**Commit:** `feat(plugin): add the capcom-setup skill`

## 7. Point the main skill and the docs at capcom-setup — ✅ DONE (2026-12-11)

NOTES (2026-12-11): the SKILL.md fallback drops the old optional `capcom init --claude-hooks` step to keep the Goal's three steps (init, agents, commit); the hooks choice now lives in capcom-setup's Step 3. The section's trigger also covers "finish or check a setup", matching capcom-setup's description.
NOTES (2026-12-11): README gains a short paragraph under the Quick start block (the Goal's "setup" bullet) besides the plugin bullet; the agent-setup capcom skill bullet now names filing and editing (item 2) instead of the setup commands, which moved to the new capcom-setup bullet.
NOTES (2026-12-11): left untouched although in Read first: .claude-plugin/marketplace.json (its description stays true), docs/site/getting-started/faq.md (plugin line stays true) and llms.txt's install line, which still says "skill plus session hooks" though the plugin now ships two skills.

**What:**
**Goal:** Section 2 of `plugins/capcom/skills/capcom/SKILL.md` points to the `capcom-setup` skill
(keeping a three-line fallback: `capcom init`, `capcom agents`, commit); `docs/site/agents/agent-setup.md`
(plugin section) and `README.md` (setup and plugin bullets) name it as the way to set up a
repository with the plugin; the plugin description in `plugins/capcom/.claude-plugin/plugin.json`
mentions guided setup.
**Approach (assumed at the header base):** Edit in place; docs pages keep their frontmatter and
never pin a version (Note `docs-layout`).
**Regression guard.** docs/site/agents/agent-setup.md's "brings two things" sentence becomes three, adding the capcom-setup skill.
**Files:** plugins/capcom/skills/capcom/SKILL.md; docs/site/agents/agent-setup.md; README.md; plugins/capcom/.claude-plugin/plugin.json
**Read first:** docs/site/agents/agent-setup.md — "Claude Code plugin" section ("brings two things", capcom skill bullet); README.md — "Works with any coding agent" plugin bullet, quick start;
plugins/capcom/skills/capcom/SKILL.md — "2. Set up a repository", description; plugins/capcom/.claude-plugin/plugin.json — description; .claude-plugin/marketplace.json — plugins[].description;
docs/site/getting-started/faq.md — plugin line; llms.txt — install line
**Tests:** none (docs).
**Acceptance:**
- `grep -n "capcom-setup" plugins/capcom/skills/capcom/SKILL.md docs/site/agents/agent-setup.md README.md` hits each.
- `python3 -m json.tool plugins/capcom/.claude-plugin/plugin.json`
Depends on items 2 and 6.
**Commit:** `docs(plugin): point setup at the capcom-setup skill`
