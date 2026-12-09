package nodestore

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/airiclenz/capcom/internal/frontmatter"
	"github.com/airiclenz/capcom/internal/knowledge"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/tree"
)

// errNoResolver is the failure of Edit on a Kind built without a Resolver.
var errNoResolver = errors.New("nodestore: the kind has no resolver")

// beforeRecheck runs between Edit's validation of the changed node and its re-read of the node
// file, and between Format's check of a file's canonical form and its re-read before the rewrite.
// It does nothing in production; tests set it to change the file at that moment.
var beforeRecheck = func(path string) {}

// Edit changes the existing node ref names (its id, one of its Aliases or a unique id prefix) and
// writes it back, returning the node written. Once ref has resolved, the Written names the node's
// id and file even when Edit fails, its ETag empty, so the caller can locate a failure of change.
//
// It runs, in this order, stopping at the first failure:
//  1. the resolution of ref through the Kind's Resolver, whose failure is returned as it is.
//  2. the read of the node file: a file that cannot be read, or one that is not a regular file or
//     is larger than 1 MiB (nodefile.ReadRegularFile refuses it unread), fails with a *FileError
//     at it.
//  3. the etag check: when ifMatch is set and is not the file's etag, a *ConflictError.
//  4. the parse: a file that does not parse fails with a *FileError at its line when known.
//  5. change, applied to the parsed node, whose failure is returned unwrapped.
//  6. validation: a node that does not validate fails with a *FileError at the file, listing every
//     problem and citing the first problem's line.
//  7. the re-check, whether or not ifMatch is set: the node file is read again, a read failure
//     being a *FileError at it as in step 2, and when its etag is no longer the one step 2 read,
//     a *ConflictError naming that first-read etag as stale; the newer file is left as it is.
//  8. the format gate, after every check: when the file about to be written carries a key line of
//     a newer store format than the store declares, whatever the line holds and whether or not the
//     edit added it, the Kind's FormatGate refuses the write, by default with a *store.FormatError
//     naming the file, and the file is left as it was.
//  9. the atomic write: a node file removed or moved since the re-check fails with a *FileError at
//     it and is not recreated; any other failure is returned as it is. An edit landing between the
//     re-check and this write is still overwritten: the store takes no lock. When the Kind's home
//     hook puts the edited node in another root of its tree than the one its file is in (an issue
//     closed or reopened at a store format that keeps closed issues apart), the write is a
//     relocation instead, failing as relocate documents, and the Written names the node file at
//     its new path.
//
// Once the write has landed, a node file whose frontmatter held a YAML comment, which the
// canonical form written does not keep, is named on Effects.DroppedComments at the path written,
// followed by the Notes a relocation rewrote that held one; a relocation names the Notes it could
// not check on Effects.UncheckedNotes and an emptied directory it could not remove on
// Effects.LeftDirs, as relocate documents. The Kind's sync hook then runs (WithSync), its outcome
// on the Written's Effects. The read, the re-check and the write go through the Kind's FS
// (WithFS), and the gate is the Kind's FormatGate (WithFormatGate).
func (k *Kind[T]) Edit(ref string, ifMatch string, change func(T) (T, error)) (Written, error) {
	if k.resolver == nil {
		return Written{}, errNoResolver
	}
	target, err := k.resolver.Resolve(ref)
	if err != nil {
		return Written{}, err
	}
	located := Written{ID: target.ID, Path: target.Path}
	path := filepath.Join(k.worktreeRoot, filepath.FromSlash(target.Path))

	data, err := k.fsys.ReadRegularFile(path)
	if err != nil {
		return located, k.fileError(path, err)
	}
	firstETag := nodefile.ETag(data)
	if ifMatch != "" && ifMatch != firstETag {
		return located, k.conflictError(path, ifMatch, firstETag)
	}
	node, err := k.codec.Parse(target.Path, data)
	if err != nil {
		return located, k.fileError(path, err)
	}
	hasComments := frontmatter.HasComments(data)
	edited, err := change(node)
	if err != nil {
		return located, err
	}
	encoded, err := k.encode(path, edited)
	if err != nil {
		return located, err
	}
	if err := k.recheck(path, firstETag); err != nil {
		return located, err
	}
	if err := k.gateFormat(path, encoded); err != nil {
		return located, err
	}
	var written Written
	var commentedNotes []string
	if moved, isRelocated := k.relocation(path, edited); isRelocated {
		written, commentedNotes, err = k.relocate(moved, target.ID, data, encoded)
	} else {
		written, err = k.place(path, target.ID, encoded, replaceFile)
	}
	if err != nil {
		return located, err
	}
	if hasComments {
		written.DroppedComments.add(written.Path)
	}
	for _, note := range commentedNotes {
		written.DroppedComments.add(note)
	}
	k.runSync(&written.Effects)
	return written, nil
}

