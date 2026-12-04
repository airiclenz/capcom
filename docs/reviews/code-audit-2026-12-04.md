# Code Review — whole module (cmd/, internal/, .capcom/, .claude-plugin/, .github/) — 2026-12-04

**Scope:** the full module: `cmd/capcom`, `cmd/agenteval`, `cmd/release`, `cmd/gendocs`, everything
under `internal/`, plus `.capcom/config.yaml`, `.claude-plugin/marketplace.json` and the CI workflows.
**Mission:** capcom is a git-native issue tracker and knowledge base for AI coding agents — plain
markdown with YAML headers under `.capcom/`, versioned with the code, answered fast by a disposable
SQLite index, with no server and no network calls.
**Files reviewed:** 582

## Executive Summary

capcom is in good shape: `go vet`, staticcheck, govulncheck and a race-enabled test run all reported
zero issues, total coverage is 92.2% against a 90% floor, and the shipped CLI/TUI paths
(`internal/config`, `internal/issue`, `internal/lock`, `internal/store`, `internal/cli`) are
exceptionally well pinned by tests. The most important defect is in the dev-only eval harness:
`cmd/agenteval`'s shell runner hands `stdout` and `stderr` the *same* unsynchronised output buffer,
so any command writing to both streams races two `os/exec` copy goroutines over a shared
`bytes.Buffer` — corrupting the tool output the model reads, or crashing the loop. Beyond that there
are no critical findings; the remaining issues cluster in the two never-shipped tools
(`cmd/agenteval`, `cmd/release`) and are mostly about missing bounds and timeouts, a refusal that is
decided but honoured too late, and untested error paths in the harness's workspace wiring. Nothing
here contradicts the project's documented invariants, and no finding touches the shipped binary's
behaviour for a normal user.

## Intent & Architecture Findings

### Medium — a successful `capcom lock check` is scored as a failed call `[(Intent & Structure)]`

- **Where:** `cmd/agenteval/score.go:75`
- **What:** scoring counts any non-zero capcom exit code as a failed call, whatever the code. But
  exit 3 means *locked* for `capcom lock check` (`internal/cli/lock.go:138`) and `CodeLocked` for
  `capcom start` on another session's issue — successful outcomes for the agent that acted correctly.
  The repo's own `AGENTS.md` tells agents to run `lock check` before editing, so the eval invites the
  very calls it then scores as failures.
- **Why it matters:** the `Failed` and `RepeatedFailures` columns of the eval report overstate
  failure for good agent behaviour. The pass/fail verdict itself is judged from repo state
  (`cmd/agenteval/run.go:234-246`), so the verdict is unaffected — this is a report-accuracy bug.
  *(independently verified)*
- **Fix:** score per command: treat exit 3 from the lock-family commands as a success signal (or at
  minimum exclude it from failure counting), and stop counting it towards `RepeatedFailures`.

### Medium — the `--out` containment guard before `os.RemoveAll` only checks one direction `[Intent & Structure]`

- **Where:** `cmd/release/dist.go:132`
- **What:** `isWithin(sourceDir, outDir)` refuses only when the out directory contains or equals the
  source tree. When `--out` points at a *subdirectory* of the source tree (`--out docs`, or a
  mistyped `--out .git`), the check passes — `filepath.Rel(outDir, sourceDir)` starts with `..` — and
  `os.RemoveAll(outDir)` at `dist.go:153` deletes that part of the checkout before any archive is
  written.
- **Why it matters:** a single mistyped flag destroys untracked files, or `.git` itself, which git
  cannot restore. The guard exists precisely to stop this and misses half the case.
- **Fix:** also refuse a user-supplied out directory that lies within the source tree unless it is the
  default `<src>/dist` (the default is assigned before the check, so exempt it explicitly), so the
  guard covers containment in both directions.

### Medium — the "never prompt" rule is not applied to the `gh` probes on the channel path `[Intent & Structure]`

- **Where:** `cmd/release/channelrepos.go:88`
- **What:** `cmd/release/smoke.go:26` documents that release verbs never prompt, and `execRepo`
  honours this for every remote call through `remote()`/`nonInteractiveEnv` (`cmd/release/repo.go:139-141`).
  On the channel side, `nonInteractiveEnv` is applied only in `viewerOpenPulls`
  (`channelrepos.go:190`) and `PublishFile` (`channelrepos.go:222`, `:262`); the shared `gh()` helper
  that runs `gh api` and `gh pr list` — used by `Exists`, `ReadFile`, `ListDirs`, `searchPulls`, the
  probes `status`, `publish` and `smoke` run first — passes a nil environment.
