package tree

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/airiclenz/capcom/internal/nodefile"
)

// readDir lists a directory for the walk; a test swaps it to change the tree mid-walk.
var readDir = os.ReadDir

// diskFS is nodefile.Disk with its directory listing read through readDir: the FS of every entry
// point that reads the disk, so a test that swaps readDir reaches them all.
type diskFS struct {
	nodefile.Disk
}

// ReadDir lists dir through readDir.
func (diskFS) ReadDir(dir string) ([]fs.DirEntry, error) {
	return readDir(dir)
}

// Walk lists the node files of the tree stored across roots: the one directory walk of ADR 0001,
// which Load and the index both build on. The roots hold one tree between them, each node file at
// the path it would have in any of them: a node's id and parent come from its path relative to its
// root, so a node file in one root may sit in the children directory of a node file in another. A
// missing root walks as empty, and so does a tree whose every root is missing. Names starting with a
// dot and files not ending in .md are skipped. Each Node's Path is joined onto its root and its
// Aliases are nil; the nodes come in walk order, each directory's files by root, then by name,
// before its child directories, each by name once across the roots.
//
// Walk reports, as an *Error naming the file or directory, a node file whose name is not a valid id
// (wrapping ErrInvalidID), an entry that is neither a regular file nor a directory, a symlink
// included, whatever its name (wrapping ErrNotRegular), a node file larger than 1 MiB by its Lstat
// (wrapping ErrTooLarge) and a child directory that has no node file the walk kept beside it at the
// mirrored path in any root (wrapping ErrOrphanDirectory), one problem per root that holds the
// directory, in walk order. Such a file, and such a directory with its whole subtree, are left out;
// no file is opened, so a named pipe never blocks the walk. A directory that cannot be read stops
// the walk, and so does a node file whose Lstat fails other than by being gone: its os error comes
// back unchanged, with no nodes and no problems. A child directory gone since its parent was read
// walks as empty. The same id in two roots is no problem of the walk: Load reports it.
func Walk(roots []string) ([]Node, Errors, error) {
	walker, err := walkTree(diskFS{}, roots)
	if err != nil {
		return nil, nil, err
	}
	return walker.nodes, walker.problems, nil
}

// walkTree walks the tree stored across roots, reading through fsys, and returns the walker that
// holds what Walk returns and the root of every node. A failed walk returns no walker.
func walkTree(fsys nodefile.FS, roots []string) (*treeWalker, error) {
	walker := &treeWalker{fsys: fsys}
	var present []rootDir
	for _, root := range roots {
		if _, err := fsys.Stat(root); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		present = append(present, rootDir{root: filepath.Clean(root), path: root})
	}
	if len(present) == 0 {
		return walker, nil
	}
	if err := walker.walk(present, rootParentID); err != nil {
		return nil, err
	}
	return walker, nil
}

// rootDir is one root's copy of a directory of the tree: the directory at path, below root.
type rootDir struct {
	// root is the root, cleaned, as the paths below it spell it.
	root string
	// path is the directory.
	path string
}

// treeWalker collects the nodes and the problems of one Walk, reading through fsys.
type treeWalker struct {
	fsys     nodefile.FS
	nodes    []Node
	problems Errors
	// nodeRoots holds the root of each of nodes, in the same order.
	nodeRoots []string
}

// walk collects the nodes of dirs, one directory of the tree in each root that holds it, all
// children of parentID, and recurses into the child directories that have their node file in some
// root, adding every entry left out — an invalid id, an entry that is not a regular file, a node
// file over 1 MiB, an orphan directory in each root that holds it — to problems. A child directory
// gone since its parent was read walks as empty; any other failure to read one of dirs is returned
// unchanged.
func (w *treeWalker) walk(dirs []rootDir, parentID string) error {
	validIDs := map[string]bool{}
	leftOutIDs := map[string]string{}
	childDirs := map[string][]rootDir{}
	var childNames []string
	for _, dir := range dirs {
		entries, err := w.fsys.ReadDir(dir.path)
		if errors.Is(err, fs.ErrNotExist) && parentID != rootParentID {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if isSkippedEntry(entry) {
				continue
			}
			if entry.IsDir() {
				if childDirs[name] == nil {
					childNames = append(childNames, name)
				}
				childDir := rootDir{root: dir.root, path: filepath.Join(dir.path, name)}
				childDirs[name] = append(childDirs[name], childDir)
				continue
			}
			if err := w.addFile(dir, entry, parentID, validIDs, leftOutIDs); err != nil {
				return err
			}
		}
	}

	slices.Sort(childNames)
	for _, name := range childNames {
		if err := w.walkChild(name, childDirs[name], validIDs, leftOutIDs); err != nil {
			return err
		}
	}
	return nil
}

