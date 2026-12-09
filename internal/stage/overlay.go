// Package stage stages node writes in memory: an Overlay is a nodefile.FS, and a
// nodefile.Relocator, that reads through to the disk and keeps every write and move to itself, so a
// batch of operations runs against the files as they would be, and Overlay.Plan turns what was
// staged into one tree.Plan that lands every write or none.
package stage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/store"
)

// Ops of the *fs.PathError values the Overlay fails with, as the Disk calls they stand for name
// theirs.
const (
	readOp    = "read"
	replaceOp = "replace"
	createOp  = "create"
	mkdirOp   = "mkdir"
	statOp    = "stat"
	lstatOp   = "lstat"
	moveOp    = "move"
	removeOp  = "remove"
)

// Permissions a staged file and a staged directory report, the ones nodefile's writes give them.
const (
	filePermissions fs.FileMode = 0o644
	dirPermissions  fs.FileMode = 0o755
)

// crlf and lf are the line endings the Disk writes convert from and to.
const (
	crlf = "\r\n"
	lf   = "\n"
)

// errNotDirectory reports an ancestor of a staged create that exists but is not a directory, as
// os.MkdirAll refuses it, and a directory to remove that is not one.
var errNotDirectory = errors.New("not a directory")

// errDirNotEmpty refuses the removal of a staged directory that still holds an entry.
var errDirNotEmpty = errors.New("directory not empty")

// errDirOnDisk refuses the removal of a directory on disk: the Overlay stages none, and the Plan of
// a staged move removes the directories the move empties once it lands. It wraps
// nodefile.ErrRemovalDeferred, so a relocation does not report the directory as left in place.
var errDirOnDisk = fmt.Errorf("%w: a directory on disk is removed only when the staged writes land", nodefile.ErrRemovalDeferred)

// Overlay is a nodefile.FS and a nodefile.Relocator over the disk with every write and move kept in
// memory. Reads see the staged files first and the disk below them; ReplaceFile, CreateFile,
// MoveFile and RemoveEmptyDir change nothing on disk, a create or a move records the directories it
// would make, which Stat, Lstat and ReadDir then report, and a file on disk a move took away is
// reported missing. The first disk read of each file is kept as its Original, the file as the batch
// found it. Plan returns the tree.Plan that makes every staged write and move on disk at once. An
// Overlay is not safe for concurrent use.
type Overlay struct {
	// store is the store whose files the Overlay stages: its Catalog reads the issue tree's
	// directory, working tree root and config from it.
	store *store.Store
	// files holds the staged files by clean absolute path, and order their paths in the order
	// each was first written.
	files map[string]*stagedFile
	order []string
	// originals holds the first disk read of every file read or replaced, by clean absolute path.
	originals map[string][]byte
	// dirs holds the directories the staged creates and moves make, missing on disk, by clean
	// absolute path.
	dirs map[string]bool
	// removed holds the files on disk a staged move took away, by clean absolute path.
	removed map[string]bool
}

// stagedFile is one file a staged write left in memory.
type stagedFile struct {
	// data is the file's content, with LF line endings as the Disk writes leave it.
	data []byte
	// isNew says whether CreateFile staged it: it is missing on disk. A move keeps it.
	isNew bool
	// movedFrom is the file on disk a staged move brought here, its Original the file's own, or ""
	// for a file staged where it is on disk or created. A file moved again keeps it.
	movedFrom string
}

// New returns an empty Overlay over the disk that stages the writes to the files of s.
func New(s *store.Store) *Overlay {
	return &Overlay{
		store:     s,
		files:     map[string]*stagedFile{},
		originals: map[string][]byte{},
		dirs:      map[string]bool{},
		removed:   map[string]bool{},
	}
}

// Stat returns the FileInfo of a staged file or directory, or os.Stat of path. A file a staged move
// took away fails with a *fs.PathError naming it that wraps fs.ErrNotExist.
func (o *Overlay) Stat(path string) (fs.FileInfo, error) {
	if info, isStaged := o.stagedInfo(filepath.Clean(path)); isStaged {
		return info, nil
	}
	if o.removed[filepath.Clean(path)] {
		return nil, &fs.PathError{Op: statOp, Path: path, Err: fs.ErrNotExist}
	}
	return os.Stat(path)
}

