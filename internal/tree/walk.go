package tree

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/airiclenz/capcom/internal/nodefile"
)

// readDir lists a directory for the walk; a test swaps it to change the tree mid-walk.
var readDir = os.ReadDir

// walkWorkers is the most goroutines a walk stats one directory's node files on at once; a test
// sets it to 1 to stat them one at a time, in order.
var walkWorkers = min(runtime.GOMAXPROCS(0), 8)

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
// directory, in walk order. Such a file, and such a directory with its whole subtree, are left out
// unopened, so a named pipe never blocks the walk. A directory that cannot be read stops
// the walk, and so does a node file whose Lstat fails other than by being gone: its os error comes
// back unchanged, with no nodes and no problems. A child directory gone since its parent was read
// walks as empty. The same id in two roots is no problem of the walk: Load reports it. A node file
// that is the same file as an earlier node file of its id, by their Lstats, and holds the same
// bytes, read with the guarded reader, is left out without a problem: a move, between roots or
// within one, links the file at its new path before it removes the old one, and a walk in that
// instant lists the one file under both names. WalkLinked returns such files, and Load's Tree names
// them in LinkedCopies, for a caller that must not hide them. Once every root's copy of a directory
// is listed, the copies in every root but the last are listed again: a node file that appeared in
// one meanwhile makes the walk start over, once, since a move from a later root into an earlier one
// (a reopen) can land between their listings and so be in neither. An earlier root's copy that did
// not exist when its parent was listed, under a directory a later root holds, is listed then too,
// so a reopen that creates the directory in the earlier root, at one level or several, makes the
// walk start over as well. Each directory's node files are stat'ed on a few goroutines at once
// before the walk takes them in order, so the nodes, the problems and the error are those of
// statting them one at a time.
func Walk(roots []string) ([]Node, Errors, error) {
	walker, err := walkTree(diskFS{}, roots)
	if err != nil {
		return nil, nil, err
	}
	return walker.nodes, walker.problems, nil
}

// WalkLinked walks the tree stored across roots as Walk does, and also returns the node files
// the walk left out as a second name of a node file it kept, in walk order: what a Tree's
// LinkedCopies holds after Load. A failed walk returns no linked copies either.
func WalkLinked(roots []string) ([]Node, []LinkedCopy, Errors, error) {
	walker, err := walkTree(diskFS{}, roots)
	if err != nil {
		return nil, nil, nil, err
	}
	return walker.nodes, walker.linkedCopies, walker.problems, nil
}

// walkTree walks the tree stored across roots, reading through fsys, and returns the walker that
// holds what Walk returns and the root of every node. A walk during which a node file appeared in
// an earlier root's copy of a directory (treeWalker.isChanged) is made again, once. A failed walk
// returns no walker.
func walkTree(fsys nodefile.FS, roots []string) (*treeWalker, error) {
	var present []rootDir
	for _, root := range roots {
		if _, err := fsys.Stat(root); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		present = append(present, rootDir{root: filepath.Clean(root), path: root})
	}
	walker, err := walkRoots(fsys, present)
	if err == nil && walker.isChanged {
		// A move from a later root into an earlier one, a reopen, landed between their listings:
		// a second walk finds the file where it went.
		walker, err = walkRoots(fsys, present)
	}
	return walker, err
}

// walkRoots walks the tree stored across present, the roots that exist, once, as walkTree does.
func walkRoots(fsys nodefile.FS, present []rootDir) (*treeWalker, error) {
	walker := &treeWalker{fsys: fsys}
	if len(present) == 0 {
		return walker, nil
	}
	if err := walker.walk(present, rootParentID); err != nil {
		return nil, err
	}
	walker.dropLinkedCopies()
	return walker, nil
}