// recheck reads the node file at path again, failing as Edit's step 7 documents when it cannot be
// read or its etag is no longer firstETag, the etag Edit first read.
func (k *Kind[T]) recheck(path string, firstETag string) error {
	beforeRecheck(path)
	data, err := k.fsys.ReadRegularFile(path)
	if err != nil {
		return k.fileError(path, err)
	}
	if current := nodefile.ETag(data); current != firstETag {
		return k.conflictError(path, firstETag, current)
	}
	return nil
}

// errNoRelocator is the failure of a write that must move a node file to another root of its tree
// through a Kind's FS that is no nodefile.Relocator.
var errNoRelocator = errors.New("the file system cannot move a node file to another root")

// relocation is the move of one node file to the mirrored path in another root of its tree, the
// same path relative to that root, as an Edit makes it. Every path is absolute.
type relocation struct {
	// oldPath is the node file before the move, below oldRoot.
	oldPath string
	// newPath is the node file after the move, below newRoot.
	newPath string
	// oldRoot is the root of the tree oldPath lies in.
	oldRoot string
	// newRoot is the root the Kind's home hook names for the node.
	newRoot string
}

// relocation returns the move of the node file at path, about to hold node, to the root of the
// Kind's tree its home hook names for node, and reports whether there is one: false when the Kind
// has no hook, the hook names no root, path already lies in that root, or path lies in none of the
// Kind's roots. The new path comes from path relative to its root: the tree is not loaded.
func (k *Kind[T]) relocation(path string, node T) (relocation, bool) {
	if k.home == nil {
		return relocation{}, false
	}
	home := k.home(node)
	if home == "" {
		return relocation{}, false
	}
	for _, root := range k.roots {
		relative, isBelow := relativeBelow(root, path)
		if !isBelow {
			continue
		}
		if filepath.Clean(root) == filepath.Clean(home) {
			return relocation{}, false
		}
		moved := relocation{oldPath: path, newPath: filepath.Join(home, relative), oldRoot: root, newRoot: home}
		return moved, true
	}
	return relocation{}, false
}