// Lstat returns the FileInfo of a staged file or directory, or os.Lstat of path. A file a staged
// move took away fails with a *fs.PathError naming it that wraps fs.ErrNotExist.
func (o *Overlay) Lstat(path string) (fs.FileInfo, error) {
	if info, isStaged := o.stagedInfo(filepath.Clean(path)); isStaged {
		return info, nil
	}
	if o.removed[filepath.Clean(path)] {
		return nil, &fs.PathError{Op: lstatOp, Path: path, Err: fs.ErrNotExist}
	}
	return os.Lstat(path)
}

// ReadDir lists dir as the disk holds it, with every staged file and directory directly inside it
// added or put in place of the disk entry of that name, and every file a staged move took away left
// out, sorted by name. A directory only a staged create or move makes lists the staged entries
// alone.
func (o *Overlay) ReadDir(dir string) ([]fs.DirEntry, error) {
	dir = filepath.Clean(dir)
	entries, err := os.ReadDir(dir)
	if err != nil && !(o.dirs[dir] && errors.Is(err, fs.ErrNotExist)) {
		return nil, err
	}
	byName := make(map[string]fs.DirEntry, len(entries))
	for _, entry := range entries {
		if !o.removed[filepath.Join(dir, entry.Name())] {
			byName[entry.Name()] = entry
		}
	}
	for path := range o.files {
		if filepath.Dir(path) == dir {
			info, _ := o.stagedInfo(path)
			byName[info.Name()] = fs.FileInfoToDirEntry(info)
		}
	}
	for path := range o.dirs {
		if filepath.Dir(path) == dir {
			info, _ := o.stagedInfo(path)
			byName[info.Name()] = fs.FileInfoToDirEntry(info)
		}
	}
	merged := make([]fs.DirEntry, 0, len(byName))
	for _, entry := range byName {
		merged = append(merged, entry)
	}
	slices.SortFunc(merged, func(a fs.DirEntry, b fs.DirEntry) int {
		return strings.Compare(a.Name(), b.Name())
	})
	return merged, nil
}

// ReadRegularFile returns a staged file's content, refused with nodefile.ErrTooLarge over 1 MiB as
// the disk read would refuse it, and a staged directory with nodefile.ErrNotRegular; a file a staged
// move took away fails with a *fs.PathError naming it that wraps fs.ErrNotExist. Any other path is
// read from disk with nodefile.ReadRegularFile, and its first successful read kept as the file's
// Original.
func (o *Overlay) ReadRegularFile(path string) ([]byte, error) {
	path = filepath.Clean(path)
	if file, isStaged := o.files[path]; isStaged {
		if len(file.data) > nodefile.MaxNodeFileSize {
			return nil, &fs.PathError{Op: readOp, Path: path, Err: nodefile.ErrTooLarge}
		}
		return bytes.Clone(file.data), nil
	}
	if o.dirs[path] {
		return nil, &fs.PathError{Op: readOp, Path: path, Err: nodefile.ErrNotRegular}
	}
	if o.removed[path] {
		return nil, &fs.PathError{Op: readOp, Path: path, Err: fs.ErrNotExist}
	}
	return o.original(path)
}

// ReplaceFile stages everything read from content, CRLF line endings turned to LF, as the new
// content of the file at path, a staged one or one on disk. A path that is neither, a file a staged
// move took away among them, fails with a *fs.PathError naming it that wraps fs.ErrNotExist; a
// file on disk not read before is read now, for its Original.
func (o *Overlay) ReplaceFile(path string, content io.Reader) error {
	path = filepath.Clean(path)
	data, err := readContent(path, content)
	if err != nil {
		return err
	}
	if file, isStaged := o.files[path]; isStaged {
		file.data = data
		return nil
	}
	if _, err := o.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return &fs.PathError{Op: replaceOp, Path: path, Err: fs.ErrNotExist}
	}
	if _, err := o.original(path); err != nil {
		return err
	}
	o.files[path] = &stagedFile{data: data}
	o.order = append(o.order, path)
	return nil
}

