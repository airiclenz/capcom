package tree

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/airiclenz/capcom/internal/nodefile"
)

// ChildrenError refuses the removal of a node that has children in the tree.
type ChildrenError struct {
	// Node is the refused node.
	Node Node
	// Count is the number of its children.
	Count int
	// Kind is the kind of node, as a noun phrase with its article: "an issue", "a Note".
	Kind string
}

// Error names the node and counts its children, by the bare noun of its Kind.
func (e *ChildrenError) Error() string {
	noun := bareNoun(e.Kind)
	return fmt.Sprintf("%s %s has %s; remove or move them first", noun, e.Node.ID, childCount(e.Count, noun))
}

// ChildrenDirError refuses the removal of a node whose children directory holds anything, files
// the tree skips such as dotfiles and non-node files among them, so the removal never orphans it.
type ChildrenDirError struct {
	// Dir is the node's children directory.
	Dir string
	// Entries is the number of entries it holds.
	Entries int
	// Kind is the kind of node, as a noun phrase with its article: "an issue", "a Note".
	Kind string
}

// Error counts the entries the children directory holds, naming the node by the bare noun of Kind.
func (e *ChildrenDirError) Error() string {
	return fmt.Sprintf(
		"the %s's children directory still holds %s; remove them first",
		bareNoun(e.Kind),
		entryCount(e.Entries),
	)
}

// CleanupError is a best-effort cleanup of a Plan (a removal or a move) that failed: Path is the
// directory it left in place and Err why.
type CleanupError struct {
	// Path is the directory the cleanup left in place.
	Path string
	// Err is why it was left.
	Err error
}

// Error names the directory and why it was left.
func (e *CleanupError) Error() string {
	return e.Path + ": " + e.Err.Error()
}

// Unwrap returns Err.
func (e *CleanupError) Unwrap() error {
	return e.Err
}

// Removal is the removal of one node file, worked out by PlanRemove before anything on disk
// changes, then carried out by Apply of its Plan. It knows nothing of the node files' format: a
// caller that changes other files adds them with AddRewrite, and Apply writes those before it
// removes anything, each only over a file that still holds the rewrite's Original (ErrChanged
// otherwise), and takes one back only over a file that still holds the bytes it wrote. Its steps
// remove the node's empty children directory in every root that has one, then each other name the
// node file is held under (a LinkedCopy of it, with its own empty children directories when it
// lies at another place in its root), and then the node file, so no directory is ever left without
// its node file; its cleanups remove, in each root, the parent's children directory when the
// removal emptied it and each directory above it so emptied below the root, and likewise the
// directory of each linked copy.
type Removal struct {
	// Node is the removed node.
	Node Node
	// ChildrenDirs are the node's empty children directory in every root that has one, in the order
	// of Tree.Roots, then those of each linked copy at another place than the node's; removed before
	// the file whose children they hold. None when there are none.
	ChildrenDirs []string
	// LinkedCopies are the other names the node file is held under (Tree.LinkedCopies), in walk
	// order, each removed before the node file; none when the file has one name.
	LinkedCopies []string

	Plan
}

