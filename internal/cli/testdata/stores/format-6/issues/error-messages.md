---
title: Name the line in every parse error
status: open
type: bug
priority: 1
deps: [grammar]
related: [tokenizer]
aliases: [parse-errors]
created: 2026-01-11T14:00:00Z
---

A parse error names the file but not the line.

## Acceptance

- Every parse error names the file and the line.

## Log

- 2026-01-11 dev: seen on a config with a stray tab.