// CreateFile stages everything read from content, CRLF line endings turned to LF, as a new file at
// path, and every missing directory above it as made. A path that is staged or on disk fails with
// a *fs.PathError naming it that wraps fs.ErrExist, and an ancestor that is not a directory as
// os.MkdirAll fails on it.
func (o *Overlay) CreateFile(path string, content io.Reader) error {
	path = filepath.Clean(path)
	data, err := readContent(path, content)
	if err != nil {
		return err
	}
	if _, err := o.Lstat(path); err == nil {
		return &fs.PathError{Op: createOp, Path: path, Err: fs.ErrExist}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	missing, err := o.missingDirs(filepath.Dir(path))
	if err != nil {
		return err
	}
	for _, dir := range missing {
		o.dirs[dir] = true
	}
	o.files[path] = &stagedFile{data: data, isNew: true}
	o.order = append(o.order, path)
	return nil
}

// OriginalETag returns the ETag of the file at path as the batch found it on disk, its Original,
// for an if-match check: a file not read yet is read now, and a file a staged move brought to path
// answers with the Original of the file on disk it moved from. A file only a staged create made has
// no Original and fails with a *fs.PathError naming it that wraps fs.ErrNotExist, as a file missing
// on disk does.
func (o *Overlay) OriginalETag(path string) (string, error) {
	path = filepath.Clean(path)
	if file, isStaged := o.files[path]; isStaged {
		if file.isNew {
			return "", &fs.PathError{Op: readOp, Path: path, Err: fs.ErrNotExist}
		}
		if file.movedFrom != "" {
			path = file.movedFrom
		}
	}
	data, err := o.original(path)
	if err != nil {
		return "", err
	}
	return nodefile.ETag(data), nil
}

// MoveFile stages the move of the file at oldPath, a staged one or one on disk, to newPath, with
// every missing directory above newPath staged as made, as nodefile.MoveFileExclusive moves it on
// disk. The file keeps its content; a file on disk not read before is read now, for its Original,
// and is then reported missing at oldPath. A file moved back to the path it has on disk is staged
// there as a replacement. A missing oldPath fails with an error wrapping fs.ErrNotExist, and an
// existing newPath with a *fs.PathError naming it that wraps fs.ErrExist, both checked before
// anything is staged; an ancestor of newPath that is not a directory fails as CreateFile fails on
// it.
func (o *Overlay) MoveFile(oldPath string, newPath string) error {
	oldPath, newPath = filepath.Clean(oldPath), filepath.Clean(newPath)
	if _, err := o.Lstat(oldPath); err != nil {
		return err
	}
	if _, err := o.Lstat(newPath); err == nil {
		return &fs.PathError{Op: moveOp, Path: newPath, Err: fs.ErrExist}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	missing, err := o.missingDirs(filepath.Dir(newPath))
	if err != nil {
		return err
	}
	moved, err := o.take(oldPath)
	if err != nil {
		return err
	}
	if moved.movedFrom == newPath {
		moved.movedFrom = ""
		delete(o.removed, newPath)
	}
	for _, dir := range missing {
		o.dirs[dir] = true
	}
	o.files[newPath] = moved
	if position := slices.Index(o.order, oldPath); position >= 0 {
		o.order[position] = newPath
	} else {
		o.order = append(o.order, newPath)
	}
	return nil
}

// take returns the file at the clean path, a staged one or one on disk, as the staged file a move
// of it makes, and takes it out of the Overlay: a staged file is no longer staged there, and a file
// on disk is reported missing there from now on. A file on disk is read for its Original; a staged
// directory or anything else that is not a regular file fails with nodefile.ErrNotRegular.
func (o *Overlay) take(path string) (*stagedFile, error) {
	if o.dirs[path] {
		return nil, &fs.PathError{Op: moveOp, Path: path, Err: nodefile.ErrNotRegular}
	}
	file, isStaged := o.files[path]
	if !isStaged {
		data, err := o.original(path)
		if err != nil {
			return nil, err
		}
		file = &stagedFile{data: data}
	}
	delete(o.files, path)
	moved := &stagedFile{data: file.data, isNew: file.isNew, movedFrom: file.movedFrom}
	if !file.isNew && file.movedFrom == "" {
		moved.movedFrom = path
		o.removed[path] = true
	}
	return moved, nil
}

// RemoveEmptyDir removes the staged directory dir when nothing is in it as the Overlay holds it. A
// staged directory holding an entry fails with a *fs.PathError naming it that wraps
// errDirNotEmpty, and a directory on disk is left as it is, failing with one that wraps
// errDirOnDisk, a nodefile.ErrRemovalDeferred: Plan removes the directories on disk a staged move empties once the move lands. A
// path that is no directory fails with one wrapping errNotDirectory, and a missing one as Lstat
// fails on it.
func (o *Overlay) RemoveEmptyDir(dir string) error {
	dir = filepath.Clean(dir)
	if !o.dirs[dir] {
		info, err := o.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return &fs.PathError{Op: removeOp, Path: dir, Err: errNotDirectory}
		}
		return &fs.PathError{Op: removeOp, Path: dir, Err: errDirOnDisk}
	}
	entries, err := o.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return &fs.PathError{Op: removeOp, Path: dir, Err: errDirNotEmpty}
	}
	delete(o.dirs, dir)
	return nil
}