// addFile adds entry, a file of dir, as a node below parentID, recording its id in validIDs, or adds
// its problem when the walk leaves it out, recording why in leftOutIDs for a node file named by an
// id no earlier root's file was left out for. A failed Lstat is returned unchanged.
func (w *treeWalker) addFile(
	dir rootDir,
	entry fs.DirEntry,
	parentID string,
	validIDs map[string]bool,
	leftOutIDs map[string]string,
) error {
	id, isNode := strings.CutSuffix(entry.Name(), nodeExtension)
	path := filepath.Join(dir.path, entry.Name())
	leftOut, err := leftOutFileOf(entry, id)
	if err != nil {
		return err
	}
	if leftOut != nil {
		w.problems = append(w.problems, &Error{Path: path, Err: leftOut.problem})
		if isNode && leftOutIDs[id] == "" {
			leftOutIDs[id] = leftOut.reason
		}
		return nil
	}
	validIDs[id] = true
	w.nodes = append(w.nodes, Node{ID: id, Path: path, ParentID: parentID})
	w.nodeRoots = append(w.nodeRoots, dir.root)
	return nil
}

// walkChild walks dirs, the child directory name in each root that holds it, when some root holds
// its node file the walk kept, and otherwise adds a problem for each of dirs: left out with its node
// file when that was left out in some root, an orphan directory when no root has one.
func (w *treeWalker) walkChild(
	name string,
	dirs []rootDir,
	validIDs map[string]bool,
	leftOutIDs map[string]string,
) error {
	if validIDs[name] {
		return w.walk(dirs, name)
	}
	for _, dir := range dirs {
		if reason := leftOutIDs[name]; reason != "" {
			w.problems = append(w.problems, &Error{
				Path: dir.path,
				Err:  &invalidIDDirectoryError{name: name, reason: reason},
			})
			continue
		}
		w.problems = append(w.problems, &Error{
			Path: dir.path,
			Err:  fmt.Errorf("%w: no %s%s beside it; left out", ErrOrphanDirectory, name, nodeExtension),
		})
	}
	return nil
}

// isSkippedEntry reports whether a walk passes over entry without a word: an entry whose name
// starts with a dot, or a regular file whose name does not end in .md. A directory, a node file by
// its name and an entry that is not a regular file are not skipped.
func isSkippedEntry(entry fs.DirEntry) bool {
	name := entry.Name()
	if strings.HasPrefix(name, hiddenPrefix) {
		return true
	}
	if entry.IsDir() {
		return false
	}
	return !strings.HasSuffix(name, nodeExtension) && !nodefile.IsNotRegular(entry.Type())
}

// leftOutFile is why a walk leaves a file out: the problem reported at the file, and the reason
// the directory beside it is left out too.
type leftOutFile struct {
	problem error
	reason  string
}

// leftOutFileOf returns why the walk leaves out entry, a file that is a node file by its name (id
// is its name without .md) or is not a regular file: ErrNotRegular, an invalid id, or ErrTooLarge
// by its Lstat size. It returns nil for a node file the walk keeps, and for one gone since its
// directory was read. A failed Lstat is returned unchanged.
func leftOutFileOf(entry fs.DirEntry, id string) (*leftOutFile, error) {
	if nodefile.IsNotRegular(entry.Type()) {
		return &leftOutFile{problem: ErrNotRegular, reason: notRegularReason}, nil
	}
	if err := ValidateID(id); err != nil {
		return &leftOutFile{problem: err, reason: invalidIDReason}, nil
	}
	info, err := entry.Info()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Size() > nodefile.MaxNodeFileSize {
		return &leftOutFile{problem: ErrTooLarge, reason: tooLargeReason}, nil
	}
	return nil, nil
}
