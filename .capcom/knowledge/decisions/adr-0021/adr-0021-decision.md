---
title: "ADR 0021 decision: a closed issue sits at its mirrored path in issues-closed/, each issue moves alone, and every write that crosses the closed boundary moves it"
---

Once hundreds of issues are closed, `.capcom/issues/` no longer shows what is open: in this
repository 131 of 134 issue files were closed when this was decided, and a human reviewing agent
work in an editor's file tree, or an agent listing files, saw the few open ones drown among them.
Reading the tree without capcom is why ADR 0001 stores the hierarchy as directories, so the open
work should read off `ls` too.

**What counts as closed.** An issue whose status is in the `done` or `dropped` category; rules read
the category, never the status name (ADR 0003). Every other category stays in `.capcom/issues/`.
A standing issue never closes, so it never moves, and an issue whose status `config.yaml` does not
declare stays where it is.

**The mirrored path.** A closed issue sits at the same relative path in `.capcom/issues-closed/`
that it would have in `.capcom/issues/`, so its id and Parent still read off its path. Each issue
moves alone: a closed child of an open Parent goes to `issues-closed/<parent>/<child>.md` while
`<parent>.md` stays in `issues/`. A children directory therefore needs its node file at the
mirrored path in either root, not necessarily in its own.

**Which writes move.** `capcom close`, `capcom finish`, a `close` operation of `capcom apply` and a
close in `capcom ui` move the file to `.capcom/issues-closed/`, and `capcom reopen` moves it back.
`capcom update --status` still refuses a status across the closed boundary, so it never moves a
file. `capcom mv` moves an issue's children directory in both roots. Each move rewrites the Note
refs that name the issue's file, as `capcom mv` does; the first move creates
`.capcom/issues-closed/`, and a directory a move leaves empty is removed. Output is unchanged except
that `path` names the new location. capcom still runs no writing git command: git sees a rename.

**check heals.** A hand edit of `status:` or a merge can leave a file in the wrong root.
`capcom check` moves every such issue before it checks and prints `moved: <id> -> <path>`; moves
alone do not fail it, and in `--json` each move is an envelope warning while `data` stays the list
of problems. Since check now writes, it warns under another session's Tree lock like any capcom
write (ADR 0017). With the post-merge hook running check, a merge heals itself. A file whose root
cannot be told stays where it is. The same id in both roots, which a merge where git did not see
the rename can leave behind, is a `duplicate id` problem check never resolves: which file holds the
truth is a judgement only a reader can make.

**Rollout.** The layout comes with format 7 (ADR 0009), which only `capcom upgrade` raises a store
to (ADR 0019). Raising it moves every closed issue and, when `.gitattributes` hands
`.capcom/issues/` to the `capcom-log` merge driver, adds the line handing it
`.capcom/issues-closed/**/*.md` too. `capcom init` creates format-7 stores. A store at format 6 or
below keeps every issue in `.capcom/issues/` and never reads `.capcom/issues-closed/`, and an older
binary refuses a format-7 store, so none can miss the closed issues. At format 7 the Managed block
names both roots; below it its text is unchanged.