// original returns the Original of the file at path, reading it from disk with
// nodefile.ReadRegularFile and keeping it when no earlier read did.
func (o *Overlay) original(path string) ([]byte, error) {
	if data, isKept := o.originals[path]; isKept {
		return bytes.Clone(data), nil
	}
	data, err := nodefile.ReadRegularFile(path)
	if err != nil {
		return nil, err
	}
	o.originals[path] = bytes.Clone(data)
	return data, nil
}

// missingDirs returns dir and each of its ancestors missing from the overlay, up to the nearest one
// that exists, deepest first. An existing ancestor that is not a directory fails as os.MkdirAll
// fails on it.
func (o *Overlay) missingDirs(dir string) ([]string, error) {
	var missing []string
	for current := dir; ; current = filepath.Dir(current) {
		info, err := o.Stat(current)
		if err == nil {
			if !info.IsDir() {
				return nil, &fs.PathError{Op: mkdirOp, Path: current, Err: errNotDirectory}
			}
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

// stagedInfo returns the FileInfo of the staged file or directory at the clean path, and whether
// one is staged there.
func (o *Overlay) stagedInfo(path string) (fs.FileInfo, bool) {
	if file, isStaged := o.files[path]; isStaged {
		return stagedFileInfo{name: filepath.Base(path), size: int64(len(file.data))}, true
	}
	if o.dirs[path] {
		return stagedFileInfo{name: filepath.Base(path), isDir: true}, true
	}
	return nil, false
}

// readContent reads everything from content, the content a write of path stages, with CRLF line
// endings turned to LF; a failed read names path.
func readContent(path string, content io.Reader) ([]byte, error) {
	data, err := io.ReadAll(content)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return bytes.ReplaceAll(data, []byte(crlf), []byte(lf)), nil
}

// stagedFileInfo is the fs.FileInfo of a staged file or directory: the mode nodefile's writes give
// it, the staged size, and no modification time, since none was made on disk.
type stagedFileInfo struct {
	name  string
	size  int64
	isDir bool
}

// Name returns the base name of the staged entry.
func (i stagedFileInfo) Name() string { return i.name }

// Size returns the staged file's length in bytes, 0 for a directory.
func (i stagedFileInfo) Size() int64 { return i.size }

// Mode returns 0644 for a staged file and a directory with 0755 for a staged directory.
func (i stagedFileInfo) Mode() fs.FileMode {
	if i.isDir {
		return fs.ModeDir | dirPermissions
	}
	return filePermissions
}

// ModTime returns the zero time: a staged entry was never written to disk.
func (i stagedFileInfo) ModTime() time.Time { return time.Time{} }

// IsDir reports whether the staged entry is a directory.
func (i stagedFileInfo) IsDir() bool { return i.isDir }

// Sys returns nil: a staged entry has no underlying data source.
func (i stagedFileInfo) Sys() any { return nil }
