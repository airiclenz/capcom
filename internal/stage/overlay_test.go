package stage_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/stage"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// Contents the tests write and stage.
const (
	existingContent = "existing\n"
	editedContent   = "edited\n"
	createdContent  = "created\n"
	concurrentEdit  = "written meanwhile\n"
)

// fixture is a store directory holding one issue file, with an Overlay over it.
type fixture struct {
	overlay   *stage.Overlay
	store     *store.Store
	issuesDir string
	existing  string
	newDir    string
	newFile   string
}

// newFixture creates a store directory holding the issue file existing-node.md and returns an
// Overlay over it, with the path of a child file a create would put in a new directory.
func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	s := &store.Store{Root: filepath.Join(root, ".capcom"), WorktreeRoot: root}
	issuesDir := filepath.Join(s.Root, "issues")
	if err := os.MkdirAll(issuesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(issuesDir, "existing-node.md")
	writeFile(t, existing, existingContent)
	newDir := filepath.Join(issuesDir, "existing-node")
	return fixture{
		overlay:   stage.New(s),
		store:     s,
		issuesDir: issuesDir,
		existing:  existing,
		newDir:    newDir,
		newFile:   filepath.Join(newDir, "new-node.md"),
	}
}

// stageCreateAndEdit stages an edit of the existing file, read first as Edit reads it, and the
// create of the new child file.
func (f fixture) stageCreateAndEdit(t *testing.T) {
	t.Helper()
	if _, err := f.overlay.ReadRegularFile(f.existing); err != nil {
		t.Fatalf("ReadRegularFile: %v", err)
	}
	if err := f.overlay.ReplaceFile(f.existing, strings.NewReader(editedContent)); err != nil {
		t.Fatalf("ReplaceFile: %v", err)
	}
	if err := f.overlay.CreateFile(f.newFile, strings.NewReader(createdContent)); err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
}

func TestOverlay_StagedCreateAndEdit_InvisibleOnDiskUntilApplyLandsBoth(t *testing.T) {
	f := newFixture(t)
	f.stageCreateAndEdit(t)

	assertFile(t, f.existing, existingContent)
	if _, err := os.Lstat(f.newDir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("new directory before Apply: Lstat err = %v, want it missing on disk", err)
	}

	if _, err := f.overlay.Plan().Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	assertFile(t, f.existing, editedContent)
	assertFile(t, f.newFile, createdContent)
}

func TestOverlay_StagedCreateAndEdit_ReadsSeeTheStagedFiles(t *testing.T) {
	f := newFixture(t)
	f.stageCreateAndEdit(t)

	if data, err := f.overlay.ReadRegularFile(f.existing); err != nil || string(data) != editedContent {
		t.Errorf("ReadRegularFile(existing) = %q %v, want the staged edit", data, err)
	}
	if data, err := f.overlay.ReadRegularFile(f.newFile); err != nil || string(data) != createdContent {
		t.Errorf("ReadRegularFile(new) = %q %v, want the staged create", data, err)
	}
	if info, err := f.overlay.Lstat(f.newDir); err != nil || !info.IsDir() {
		t.Errorf("Lstat(new directory) = %v %v, want a staged directory", info, err)
	}
	if info, err := f.overlay.Stat(f.existing); err != nil || info.Size() != int64(len(editedContent)) {
		t.Errorf("Stat(existing) = %v %v, want the staged size", info, err)
	}
	assertDirNames(t, f.overlay, f.issuesDir, "existing-node", "existing-node.md")
	assertDirNames(t, f.overlay, f.newDir, "new-node.md")
}

func TestOverlay_StagedCreateAndEdit_TreeLoadsTheStagedNodes(t *testing.T) {
	f := newFixture(t)
	f.stageCreateAndEdit(t)

	loaded, err := tree.LoadContentFS(f.overlay, []string{f.issuesDir}, "issue", nil)
	if err != nil {
		t.Fatalf("LoadContentFS: %v", err)
	}

	if node, isFound := loaded.Lookup("new-node"); !isFound || node.ParentID != "existing-node" {
		t.Errorf("Lookup(new-node) = %+v %v, want the staged create below existing-node", node, isFound)
	}
}

func TestOverlay_FileChangedAfterStaging_ApplyFailsChangedAndKeepsEveryFile(t *testing.T) {
	f := newFixture(t)
	f.stageCreateAndEdit(t)
	writeFile(t, f.existing, concurrentEdit)

	_, err := f.overlay.Plan().Apply()

	if !errors.Is(err, tree.ErrChanged) || !strings.Contains(err.Error(), f.existing) {
		t.Fatalf("Apply err = %v, want tree.ErrChanged naming %s", err, f.existing)
	}
	assertFile(t, f.existing, concurrentEdit)
	if _, err := os.Lstat(f.newDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("new directory after the failed Apply: Lstat err = %v, want it missing", err)
	}
}

