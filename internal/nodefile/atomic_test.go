package nodefile_test

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/airiclenz/capcom/internal/nodefile"
)

func TestWriteFileExclusive_FreePath_CreatesFileAsLFAndLeavesNoTempFile(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "login-flow")
	path := filepath.Join(dir, "login-timeout-race.md")

	err := nodefile.WriteFileExclusive(path, strings.NewReader("new\r\ncontent\n"))

	if err != nil {
		t.Fatalf("WriteFileExclusive: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "new\ncontent\n" {
		t.Fatalf("content = %q", got)
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-timeout-race.md"}) {
		t.Fatalf("dir holds %v, want only login-timeout-race.md", names)
	}
}

func TestWriteFileExclusive_PathExists_FailsWithErrExistAndLeavesFileAndNoTempFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "login-flow.md")
	writeNodes(t, dir, "login-flow.md")

	err := nodefile.WriteFileExclusive(path, strings.NewReader("new\ncontent\n"))

	if !errors.Is(err, fs.ErrExist) || !strings.Contains(err.Error(), path) {
		t.Fatalf("WriteFileExclusive = %v, want fs.ErrExist naming %s", err, path)
	}
	if got, _ := os.ReadFile(path); string(got) != "x\n" {
		t.Fatalf("existing file changed to %q", got)
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-flow.md"}) {
		t.Fatalf("dir holds %v, want only login-flow.md", names)
	}
}

func TestWriteFileExclusiveVerbatim_FreePath_WritesBytesUnchangedWithGivenModeAndLeavesNoTempFile(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "capcom")
	path := filepath.Join(dir, "ui-web.json")

	err := nodefile.WriteFileExclusiveVerbatim(path, strings.NewReader("a\r\nb\r"), 0o600)

	if err != nil {
		t.Fatalf("WriteFileExclusiveVerbatim: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "a\r\nb\r" {
		t.Fatalf("content = %q, want %q", got, "a\r\nb\r")
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("Stat = %v, %v; want mode 0600", info, err)
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"ui-web.json"}) {
		t.Fatalf("dir holds %v, want only ui-web.json", names)
	}
}

func TestWriteFileExclusiveVerbatim_PathExists_FailsWithErrExistAndLeavesFileAndNoTempFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "ui-web.json")
	writeNodes(t, dir, "ui-web.json")

	err := nodefile.WriteFileExclusiveVerbatim(path, strings.NewReader("new\r\n"), 0o600)

	if !errors.Is(err, fs.ErrExist) || !strings.Contains(err.Error(), path) {
		t.Fatalf("WriteFileExclusiveVerbatim = %v, want fs.ErrExist naming %s", err, path)
	}
	if got, _ := os.ReadFile(path); string(got) != "x\n" {
		t.Fatalf("existing file changed to %q", got)
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o644) {
		t.Fatalf("Stat = %v, %v; want the existing mode 0644 kept", info, err)
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"ui-web.json"}) {
		t.Fatalf("dir holds %v, want only ui-web.json", names)
	}
}

// Without hard links, and then without a no-replace rename, the verbatim create still writes the
// bytes unchanged with the given mode: the rename keeps the temp file's mode and the copy opens
// the file with it.
func TestWriteFileExclusiveVerbatim_Fallbacks_WriteBytesUnchangedWithGivenMode(t *testing.T) {
	cases := []struct {
		name   string
		refuse func(t *testing.T)
	}{
		{"without hard links", func(t *testing.T) { refuseHardLinks(t) }},
		{"without hard links or a no-replace rename", func(t *testing.T) {
			refuseHardLinks(t)
			refuseNoReplaceRenames(t)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.refuse(t)
			dir := t.TempDir()
			path := filepath.Join(dir, "ui-web.json")

			err := nodefile.WriteFileExclusiveVerbatim(path, strings.NewReader("a\r\nb"), 0o600)

			if err != nil {
				t.Fatalf("WriteFileExclusiveVerbatim: %v", err)
			}
			if got, _ := os.ReadFile(path); string(got) != "a\r\nb" {
				t.Fatalf("content = %q, want %q", got, "a\r\nb")
			}
			if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
				t.Fatalf("Stat = %v, %v; want mode 0600", info, err)
			}
			if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"ui-web.json"}) {
				t.Fatalf("dir holds %v, want only ui-web.json", names)
			}
		})
	}
}

