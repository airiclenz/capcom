# capcom init --pi-hooks, and the hooks under OpenRouter's ori

**Goal:** a pi session starts with the capcom Briefing through `capcom init --pi-hooks`, as OMP does
through `--omp-hooks`. The docs say that capcom's hooks also work in agents started through
OpenRouter's `ori`.
**Date:** 2027-01-01
**Status:** unexecuted
**sized for:** ~200k-context host
**base:** 5983f55

**Sources:**
- `.capcom/issues/pi-hooks.md`, `.capcom/issues/ori-hooks-docs.md`
- pi 1.12.0, npm `@earendil-works/pi-coding-agent`: `docs/extensions.md`, `docs/security.md`
- https://openrouter.ai/docs/guides/ori/harness.md, https://openrouter.ai/docs/guides/ori/overview.md
- Commit 5983f55, `capcom init --omp-hooks` (the precedent flag)
- Notes `cli-test-harness`, `error-messages`, `coding-conventions`

**Ratified design calls:**
- **OpenRouter:** no flag of its own; "openrouter" means agents started through `ori` (the user, 2027-01-01).
- **Names:** flag `--pi-hooks`, file `.pi/extensions/capcom.ts`, JSON key `pi_hooks` (writer, after `--omp-hooks`).
- **Separate module:** pi gets its own TypeScript file; its events and package name differ from OMP's (writer).
- **Delivery:** events only mark the Briefing due; `before_agent_start` hands it over, and a `tool_result` does after a mid-run compaction (writer, tried live in pi 1.12.0).
- **Reload:** `/reload` does not brief again once the Briefing was delivered, and a Briefing still due when `/reload` runs is not lost (writer).
- **Existing file:** kept when it runs `capcom prime`, otherwise refused (writer, after `--omp-hooks`).

**Standing requirements:**
- skills: coding-standards
- CLI tests go through `runCLI`, never `t.Parallel()` (Note `cli-test-harness`).
- Tests on this host: `GOMEMLIMIT=2GiB`, one package at a time, never `./...` with `-race`.
- A help-text or flag change regenerates the committed reference: `go run ./cmd/gendocs`.
- Install pi only in a new temp directory with its own `HOME`, never globally.

**Out of scope:**
- A hook for Ori Code (`ori code`), which documents none, and a flag for OpenCode.
- The behaviour of the other installers, and the text of `omp_extension.ts`.
- User-level pi files (`~/.pi/agent/`), and any change to pi's trust settings.

**Regression check (2027-01-01, 5983f55):**
- 1: guards folded (a Briefing still due survives `/reload`; the Goal states the contract)
- 3: guards folded (every count of the agents becomes six; Acceptance covers `briefing.md` and `llms.txt`)
- 4: guard folded (the Goal and Acceptance are checkable facts)

## 1. The pi extension and its installer — ✅ DONE (2027-01-01)

NOTES (2027-01-01): `ompPrimeCall` and `ompForeignMessage` became `extensionPrimeCall` and `extensionForeignMessage`, since the shared `mergeExtension` uses them for both agents.
NOTES (2027-01-01): `run-pi.mjs` (gitignored, not in FILES) gained the two `/reload` cases and one showing no second Briefing once briefed; RPC mode has no `/reload`, so the script adds a test command that calls `ctx.reload()`. The start case uses `new_session`, not the process start.
NOTES (2027-01-01): by the Regression guard's rule, a `/reload` right after a resume, fork or tree move (before any prompt) gives no fresh Briefing when the context still holds an older one.

**What:**
**Goal:** `internal/hooks` exports `PiPath` (`.pi/extensions/capcom.ts`), `InstallPi`, `InspectPi` and `MergePi`. Blank content gives the embedded extension and `Added`; content that runs `capcom prime` comes back unchanged with `Present`; any other content fails as `*Error` naming `PiPath`. `InspectPi` writes nothing. One function holds the merge rule for both agents. Item 2's Goal and live check cover the briefing behaviour.
**Approach (assumed at the header base):**
- New `internal/hooks/pi.go` and `internal/hooks/pi_extension.ts` (`go:embed`). Move the blank, present and foreign cases of `MergeOMP` into one unexported function taking the path and the embedded source; `MergeOMP` and `MergePi` call it.
- The module imports only types, from `@earendil-works/pi-coding-agent`, and default-exports a factory with one `isDue` flag, false at first.
- `session_start` sets `isDue`, but for `event.reason` `"reload"` only when the context holds no Briefing (see the Regression guard); `session_tree` and `session_compact` set it. pi loads a new instance for each new, resumed or forked session.
- `before_agent_start`: when due, clear the flag, run `pi.exec("capcom", ["prime"], { cwd: ctx.cwd, timeout: 10_000 })` and return `{ message: { customType: "capcom-prime", content, display: false } }`.
- `tool_result`: when due, do the same and call `pi.sendMessage(message, { deliverAs: "steer" })`, which pi delivers after the running tools, before the next request.
- A nonzero `code` or a throw calls `ctx.ui.notify("capcom prime failed: <reason>", "warning")` and adds no message.
- Extend every comment in `internal/hooks/settings.go` that lists the installers; find them with `grep -n OMP internal/hooks/settings.go`.
- When present, `docs/skill-runs/implement-plan/2027-01-01_-_00_-_pi-hooks-plan/live/pi_extension.prototype.ts` is the module as tried live.