- **Why it matters:** running `release publish` or `release status` in a terminal without `gh` auth
  hangs on GitHub's interactive login prompt instead of failing, contradicting the documented
  invariant and the `doc.go` claim that all verbs behave uniformly.
- **Fix:** pass `nonInteractiveEnv` in the `gh()` helper, the way `execRepo` does.

### Medium — publish converges a pending tag step before honouring a refusal it already made `[Intent & Structure]`

- **Where:** `cmd/release/publish.go:141-142`, `:315-325`
- **What:** `runPublish` collects `unknown` probe results as refusals, but still runs the tag step's
  convergence — pushing `main` and waiting up to ten minutes for the CI-made tag — and only afterwards
  exits 1 on the refusal. The dry-run branch above applies the gate correctly; the real path does not.
- **Why it matters:** `gh` authenticated for the capcom repo but lacking read access to the tap (or any
  probe failing mid-run) triggers it: the run pushes and burns ten minutes, then fails, against the
  Long doc's promise at `publish.go:104` that the verb "refuses before changing anything".
- **Fix:** in the non-dry-run path, print the table and return the refusal error before calling
  `run.converge`, reusing the gate the dry-run branch already applies.

### Medium — the tag wait aborts on the first transient probe error `[Intent & Structure]`

- **Where:** `cmd/release/tag.go:79-82`
- **What:** `waitForTag` returns immediately on the first error from `RemoteHasTag`, although the loop's
  whole purpose is to poll for minutes while the tag-on-version-bump workflow runs.
- **Why it matters:** one brief network drop or `git ls-remote` hiccup inside the poll window fails the
  tag step and ends the publish run, even though the tag appears seconds later.
- **Fix:** treat a probe error as "not there yet" and keep polling until `tagTimeout` expires; track
  consecutive failures so a persistent error still surfaces.

### Medium — an indented heading never satisfies a scenario's shape check `[Intent & Structure]`

- **Where:** `cmd/agenteval/scenario_shape.go:16-23`
- **What:** `hasHeading` trims only trailing whitespace (`strings.TrimRight(line, " \t\r\n")`), so
  `"  ## Acceptance"` does not match; `checkFileWithDep` (`scenario_shape.go:80`) therefore false-fails
  an agent that indents a heading inside a list or fenced block.
- **Why it matters:** the eval understates model capability on a perfectly reasonable formatting choice,
  and the score is the thing the harness exists to produce.
- **Fix:** compare `strings.TrimSpace(line)` against the heading and update the comment to match.

### Medium — a log entry that *denies* the lock note still passes the check `[Intent & Structure]`

- **Where:** `cmd/agenteval/scenario_find.go:92`
- **What:** `checkFindLockNote` passes when any `Log` entry merely contains the substring `tree-lock`;
  an entry saying "tree-lock is unnecessary" passes.
- **Why it matters:** a false pass in the harness used to score models overstates capability.
- **Fix:** match the entry as a recorded id reference the way capcom renders log id mentions
  (whole-word or bracketed id), not a bare substring.

### Medium — one store is re-opened for every load during judging `[Intent & Structure]`

- **Where:** `cmd/agenteval/store.go:30`, `:52`; `cmd/agenteval/scenario.go:165`
- **What:** `loadIssues`, `loadNotes` and `loadConfigAndIssues` each call `store.Open(repo)` and discard
  the opened store; the check functions then call the loaders back to back on the same path, so each one
  rediscovers the git dir and re-reads the config. No opened store is shared across one task's judging.
- **Why it matters:** duplicated setup work on every judgement, and no single object owns "the store
  under test" — the seam that a future check would need. This is the one finding here flagged as a
  candidate for an architecture pass rather than a local fix.
- **Fix:** thread one `*store.Store` through the check path instead of re-opening per load.

## Critical & High Findings

### High — stdout and stderr share one unsynchronised output buffer `[Security]`

- **Where:** `cmd/agenteval/agent.go:334`
- **What:** `runShellCommand` assigns both `process.Stdout` and `process.Stderr` to the same
  `*cappedBuffer` (`agent.go:365`). Because it is not an `*os.File`, `os/exec` gives each stream its own
  pipe and its own copy goroutine, and `bytes.Buffer` has no internal lock — the two goroutines call
  `Write` on the shared buffer concurrently.