func TestOverlay_LaterCreateClashes_TakesBackEveryWrite(t *testing.T) {
	f := newFixture(t)
	f.stageCreateAndEdit(t)
	clash := filepath.Join(f.issuesDir, "clashing-node.md")
	if err := f.overlay.CreateFile(clash, strings.NewReader(createdContent)); err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	writeFile(t, clash, concurrentEdit)

	_, err := f.overlay.Plan().Apply()

	if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("Apply err = %v, want fs.ErrExist for the clashing create", err)
	}
	assertFile(t, f.existing, existingContent)
	assertFile(t, clash, concurrentEdit)
	if _, err := os.Lstat(f.newDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("new directory after the failed Apply: Lstat err = %v, want it removed", err)
	}
}

func TestOverlay_WriteRefusals(t *testing.T) {
	f := newFixture(t)
	missing := filepath.Join(f.issuesDir, "missing-node.md")

	createErr := f.overlay.CreateFile(f.existing, strings.NewReader(createdContent))
	replaceErr := f.overlay.ReplaceFile(missing, strings.NewReader(editedContent))

	if !errors.Is(createErr, fs.ErrExist) || !strings.Contains(createErr.Error(), f.existing) {
		t.Errorf("CreateFile over a file on disk: err = %v, want fs.ErrExist naming it", createErr)
	}
	if !errors.Is(replaceErr, fs.ErrNotExist) || !strings.Contains(replaceErr.Error(), missing) {
		t.Errorf("ReplaceFile of a missing file: err = %v, want fs.ErrNotExist naming it", replaceErr)
	}
	if err := f.overlay.CreateFile(f.newFile, strings.NewReader(createdContent)); err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	if err := f.overlay.CreateFile(f.newFile, strings.NewReader(createdContent)); !errors.Is(err, fs.ErrExist) {
		t.Errorf("CreateFile over a staged create: err = %v, want fs.ErrExist", err)
	}
}

func TestOverlay_ReadRegularFile_StagedFileOverOneMiB_FailsTooLarge(t *testing.T) {
	f := newFixture(t)
	atCap := strings.Repeat("x", nodefile.MaxNodeFileSize)
	if err := f.overlay.ReplaceFile(f.existing, strings.NewReader(atCap)); err != nil {
		t.Fatalf("ReplaceFile at the cap: %v", err)
	}
	if data, err := f.overlay.ReadRegularFile(f.existing); err != nil || len(data) != nodefile.MaxNodeFileSize {
		t.Fatalf("ReadRegularFile at the cap = %d bytes %v, want all %d bytes", len(data), err, nodefile.MaxNodeFileSize)
	}
	if err := f.overlay.ReplaceFile(f.existing, strings.NewReader(atCap+"x")); err != nil {
		t.Fatalf("ReplaceFile over the cap: %v", err)
	}

	data, err := f.overlay.ReadRegularFile(f.existing)

	if !errors.Is(err, nodefile.ErrTooLarge) || !strings.Contains(err.Error(), f.existing) {
		t.Errorf("ReadRegularFile over the cap: err = %v, want nodefile.ErrTooLarge naming it", err)
	}
	if data != nil {
		t.Errorf("ReadRegularFile over the cap returned %d bytes, want none", len(data))
	}
}

func TestOverlay_ReadRegularFile_StagedDirectory_FailsNotRegular(t *testing.T) {
	f := newFixture(t)
	if err := f.overlay.CreateFile(f.newFile, strings.NewReader(createdContent)); err != nil {
		t.Fatalf("CreateFile: %v", err)
	}

	data, err := f.overlay.ReadRegularFile(f.newDir)

	if !errors.Is(err, nodefile.ErrNotRegular) || !strings.Contains(err.Error(), f.newDir) {
		t.Errorf("ReadRegularFile of a staged directory: err = %v, want nodefile.ErrNotRegular naming it", err)
	}
	if data != nil {
		t.Errorf("ReadRegularFile of a staged directory returned %d bytes, want none", len(data))
	}
}

func TestOverlay_OriginalETag_IsTheFileAsTheBatchFoundIt(t *testing.T) {
	f := newFixture(t)
	f.stageCreateAndEdit(t)

	etag, err := f.overlay.OriginalETag(f.existing)
	_, newErr := f.overlay.OriginalETag(f.newFile)

	if err != nil || etag != nodefile.ETag([]byte(existingContent)) {
		t.Errorf("OriginalETag(existing) = %q %v, want the ETag of the content before the edit", etag, err)
	}
	if !errors.Is(newErr, fs.ErrNotExist) {
		t.Errorf("OriginalETag(created) err = %v, want fs.ErrNotExist", newErr)
	}
}

