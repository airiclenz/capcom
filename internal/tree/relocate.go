package tree

import "path/filepath"

// Relocation is the move of one node file to the mirrored path in another root of its tree, worked
// out by PlanRelocate before anything on disk changes, then carried out by Apply of its Plan. The
// node keeps its id and its place in the hierarchy, and its children stay where they are: the tree
// is the union of its roots, so they stay its children. It knows nothing of the node files' format:
// a caller that changes other files adds them with AddRewrite, which Apply writes before it moves
// anything.
type Relocation struct {
	// Node is the relocated node, as it was before the relocation.
	Node Node
	// NewPath is the node file after the relocation; Node.Path when the node is already in the
	// root, and then the Plan is empty.
	NewPath string

	Plan
}

// PlanRelocate works out the move of the node file of the node with exact id id to the path it has
// below root, one of Roots, changing nothing on disk. Its steps create the directories missing
// above the new path, shallowest first, once a check that the parent's node file is still there, in
// whichever root, passes, then move the node file without replacing a file already at the new path.
// Its cleanups remove the directory the node file leaves, when nothing is left in it, and each
// directory above it so emptied, up to but never including the node's old root. Apply takes back
// the steps already made when a later one fails, the directories it made among them; failing a
// cleanup fails nothing, and Plan.Apply returns it as a *CleanupError warning.
//
// PlanRelocate fails with ErrNotFound for an unknown node, with an error naming root when it is
// not a root of the tree, and as PathIn does for a children directory of the parent at the mirrored
// path that is not a real directory. A node file already at the new path fails Apply with an error
// naming it that wraps ErrMoveTarget.
func (t *Tree) PlanRelocate(id string, root string) (*Relocation, error) {
	node, err := t.lookupExact(id)
	if err != nil {
		return nil, err
	}
	newPath, err := t.PathIn(root, node.ID, node.ParentID)
	if err != nil {
		return nil, err
	}

	relocation := &Relocation{Node: node, NewPath: newPath}
	if newPath == node.Path {
		return relocation, nil
	}
	oldRoot := t.rootOf(node)
	relocation.steps = append(relocation.steps,
		relocation.makeDirsStep(filepath.Dir(newPath), t.parentFile(node.ParentID)),
		relocation.fileRenameStep(node.Path, newPath),
	)
	oldDir := filepath.Dir(node.Path)
	relocation.AddCleanup(func() error { return removeEmptiedDirs(oldDir, oldRoot, relocation.doRemove) })
	return relocation, nil
}
