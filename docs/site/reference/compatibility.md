---
title: "Compatibility"
description: "What capcom keeps stable from one release to the next, each promise with the test that holds it: the store files and store formats, the --json and --kv output, the exit codes and error codes, how something stable is retired, and why the experimental Go API is not yet stable."
sidebar: { order: 5 }
---

An agent, script or CI job written against capcom keeps working on a newer capcom as long as it
relies only on what this page promises. Each promise names the test that holds it: a change that
breaks the promise fails that test, so it cannot reach a release unnoticed. The three promises
with no test, the CHANGELOG entry for a format bump, the CHANGELOG entry for a break of the Go API
and the deprecation rule, are marked as policy.

## Store files

The files under `.capcom/` are described in the [File format](file-format.md) reference.

- **Every store format capcom ever wrote is still read.** Each format has a fixture store under
  `internal/cli/testdata/stores/format-<n>`, written with only the keys its format allows.
  `TestFormatFixture_Reads` checks, reindexes and lists every one of them, and
  `TestFormatFixture_CurrentFormatHasFixture` fails when a new format arrives without its fixture.
- **A store's format is raised only by `capcom upgrade`**
  ([ADR 0019](../../../.capcom/knowledge/decisions/adr-0019.md)), on request, and never lowered. A
  write that needs a newer format than the store declares fails with code `invalid` and writes
  nothing; its hint names [`capcom upgrade --format <n>`](cli/capcom_upgrade.md). A write that
  needs no newer format leaves `config.yaml` as it is. Tests: `TestFormatFixture_StandingNeedsUpgrade`,
  `TestFormatFixture_ApplyNeedingNewerFormat_WritesNothing`, `TestFormatFixture_LogKeepsFormat`.
- **An older capcom refuses a newer store instead of misreading it.** A store whose format is newer
  than the binary reads fails every command with `store format <n> is newer than this capcom reads`,
  except `capcom prime`, which reports it as a warning and exits 0. Test:
  `TestFormatFixture_NewerFormatRefused`.
- **A store keeps its layout until it is raised.** Below format 7 every Issue stays under
  `.capcom/issues/`, closed ones included; from format 7 a close moves the file to
  `.capcom/issues-closed/`. Raising a store to format 7 moves its closed Issues for you. Tests:
  `TestFormatFixture_Close_LandsInTheRootOfTheFormat`,
  `TestUpgrade_AcrossFormatSeven_MovesEveryClosedIssueToTheClosedRoot`.
- **The CHANGELOG names each format bump** (policy): the new format, what it adds, and that earlier
  releases cannot read a store raised to it.

### Store formats

Each store format adds to the one before it. A capcom release that reads at most format
`n - 1` refuses a store at format `n`, so raise a shared store only once everyone who works on it
runs a capcom that reads the new format. `capcom upgrade` prints which releases can no longer read
the store.

| Format | Adds |
| --- | --- |
| 1 | The first format: Issue files, Note files and `config.yaml`. A store without a `format` key is at format 1. |
| 2 | The `related` key in Issue files. |
| 3 | The `retired` and `superseded-by` keys in Note files. |
| 4 | The `agents.guides` key in `config.yaml`. |
| 5 | The `standing` key in Issue files. |
| 6 | The `agents.file` key in `config.yaml`. |
| 7 | Closed Issues live in `.capcom/issues-closed/`. |
| 8 | The `ext` key in Issue files. |

`capcom init` creates stores at format 8, so a release that reads at most format 7 refuses a store
made by a current `capcom init`. An existing store stays at the format its `config.yaml` declares
until you run `capcom upgrade`.

## JSON and KV output

The formats are described in [JSON and KV output](json-output.md).

- **Within `schema: 1`, fields are only added.** Every `--json` envelope carries `schema`,
  currently `1`. An existing field never changes its meaning or disappears while `schema` stays the
  same; new fields can appear at any time, so a parser should ignore members it does not know. The
  same holds for the keys of a `--kv` record. `TestGolden_ReadKinds` and `TestGolden_WriteKinds` pin
  the envelope of the main read and write kinds against golden files, and `TestGolden_KV` pins the
  `--kv` records of every command that offers `--kv` (`TestGolden_KVCovered` fails when one has no
  golden file), so any change to an existing field shows up as a failed test and a golden diff.
- **A breaking change bumps `schema`.** A change that removes a field or changes its meaning, in
  either format, comes with a new `schema` value. Check `schema` once, and treat any value other
  than the one you were written for as a reason to stop.

## Exit codes and error codes

The meanings are listed under [Errors](json-output.md#errors) and
[Exit codes](json-output.md#exit-codes).

| Exit code | Meaning |
| --- | --- |
| 0 | Success. |
| 1 | An error. |
| 2 | A usage error. |
| 3 | Not found, or locked. |
| 4 | Nothing is Ready, or other worktrees have taken all that is (`capcom next` only). |

The error codes are `not_found`, `exists`, `invalid`, `conflict`, `locked` and `not_initialized`.

- **These exit codes and error codes are fixed; new ones are only added.** An existing code never
  changes its meaning or its exit code. `TestError_ExitCode_MapsCodes` pins the exit code of each
  of the six error codes, of a usage error and of nothing Ready, and
  `TestDefaultHints_EveryCode_HasOne` fails when an error code has no default hint, so a new code
  cannot arrive half-documented. `TestExitCodes` produces exit codes 0 to 4 from real commands, and
  `TestGolden_Errors` pins the error envelope in each of its documented forms; between them they
  run the `not_found`, `invalid` and `locked` codes end to end.

## What may change in any release

- **Human-readable text.** The plain-text output of every command, the wording of messages,
  warnings and hints, and help text. A script that needs a value reads it from `--json` or `--kv`,
  and tells failures apart by their `code`, never by their `message`.
- **`capcom ui`.** The terminal UI's screens, keys and layout, in a terminal and in a browser,
  and the page `capcom ui --web` serves. It takes `--json` only with `--web` (kind `ui-web`).
- **Boards.** The `capcom board` commands, their `--json` output (kind `board`), what sessions send to
  a [Board](../concepts/boards.md) and the two board records are experimental: the promises above do
  not cover them yet. Let every session on a Board run the same capcom version.
- **The Go API.** The package `github.com/airiclenz/capcom/store` (see [Go API](go-api.md)) is
  experimental until a v1 is announced: any release may change or remove its types, functions and
  methods. **Every breaking change gets a CHANGELOG entry that starts `Go API (breaking):`**
  (policy), saying what changed and what to use instead, so a search of the CHANGELOG for that text
  lists what to check before you upgrade. The store files it writes are the ones `capcom` writes,
  and the promises under Store files hold for them.

## Deprecation

Anything this page promises that has to go is first warned about for at least one minor release,
with a CHANGELOG entry that says what goes and what to use instead (policy). Only after that
release can it be removed, and a removal from `--json` or `--kv` output also bumps `schema`. The
Go API is not covered while it is experimental: a break of it lands in the release that announces
it.
