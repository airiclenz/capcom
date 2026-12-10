---
title: "Format version: the integer in config.yaml that names the file format a store is written in"
---

The integer a repository's capcom files declare in the `format:` key of `config.yaml`, saying which
file format they are written in; a missing key means 1. A binary refuses a store whose **Format
version** is above the highest it reads. Each key added to the files comes with a new **Format
version**, and only `capcom upgrade` raises a store's (ADR 0019): format 2 added **Related links**,
format 3 added the Note keys `retired` and `superseded-by`, format 4 added the
`config.yaml` key `agents.guides`, format 5 added the issue key `standing`, format 6 added the
`config.yaml` key `agents.file`, format 7 moves closed issues to `.capcom/issues-closed/`
(ADR 0021), and format 8 added the issue key `ext`, the **Ext map** (ADR 0023).
_Avoid_: schema version, store version, config version