func TestReplaceFileAtomic_ExistingFile_ReplacesAsLFAndLeavesNoTempFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "login-flow.md")
	writeNodes(t, dir, "login-flow.md")
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("Chmod: %v", err)
	}

	err := nodefile.ReplaceFileAtomic(path, strings.NewReader("new\r\ncontent\n"))

	if err != nil {
		t.Fatalf("ReplaceFileAtomic: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "new\ncontent\n" {
		t.Fatalf("content = %q", got)
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o644) {
		t.Fatalf("Stat = %v, %v; want mode 0644", info, err)
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-flow.md"}) {
		t.Fatalf("dir holds %v, want only login-flow.md", names)
	}
}

func TestReplaceFileAtomic_MissingPath_FailsNotExistCreatingNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// relativePath is the missing file, below a fresh empty directory.
		relativePath string
	}{
		{name: "missing file in an existing directory", relativePath: "login-flow.md"},
		{name: "missing directory", relativePath: filepath.Join("login-flow", "login-timeout-race.md")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, test.relativePath)

			err := nodefile.ReplaceFileAtomic(path, strings.NewReader("new\ncontent\n"))

			if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), path) {
				t.Fatalf("ReplaceFileAtomic = %v, want fs.ErrNotExist naming %s", err, path)
			}
			if names := dirEntries(t, dir); len(names) != 0 {
				t.Fatalf("dir holds %v, want nothing: no file, no directory, no temp file", names)
			}
		})
	}
}

func TestReplaceFileVerbatim_MissingPath_FailsNamingItAndCreatesNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "login-flow.md")

	err := nodefile.ReplaceFileVerbatim(path, strings.NewReader("new\r\ncontent\n"))

	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), path) {
		t.Fatalf("ReplaceFileVerbatim = %v, want fs.ErrNotExist naming %s", err, path)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("Stat(%s) = %v, want the file still missing", path, statErr)
	}
	if names := dirEntries(t, dir); len(names) != 0 {
		t.Fatalf("dir holds %v, want nothing: no file and no temp file", names)
	}
}

func TestReplaceFileVerbatim_CRLFFile_KeepsBytesAndModeAndLeavesNoTempFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "login-flow.md")
	if err := os.WriteFile(path, []byte("old\r\ncontent\r\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("Chmod: %v", err)
	}

	err := nodefile.ReplaceFileVerbatim(path, strings.NewReader("new\r\ncontent\r\n"))

	if err != nil {
		t.Fatalf("ReplaceFileVerbatim: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "new\r\ncontent\r\n" {
		t.Fatalf("content = %q, want the CRLF bytes unchanged", got)
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("Stat = %v, %v; want mode 0600 kept", info, err)
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-flow.md"}) {
		t.Fatalf("dir holds %v, want only login-flow.md", names)
	}
}

func TestReplaceFileVerbatim_FileRemovedMidWrite_FailsNotExistAndCreatesNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "login-flow.md")
	writeNodes(t, dir, "login-flow.md")
	reader := &removingReader{path: path, content: strings.NewReader("new\r\ncontent\r\n")}

	err := nodefile.ReplaceFileVerbatim(path, reader)

	if reader.removeErr != nil {
		t.Fatalf("removing %s mid-write: %v", path, reader.removeErr)
	}
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), path) {
		t.Fatalf("ReplaceFileVerbatim = %v, want fs.ErrNotExist naming %s", err, path)
	}
	if names := dirEntries(t, dir); len(names) != 0 {
		t.Fatalf("dir holds %v, want nothing: no file brought back and no temp file", names)
	}
}

func TestWriteFileAtomicVerbatim_CRLF_WrittenUnchangedWithGivenMode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "login-flow.md")

	err := nodefile.WriteFileAtomicVerbatim(path, strings.NewReader("a\r\nb"), 0o600)

	if err != nil {
		t.Fatalf("WriteFileAtomicVerbatim: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "a\r\nb" {
		t.Fatalf("content = %q, want %q", got, "a\r\nb")
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("Stat = %v, %v; want mode 0600", info, err)
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-flow.md"}) {
		t.Fatalf("dir holds %v, want only login-flow.md", names)
	}
}

