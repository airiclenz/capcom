package tree

import (
	"io"
	"io/fs"
	"testing"

	"github.com/airiclenz/capcom/internal/nodefile"
)

// SetMoveRename replaces the rename a Move makes its renames with, so a test can inject a failure.
func SetMoveRename(move *Move, rename func(oldPath string, newPath string) error) {
	move.rename = rename
}

// SetMoveRemove replaces the remove a Move's cleanup removes the emptied old parent directory with,
// so a test can inject a failure.
func SetMoveRemove(move *Move, remove func(path string) error) {
	move.remove = remove
}

// SetRemovalRemove replaces the remove a Removal removes its directories and files with, cleanup
// included, so a test can inject a failure.
func SetRemovalRemove(removal *Removal, remove func(path string) error) {
	removal.remove = remove
}

// SetLink replaces the hard link a Move's node-file rename gives the file its new name with,
// nodefile.Link, until t ends, so a test can force the rename fallback or plant a file at the
// target. It swaps a package variable of nodefile through nodefile.SwapLink: a test that calls it
// never runs in parallel.
func SetLink(t *testing.T, fn func(oldPath string, newPath string) error) {
	t.Helper()
	t.Cleanup(nodefile.SwapLink(fn))
}

// SetRemoveFile replaces the remove a Move's node-file rename removes the old name with, and takes
// a failed rename's new name back with, until t ends, so a test can inject a failure. It swaps a
// package variable: a test that calls it never runs in parallel.
func SetRemoveFile(t *testing.T, fn func(path string) error) {
	t.Helper()
	saved := removeFile
	removeFile = fn
	t.Cleanup(func() { removeFile = saved })
}

// SetReadDir replaces the directory listing Walk reads every directory with until t ends, so a test
// can change the tree mid-walk. It swaps a package variable: a test that calls it never runs in
// parallel.
func SetReadDir(t *testing.T, fn func(dir string) ([]fs.DirEntry, error)) {
	t.Helper()
	saved := readDir
	readDir = fn
	t.Cleanup(func() { readDir = saved })
}

// SetWalkWorkers sets the most goroutines a walk stats one directory's node files on at once to n
// until t ends, so a test can walk with one and with several. It swaps a package variable: a test
// that calls it never runs in parallel.
func SetWalkWorkers(t *testing.T, n int) {
	t.Helper()
	saved := walkWorkers
	walkWorkers = n
	t.Cleanup(func() { walkWorkers = saved })
}

// SetPlanCreate replaces the write a Plan creates its AddCreate files with, so a test can inject a
// failure.
func SetPlanCreate(plan *Plan, create func(path string, content io.Reader) error) {
	plan.create = create
}

// ReadWorkers returns the most goroutines LoadParallel reads node files on at once.
func ReadWorkers() int {
	return readWorkers()
}
