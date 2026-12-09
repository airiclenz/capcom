package stage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/tree"
)

// Plan returns the tree.Plan that makes every staged write on disk, all of them or none. Each file
// staged over one on disk is a rewrite (tree.Plan.AddRewrite) from its Original, so Apply fails
// with tree.ErrChanged when the file no longer holds the bytes the batch found; each staged create
// is a tree.Plan.AddCreate, in the order staged, which makes the missing directories above it.
// Each file a staged move brought from a file on disk is a rewrite of that file, from its Original,
// followed by a step, in the order staged, that moves it as nodefile.MoveFileExclusive does,
// making the missing directories above its new path, and a cleanup that removes the directory it
// leaves and each above it so emptied, up to but never including the issue root it was in (see
// addMove). Apply makes the rewrites before every other step, as it does in any tree.Plan. Plan
// changes nothing on disk; the Overlay stays usable, and a later Plan holds what was staged by
// then.
func (o *Overlay) Plan() *tree.Plan {
	var plan tree.Plan
	for _, path := range o.order {
		file := o.files[path]
		switch {
		case file.isNew:
			plan.AddCreate(path, file.data)
		case file.movedFrom != "":
			original := o.originals[file.movedFrom]
			plan.AddRewrite(tree.Rewrite{Path: file.movedFrom, Original: original, Content: file.data})
			o.addMove(&plan, file.movedFrom, path)
		default:
			plan.AddRewrite(tree.Rewrite{Path: path, Original: o.originals[path], Content: file.data})
		}
	}
	return &plan
}

// addMove adds to plan the move of the file oldPath to newPath, both clean absolute paths. Its step
// records with Lstat the directories missing above newPath, then moves the file with
// nodefile.MoveFileExclusive, which makes them and never replaces a file at newPath: a file there,
// however late it appeared, fails Apply with an error wrapping fs.ErrExist. A failed move removes
// the directories it made; taking the move back moves the file back the same way, then removes
// them, deepest first. Its cleanup removes the directory the file left when nothing is in it, and
// each directory above it so emptied, up to but never including the root of the store's issue
// tree oldPath lies in; failing to read or remove one is a *tree.CleanupError warning of Apply.
func (o *Overlay) addMove(plan *tree.Plan, oldPath string, newPath string) {
	var made []string
	plan.AddStep(
		func() error {
			missing, err := missingDiskDirs(filepath.Dir(newPath))
			if err != nil {
				return err
			}
			if err := nodefile.MoveFileExclusive(oldPath, newPath); err != nil {
				return errors.Join(err, removeMadeDirs(missing))
			}
			made = missing
			return nil
		},
		func() error {
			if err := nodefile.MoveFileExclusive(newPath, oldPath); err != nil {
				return err
			}
			return removeMadeDirs(made)
		},
	)
	if root, isIssue := issueRootOf(issueRoots(o.store), oldPath); isIssue {
		plan.AddCleanup(func() error { return removeEmptiedDirs(filepath.Dir(oldPath), root) })
	}
}

// missingDiskDirs returns dir and each of its ancestors Lstat finds missing on disk, up to the
// nearest one that exists, deepest first. A Lstat failing for any other reason is returned as it
// is.
func missingDiskDirs(dir string) ([]string, error) {
	var missing []string
	for current := dir; ; current = filepath.Dir(current) {
		_, err := os.Lstat(current)
		if err == nil {
			return missing, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		missing = append(missing, current)
		if filepath.Dir(current) == current {
			return missing, nil
		}
	}
}

// removeMadeDirs removes, in the order given, each of dirs that exists, and returns every failure
// joined. A directory already gone is skipped: a move that failed before it made one made none.
func removeMadeDirs(dirs []string) error {
	var failures []error
	for _, dir := range dirs {
		if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := os.Remove(dir); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// removeEmptiedDirs removes dir when nothing is in it, then each directory above it so emptied, up
// to but never including root, and stops at the first one that holds anything. A directory that
// cannot be read or removed fails with a *tree.CleanupError naming it, and those above it are left.
func removeEmptiedDirs(dir string, root string) error {
	for ; isStrictlyBelow(dir, root); dir = filepath.Dir(dir) {
		entries, err := os.ReadDir(dir)
		if err == nil && len(entries) > 0 {
			return nil
		}
		if err == nil {
			err = os.Remove(dir)
		}
		if err != nil {
			return &tree.CleanupError{Path: dir, Err: err}
		}
	}
	return nil
}

// isStrictlyBelow reports whether the clean path lies below the clean root and is not root itself.
func isStrictlyBelow(path string, root string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != "." && filepath.IsLocal(relative)
}