// moveFixture is a store at the store format that keeps closed issues apart, holding one issue file
// in a group directory of the issues directory, with an Overlay over it and the path the file has
// in the closed issues' directory, which does not exist yet.
type moveFixture struct {
	overlay   *stage.Overlay
	issuesDir string
	closedDir string
	groupDir  string
	existing  string
	moved     string
}

// newMoveFixture creates the store of a moveFixture, its issue file at group/moved-node.md.
func newMoveFixture(t *testing.T) moveFixture {
	t.Helper()
	root := t.TempDir()
	s := &store.Store{Root: filepath.Join(root, ".capcom"), WorktreeRoot: root}
	s.Config.Format = config.FormatClosedDir
	groupDir := filepath.Join(s.IssuesDir(), "group")
	if err := os.MkdirAll(groupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(groupDir, "moved-node.md")
	writeFile(t, existing, existingContent)
	return moveFixture{
		overlay:   stage.New(s),
		issuesDir: s.IssuesDir(),
		closedDir: s.IssuesClosedDir(),
		groupDir:  groupDir,
		existing:  existing,
		moved:     filepath.Join(s.IssuesClosedDir(), "group", "moved-node.md"),
	}
}

// stageEditAndMove stages an edit of the issue file, read first as Edit reads it, then its move to
// the closed issues' directory, as a relocating Edit stages them.
func (f moveFixture) stageEditAndMove(t *testing.T) {
	t.Helper()
	if _, err := f.overlay.ReadRegularFile(f.existing); err != nil {
		t.Fatalf("ReadRegularFile: %v", err)
	}
	if err := f.overlay.MoveFile(f.existing, f.moved); err != nil {
		t.Fatalf("MoveFile: %v", err)
	}
	if err := f.overlay.ReplaceFile(f.moved, strings.NewReader(editedContent)); err != nil {
		t.Fatalf("ReplaceFile: %v", err)
	}
}

// assertMissing fails the test unless nothing is at path on disk.
func assertMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s: Lstat err = %v, want it missing on disk", path, err)
	}
}

func TestOverlay_StagedMove_ReadsSeeTheFileAtItsNewPath(t *testing.T) {
	f := newMoveFixture(t)
	f.stageEditAndMove(t)

	if data, err := f.overlay.ReadRegularFile(f.moved); err != nil || string(data) != editedContent {
		t.Errorf("ReadRegularFile(moved) = %q %v, want the staged edit", data, err)
	}
	if _, err := f.overlay.Lstat(f.existing); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Lstat(old path) err = %v, want fs.ErrNotExist", err)
	}
	if _, err := f.overlay.ReadRegularFile(f.existing); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadRegularFile(old path) err = %v, want fs.ErrNotExist", err)
	}
	if err := f.overlay.ReplaceFile(f.existing, strings.NewReader(editedContent)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReplaceFile(old path) err = %v, want fs.ErrNotExist", err)
	}
	assertDirNames(t, f.overlay, f.groupDir)
	assertDirNames(t, f.overlay, f.closedDir, "group")
	assertDirNames(t, f.overlay, filepath.Dir(f.moved), "moved-node.md")
	if etag, err := f.overlay.OriginalETag(f.moved); err != nil || etag != nodefile.ETag([]byte(existingContent)) {
		t.Errorf("OriginalETag(moved) = %q %v, want the ETag of the file it moved from", etag, err)
	}
	assertFile(t, f.existing, existingContent)
	assertMissing(t, f.closedDir)
}

func TestOverlay_StagedMove_ApplyMovesTheFileAndRemovesTheEmptiedDirectory(t *testing.T) {
	f := newMoveFixture(t)
	f.stageEditAndMove(t)

	warnings, err := f.overlay.Plan().Apply()

	if err != nil || len(warnings) != 0 {
		t.Fatalf("Apply = %v %v, want no warning and no error", warnings, err)
	}
	assertFile(t, f.moved, editedContent)
	assertMissing(t, f.existing)
	assertMissing(t, f.groupDir)
	if info, err := os.Lstat(f.issuesDir); err != nil || !info.IsDir() {
		t.Errorf("issues directory after Apply: %v %v, want it kept", info, err)
	}
}

func TestOverlay_StagedMove_FileChangedAfterStaging_ApplyLeavesItWhereItWas(t *testing.T) {
	f := newMoveFixture(t)
	f.stageEditAndMove(t)
	writeFile(t, f.existing, concurrentEdit)

	_, err := f.overlay.Plan().Apply()

	if !errors.Is(err, tree.ErrChanged) || !strings.Contains(err.Error(), f.existing) {
		t.Fatalf("Apply err = %v, want tree.ErrChanged naming %s", err, f.existing)
	}
	assertFile(t, f.existing, concurrentEdit)
	assertMissing(t, f.closedDir)
}