// dropLinkedCopies leaves out of the walk every node file that is the same file as an earlier node
// file of its id, by their Lstats through the walk's FS and by their bytes, recording each in
// linkedCopies: one file listed under two names, the old and the new, while
// nodefile.MoveFileExclusive moves it, between roots or within one. Comparing the bytes too keeps
// two distinct files apart on a file system that gives no file a unique id. The earliest in walk
// order stays. A file whose Lstat or read fails is compared with none and stays.
func (w *treeWalker) dropLinkedCopies() {
	filesOf := map[string][]int{}
	for i, node := range w.nodes {
		filesOf[node.ID] = append(filesOf[node.ID], i)
	}
	copyOf := map[int]string{}
	for _, indexes := range filesOf {
		if len(indexes) < 2 {
			continue
		}
		type statted struct {
			path string
			info fs.FileInfo
		}
		var kept []statted
		for _, i := range indexes {
			info, err := w.fsys.Lstat(w.nodes[i].Path)
			if err != nil {
				continue
			}
			index := slices.IndexFunc(kept, func(other statted) bool { return os.SameFile(info, other.info) })
			if index >= 0 && w.haveSameBytes(w.nodes[i].Path, kept[index].path) {
				copyOf[i] = kept[index].path
				continue
			}
			kept = append(kept, statted{path: w.nodes[i].Path, info: info})
		}
	}
	if len(copyOf) == 0 {
		return
	}
	nodes := make([]Node, 0, len(w.nodes)-len(copyOf))
	nodeRoots := make([]string, 0, len(w.nodes)-len(copyOf))
	for i, node := range w.nodes {
		if of, isCopy := copyOf[i]; isCopy {
			w.linkedCopies = append(w.linkedCopies, LinkedCopy{Node: node, Of: of})
			continue
		}
		nodes = append(nodes, node)
		nodeRoots = append(nodeRoots, w.nodeRoots[i])
	}
	w.nodes, w.nodeRoots = nodes, nodeRoots
}

// haveSameBytes reports whether the files at path and other, read through the walk's FS, hold the
// same bytes; false when either read fails.
func (w *treeWalker) haveSameBytes(path string, other string) bool {
	data, err := w.fsys.ReadRegularFile(path)
	if err != nil {
		return false
	}
	otherData, err := w.fsys.ReadRegularFile(other)
	if err != nil {
		return false
	}
	return bytes.Equal(data, otherData)
}

// rootDir is one root's copy of a directory of the tree: the directory at path, below root.
type rootDir struct {
	// root is the root, cleaned, as the paths below it spell it.
	root string
	// path is the directory.
	path string
	// isProbe reports whether the copy did not exist when its parent was listed: walk does not
	// list it, and only gainsNodeFile looks into it, for a node file moved there since.
	isProbe bool
}

// treeWalker collects the nodes and the problems of one Walk, reading through fsys.
type treeWalker struct {
	fsys     nodefile.FS
	nodes    []Node
	problems Errors
	// nodeRoots holds the root of each of nodes, in the same order.
	nodeRoots []string
	// linkedCopies are the node files dropLinkedCopies left out, in walk order.
	linkedCopies []LinkedCopy
	// isChanged reports whether a node file appeared in a root's copy of a directory, other than
	// the last root's, while the walk listed the later roots' copies (gainsNodeFile): in a copy
	// the walk listed, or in one created since its parent was listed.
	isChanged bool
}

// walk collects the nodes of dirs, one directory of the tree in each root that holds it, all
// children of parentID, and recurses into the child directories that have their node file in some
// root, adding every entry left out — an invalid id, an entry that is not a regular file, a node
// file over 1 MiB, an orphan directory in each root that holds it — to problems. A probe among dirs
// (rootDir.isProbe) is not listed. A child directory gone since its parent was read walks as
// empty; any other failure to read one of dirs is returned unchanged.
func (w *treeWalker) walk(dirs []rootDir, parentID string) error {
	validIDs := map[string]bool{}
	leftOutIDs := map[string]string{}
	childHolders := map[string][]int{}
	var childNames []string
	listed := make([]map[string]bool, len(dirs))
	for index, dir := range dirs {
		if dir.isProbe {
			continue
		}
		entries, err := w.fsys.ReadDir(dir.path)
		if errors.Is(err, fs.ErrNotExist) && parentID != rootParentID {
			continue
		}
		if err != nil {
			return err
		}
		listed[index] = map[string]bool{}
		for _, entry := range statEntries(entries) {
			name := entry.Name()
			listed[index][name] = true
			if isSkippedEntry(entry) {
				continue
			}
			if entry.IsDir() {
				if childHolders[name] == nil {
					childNames = append(childNames, name)
				}
				childHolders[name] = append(childHolders[name], index)
				continue
			}
			if err := w.addFile(dir, entry, parentID, validIDs, leftOutIDs); err != nil {
				return err
			}
		}
	}

	if !w.isChanged && len(dirs) > 1 {
		w.isChanged = w.gainsNodeFile(dirs[:len(dirs)-1], listed)
	}

	slices.Sort(childNames)
	for _, name := range childNames {
		copies := childCopies(dirs, listed, name, childHolders[name])
		if err := w.walkChild(name, copies, validIDs, leftOutIDs); err != nil {
			return err
		}
	}
	return nil
}