func TestVerbatimWrites_ReaderFails_OldFileIntactNoTempFile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		write func(path string, content io.Reader) error
	}{
		{name: "ReplaceFileVerbatim", write: nodefile.ReplaceFileVerbatim},
		{
			name: "WriteFileAtomicVerbatim",
			write: func(path string, content io.Reader) error {
				return nodefile.WriteFileAtomicVerbatim(path, content, 0o644)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "login-flow.md")
			writeNodes(t, dir, "login-flow.md")
			reader := &failingReader{content: strings.NewReader(strings.Repeat("partial\r\n", 10000))}

			err := test.write(path, reader)

			if !errors.Is(err, errReaderFailed) || !strings.Contains(err.Error(), path) {
				t.Fatalf("%s = %v, want the reader failure naming %s", test.name, err, path)
			}
			if got, _ := os.ReadFile(path); string(got) != "x\n" {
				t.Fatalf("old file changed to %q", got)
			}
			if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-flow.md"}) {
				t.Fatalf("dir holds %v, want only login-flow.md", names)
			}
		})
	}
}

// Without hard links: on a file system that refuses them, WriteFileExclusive renames the temp file
// into place with a rename that refuses an existing path, and copies it in place only where that
// rename is refused too. These tests swap package variables, so they never run in parallel.

func TestWriteFileExclusive_FreePathWithoutHardLinks_RenamesWholeFileAsLFAndLeavesNoTempFile(t *testing.T) {
	refused := refuseHardLinks(t)
	renames := countNoReplaceRenames(t)
	dir := filepath.Join(t.TempDir(), "login-flow")
	path := filepath.Join(dir, "login-timeout-race.md")
	content := strings.Repeat("retry the login\r\n", 4096) // past one 32 KiB copy buffer

	err := nodefile.WriteFileExclusive(path, strings.NewReader(content))

	if err != nil {
		t.Fatalf("WriteFileExclusive: %v", err)
	}
	if *refused != 1 || renames.calls != 1 || renames.err != nil {
		t.Fatalf("hard link tried %d times, no-replace rename %d times (last error %v), want 1 each and the rename to succeed",
			*refused, renames.calls, renames.err)
	}
	want := strings.ReplaceAll(content, "\r\n", "\n")
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Fatalf("content = %d bytes, want the %d bytes written with LF endings", len(got), len(want))
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-timeout-race.md"}) {
		t.Fatalf("dir holds %v, want only login-timeout-race.md", names)
	}
}

func TestWriteFileExclusive_PathExistsWithoutHardLinks_RenameFailsWithErrExistAndLeavesFileAndNoTempFile(t *testing.T) {
	refused := refuseHardLinks(t)
	renames := countNoReplaceRenames(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "login-flow.md")
	writeNodes(t, dir, "login-flow.md")

	err := nodefile.WriteFileExclusive(path, strings.NewReader("new\ncontent\n"))

	if !errors.Is(err, fs.ErrExist) || !strings.Contains(err.Error(), path) {
		t.Fatalf("WriteFileExclusive = %v, want fs.ErrExist naming %s", err, path)
	}
	if *refused != 1 || renames.calls != 1 || !errors.Is(renames.err, fs.ErrExist) {
		t.Fatalf("hard link tried %d times, no-replace rename %d times (last error %v), want 1 each and the rename to fail with fs.ErrExist",
			*refused, renames.calls, renames.err)
	}
	if got, _ := os.ReadFile(path); string(got) != "x\n" {
		t.Fatalf("existing file changed to %q", got)
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-flow.md"}) {
		t.Fatalf("dir holds %v, want only login-flow.md", names)
	}
}

func TestWriteFileExclusive_FreePathWithoutHardLinksOrNoReplaceRename_CopiesWholeFileAsLFAndLeavesNoTempFile(t *testing.T) {
	refuseHardLinks(t)
	refused := refuseNoReplaceRenames(t)
	dir := filepath.Join(t.TempDir(), "login-flow")
	path := filepath.Join(dir, "login-timeout-race.md")
	content := strings.Repeat("retry the login\r\n", 4096) // past one 32 KiB copy buffer

	err := nodefile.WriteFileExclusive(path, strings.NewReader(content))

	if err != nil {
		t.Fatalf("WriteFileExclusive: %v", err)
	}
	if *refused != 1 {
		t.Fatalf("no-replace rename tried %d times, want 1", *refused)
	}
	want := strings.ReplaceAll(content, "\r\n", "\n")
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Fatalf("content = %d bytes, want the %d bytes written with LF endings", len(got), len(want))
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-timeout-race.md"}) {
		t.Fatalf("dir holds %v, want only login-timeout-race.md", names)
	}
}