// PlanRemove works out the removal of the node with exact id id, changing nothing on disk. kind
// names the kind of node as a noun phrase with its article ("an issue", "a Note") for the errors
// below. Every check runs here, before a caller reads any file for its rewrites; PlanRemove never
// reads the node file, so a node whose file does not parse is removed like any other. A node file
// held under two names, as a move stopped after its link leaves it, is removed under both, so the
// id never comes back from the other name.
//
// PlanRemove fails with ErrNotFound for an unknown node, a *ChildrenError for a node with
// children in any root, a *ChildrenDirError for a children directory in any root that holds
// anything, and the *fs.PathError of a children directory that cannot be read.
//
// Apply takes back the removals already made when a later one fails: a children directory comes
// back with its permissions, and a node file as another name of a name of it still there, else
// byte for byte with its permissions, so a failed removal leaves one file under all its names. A
// linked copy already gone when Apply reaches it, as a reopen in flight removes the closed name,
// counts as removed. Failing to remove an emptied directory fails nothing: Apply returns it as a
// *CleanupError warning.
func (t *Tree) PlanRemove(id string, kind string) (*Removal, error) {
	node, err := t.lookupExact(id)
	if err != nil {
		return nil, err
	}
	if children := t.ChildrenOf(node.ID); len(children) > 0 {
		return nil, &ChildrenError{Node: node, Count: len(children), Kind: kind}
	}
	nodeRoot := t.rootOf(node)
	parentDir := filepath.Dir(node.Path)
	removal := &Removal{Node: node}
	emptiedRoots, err := removal.planChildrenDirs(t, node.Path, nodeRoot, kind)
	if err != nil {
		return nil, err
	}
	emptiedRoots[nodeRoot] = true

	copies := t.linkedCopiesOf(node.Path)
	names := []string{node.Path}
	for _, linked := range copies {
		names = append(names, linked.Node.Path)
	}
	var copyDirs []emptiedDir
	for _, linked := range copies {
		copyRoot := t.rootBelow(linked.Node.Path, nodeRoot)
		copyParentDir := filepath.Dir(linked.Node.Path)
		if copyParentDir == mirrorPath(parentDir, nodeRoot, copyRoot) {
			// At the node's own place in its root: its children directories are the node's.
			emptiedRoots[copyRoot] = true
		} else {
			copyEmptiedRoots, err := removal.planChildrenDirs(t, linked.Node.Path, copyRoot, kind)
			if err != nil {
				return nil, err
			}
			copyEmptiedRoots[copyRoot] = true
			for _, root := range t.roots {
				root = filepath.Clean(root)
				if copyEmptiedRoots[root] {
					copyDirs = append(copyDirs, emptiedDir{dir: mirrorPath(copyParentDir, copyRoot, root), root: root})
				}
			}
		}
		removal.LinkedCopies = append(removal.LinkedCopies, linked.Node.Path)
		removal.steps = append(removal.steps, removal.removeFileStep(linked.Node.Path, names, true))
	}
	removal.steps = append(removal.steps, removal.removeFileStep(node.Path, names, false))

	var cleanupDirs []emptiedDir
	for _, root := range t.roots {
		root = filepath.Clean(root)
		if emptiedRoots[root] {
			cleanupDirs = append(cleanupDirs, emptiedDir{dir: mirrorPath(parentDir, nodeRoot, root), root: root})
		}
	}
	for _, copyDir := range copyDirs {
		// One cleanup per directory: a second one would meet the directory the first removed.
		if !slices.Contains(cleanupDirs, copyDir) {
			cleanupDirs = append(cleanupDirs, copyDir)
		}
	}
	for _, emptied := range cleanupDirs {
		removal.AddCleanup(func() error { return removeEmptiedDirs(emptied.dir, emptied.root, removal.doRemove) })
	}
	return removal, nil
}

// emptiedDir is a directory a removal may empty, and the root its cleanup stops below.
type emptiedDir struct {
	dir  string
	root string
}

// planChildrenDirs adds a step that removes the children directory of the node file at path, which
// lies below fromRoot, in every root of t that has one, and returns those roots, cleaned. A children
// directory that holds anything is refused with a *ChildrenDirError.
func (r *Removal) planChildrenDirs(t *Tree, path string, fromRoot string, kind string) (map[string]bool, error) {
	roots := map[string]bool{}
	for i, childrenDir := range t.mirroredPaths(ChildrenDir(path), fromRoot) {
		hasChildrenDir, err := checkChildrenDir(childrenDir, kind)
		if err != nil {
			return nil, err
		}
		if hasChildrenDir {
			r.ChildrenDirs = append(r.ChildrenDirs, childrenDir)
			r.steps = append(r.steps, r.removeDirStep(childrenDir))
			roots[filepath.Clean(t.roots[i])] = true
		}
	}
	return roots, nil
}

// linkedCopiesOf returns the linked copies of the node file at path, in walk order.
func (t *Tree) linkedCopiesOf(path string) []LinkedCopy {
	var copies []LinkedCopy
	for _, linked := range t.linkedCopies {
		if linked.Of == path {
			copies = append(copies, linked)
		}
	}
	return copies
}