// childCopies returns the copies of the child directory name of dirs, in root order: one in each
// root whose copy of dirs listed it as a directory, holders by index, and a probe in each earlier
// root than the last of holders whose copy of dirs listed nothing by that name, or was not listed:
// the copy a reopen creates when it moves a node file there from a later root. A root whose copy
// of dirs listed an entry of that name that is not a directory gets none.
func childCopies(dirs []rootDir, listed []map[string]bool, name string, holders []int) []rootDir {
	last := holders[len(holders)-1]
	copies := make([]rootDir, 0, last+1)
	for index, dir := range dirs[:last+1] {
		isHeld := slices.Contains(holders, index)
		if !isHeld && listed[index][name] {
			continue
		}
		childCopy := rootDir{root: dir.root, path: filepath.Join(dir.path, name), isProbe: !isHeld}
		copies = append(copies, childCopy)
	}
	return copies
}

// statEntries returns entries with the Info of each node file by its name, a regular file whose
// name ends in .md and does not start with a dot, read on at most walkWorkers goroutines at once
// and kept in its place: walk, taking the entries in order, sees what statting them one at a time
// in that order gives, the first failure included. With fewer than two workers or two such files
// it returns entries as they are, each statted when walk asks. Each entry's Info is called once,
// on any goroutine, so the FS's ReadDir must give entries whose Info is safe to call concurrently.
func statEntries(entries []fs.DirEntry) []fs.DirEntry {
	var nodeFiles []int
	for index, entry := range entries {
		if !isSkippedEntry(entry) && !entry.IsDir() && !nodefile.IsNotRegular(entry.Type()) {
			nodeFiles = append(nodeFiles, index)
		}
	}
	workers := min(walkWorkers, len(nodeFiles))
	if workers < 2 {
		return entries
	}
	statted := slices.Clone(entries)
	indexes := make(chan int)
	var statters sync.WaitGroup
	for range workers {
		statters.Go(func() {
			// Each statter writes only the slots of the indexes it receives, so no two share one.
			for index := range indexes {
				info, err := entries[index].Info()
				statted[index] = &stattedEntry{DirEntry: entries[index], info: info, err: err}
			}
		})
	}
	for _, index := range nodeFiles {
		indexes <- index
	}
	close(indexes)
	statters.Wait()
	return statted
}

// stattedEntry is a directory entry whose Info was read ahead: Info returns that read.
type stattedEntry struct {
	fs.DirEntry
	info fs.FileInfo
	err  error
}

// Info returns the FileInfo and the error the entry's Info gave when statEntries read it.
func (e *stattedEntry) Info() (fs.FileInfo, error) {
	return e.info, e.err
}

// gainsNodeFile lists dirs, the copies of one directory of the tree in every root but the last,
// again, and reports whether one of them now holds a node file, by its name, that listed, the
// names each held when walk first listed it, by index, does not: a file moved into it from a later
// root between that listing and the later root's, which neither listing holds. A copy walk did not
// list, a probe or one gone at its listing, holds no names in listed, so any node file in it is
// new. A copy that cannot be listed now, missing or not a directory, gains nothing.
func (w *treeWalker) gainsNodeFile(dirs []rootDir, listed []map[string]bool) bool {
	for index, dir := range dirs {
		entries, err := w.fsys.ReadDir(dir.path)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if !listed[index][name] && !entry.IsDir() && !isSkippedEntry(entry) {
				return true
			}
		}
	}
	return false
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

// walkChild walks dirs, the copies of the child directory name (childCopies), when some root holds
// its node file the walk kept, and otherwise adds a problem for each of dirs but the probes: left
// out with its node file when that was left out in some root, an orphan directory when no root has
// one.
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
		if dir.isProbe {
			continue
		}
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
