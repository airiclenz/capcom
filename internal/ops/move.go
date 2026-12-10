package ops

import (
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/tree"
)

// MoveIssue renames the issue ref names (its id, one of its Aliases or a unique id prefix), moves it
// below another, or both, as to says, carrying its subtree along (nodestore.Kind.Move): a rename
// keeps the old id as an Alias and rewrites every deps and related entry naming the issue, and a
// rename or a re-parent rewrites every Note Ref naming its file or children directory. A closed
// issue stays in the closed issues' directory at a store format that keeps them apart. It refuses
// with a *nodestore.ConflictError, before anything moves, when ifMatch is set and is not the issue
// file's etag.
//
// Unlike an edit, it resolves ref and to.Parent against the issue tree it loads, never through the
// Catalog, and a failure returns a zero Moved, failing as nodestore.Kind.Move does. Beside the
// issue moved it returns the tree problems that concern neither the issue, its new file nor its new
// parent, for the caller to report once it has renamed the paths inside the moved children
// directory (Moved.ChildrenDirs). It writes the disk whatever FS the Ops was given
// (nodestore.Kind.WithFS), so it is for an Ops from New only.
func (o *Ops) MoveIssue(ref string, to nodestore.Destination, ifMatch string) (nodestore.Moved, tree.Errors, error) {
	return o.issues().Move(ref, to, ifMatch)
}

// RemoveIssue deletes the file of the issue ref names (its id, one of its Aliases or a unique id
// prefix), with its own children directory when that is empty and the parent's when the removal
// emptied it, and drops every related entry of another issue naming it (nodestore.Kind.Remove). An
// issue other issues depend on is refused with a *nodestore.DependentsError, writing nothing,
// unless shouldDropDeps, which drops those deps entries too; an issue with children is refused,
// and so is a stale ifMatch, with a *nodestore.ConflictError.
//
// Unlike an edit, it resolves ref against the issue tree it loads, never through the Catalog, and a
// failure returns a zero Removed, failing as nodestore.Kind.Remove does. Beside the issue removed
// it returns the tree problems that concern neither the issue nor its parent, for the caller to
// report. It writes the disk whatever FS the Ops was given (nodestore.Kind.WithFS), so it is for
// an Ops from New only.
func (o *Ops) RemoveIssue(ref string, ifMatch string, shouldDropDeps bool) (nodestore.Removed, tree.Errors, error) {
	return o.issues().Remove(ref, ifMatch, shouldDropDeps)
}
