package nodefile_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/nodefile"
)

// The FS every Disk test reads and writes through, so Disk is checked as the interface callers see.
var disk nodefile.FS = nodefile.Disk{}

func TestDiskStatAndLstat_Symlink_StatFollowsLstatDoesNot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "target.md")
	writeSizedFile(t, target, 3)
	link := filepath.Join(dir, "link.md")
	makeSymlink(t, target, link)

	followed, statErr := disk.Stat(link)
	own, lstatErr := disk.Lstat(link)

	if statErr != nil || !followed.Mode().IsRegular() {
		t.Errorf("Stat(link) = %v, %v; want the regular target", followed, statErr)
	}
	if lstatErr != nil || own.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("Lstat(link) = %v, %v; want the symlink itself", own, lstatErr)
	}
}

func TestDiskStatAndLstat_Missing_IsErrNotExist(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "missing.md")

	_, statErr := disk.Stat(missing)
	_, lstatErr := disk.Lstat(missing)

	if !errors.Is(statErr, fs.ErrNotExist) || !errors.Is(lstatErr, fs.ErrNotExist) {
		t.Errorf("Stat, Lstat of a missing path = %v, %v; want fs.ErrNotExist", statErr, lstatErr)
	}
}

func TestDiskReadDir_Directory_ListsEntriesByName(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeNodes(t, dir, "b.md", "a.md", "a/c.md")

	entries, err := disk.ReadDir(dir)

	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{"a", "a.md", "b.md"}; !reflect.DeepEqual(names, want) {
		t.Errorf("ReadDir names = %v, want %v", names, want)
	}
}

func TestDiskReadRegularFile_GuardedReader_ReadsRegularRefusesTooLarge(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	small := filepath.Join(dir, "small.md")
	writeSizedFile(t, small, 5)
	large := filepath.Join(dir, "large.md")
	writeSizedFile(t, large, nodefile.MaxNodeFileSize+1)

	data, smallErr := disk.ReadRegularFile(small)
	_, largeErr := disk.ReadRegularFile(large)

	if smallErr != nil || len(data) != 5 {
		t.Errorf("ReadRegularFile(small) = %d bytes, %v; want 5 bytes", len(data), smallErr)
	}
	if !errors.Is(largeErr, nodefile.ErrTooLarge) {
		t.Errorf("ReadRegularFile(large) error = %v, want ErrTooLarge", largeErr)
	}
}

func TestDiskReplaceFile_ExistingFile_ReplacedWithLFEndings(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "node.md")
	writeSizedFile(t, path, 3)

	err := disk.ReplaceFile(path, strings.NewReader("new\r\n"))

	if err != nil {
		t.Fatalf("ReplaceFile: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "new\n" {
		t.Errorf("file after ReplaceFile = %q, %v; want %q", data, err, "new\n")
	}
}

func TestDiskReplaceFile_Missing_IsErrNotExistAndCreatesNothing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "node.md")

	err := disk.ReplaceFile(path, strings.NewReader("new\n"))

	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReplaceFile of a missing file = %v, want fs.ErrNotExist", err)
	}
	if _, statErr := os.Lstat(path); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("Lstat after the failed ReplaceFile = %v, want fs.ErrNotExist", statErr)
	}
}

func TestDiskCreateFile_NewFile_CreatedWithItsDirectory(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "parent", "node.md")

	err := disk.CreateFile(path, strings.NewReader("new\r\n"))

	if err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "new\n" {
		t.Errorf("file after CreateFile = %q, %v; want %q", data, err, "new\n")
	}
}

func TestDiskCreateFile_ExistingFile_IsErrExistAndLeavesIt(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "node.md")
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	err := disk.CreateFile(path, strings.NewReader("new\n"))

	if !errors.Is(err, fs.ErrExist) {
		t.Errorf("CreateFile over an existing file = %v, want fs.ErrExist", err)
	}
	if data, readErr := os.ReadFile(path); readErr != nil || string(data) != "old\n" {
		t.Errorf("file after the failed CreateFile = %q, %v; want %q", data, readErr, "old\n")
	}
}

// The Relocator every Disk relocation test moves through, so Disk is checked as the optional
// interface callers assert it as.
var relocator nodefile.Relocator = nodefile.Disk{}

func TestDiskMoveFile_IntoAMissingDirectory_MakesItAndMovesTheFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeNodes(t, dir, "open/task.md")
	newPath := filepath.Join(dir, "closed", "epic", "task.md")

	err := relocator.MoveFile(filepath.Join(dir, "open", "task.md"), newPath)

	if err != nil {
		t.Fatalf("MoveFile: %v", err)
	}
	if data, err := os.ReadFile(newPath); err != nil || string(data) != "x\n" {
		t.Errorf("moved file = %q, %v; want the old content", data, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "open", "task.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("old file Lstat err = %v, want it gone", err)
	}
}