// relocate moves the node file of the node id as moved says and writes data, the bytes encode
// returned, at its new path, where original, the file as Edit read it, was. It goes through the
// Kind's FS alone, which must be a nodefile.Relocator: the move creates the directories missing above
// the new path, and the write replaces the moved file atomically. Each Ref of a Note of the store's
// Knowledge tree naming the old file is then rewritten to the new one (knowledge.RewriteFileRefs);
// a Ref to the node's children directory, which stays where it is, is not, and a Note whose Refs
// cannot be checked is left as it is, named on the Written's Effects.UncheckedNotes. Last, the
// directory the old file leaves and each directory above it so emptied, up to but never including
// its root, are removed, best effort: one left in place is no failure, and the first that holds no
// entry yet could not be removed is named on Effects.LeftDirs. It returns the node written and the
// Notes it rewrote whose frontmatter held a YAML comment, relative to the working tree root with
// forward slashes.
//
// Before it changes anything, an FS that is no nodefile.Relocator fails with a *FileError at the old
// file. Once it has started, a failing step takes back those already made, newest first: a file
// already at the new path fails with a *FileError at it; a node file moved or removed since it was
// read with a *FileError at it; a Note changed since it was read with a *ConflictError at the Note;
// any other failure with a *FileError at the old file. A failure names each step that could not be
// taken back.
func (k *Kind[T]) relocate(moved relocation, id string, original []byte, data []byte) (Written, []string, error) {
	relocator, isRelocator := k.fsys.(nodefile.Relocator)
	if !isRelocator {
		err := fmt.Errorf("moving it to %s: %w", k.relative(moved.newPath), errNoRelocator)
		return Written{}, nil, k.fileError(moved.oldPath, err)
	}
	rewrites := &rewriteSet{}
	oldFile, newFile := k.relative(moved.oldPath), k.relative(moved.newPath)
	_, unread := k.planRefRewrites(rewrites, nil, k.readNote, func(refs []string) ([]string, bool) {
		return knowledge.RewriteFileRefs(refs, oldFile, newFile)
	})

	// A failed move or rollback is the error returned; a directory it leaves is not reported.
	if err := relocator.MoveFile(moved.oldPath, moved.newPath); err != nil {
		k.removeEmptiedDirs(relocator, filepath.Dir(moved.newPath), moved.newRoot)
		return Written{}, nil, k.moveFailure(moved, id, err)
	}
	var undo undoStack
	undo.push(func() error {
		err := relocator.MoveFile(moved.newPath, moved.oldPath)
		if err == nil {
			k.removeEmptiedDirs(relocator, filepath.Dir(moved.newPath), moved.newRoot)
		}
		return err
	})
	if err := k.fsys.ReplaceFile(moved.newPath, bytes.NewReader(data)); err != nil {
		return Written{}, nil, k.relocationError(moved.oldPath, err, undo.rollBack())
	}
	undo.push(func() error { return k.fsys.ReplaceFile(moved.newPath, bytes.NewReader(original)) })
	for _, rewrite := range rewrites.rewrites {
		if err := k.rewriteNote(rewrite); err != nil {
			if errors.Is(err, tree.ErrChanged) {
				return Written{}, nil, k.changedError(rewrite.Path, undo.rollBack())
			}
			return Written{}, nil, k.relocationError(moved.oldPath, err, undo.rollBack())
		}
		undo.push(func() error { return k.fsys.ReplaceFile(rewrite.Path, bytes.NewReader(rewrite.Original)) })
	}
	written := Written{ID: id, Path: newFile, ETag: nodefile.ETag(data)}
	if left, isLeft := k.removeEmptiedDirs(relocator, filepath.Dir(moved.oldPath), moved.oldRoot); isLeft {
		written.LeftDirs.add(left)
	}
	for _, path := range unread {
		written.UncheckedNotes.add(k.relative(path))
	}

	var commented []string
	for _, path := range commentedPaths(rewrites.rewrites) {
		commented = append(commented, k.relative(path))
	}
	return written, commented, nil
}

// Relocate moves the node file at path, an absolute path below one of the Kind's roots, to the
// mirrored path in the root the Kind's home hook names for the node it holds, as an Edit that
// relocates moves it, and reports whether it moved it. It is for a node file that a hand edit left
// in the wrong root: it needs no Resolver, loads no tree and leaves the file's bytes as they are, so
// it is the caller's to have found the file, and to skip one whose id another file also has.
//
// It moves nothing, and reports false with no error, when the Kind has no home hook, when the file
// does not parse or its node is one the hook places in no root, since its root cannot then be known,
// when the file already lies in its root, and when the file is gone, moved or removed by another
// session since the caller found it. A file that cannot be read otherwise fails with a *FileError at
// it, and the move fails as relocate documents. The Written names the node by the file's id, at its
// new path, with the Notes the move rewrote whose frontmatter held a YAML comment on its
// Effects.DroppedComments, and the Notes it could not check and an emptied directory it could not
// remove on its Effects.UncheckedNotes and Effects.LeftDirs; the Kind's sync hook then runs, its
// outcome on the same Effects. The read and the move go through the Kind's FS (WithFS).
func (k *Kind[T]) Relocate(path string) (Written, bool, error) {
	if k.home == nil {
		return Written{}, false, nil
	}
	data, err := k.fsys.ReadRegularFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Written{}, false, nil
	}
	if err != nil {
		return Written{}, false, k.fileError(path, err)
	}
	node, err := k.codec.Parse(k.relative(path), data)
	if err != nil {
		return Written{}, false, nil
	}
	moved, isRelocated := k.relocation(path, node)
	if !isRelocated {
		return Written{}, false, nil
	}
	written, commentedNotes, err := k.relocate(moved, tree.IDOf(path), data, data)
	if err != nil {
		return Written{}, false, err
	}
	for _, note := range commentedNotes {
		written.DroppedComments.add(note)
	}
	k.runSync(&written.Effects)
	return written, true, nil
}