func TestWriteFileExclusive_PathExistsWithoutHardLinksOrNoReplaceRename_FailsWithErrExistAndLeavesFileAndNoTempFile(t *testing.T) {
	refuseHardLinks(t)
	refused := refuseNoReplaceRenames(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "login-flow.md")
	writeNodes(t, dir, "login-flow.md")

	err := nodefile.WriteFileExclusive(path, strings.NewReader("new\ncontent\n"))

	if !errors.Is(err, fs.ErrExist) || !strings.Contains(err.Error(), path) {
		t.Fatalf("WriteFileExclusive = %v, want fs.ErrExist naming %s", err, path)
	}
	if *refused != 1 {
		t.Fatalf("no-replace rename tried %d times, want 1", *refused)
	}
	if got, _ := os.ReadFile(path); string(got) != "x\n" {
		t.Fatalf("existing file changed to %q", got)
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-flow.md"}) {
		t.Fatalf("dir holds %v, want only login-flow.md", names)
	}
}

// refuseHardLinks makes WriteFileExclusive's hard link fail as a file system without hard links
// fails it, with an error that is not fs.ErrExist, until t ends. It returns the count of links
// refused.
func refuseHardLinks(t *testing.T) *int {
	t.Helper()
	refused := 0
	nodefile.SetLink(t, func(oldPath string, newPath string) error {
		refused++
		return &os.LinkError{Op: "link", Old: oldPath, New: newPath, Err: errors.ErrUnsupported}
	})
	return &refused
}

// noReplaceRenames records the calls of WriteFileExclusive's no-replace rename.
type noReplaceRenames struct {
	calls int
	err   error // the last call's result
}

// countNoReplaceRenames records the calls of WriteFileExclusive's no-replace rename, which still
// runs, until t ends.
func countNoReplaceRenames(t *testing.T) *noReplaceRenames {
	t.Helper()
	renames := &noReplaceRenames{}
	nodefile.SetNoReplaceRename(t, func(platformRename func(string, string) error, oldPath string, newPath string) error {
		renames.calls++
		renames.err = platformRename(oldPath, newPath)
		return renames.err
	})
	return renames
}

// refuseNoReplaceRenames makes WriteFileExclusive's no-replace rename fail as a platform without
// one fails it, with an error that is not fs.ErrExist, until t ends. It returns the count of
// renames refused.
func refuseNoReplaceRenames(t *testing.T) *int {
	t.Helper()
	refused := 0
	nodefile.SetNoReplaceRename(t, func(_ func(string, string) error, oldPath string, newPath string) error {
		refused++
		return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: errors.ErrUnsupported}
	})
	return &refused
}

// failingReader returns its content, then fails, so a write breaks after the temp file opens.
type failingReader struct {
	content io.Reader
}

var errReaderFailed = errors.New("reader failed")

func (r *failingReader) Read(p []byte) (int, error) {
	n, err := r.content.Read(p)
	if err == io.EOF {
		return n, errReaderFailed
	}
	return n, err
}

// removingReader removes the file at path on its first read, as another session removing a node
// file mid-write does, then returns its content; removeErr holds that removal's error.
type removingReader struct {
	path      string
	content   io.Reader
	isRemoved bool
	removeErr error
}

func (r *removingReader) Read(p []byte) (int, error) {
	if !r.isRemoved {
		r.isRemoved = true
		r.removeErr = os.Remove(r.path)
	}
	return r.content.Read(p)
}

// dirEntries returns the names in dir.
func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// syncWrites are the two writes that sync the directory once the file is in place: the atomic
// replace and the exclusive create.
var syncWrites = []struct {
	name  string
	write func(path string, content io.Reader) error
}{
	{"WriteFileAtomic", nodefile.WriteFileAtomic},
	{"WriteFileExclusive", nodefile.WriteFileExclusive},
}

