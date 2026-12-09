package tree

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// movedDirPermissions are the permissions of a children directory a move creates.
const movedDirPermissions = 0o755

// ErrMoveIntoSubtree reports a move that would place a node below itself or one of its own
// descendants. PlanMove wraps it in a message that names the kind of node.
var ErrMoveIntoSubtree = errors.New("below itself or its own descendants")

// ErrMoveTarget reports a path a move would rename onto that is already there on disk.
var ErrMoveTarget = errors.New("the move's target path already exists")

// TakenError refuses a new id that another node already holds as its id or as an Alias. It
// matches ErrDuplicate under errors.Is.
type TakenError struct {
	// ID is the refused new id.
	ID string
	// Owner is the node that holds it.
	Owner Node
	// Kind is the kind of node, as a noun phrase with its article: "an issue", "a Note".
	Kind string
}

// Error names the id and the node that holds it, by the bare noun of its Kind.
func (e *TakenError) Error() string {
	noun := bareNoun(e.Kind)
	if e.Owner.ID == e.ID {
		return fmt.Sprintf("%v id %q: already taken by %s %s", ErrDuplicate, e.ID, noun, e.Owner.ID)
	}
	return fmt.Sprintf("%v id %q: already an alias of %s %s", ErrDuplicate, e.ID, noun, e.Owner.ID)
}

// Unwrap returns ErrDuplicate.
func (e *TakenError) Unwrap() error {
	return ErrDuplicate
}

// bareNoun returns the noun phrase kind without its leading article: "issue" for "an issue".
func bareNoun(kind string) string {
	if _, noun, hasArticle := strings.Cut(kind, " "); hasArticle {
		return noun
	}
	return kind
}

// Destination is where a move puts a node.
type Destination struct {
	// ID is the node's id after the move; its current id leaves it unrenamed.
	ID string
	// ParentID is the id of the node it is to sit directly below, "" for the top of the tree; its
	// current parent leaves it in place.
	ParentID string
}

// Rewrite is one file whose content a Move replaces.
type Rewrite struct {
	// Path is the file, at its path before the move.
	Path string
	// Original is the file's content before the move: Apply writes the rewrite only over a file
	// that still holds it, and writes it back to take the rewrite back.
	Original []byte
	// Content is the file's content after the move.
	Content []byte
}

// DirRename is one root's copy of a moved node's children directory, before and after the move.
type DirRename struct {
	// Old is the directory before the move.
	Old string
	// New is the directory after the move.
	New string
}

// Move is a rename and re-parent of one node, worked out by PlanMove before anything on disk
// changes, then carried out by Apply. It knows nothing of the node files' format: a caller that
// changes file contents adds them with AddRewrite. Its renames, and the directories they need
// created, are the steps of its Plan, and the removal of each directory the move empties is its
// Plan's cleanup.
type Move struct {
	// Node is the moved node, as it was before the move.
	Node Node
	// NewID is the node's id after the move.
	NewID string
	// NewPath is the node file after the move, in the root that holds the node file now.
	NewPath string
	// ChildrenDirs are the node's children directory in every root of the tree, in the order of
	// Tree.Roots, whether or not the directory exists there: the move renames each one that does.
	ChildrenDirs []DirRename

	Plan
}

// PlanMove works out the move of the node with exact id id to the destination to, changing
// nothing on disk. kind names the kind of node as a noun phrase with its article ("an issue",
// "a Note") for the errors below. The node file stays in the root that holds it, at the path
// PathIn gives there; its children directory in every root, with its whole subtree, moves along
// with it, each in its own root. Every check runs here, before a caller reads any file for its
// rewrites.
//
// PlanMove fails with ErrInvalidID for an invalid new id, a *TakenError for a new id another node
// holds, ErrNotFound for an unknown node or parent, and ErrMoveIntoSubtree for a parent at or
// below the node itself.
//
// When the move empties the old parent's children directory in a root, PlanMove adds its removal,
// and that of each directory above it the removal empties below the root, as a cleanup: failing to
// remove one fails nothing, and Plan.Apply returns it as a *CleanupError warning. A caller wanting
// that warning calls Plan.Apply rather than Move.Apply.
func (t *Tree) PlanMove(id string, to Destination, kind string) (*Move, error) {
	node, err := t.lookupExact(id)
	if err != nil {
		return nil, err
	}
	if err := t.checkDestination(node, to, kind); err != nil {
		return nil, err
	}
	nodeRoot := t.rootOf(node)
	newPath, err := t.PathIn(nodeRoot, to.ID, to.ParentID)
	if err != nil {
		return nil, err
	}

	move := &Move{Node: node, NewID: to.ID, NewPath: newPath}
	oldDirs := t.mirroredPaths(ChildrenDir(node.Path), nodeRoot)
	newDirs := t.mirroredPaths(ChildrenDir(newPath), nodeRoot)
	for i := range oldDirs {
		move.ChildrenDirs = append(move.ChildrenDirs, DirRename{Old: oldDirs[i], New: newDirs[i]})
	}
	if newPath != node.Path {
		move.planRenames(t, nodeRoot, t.parentFile(to.ParentID))
	}
	return move, nil
}

