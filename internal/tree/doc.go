// Package tree loads one store tree (`.capcom/issues/` with `.capcom/issues-closed/`, or
// `.capcom/knowledge/`) as a Tree of nodes and writes node files back atomically. The directory
// tree is the hierarchy (ADR 0001): a node is the markdown file `<id>.md`, and its children live in
// the sibling directory `<id>/`. A tree may be stored across several roots, each node file at the
// path it would have in any of them: the hierarchy is their union, and a node's children directory
// is the one at the mirrored path in every root.
// Ids are chosen kebab slugs, unique across the whole tree together with every node's Aliases
// (ADR 0002). The package is generic over the node kind; reading a node's Aliases out of its file
// is left to the caller through an AliasFunc, or a ContentFunc that also says whether it parses and
// is usable.
//
// # Files
//
// Every non-test file of the package, with its responsibility. TestDocFileMap_MatchesDirectory
// fails when a file is missing from this map or the map names a file that does not exist.
//
//   - `claims.go` — the facts Load reads for DecideMembership and the problems it renders from the
//     verdict, and Claimant: the file that holds a name, live, orphan, duplicate or unparsed
//   - `doc.go` — the package comment and this file map
//   - `errors.go` — the sentinel errors, Error and Errors, and the problem types they wrap
//   - `ids.go` — ValidateID, ValidateAlias, CheckAliases and RenameAliases: what an id or alias may be
//   - `membership.go` — DecideMembership: the pure membership function over per-file facts
//   - `move.go` — PlanMove: renames a node or moves it below another, in its own root, with its
//     reference rewrites
//   - `plan.go` — Plan: the steps, rewrites, creates and cleanups of a move, a relocation, a removal
//     or a staged batch, applied with undo
//   - `relocate.go` — PlanRelocate: moves one node file to its mirrored path in another root
//   - `remove.go` — PlanRemove: removes a node that has no children, and the emptied directories
//   - `resolve.go` — Lookup and Resolve: an argument to its node by id, alias or id prefix
//   - `tree.go` — Tree, Node, Load, LoadParallel, LoadParallelOnRetry, LoadContent, LoadContentFS
//     and the accessors, and PathFor and PathIn
//   - `walk.go` — Walk: the one directory walk of ADR 0001 across the roots of a tree and the
//     entries it leaves out, and the Disk-backed FS the exported entry points read through
package tree
