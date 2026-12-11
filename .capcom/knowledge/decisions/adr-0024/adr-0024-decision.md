---
title: "ADR 0024 decision: an open question is a task Issue labelled question or decision, closed with a reason naming the Note that records its answer"
---

On 2026-12-11 a session in another repository was asked to file an open question ("Dataverse,
Azure or both?"). Nothing in the capcom skill or the Managed block said how, so it invented type
`task` with the Label `question` (`skill-filing-guidance`, gap 2). Every session that meets the
same request guesses again, and two sessions guess differently, so the questions of one repository
end up filed in several shapes that no single `capcom list` finds.

**The question is an Issue.** An open question is work: someone has to find or give the answer,
and other Issues may wait for it. As an Issue it can block them through deps (`capcom dep add`),
and `capcom ready` and `capcom next` surface it like any other work until it is answered. Its type
is `task`; it carries the Label `question`, or `decision` when the answer is a choice between known
options. Its body states the question, why it matters and the options known so far, and its
`## Acceptance` ends with "the answer is recorded as a Note".

**The answer is a Note.** When the question is answered, the answer is written as a Note: a fact
or rule that lasts, where `capcom know search` and the Knowledge tree reach it long after the Issue
has left `ready`, `next` and the Briefing. A decision that shapes how the repository works is
written as a decision record under `decisions` (ADR 0010). The Issue is then closed with
`capcom close <id> --reason <text>`, the reason naming the Note's id, so the closed Issue points to
where its answer lives.

**A Label, not a type.** capcom adds no `question` or `decision` type to its default config. Types
are configured per store, and a new default would reach only stores created after it; a Label works
in every store as it stands, with no config change and no new store format, and
`capcom list --label question` lists the open questions. A repository that wants a type of its own
may still add one to its `config.yaml`.
