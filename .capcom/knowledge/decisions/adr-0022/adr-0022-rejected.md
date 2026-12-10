---
title: "ADR 0022 rejected options: several packages, aliases of internal types, semantic versioning now, the CLI importing the facade, a lock check always or never, a library that commits, --author, a walk-up Open, refresh on demand"
labels: [background]
---

- **Several public packages,** one per area (Issues, Notes, the index). Each seam between them
  would become a promise, and the surface to keep stable would grow with every package. One facade
  keeps the promise in one place and leaves the internal packages free to move.
- **Type aliases of internal types** (`type Issue = issue.Issue`). The cheapest start, but every
  change to an internal type would break the public API, and an alias drags the internal type's
  methods and field types into the public surface.
- **Semantic versioning now.** The API has one user, the program it is built for; a v1 now would
  freeze a shape no use has tested yet. The experimental label with a `Go API (breaking):` entry
  per break warns a program without the freeze.
- **The CLI importing the facade.** The CLI would become a client of the public API, and its own
  needs (rendered text, the AGENTS.md sync, the lock warning as text, `capcom upgrade`) would leak
  into it or bend it. Both calling `internal/ops` keeps one write path without coupling them.
- **A lock check always on.** A program that is the only writer of its store would read a Tree lock
  on every write for a warning that never applies to it.
- **No lock check at all.** A program that shares a worktree with agents would write silently
  under another session's lock, the very case ADR 0017 warns on.
- **A library that commits its writes.** capcom runs no writing git command (ADR 0004), and a
  program knows better when a set of writes makes a commit and how it is messaged, authored and
  signed. The store setting ADR 0004 keeps open stays open for a central store.
- **A CLI `--author` flag.** A CLI run acts for the one person whose git identity already names
  them, and a flag would let any run write any name into the Log. Naming a different actor per
  write is the need of a long-running process serving several clients, which only the library is.
- **An Open that walks up from a directory,** as the CLI's lookup does. A service passes a
  configured path; walking up would quietly open a parent repository's store when the path is wrong
  or not yet initialised, and an Init would create the store in the wrong place.
- **A refresh only on demand.** Reads would serve stale data after a hand edit, a merge or a pull
  until the program remembered to call `Refresh`. A refresh that finds nothing changed is cheap, and
  `Refresh` still reports what the reads' refreshes found.
