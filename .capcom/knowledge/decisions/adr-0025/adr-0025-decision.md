---
title: "ADR 0025 decision: the lock advice scopes to code and docs, a warning still means ask, and the agent names uncommitted store files instead of committing them"
---

On 2026-12-11 a session in another repository filed a standing parent, 10 Issues with deps and 2
Notes. The Briefing told it to take the Tree lock "before a multi-file change", and it could not
tell whether filing many Issues counts (`skill-filing-guidance`, gap 4). Nothing said whether or
when to commit the new files either (gap 5); it left them uncommitted, which was right, but by
chance.

**The scope of the lock advice.** The Tree lock (ADR 0005) keeps two sessions from changing the
same worktree's code at once and leaving each other a tree that half-builds. "A multi-file change"
in the Briefing, and "a change that spans several files or commits" in the Managed block, mean a
change to the working tree's code or docs. Filing or editing Issues and Notes through capcom is not
one, however many records it writes: each capcom write is validated and lands as one file, and the
work needs no claim on the worktree. This is the scope of the existing advice, not an exception to
it, so the Managed block and the Briefing lock lines keep their words.

**A warning still means ask.** The lock is signalled, not enforced (ADR 0017): a capcom write is
never refused, and a write made while another session holds the lock lands with a warning naming
the holder. That warning keeps its meaning for store-only writes: the write landed, and the agent
asks the user before writing more. Needing no lock is not leave to ignore one another session
holds.

**Committing.** Whether and when to commit is the repository's workflow and the user's call. An
agent never commits store-only writes unasked. At the end of its turn it names the `.capcom/` files
it left uncommitted, so the user sees what is pending and decides, unless the repository's agent
guide sets its own rule (for example, to commit them with the change their Issue belongs to).

**Rejected.** Taking the lock for every batch of store writes would guard nothing, since the lock
is not enforced and store writes do not break a build, and it would show a session that only files
work as holding the worktree's code. Committing each store write automatically would decide a
repository's workflow for it and could sweep the user's own staged changes into the commit.
