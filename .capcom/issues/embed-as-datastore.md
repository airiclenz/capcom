---
title: Make capcom usable as the datastore of another Go program
status: open
type: feature
priority: 2
standing: true
created: 2026-12-10T12:32:54Z
---

Groups the work that lets a long-running Go program use a capcom store as its datastore,
without running the capcom binary.

The first such program is a personal task manager (working name doolittle). It runs one
always-on hub service that keeps a person's tasks in their own git repository, in capcom's
format, and serves them to desktop and mobile apps and to an AI assistant. It needs to:

- open a store at a given path and read and write Issues and Notes from Go code;
- name who made each change (the person, or the assistant acting for them);
- serve several clients at once from one process;
- keep fields capcom does not know, such as a due date or a recurrence rule;
- stay fast with years of closed tasks.

Today none of capcom's packages can be imported: they all sit under `internal/`, which Go
forbids other modules to import. The write path other front ends need already exists in
`internal/ops` (ADR 0012); this group makes it reachable from outside the module.

This is a standing Parent: it only groups its children and is never claimed or closed.
