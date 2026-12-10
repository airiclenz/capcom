// Package store lets another Go program use a capcom store as its datastore: it opens the store
// of a git working tree by its root, and reads and writes its Issues and Notes as the capcom
// command does, without running the command.
//
// Experimental: the package's API may change in any release until a v1 is announced. Every
// breaking change is listed in the CHANGELOG under an entry that starts "Go API (breaking):".
//
// Open takes the exact root of a git working tree that holds a .capcom directory and never walks
// up from a directory below it; Init creates a bare store there first: config.yaml, issues/ and
// knowledge/, with no git hooks, agent guides or seed Notes. The package writes files only and
// never commits them: committing is the program's own decision. Once a program opened or created
// a store, the git commands this package runs ignore the git location variables (GIT_DIR,
// GIT_WORK_TREE and the like) the program inherited, so git finds the repository from the root.
//
// Concurrency: every method of a *Store is safe for use by many goroutines, and a process may
// open many handles on one working tree root. Every handle of one root shares a single mutex and
// the root's index, so the calls on that root run one at a time, in any handle; a call waiting
// for the mutex gives up with the context's error when its context ends. Every write, Apply's
// included, brings the shared index up to date with the files under that mutex before it resolves
// the names it was given, so a write right after another handle's close or move finds the Issue
// as that write left it. Of two writes given the same if-match etag, one succeeds and the other
// fails with a *ConflictError. Nothing locks across processes: a capcom command or another
// process writing the same store keeps the guarantees two capcom commands give each other and no
// more, so its writes can interleave with the package's. The Tree lock is not consulted unless
// the handle was opened with WithLockCheck.
//
// The reads return what the capcom commands show, as typed values: one Issue or Note in full
// (Issue, Note), the Issue tree (Tree), the Ready Issues and the one to work on next (Ready,
// Next), the dependencies and dependents of an Issue (Deps, Dependents), a search over Issues and
// Notes with excerpts (Search) and the Knowledge tree (KnowledgeTree). The package example opens a
// store and reads it. Every read brings the store's index under the git directory up to date with
// the files first, so a hand edit, a merge or a git pull is seen by the next read without a call.
// Refresh does the same and returns the Changes: the Issues and Notes added, changed and removed
// outside the handle since it was opened or Refresh last returned, those the reads' refreshes
// found included. A handle's own writes never appear in them; another handle's do.
//
// The writes of an Issue go through the same write path as the capcom commands: Create, Update,
// Claim, CloseIssue (which names the Issues the close made Ready), Reopen and AppendLog. Each write
// but Create takes an optional if-match etag, as Issue returns it, and fails with a *ConflictError
// when the file changed since; Reopen and AppendLog take an optional author for the Log entry they
// add. Each returns the Issue's new etag and, on a handle opened WithLockCheck, the Tree lock's
// warning as data. A write that would put a key line in a file that the store's format does not
// admit yet, such as an ext map, fails with a *FormatError naming capcom upgrade: the package never
// raises the format. The links and the place of an Issue are written the same way: AddDep and
// RemoveDep edit its dependencies, AddRelated and RemoveRelated its related links, Move renames it
// or moves it below another Issue, and Remove deletes it; a refused dependency or link, such as
// one that would close a cycle, fails with a *RefusalError, and the removal of an Issue others
// depend on with a *DependentsError.
//
// Apply runs a batch of Issue writes all or none, as capcom apply runs an apply file: a CreateOp,
// UpdateOp, DepAddOp, CloseOp or LogOp each, staged in memory in order and landing together only
// once every one has passed. The first op that fails stops the batch with a *BatchError naming it,
// and nothing is written; it matches what the op's own write method would fail with.
//
// The Notes are written the same way: AddNote, UpdateNote (which also retires and unretires a
// Note), MoveNote and RemoveNote. A Note write changes the Knowledge tree only: it never touches
// AGENTS.md or the capcom block it carries, which capcom agents refreshes.
//
// The failures the package names are sentinel errors to match with errors.Is (ErrNotStoreRoot,
// ErrFormatTooNew, ErrClosed, ErrNotFound, ErrInvalidID, ErrConflict, ErrExists, ErrInvalidValue
// and ErrRefused) and the *AmbiguousError, *ConflictError, *FormatError, *RefusalError,
// *DependentsError and *BatchError to match with errors.As.
package store