**Regression guard.** On reason `"reload"`, set `isDue` unless `ctx.sessionManager.buildContextEntries()` holds a `custom_message` entry with customType `capcom-prime`. The prototype lacks this rule and loses a Briefing still due at `/reload`.
Add both cases to `run-pi.mjs`: start, `/reload`, prompt; and compact, `/reload`, prompt.

**Files:** `internal/hooks/omp.go`, `internal/hooks/pi.go`, `internal/hooks/pi_extension.ts`, `internal/hooks/pi_test.go`, `internal/hooks/settings.go`, `docs/skill-runs/implement-plan/2027-01-01_-_00_-_pi-hooks-plan/live/run-pi.mjs` (gitignored, not committed)
**Read first:** internal/hooks/omp.go — MergeOMP, InstallOMP, InspectOMP, ompPrimeCall, ompForeignMessage; internal/hooks/omp_extension.ts — capcomPrime, readBriefing; internal/hooks/omp_test.go — ompSource

**Tests:** `pi_test.go` covers what `omp_test.go` covers: blank content, present (as written, edited, CRLF), foreign content with the path in the error, install, second install, inspect writes nothing. `omp_test.go` passes unchanged. The two `/reload` cases in `run-pi.mjs` each show a new `BRIEF#n` in the first request after `/reload`; item 2's live check runs them.

**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/hooks/`
- `go vet ./internal/hooks/`
- `git diff --exit-code 5983f55 -- internal/hooks/omp_test.go internal/hooks/omp_extension.ts`

**Commit:** `feat(hooks): add the pi extension that runs capcom prime`

## 2. capcom init --pi-hooks — ✅ DONE (2027-01-01)

Depends on item 1.

**What:**
**Goal:** `capcom init --pi-hooks` writes the extension, prints `added the capcom prime extension to .pi/extensions/capcom.ts` (or that it already runs), then `pi loads it only when started in the root of the working tree, once you trust the project`. `--json` carries `pi_hooks`; `--dry-run` and every other flag combine with it. A live pi session shows the Briefing.
**Approach (assumed at the header base):**
- In `internal/cli/init.go`, mirror every `OMP` site: the `initData` field, flag constant, `initLong`, `initExample`, start note, command doc comment (now seven flags), `installPiHooks`, flag help.
- In `internal/cli/prime.go`, `primeLong` names `init --pi-hooks` beside `init --omp-hooks`.
- Regenerate the CLI reference.

**Files:** `internal/cli/init.go`, `internal/cli/prime.go`, `internal/cli/init_test.go`, `docs/site/reference/cli/capcom_init.md`, `docs/site/reference/cli/capcom_prime.md`
**Read first:** internal/cli/init.go — initData, initLong, newInitCommand, installOMPHooks; internal/cli/init_test.go — wantOMPStart, initDryRunFlags; internal/cli/prime.go — primeLong; internal/cli/help_text_test.go — helpRuleMaxLines (a Long paragraph is at most 4 lines at 100 columns)

**Tests:** in `init_test.go`, the three `OMPHooks` tests get pi counterparts, and the dry-run lists and exact outputs (`initDryRunFlags`, `initDryRunKeys`, `initDryRunFiles`, the would-add and already lines) gain the pi entry.

**Acceptance:**
- `GOMEMLIMIT=2GiB go test -count=1 ./internal/cli/`
- `go run ./cmd/gendocs && git diff --stat -- docs/site/reference/cli` shows only the two pages above
- Live: in a new temp directory run `npm install --ignore-scripts @earendil-works/pi-coding-agent`, build capcom there, then `PI_BIN=<tmp>/node_modules/.bin CAPCOM_BIN=<tmp>/capcom node docs/skill-runs/implement-plan/2027-01-01_-_00_-_pi-hooks-plan/live/run-pi.mjs <new dir>`. Expected: a new `BRIEF#n` in the first request after start, new, resume, fork, compact and "after tail"; in "MID all" from the second request after the SUMMARY; no requests on "itself" lines other than the SUMMARY of compact; one `capcom prime failed: boom` notice. Without the script (another clone), report the live check as not run.

**Commit:** `feat(init): brief pi sessions with --pi-hooks`