// parentFile returns the node file of the node parentID, "" for the top of the tree. parentID is
// "" or a node of the tree.
func (t *Tree) parentFile(parentID string) string {
	if parentID == rootParentID {
		return ""
	}
	return t.nodes[t.byID[parentID]].Path
}

// lookupExact returns the node whose id is exactly id.
func (t *Tree) lookupExact(id string) (Node, error) {
	node, isFound := t.Lookup(id)
	if !isFound || node.ID != id {
		return Node{}, fmt.Errorf("id %q %w", id, ErrNotFound)
	}
	return node, nil
}

// checkDestination refuses a new id that is invalid or held by another node, and a parent that is
// unknown or lies at or below node.
func (t *Tree) checkDestination(node Node, to Destination, kind string) error {
	if to.ID != node.ID {
		if err := ValidateID(to.ID); err != nil {
			return err
		}
		if owner, isTaken := t.Lookup(to.ID); isTaken && owner.ID != node.ID {
			return &TakenError{ID: to.ID, Owner: owner, Kind: kind}
		}
	}
	for ancestor := to.ParentID; ancestor != ""; {
		if ancestor == node.ID {
			return fmt.Errorf(
				"cannot move %s %w: %s cannot go below %s",
				kind,
				ErrMoveIntoSubtree,
				node.ID,
				to.ParentID,
			)
		}
		parent, err := t.lookupExact(ancestor)
		if err != nil {
			return fmt.Errorf("parent %w", err)
		}
		ancestor = parent.ParentID
	}
	return nil
}

// planRenames adds the steps that carry m.Node, whose file lies below nodeRoot, to m.NewPath, in
// this fixed order: create the missing directories above the new node file, rename the node file,
// then, in the order of the tree's roots, create the missing directories above each root's new
// children directory and rename the children directory, for every root that holds one. Creating a
// directory first checks that parentFile, the new parent's node file ("" at the top of the tree),
// is still there, in whichever root, so a parent removed since PlanMove fails the move instead of
// getting a children directory again. For every root the move takes an entry out of, it adds a
// cleanup that removes the old parent's directory there once the move left it empty, and each
// directory above it so emptied below the root; failing such a removal keeps the move and becomes a
// *CleanupError warning of Plan.Apply.
func (m *Move) planRenames(nodes *Tree, nodeRoot string, parentFile string) {
	roots := nodes.Roots()
	m.steps = append(m.steps, m.makeDirsStep(filepath.Dir(m.NewPath), parentFile))
	m.steps = append(m.steps, m.fileRenameStep(m.Node.Path, m.NewPath))
	emptied := map[string]bool{nodeRoot: true}
	for i, dirs := range m.ChildrenDirs {
		if info, err := os.Stat(dirs.Old); err != nil || !info.IsDir() {
			continue
		}
		m.steps = append(m.steps, m.makeDirsStep(filepath.Dir(dirs.New), parentFile))
		m.steps = append(m.steps, m.renameStep(dirs.Old, dirs.New))
		emptied[filepath.Clean(roots[i])] = true
	}

	oldDir, newDir := filepath.Dir(m.Node.Path), filepath.Dir(m.NewPath)
	if oldDir == newDir {
		return
	}
	for _, root := range roots {
		root = filepath.Clean(root)
		if !emptied[root] {
			continue
		}
		dir := mirrorPath(oldDir, nodeRoot, root)
		m.AddCleanup(func() error { return removeEmptiedDirs(dir, root, m.doRemove) })
	}
}

// Apply carries out the move through its Plan: it writes every rewrite atomically at its file's
// current path, failing with ErrChanged on a file that no longer holds the rewrite's Original, then
// makes the renames in PlanMove's fixed order. When any step fails it takes back the steps already
// made, newest first, so the tree is as it was; the error names the failing path and any step that
// could not be taken back, a rewritten file changed since its rewrite among them, left as it is.
// Apply drops the cleanup warnings: PlanMove adds the removal of an emptied old parent directory as
// a cleanup, and a caller wanting its *CleanupError calls Plan.Apply instead. Apply must run at
// most once.
func (m *Move) Apply() error {
	_, err := m.Plan.Apply()
	return err
}