func TestSyncWrites_DirectorySyncUnsupported_SucceedWithFileInPlace(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.EINVAL, syscall.ENOTSUP, syscall.EOPNOTSUPP} {
		for _, write := range syncWrites {
			t.Run(write.name+"/"+errno.Error(), func(t *testing.T) {
				nodefile.SetSyncDir(t, func(dir string) error {
					return &fs.PathError{Op: "sync", Path: dir, Err: errno}
				})
				path := filepath.Join(t.TempDir(), "login-flow.md")

				err := write.write(path, strings.NewReader("new\ncontent\n"))

				if err != nil {
					t.Fatalf("%s = %v, want nil for an unsupported directory sync", write.name, err)
				}
				if got, _ := os.ReadFile(path); string(got) != "new\ncontent\n" {
					t.Fatalf("content = %q, want the new content", got)
				}
			})
		}
	}
}

func TestSyncWrites_DirectorySyncFails_ErrNotSyncedNamingPathWithFileInPlace(t *testing.T) {
	for _, write := range syncWrites {
		t.Run(write.name, func(t *testing.T) {
			nodefile.SetSyncDir(t, func(dir string) error {
				return &fs.PathError{Op: "sync", Path: dir, Err: syscall.EIO}
			})
			path := filepath.Join(t.TempDir(), "login-flow.md")

			err := write.write(path, strings.NewReader("new\ncontent\n"))

			if !errors.Is(err, nodefile.ErrNotSynced) || !errors.Is(err, syscall.EIO) {
				t.Fatalf("%s = %v, want ErrNotSynced wrapping EIO", write.name, err)
			}
			if !strings.HasPrefix(err.Error(), path+": ") {
				t.Fatalf("error %q does not start with %s", err, path)
			}
			if got, _ := os.ReadFile(path); string(got) != "new\ncontent\n" {
				t.Fatalf("content = %q, want the new content", got)
			}
		})
	}
}

func TestWriteFileAtomic_Success_ReplacesFileAndLeavesNoTempFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "login-flow.md")
	writeNodes(t, dir, "login-flow.md")

	err := nodefile.WriteFileAtomic(path, strings.NewReader("new\ncontent\n"))

	if err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "new\ncontent\n" {
		t.Fatalf("content = %q", got)
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-flow.md"}) {
		t.Fatalf("dir holds %v, want only login-flow.md", names)
	}
}

func TestWriteFileAtomic_MissingDirectory_IsCreated(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "login-flow", "login-timeout-race.md")

	err := nodefile.WriteFileAtomic(path, strings.NewReader("x\n"))

	if err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "x\n" {
		t.Fatalf("content = %q", got)
	}
}

func TestWriteFileAtomic_CRLF_WrittenAsLF(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "login-flow.md")
	content := io.MultiReader(
		strings.NewReader("a\r\nb\r"),
		strings.NewReader("\nlone\rcr\r"),
	)

	err := nodefile.WriteFileAtomic(path, content)

	if err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "a\nb\nlone\rcr\r" {
		t.Fatalf("content = %q", got)
	}
}

func TestWriteFileAtomic_ReaderFails_OldFileIntactNoTempFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "login-flow.md")
	writeNodes(t, dir, "login-flow.md")
	reader := &failingReader{content: strings.NewReader(strings.Repeat("partial\n", 10000))}

	err := nodefile.WriteFileAtomic(path, reader)

	if !errors.Is(err, errReaderFailed) || !strings.Contains(err.Error(), path) {
		t.Fatalf("WriteFileAtomic = %v, want the reader failure naming %s", err, path)
	}
	if got, _ := os.ReadFile(path); string(got) != "x\n" {
		t.Fatalf("old file changed to %q", got)
	}
	if names := dirEntries(t, dir); !reflect.DeepEqual(names, []string{"login-flow.md"}) {
		t.Fatalf("dir holds %v, want only login-flow.md", names)
	}
}

func TestRemoveFile_FileThenGone_RemovesThenReportsNotExist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board-join.json")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := nodefile.RemoveFile(path); err != nil {
		t.Fatalf("RemoveFile = %v, want nil", err)
	}

	err := nodefile.RemoveFile(path)
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), path) {
		t.Fatalf("second RemoveFile = %v, want fs.ErrNotExist naming %s", err, path)
	}
}
