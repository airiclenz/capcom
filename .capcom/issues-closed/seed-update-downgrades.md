---
title: An older capcom's know seed --update replaces a newer seeded Note with older text
status: done
type: bug
priority: 3
plan: 2026-12-19 - 01 - ready-issues-plan
created: 2026-12-19T16:54:31Z
closed: 2026-12-20T02:47:45Z
reason: "Fixed in d28e094 on the hash list of 5c4b384: an unedited Note with a text this binary does not know is skipped as newer, and check gives no warning; released binaries up to 0.19.5 still downgrade (plan \"2026-12-19 - 01 - ready-issues-plan\", archived in e7d7238)"
---

`capcom know seed --update` run with an older capcom replaces a seeded Note that holds a newer
shipped text with its own older text, and prints `updated`. `capcom check` of the older binary
likewise warns that the newer Note is outdated and recommends that command. Seen on 2026-12-19 in
this repository: the released 0.19.5 removed the Board paragraph from `baseline-untrusted-text`,
which a build of the current source had seeded.

The state `outdated` (`internal/seed/mark.go`) means only "the text is still the one it was seeded
with, and is not the text this binary ships"; nothing asks which of the two is newer. The
`seed-text:<version>:<hash>` Label records a version, but comparing versions alone does not settle
this case: both binaries call themselves 0.19.5, since a source build between releases carries the
last release's version.

## Why

People and agents on one repository run different capcom versions. The older one is told to undo
the newer one's correction, and the two then replace each other's text in turn.

## Acceptance

- With a Note seeded by a newer release, an older capcom's `know seed --update` leaves the Note as
  it is and says why, and its `check` does not call the Note outdated.
- What happens between a release and a source build that carries the same version is decided, and
  covered by a test or stated in the command's help.
- A Note seeded by an older capcom is still reported as outdated and updated by a newer one.