// readNote returns the Note file at path, read through the Kind's FS, as read and as planned, which
// are the same, for planRefRewrites.
func (k *Kind[T]) readNote(path string) ([]byte, []byte, error) {
	data, err := k.fsys.ReadRegularFile(path)
	if err != nil {
		return nil, nil, err
	}
	return data, data, nil
}

// rewriteNote writes rewrite's Content over its file through the Kind's FS, failing with an error
// wrapping tree.ErrChanged, and writing nothing, when the file no longer holds rewrite's Original.
func (k *Kind[T]) rewriteNote(rewrite tree.Rewrite) error {
	current, err := k.fsys.ReadRegularFile(rewrite.Path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, rewrite.Original) {
		return fmt.Errorf("%s: %w", rewrite.Path, tree.ErrChanged)
	}
	return k.fsys.ReplaceFile(rewrite.Path, bytes.NewReader(rewrite.Content))
}

// moveFailure types err, the failure of the Relocator's move of the node file of the node id as
// moved says: a file already at the new path is a *FileError at it; any other failure, a node file
// moved or removed since it was read among them, a *FileError at the old file.
func (k *Kind[T]) moveFailure(moved relocation, id string, err error) *FileError {
	if errors.Is(err, fs.ErrExist) {
		return &FileError{
			Path:    k.relative(moved.newPath),
			Message: fmt.Sprintf("a file is already here, so %s %s cannot move to it", k.codec.Noun, id),
		}
	}
	return k.fileError(moved.oldPath, err)
}

// relocationError is the *FileError at path of cause, the failure of a step of a relocation, with
// each of rollbackFailures, the steps that could not be taken back, appended after "; ".
func (k *Kind[T]) relocationError(path string, cause error, rollbackFailures []error) *FileError {
	messages := []string{cause.Error()}
	for _, failure := range rollbackFailures {
		messages = append(messages, strings.ReplaceAll(failure.Error(), "\n", " "))
	}
	return k.fileError(path, errors.New(strings.Join(messages, problemSeparator)))
}

// undoStack holds the ways to take back the steps of a relocation already made, oldest first.
type undoStack []func() error

// push adds the way to take back the step just made.
func (u *undoStack) push(undo func() error) {
	*u = append(*u, undo)
}

// rollBack takes back every step made, newest first, and returns each failure to, as "rolling
// back: <failure>"; nil when every step was taken back.
func (u undoStack) rollBack() []error {
	var failures []error
	for index := len(u) - 1; index >= 0; index-- {
		if err := u[index](); err != nil {
			failures = append(failures, fmt.Errorf("rolling back: %w", err))
		}
	}
	return failures
}

// removeEmptiedDirs removes dir, when nothing is left in it, and each directory above it so
// emptied, up to but never including root, through relocator. It stops at the first directory it
// cannot remove, which is left in place, and reports it with why when the Kind's FS lists no entry
// in it. A directory still holding an entry, one that cannot be listed, and one whose removal the
// FS defers until its writes land (nodefile.ErrRemovalDeferred) stop it with nothing reported.
func (k *Kind[T]) removeEmptiedDirs(relocator nodefile.Relocator, dir string, root string) (LeftDir, bool) {
	for ; isStrictlyBelow(dir, root); dir = filepath.Dir(dir) {
		err := relocator.RemoveEmptyDir(dir)
		if err == nil {
			continue
		}
		if errors.Is(err, nodefile.ErrRemovalDeferred) {
			return LeftDir{}, false
		}
		entries, listErr := k.fsys.ReadDir(dir)
		if listErr != nil || len(entries) > 0 {
			return LeftDir{}, false
		}
		return LeftDir{Path: k.relative(dir), Reason: k.relativeText(err.Error())}, true
	}
	return LeftDir{}, false
}

// relativeBelow returns path relative to root, and whether path lies below root at all.
func relativeBelow(root string, path string) (string, bool) {
	relative, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(relative) {
		return "", false
	}
	return relative, true
}

// isStrictlyBelow reports whether path lies below root and is not root itself.
func isStrictlyBelow(path string, root string) bool {
	relative, isBelow := relativeBelow(root, path)
	return isBelow && relative != "."
}