## 3. Document --pi-hooks — ✅ DONE (2027-01-01)

Depends on item 2.

**What:**
**Goal:** every user doc that names `--omp-hooks` or lists the agents with hooks also names pi, and `docs/site/agents/agent-setup.md` has a `## pi hooks` section.
**Approach (assumed at the header base):**
- The rule: every line found by `grep -rnE 'omp-hooks|OMP' README.md llms.txt docs/site plugins --include='*.md' --include='*.txt'` outside `docs/site/reference/cli/` and the OMP section itself.
- The pi section follows the OMP section: the command and its output, when it briefs, the start directory, the kept file and how to take a newer version, the pi version checked (1.12.0).
- It says what differs: pi asks each user to trust the project before it loads the extension. Print, JSON and RPC modes cannot ask, so there the extension loads only with a saved trust decision, `--approve` or `defaultProjectTrust: "always"`.
- The setup skill adds `--pi-hooks` to its dry run, `pi_hooks` to the keys, `.pi/` to the signs of an agent and a pi entry to Step 3. An older binary may lack `--omp-hooks`, `--pi-hooks` or both: leave out each flag `capcom init --help` does not list.

**Regression guard.** Every count of the agents with hooks becomes six. Find the counts with `grep -rnwi five README.md llms.txt docs/site plugins` and ignore the unrelated hits; the rule's own grep misses them.

**Files:** `docs/site/agents/agent-setup.md`, `docs/site/agents/briefing.md`, `docs/site/getting-started/faq.md`, `docs/site/getting-started/quickstart.md`, `README.md`, `llms.txt`, `plugins/capcom/skills/capcom-setup/SKILL.md`
**Read first:** docs/site/agents/agent-setup.md — description, Codex hooks, OMP hooks, Other agents; plugins/capcom/skills/capcom-setup/SKILL.md — description, Step 0, Step 3; docs/site/getting-started/quickstart.md — the init snippet paragraph, step 8 closing line

**Tests:** none; docs only.

**Acceptance:**
- `grep -c 'pi-hooks' docs/site/agents/agent-setup.md docs/site/getting-started/faq.md docs/site/getting-started/quickstart.md README.md plugins/capcom/skills/capcom-setup/SKILL.md` prints no 0
- `grep -cw 'pi' docs/site/agents/briefing.md llms.txt` prints no 0
- `grep -rnwi five README.md llms.txt docs/site plugins` shows no count of the agents with hooks
- `grep -q '^## pi hooks' docs/site/agents/agent-setup.md`
- The output quoted in the pi section equals what `capcom init --pi-hooks` prints in a new git repository

**Closes:** pi-hooks

**Commit:** `docs(agents): document the pi hooks`

## 4. Document the hooks under OpenRouter's ori — ✅ DONE (2027-01-01)

Depends on item 3.

**What:**
**Goal:** `docs/site/agents/agent-setup.md` has a section `## Agents started through OpenRouter's ori` that names `ori claude`, `ori codex`, `ori omp` and `ori pi` as briefed by the hook of each agent's `capcom init` flag, the Codex and pi trust conditions, Ori Code without a hook, ori 0.20.5, and that other agents were not checked.
**Approach (assumed at the header base):**
- Place it after the pi section. Content, all observed with ori 0.20.5 on 2027-01-01 against a mock OpenRouter:
  - `ori claude`, `ori codex`, `ori omp` and `ori pi` start the real agent, and each got the Briefing from the hook its own `capcom init` flag writes. No extra setup.
  - Each agent's own conditions still hold. Codex ran the hook only once the project and the hook were trusted; pi needs the project trusted.
  - Ori Code (`ori code`), OpenRouter's own agent, documents no session-start hook: follow "Other agents".
- Other agents that ori can start were not checked; say so in one sentence.

**Regression guard.** The section states each fact the Goal lists, and Acceptance greps each one inside the section.

**Files:** `docs/site/agents/agent-setup.md`
**Read first:** docs/site/agents/agent-setup.md — Codex hooks, OMP hooks, pi hooks (from item 3), Other agents; .capcom/issues/ori-hooks-docs.md — Acceptance

**Tests:** none; docs only.

**Acceptance:**
- `grep -q "^## Agents started through OpenRouter's ori" docs/site/agents/agent-setup.md`
- `for w in 'ori claude' 'ori codex' 'ori omp' 'ori pi' 'capcom init' 'Codex.*trust' 'pi .*trust' 'Ori Code' '0\.20\.5' 'not checked'; do sed -n "/^## Agents started through OpenRouter's ori/,/^## /p" docs/site/agents/agent-setup.md | tr '\n' ' ' | grep -q "$w" || echo "missing: $w"; done` prints nothing

**Closes:** ori-hooks-docs

**Commit:** `docs(agents): say that the hooks work under OpenRouter's ori`