// rootBelow returns the first root of t, cleaned, that path lies below, else fallback: every path
// the walk lists lies below one of them.
func (t *Tree) rootBelow(path string, fallback string) string {
	for _, root := range t.roots {
		if isBelowRoot(path, root) {
			return filepath.Clean(root)
		}
	}
	return fallback
}

// checkChildrenDir reports whether dir, the children directory of a node of the kind kind, is
// there as a directory. One that holds anything is refused with a *ChildrenDirError.
func checkChildrenDir(dir string, kind string) (bool, error) {
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	if len(entries) > 0 {
		return false, &ChildrenDirError{Dir: dir, Entries: len(entries), Kind: kind}
	}
	return true, nil
}

// removeDirStep removes the empty directory dir, and creates it again with its permissions to undo
// that.
func (r *Removal) removeDirStep(dir string) step {
	var mode fs.FileMode
	return step{
		apply: func() error {
			info, err := os.Stat(dir)
			if err != nil {
				return err
			}
			mode = info.Mode().Perm()
			return r.doRemove(dir)
		},
		undo: func() error {
			if err := os.Mkdir(dir, mode); err != nil {
				return err
			}
			// Mkdir applies the umask; Chmod gives the directory back exactly the permissions it had.
			return os.Chmod(dir, mode)
		},
	}
}

// removeFileStep removes the file at path, read through nodefile.ReadRegularFile. path is one of
// names, the names of one file. To undo that it gives path back as another name of the first other
// of names still there (nodefile.Link), so the file stays one file under every name, and writes its
// bytes back with its permissions only when none is. A linked copy, isCopy, already gone at apply
// time counts as removed, with nothing to undo.
func (r *Removal) removeFileStep(path string, names []string, isCopy bool) step {
	var original []byte
	var mode fs.FileMode
	isGone := false
	return step{
		apply: func() error {
			info, err := os.Stat(path)
			if isCopy && errors.Is(err, fs.ErrNotExist) {
				isGone = true
				return nil
			}
			if err != nil {
				return err
			}
			data, err := nodefile.ReadRegularFile(path)
			if err != nil {
				return err
			}
			original, mode = data, info.Mode()
			return r.doRemove(path)
		},
		undo: func() error {
			if isGone {
				return nil
			}
			for _, name := range names {
				if name == path {
					continue
				}
				if _, err := os.Lstat(name); err == nil {
					return nodefile.Link(name, path)
				}
			}
			return nodefile.WriteFileAtomicVerbatim(path, bytes.NewReader(original), mode)
		},
	}
}

// removeEmptiedDirs removes dir with remove when nothing is left in it, then each directory above it
// that the removal leaves empty, up to but never including root, and stops at the first directory
// that holds anything. A dir that is root or lies outside it is left as it is. A directory that
// cannot be read or removed fails with a *CleanupError naming it, and the ones above it are left.
func removeEmptiedDirs(dir string, root string, remove func(path string) error) error {
	for dir = filepath.Clean(dir); isBelowRoot(dir, root); dir = filepath.Dir(dir) {
		entries, err := os.ReadDir(dir)
		if err == nil && len(entries) > 0 {
			return nil
		}
		if err == nil {
			err = remove(dir)
		}
		if err != nil {
			return &CleanupError{Path: dir, Err: err}
		}
	}
	return nil
}

// isBelowRoot reports whether path lies strictly below root, by their cleaned spellings.
func isBelowRoot(path string, root string) bool {
	relative, err := filepath.Rel(filepath.Clean(root), path)
	if err != nil || relative == "." || relative == ".." {
		return false
	}
	return !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// childCount phrases count children of the kind noun names: "1 child Note", "2 child issues".
func childCount(count int, noun string) string {
	if count == 1 {
		return "1 child " + noun
	}
	return fmt.Sprintf("%d child %ss", count, noun)
}

// entryCount phrases count directory entries: "1 entry", "2 entries".
func entryCount(count int) string {
	if count == 1 {
		return "1 entry"
	}
	return fmt.Sprintf("%d entries", count)
}