func TestDiskMoveFile_WithoutHardLinks_FallsBackToTheNoReplaceRename(t *testing.T) {
	nodefile.SetLink(t, func(string, string) error { return fs.ErrPermission })
	dir := t.TempDir()
	writeNodes(t, dir, "task.md", "taken.md")
	oldPath, newPath := filepath.Join(dir, "task.md"), filepath.Join(dir, "closed", "task.md")

	moveErr := relocator.MoveFile(oldPath, newPath)
	takenErr := relocator.MoveFile(newPath, filepath.Join(dir, "taken.md"))

	if moveErr != nil {
		t.Fatalf("MoveFile: %v", moveErr)
	}
	if _, err := os.Lstat(newPath); err != nil {
		t.Errorf("moved file Lstat: %v, want it at %s", err, newPath)
	}
	if !errors.Is(takenErr, fs.ErrExist) {
		t.Errorf("MoveFile onto a file = %v, want fs.ErrExist", takenErr)
	}
}

func TestDiskMoveFile_TargetExists_IsErrExistAndKeepsBoth(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeNodes(t, dir, "open/task.md", "closed/task.md")
	oldPath, newPath := filepath.Join(dir, "open", "task.md"), filepath.Join(dir, "closed", "task.md")

	err := relocator.MoveFile(oldPath, newPath)

	if !errors.Is(err, fs.ErrExist) {
		t.Errorf("MoveFile err = %v, want fs.ErrExist", err)
	}
	for _, path := range []string{oldPath, newPath} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("Lstat(%s): %v, want it kept", path, err)
		}
	}
}

func TestDiskMoveFile_MissingSource_IsErrNotExistAndMakesNoDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	newDir := filepath.Join(dir, "closed")

	err := relocator.MoveFile(filepath.Join(dir, "missing.md"), filepath.Join(newDir, "missing.md"))

	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("MoveFile err = %v, want fs.ErrNotExist", err)
	}
	if _, err := os.Lstat(newDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Lstat(closed) err = %v, want no directory made", err)
	}
}

func TestDiskRemoveEmptyDir(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		files     []string
		target    string
		isRemoved bool
	}{
		{name: "an empty directory is removed", target: "empty", isRemoved: true},
		{name: "a directory holding a file stays", files: []string{"full/task.md"}, target: "full"},
		{name: "a file is no directory and stays", files: []string{"task.md"}, target: "task.md"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeNodes(t, dir, tc.files...)
			target := filepath.Join(dir, tc.target)
			if tc.isRemoved {
				if err := os.Mkdir(target, 0o755); err != nil {
					t.Fatal(err)
				}
			}

			err := relocator.RemoveEmptyDir(target)

			_, statErr := os.Lstat(target)
			if tc.isRemoved && (err != nil || !errors.Is(statErr, fs.ErrNotExist)) {
				t.Errorf("RemoveEmptyDir = %v, Lstat err = %v; want it removed", err, statErr)
			}
			if !tc.isRemoved && (err == nil || statErr != nil) {
				t.Errorf("RemoveEmptyDir = %v, Lstat err = %v; want a failure and the entry kept", err, statErr)
			}
		})
	}
}

func TestDiskMoveFile_WithoutLinksOrNoReplaceRename_ChecksThenRenames(t *testing.T) {
	nodefile.SetLink(t, func(string, string) error { return fs.ErrPermission })
	nodefile.SetNoReplaceRename(t, func(func(string, string) error, string, string) error {
		return errors.ErrUnsupported
	})
	dir := t.TempDir()
	writeNodes(t, dir, "task.md", "taken.md")
	oldPath, newPath := filepath.Join(dir, "task.md"), filepath.Join(dir, "closed", "task.md")

	moveErr := relocator.MoveFile(oldPath, newPath)
	takenErr := relocator.MoveFile(newPath, filepath.Join(dir, "taken.md"))

	if moveErr != nil {
		t.Fatalf("MoveFile: %v", moveErr)
	}
	if _, err := os.Lstat(newPath); err != nil {
		t.Errorf("moved file Lstat: %v, want it at %s", err, newPath)
	}
	if !errors.Is(takenErr, fs.ErrExist) {
		t.Errorf("MoveFile onto a file = %v, want fs.ErrExist", takenErr)
	}
}
