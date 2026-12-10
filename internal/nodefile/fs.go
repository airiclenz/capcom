package nodefile

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// FS is the file system the node tree is read and written through. Disk is the real one; a caller
// that must see writes before they reach the disk passes its own. Every method fails as its Disk
// counterpart does, each error naming the path it was given.
type FS interface {
	// Stat returns the FileInfo of the entry at path, following a symlink.
	Stat(path string) (fs.FileInfo, error)
	// Lstat returns the FileInfo of the entry at path, never following a symlink.
	Lstat(path string) (fs.FileInfo, error)
	// ReadDir lists the directory dir, its entries sorted by name. A walk calls the entries' Info
	// on several goroutines at once, so it must be safe to call concurrently.
	ReadDir(dir string) ([]fs.DirEntry, error)
	// ReadRegularFile reads the file at path through the guarded reader's rules: an entry that is
	// not a regular file is refused with ErrNotRegular and one over 1 MiB with ErrTooLarge.
	ReadRegularFile(path string) ([]byte, error)
	// ReplaceFile replaces the existing file at path with everything read from content, as
	// ReplaceFileAtomic does, failing with an error wrapping fs.ErrNotExist when path is missing.
	ReplaceFile(path string, content io.Reader) error
	// CreateFile creates the file at path with everything read from content, as
	// WriteFileExclusive does, failing with an error wrapping fs.ErrExist when path exists.
	CreateFile(path string, content io.Reader) error
}

// Disk is the FS of the real file system: os.Stat, os.Lstat and os.ReadDir, the guarded reader
// ReadRegularFile, and the crash-safe writes ReplaceFileAtomic and WriteFileExclusive. It is a
// Relocator too, moving a file with MoveFileExclusive.
type Disk struct{}

// Stat returns os.Stat of path.
func (Disk) Stat(path string) (fs.FileInfo, error) {
	return os.Stat(path)
}

// Lstat returns os.Lstat of path.
func (Disk) Lstat(path string) (fs.FileInfo, error) {
	return os.Lstat(path)
}

// ReadDir returns os.ReadDir of dir.
func (Disk) ReadDir(dir string) ([]fs.DirEntry, error) {
	return os.ReadDir(dir)
}

// ReadRegularFile reads the file at path with the guarded reader, ReadRegularFile.
func (Disk) ReadRegularFile(path string) ([]byte, error) {
	return ReadRegularFile(path)
}

// ReplaceFile replaces the existing file at path with ReplaceFileAtomic.
func (Disk) ReplaceFile(path string, content io.Reader) error {
	return ReplaceFileAtomic(path, content)
}

// CreateFile creates the file at path with WriteFileExclusive.
func (Disk) CreateFile(path string, content io.Reader) error {
	return WriteFileExclusive(path, content)
}

// Relocator is the optional part of an FS that moves a node file between the roots of its tree. An
// FS is asked for it with a type assertion only when a write must move a node file to another
// root; Disk implements it, and a write through an FS without it that needs a move fails.
type Relocator interface {
	// MoveFile moves the file at oldPath to newPath, creating the directories missing above
	// newPath, without ever replacing a file there: an existing newPath fails with an error
	// wrapping fs.ErrExist and a missing oldPath with one wrapping fs.ErrNotExist, both files
	// left as they are. A directory it created stays when the move fails.
	MoveFile(oldPath string, newPath string) error
	// RemoveEmptyDir removes the directory dir when nothing is in it, failing, with dir left as it
	// is, when it holds an entry or is not a directory. An FS that removes dir only once its writes
	// land fails with an error wrapping ErrRemovalDeferred, which is no failure to report.
	RemoveEmptyDir(dir string) error
}

// ErrRemovalDeferred reports a Relocator's RemoveEmptyDir that left the directory in place for now
// because the FS removes it once its writes land.
var ErrRemovalDeferred = errors.New("removal deferred")

// MoveFile moves the file at oldPath to newPath with MoveFileExclusive.
func (Disk) MoveFile(oldPath string, newPath string) error {
	return MoveFileExclusive(oldPath, newPath)
}

// RemoveEmptyDir removes dir with os.Remove once os.Lstat shows it is a directory, which the file
// system refuses to remove while it holds an entry.
func (Disk) RemoveEmptyDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return &fs.PathError{Op: "remove", Path: dir, Err: syscall.ENOTDIR}
	}
	return os.Remove(dir)
}

// MoveFileExclusive moves the file at oldPath to newPath, creating the directories missing above
// newPath with mode 0755, without replacing a file at newPath, trying in turn: a hard link followed
// by the removal of oldPath, which takes the link back when the removal fails; when the file system
// refuses a link for any other reason than an existing newPath, a no-replace rename; when the
// platform has no such rename, a check that newPath is free followed by a plain rename, which only
// a file created at newPath between the two can slip past. An existing newPath fails with an error
// wrapping fs.ErrExist, a missing oldPath with one wrapping fs.ErrNotExist, checked before any
// directory is made; both files stay as they are.
func MoveFileExclusive(oldPath string, newPath string) error {
	if _, err := os.Lstat(oldPath); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(newPath), dirPermissions); err != nil {
		return err
	}
	err := link(oldPath, newPath)
	if err == nil {
		if err := os.Remove(oldPath); err != nil {
			return joinNonNil(err, os.Remove(newPath))
		}
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return err
	}
	// No hard links here (EPERM, ENOTSUP, Windows' ERROR_INVALID_FUNCTION on FAT): rename instead.
	err = renameNoReplace(oldPath, newPath)
	if err == nil || errors.Is(err, fs.ErrExist) || errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// No no-replace rename here (EINVAL, ENOSYS, ENOTSUP, another platform): check, then rename.
	if _, err := os.Lstat(newPath); err == nil {
		return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: fs.ErrExist}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(oldPath, newPath)
}
