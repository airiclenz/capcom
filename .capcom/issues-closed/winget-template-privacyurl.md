---
title: The winget defaultLocale template has no PrivacyUrl
status: done
type: task
priority: 2
labels: [release]
plan: 2026-12-14 - 00 - open-issues-plan
created: 2026-12-13T09:36:13Z
closed: 2026-12-14T22:19:44Z
reason: resolved by plan 2026-12-14 - 00 - open-issues-plan (archived in 00fd1ae), item 1
---

winget moderators now require a `PrivacyUrl` under policy 1.5.1 (microsoft/winget-pkgs#452435, 2026-12-13). `cmd/release/templates/winget/winget.defaultLocale.yaml.tmpl` has no such field, so a manifest generated from it (a first `komac submit`, or a fresh template render) lacks the link to `PRIVACY.md`. `komac update` carries the field forward once a listed manifest has it, so this bites only on a regenerated submission.

## Why

A submission without PrivacyUrl is held at moderation, as #452435 was.

## Acceptance

- The defaultLocale template emits `PrivacyUrl: https://github.com/airiclenz/capcom/blob/main/PRIVACY.md`, with a test that a rendered manifest carries it.