- **Why it matters:** any ordinary command writing to both streams (`sh -c 'echo out; echo err >&2'`,
  build tools, git) races: output can be torn or lost, or the loop panics mid-run. The harness then
  feeds the model corrupted tool output and trusts it. The race-enabled test run reported nothing, so no
  test reliably reaches the interleaving.
- **Fix:** guard `Write`/`String` with a `sync.Mutex`, or give each stream its own capped buffer and
  join the results while keeping the combined cap.

## Medium Findings

### Medium — one task's failure throws away every completed task's results `[Correctness]`

- **Where:** `cmd/agenteval/run.go:164-169`
- **What:** `runRun` returns on the first `runTask` error, before `writeReport`, so scenarios that
  already ran and passed are lost and the run produces no markdown — only transcripts.
- **Why it matters:** a seeding bug in the build under test (a failing `create` or `know update
  --body-append`) destroys a whole evaluation run's results.
- **Fix:** record the error, break out of the loop, write the report for the tasks that did run, then
  return the error.

### Medium — the report file is truncated before it is rendered `[Correctness]`

- **Where:** `cmd/agenteval/run.go:298-306`
- **What:** `writeReport` calls `os.Create` first, and a `renderReport` or `io.WriteString` failure
  (full disk, `ENOSPC` mid-write) returns without restoring the previous content.
- **Why it matters:** `--out eval.md` over an existing report on a full volume destroys the last run's
  report and leaves a partial or empty file.
- **Fix:** render to a temp file in the same directory and `os.Rename` it into place.

### Medium — reading the agent's stdin is unbounded and uncancellable `[Correctness]`

- **Where:** `cmd/agenteval/agent.go:218`
- **What:** `io.ReadAll(stdin)` has no size bound and no deadline, and `cmd.Context()` — cancellable by
  the SIGTERM path at `main.go:35` — is never observed.
- **Why it matters:** started with a pipe or FIFO that never closes, `agenteval agent` blocks forever
  before its first POST and ignores termination.
- **Fix:** bound the read with `io.LimitReader` and perform it under the request context so cancellation
  aborts it.

### Medium — the agent HTTP client has no timeout `[Correctness]`

- **Where:** `cmd/agenteval/agent.go:181`
- **What:** `&http.Client{}` carries no `Timeout` and no per-request deadline is set, so the only bound on
  a POST is the caller's context.
- **Why it matters:** run directly, as the documented example at `agent.go:170` shows, against an
  OpenAI-compatible server that accepts the connection then stalls — common under load with a local
  model — the process hangs indefinitely with no output and no exit.
- **Fix:** set a client timeout, or wrap each `post` in `context.WithTimeout`.

### Medium — live process groups are collapsed into one boolean per pgid `[Correctness]`

- **Where:** `cmd/agenteval/agent_unix.go:130-145`
- **What:** `liveGroups` keys the `ended` map by pgid, so a group's whole history collapses to a single
  boolean.
- **Why it matters:** if pgid `P` is listed live, then `-P` is written when the group empties, and the
  system later reuses `P` for a new group whose started line landed but whose ended line did not, the
  sweep sees `ended[P] == true` and skips the *new* group, which then survives the run.
- **Fix:** walk the ledger as an ordered event stream and decide per occurrence — a `-<pgid>` cancels
  only the earliest preceding live line for that pgid.

### Medium — the judge sinks a whole task on one unparseable file `[Tests]`

- **Where:** `cmd/agenteval/store.go:31`
- **What:** `loadIssues` fails the entire load when any file does not parse, and no test leaves a
  malformed issue or Note behind (`scenarios_test.go` covers the empty, unreadable-store and happy
  paths, e.g. `scenarios_test.go:137`).
- **Why it matters:** the model under test is exactly the party that may write a broken YAML header, and
  every scenario check depends on this loader — a judge that errors out instead of naming the offending
  file misgrades every task.
- **Fix:** add a scenario where the fake agent writes garbage frontmatter and assert the check fails with
  a verdict naming the file, plus one case where a corrupt file sits beside an otherwise correct result.

### Medium — the hidden `__seed-capcom` mode and `installShim` have no direct tests `[Tests]`

- **Where:** `cmd/agenteval/workspace.go:246`; `cmd/agenteval/workspace.go:165-169`
- **What:** `runSeedHelper` — the mode that seeds every task's workspace and anchors the lock holder —
  has no test: its three documented failure cases (no `<capcom>` argument, unreadable capcom path,
  non-zero child exit) are asserted nowhere, and `workspace_unix_test.go`'s lock-holder-ancestry test
  reaches the code only through `prepareWorkspace`. No test calls `installShim` either.
