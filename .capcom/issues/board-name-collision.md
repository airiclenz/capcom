---
title: Two sessions joining a board under the same default name cannot see each other's posts
status: open
type: bug
priority: 2
labels: [board]
plan: 2026-12-19 - 00 - board-followups-plan
created: 2026-12-19T10:30:21Z
---

capcom board join names a session by the base name of the worktree root unless --as is given. Two clones of the same repository on different machines are usually both called capcom, so both join as capcom. The Board treats a known name as a resume of that participant, so the two sessions become one participant: each one's posts count as its own and never reach the other through read or wait. Nothing tells either session this happened.

Seen on 2026-12-19 in a two-machine test (a Pi devbox and a Mac, both in a worktree named capcom, on capcom built from main at 2bd2435): the first message from each side was invisible to the other until one rejoined with --as.

## Why

The default exists so an agent can join without choosing a name; a default that silently merges two machines into one participant breaks the board's one job, getting a message from one agent to another.

## Acceptance

- Two worktrees whose roots share a base name, on different machines, that both run capcom board join without --as either end up under two names that see each other's posts, or the second join refuses or warns that the name is already in use by another session and names --as
- Joining again under one's own name from the same worktree still resumes that name and its read position, with no warning
- docs/site/concepts/boards.md and the board join help describe the chosen behaviour