func TestOverlay_StagedMove_LaterCreateClashes_TakesBackTheMove(t *testing.T) {
	f := newMoveFixture(t)
	f.stageEditAndMove(t)
	clash := filepath.Join(f.issuesDir, "clashing-node.md")
	if err := f.overlay.CreateFile(clash, strings.NewReader(createdContent)); err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	writeFile(t, clash, concurrentEdit)

	_, err := f.overlay.Plan().Apply()

	if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("Apply err = %v, want fs.ErrExist for the clashing create", err)
	}
	assertFile(t, f.existing, existingContent)
	assertMissing(t, f.closedDir)
}

func TestOverlay_MoveFile_Refusals(t *testing.T) {
	f := newMoveFixture(t)
	missing := filepath.Join(f.groupDir, "missing-node.md")
	taken := filepath.Join(f.groupDir, "taken-node.md")
	writeFile(t, taken, existingContent)

	missingErr := f.overlay.MoveFile(missing, f.moved)
	takenErr := f.overlay.MoveFile(f.existing, taken)

	if !errors.Is(missingErr, fs.ErrNotExist) {
		t.Errorf("MoveFile of a missing file: err = %v, want fs.ErrNotExist", missingErr)
	}
	if !errors.Is(takenErr, fs.ErrExist) || !strings.Contains(takenErr.Error(), taken) {
		t.Errorf("MoveFile onto a file: err = %v, want fs.ErrExist naming it", takenErr)
	}
	assertDirNames(t, f.overlay, f.groupDir, "moved-node.md", "taken-node.md")
	if _, err := f.overlay.Lstat(f.closedDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Lstat(closed directory) err = %v, want nothing staged", err)
	}
}

func TestOverlay_MoveFile_BackToItsPath_StagesNoMove(t *testing.T) {
	f := newMoveFixture(t)
	f.stageEditAndMove(t)
	if err := f.overlay.MoveFile(f.moved, f.existing); err != nil {
		t.Fatalf("MoveFile back: %v", err)
	}
	for _, dir := range []string{filepath.Dir(f.moved), f.closedDir} {
		if err := f.overlay.RemoveEmptyDir(dir); err != nil {
			t.Fatalf("RemoveEmptyDir(%s): %v", dir, err)
		}
	}

	if _, err := f.overlay.Plan().Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	assertFile(t, f.existing, editedContent)
	assertMissing(t, f.closedDir)
}

func TestOverlay_StagedCreateMoved_IsCreatedAtItsNewPath(t *testing.T) {
	f := newMoveFixture(t)
	created := filepath.Join(f.groupDir, "new-node.md")
	createdMoved := filepath.Join(f.closedDir, "group", "new-node.md")
	if err := f.overlay.CreateFile(created, strings.NewReader(createdContent)); err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	if err := f.overlay.MoveFile(created, createdMoved); err != nil {
		t.Fatalf("MoveFile: %v", err)
	}

	_, etagErr := f.overlay.OriginalETag(createdMoved)
	_, err := f.overlay.Plan().Apply()

	if !errors.Is(etagErr, fs.ErrNotExist) {
		t.Errorf("OriginalETag(moved create) err = %v, want fs.ErrNotExist", etagErr)
	}
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	assertFile(t, createdMoved, createdContent)
	assertMissing(t, created)
	assertFile(t, f.existing, existingContent)
}

func TestOverlay_RemoveEmptyDir_Refusals(t *testing.T) {
	f := newMoveFixture(t)
	f.stageEditAndMove(t)

	stagedErr := f.overlay.RemoveEmptyDir(f.closedDir)
	diskErr := f.overlay.RemoveEmptyDir(f.groupDir)

	if stagedErr == nil {
		t.Errorf("RemoveEmptyDir of a staged directory holding the move: err = nil, want a refusal")
	}
	if diskErr == nil {
		t.Errorf("RemoveEmptyDir of a directory on disk: err = nil, want a refusal")
	}
	assertDirNames(t, f.overlay, f.closedDir, "group")
	if info, err := os.Lstat(f.groupDir); err != nil || !info.IsDir() {
		t.Errorf("group directory on disk: %v %v, want it kept", info, err)
	}
}

// writeFile writes content to path, failing the test on any error.
func writeFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// assertFile fails the test unless the file at path holds want.
func assertFile(t *testing.T, path string, want string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil || string(content) != want {
		t.Errorf("%s = %q %v, want %q", path, content, err, want)
	}
}

// assertDirNames fails the test unless the overlay lists dir as exactly the names given, in order.
func assertDirNames(t *testing.T, overlay *stage.Overlay, dir string, names ...string) {
	t.Helper()
	entries, err := overlay.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	got := make([]string, 0, len(entries))
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if strings.Join(got, ",") != strings.Join(names, ",") {
		t.Errorf("ReadDir(%s) = %v, want %v", dir, got, names)
	}
}