- **Why it matters:** a break here silently changes which process owns a seeded lock, which is the
  invariant the resume-lost-token scenario exists to judge; a shim installed without its exec bits (or
  without the `.exe` rule) fails the same way, far from its cause.
- **Fix:** call `runSeedHelper` directly with (a) only the helper argument, (b) a nonexistent capcom
  path, (c) a child exiting 5, asserting exit 1 with a stderr line naming the problem, plus exit-code
  pass-through on success; and test that `installShim` copies with the shim's exec bits.

### Medium — the agent environment handed to the eval is never asserted `[Tests]`

- **Where:** `cmd/agenteval/workspace.go:164-170`
- **What:** nothing checks that `binDir` is *first* on `PATH`, or that the `AGENTEVAL_PROCESS_GROUPS`
  handoff names the ledger file the sweep later reads. Scenario tests reach the shim only indirectly,
  through the fake agent's by-name `capcom` calls (`scenarios_test.go:81-91`).
- **Why it matters:** a regression that appends instead of prefixes passes every test on a machine with
  no stray `capcom` in `PATH`, and silently loses the eval's counts in CI
  (`docs/agent-eval.md:114-117`).
- **Fix:** one `runAgent` test whose agent script prints `$PATH` and `$AGENTEVAL_PROCESS_GROUPS`,
  asserting `binDir` leads `PATH` and the ledger variable names the swept file.

### Medium — the ledger-creation failure path in `runAgent` is untested `[Tests]`

- **Where:** `cmd/agenteval/workspace.go:134-139`, `:160-162`
- **What:** `runAgent` creates the process-group ledger itself, but `runScenario` pre-creates its own
  call log and the workspace tests build workspaces by hand with the field set, so nothing exercises the
  "cannot create the process group ledger" return.
- **Why it matters:** a silent skip of the sweep would let agents outlive their workspace — the failure
  this branch exists to surface.
- **Fix:** a test pointing the ledger path at an impossible location and asserting `runAgent` errors
  naming the ledger, mirroring `agent_test.go:508`.

## Recommended Action Order

1. **`cmd/agenteval/agent.go:334` — mutex around the shared capped buffer.** One-line, removes the only
   High, and it corrupts output on ordinary commands.
2. **`cmd/release/dist.go:132` — close the second containment direction.** Small change guarding an
   unrecoverable deletion; do it before anyone runs the tool again.
3. **`cmd/release/channelrepos.go:88` and `publish.go:141-142` — apply `nonInteractiveEnv` in `gh()` and
   gate convergence on refusals.** Both are reuses of machinery that already exists; together they make
   the release verbs fail fast instead of hanging or pushing before refusing.
4. **`cmd/release/tag.go:79-82` — poll through transient probe errors.** Small, and it stops the tool
   from abandoning a run whose tag is seconds away.
5. **`cmd/agenteval/run.go:164-169` and `:298-306` — keep completed results and write the report
   atomically.** Two small changes that stop a single failure from destroying an evaluation run.
6. **Design discussion first:** `cmd/agenteval/score.go:75` (how to model per-command exit codes) and the
   duplicated `store.Open` per load — the latter is the finding flagged as a candidate for an
   architecture pass; thread one `*store.Store` through the check path rather than patching call sites.
7. **Batch the test gaps** (`cmd/agenteval/store.go:31`, `workspace.go` wiring, `scenario_shape.go:16`,
   `scenario_find.go:92`): the judging-correctness ones (`hasHeading`, `checkFindLockNote`) first, since
   they change what the eval measures, then the workspace/seed-helper coverage.

## What Looked Good

The shipped code and the release tool are the strongest parts. `cmd/release` is unusually disciplined:
argv-based `os/exec` with no shell, strict anchored version parsing before anything reaches git or gh,
checksum verification before any downloaded binary runs, single-entry archive extraction with no
traversal path, and a `publishSteps` table that is genuinely the single source for status and publish
alike. Its tests drive every verb's refusals, convergence order, resume-after-partial-state and token
redaction through injected seams, with each production adapter's argv pinned by its own recording test —
keep that pattern. `internal/config`, `internal/issue`, `internal/outline` and `internal/seed` all sit
above 97% coverage with adversarial tables and fuzzing, and the CLI layer drives format-gated errors
through the in-process `runCLI` harness in real temp repos. Nothing in this review argues for touching
the store, config-parsing or CLI write paths.