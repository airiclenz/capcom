package nodestore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// closedRefIssue is the content of an issue file in the done category.
const closedRefIssue = "---\ntitle: Closed\nstatus: done\ntype: task\npriority: 2\n" +
	"created: 2026-10-11T09:00:00Z\nclosed: 2026-10-12T09:00:00Z\nreason: finished\n---\n"

// newClosedRootStore writes open and closed (slash paths to content) into the issues directory and
// the closed issues' directory, and notes into the Knowledge tree, of a fresh store at the format
// that keeps closed issues apart, and returns the store.
func newClosedRootStore(t *testing.T, open, closed, notes map[string]string) *store.Store {
	t.Helper()
	s := storeAt(t, config.FormatClosedDir)
	writeRefTree(t, s.IssuesDir(), open)
	writeRefTree(t, s.IssuesClosedDir(), closed)
	writeRefTree(t, s.KnowledgeDir(), notes)
	return s
}

func TestCreate_ClosedRootInUse_ChildOfAClosedParent_LandsInTheIssuesDirectory(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t, nil, map[string]string{"closed-epic.md": closedRefIssue}, nil)

	written, problems, err := Issues(s, nil).Create(newIssueID, "closed-epic", buildIssue(t, "open"))

	if err != nil || problems != nil {
		t.Fatalf("Create = %+v, %v, %v; want it written with no problems", written, problems, err)
	}
	if want := ".capcom/issues/closed-epic/parser-fix.md"; written.Path != want {
		t.Errorf("Create path = %q, want %q", written.Path, want)
	}
}

func TestCreate_BelowTheClosedFormat_ParentOnlyInTheClosedRoot_IsNotFound(t *testing.T) {
	t.Parallel()
	s := storeAt(t, config.FormatClosedDir-1)
	writeRefTree(t, s.IssuesClosedDir(), map[string]string{"closed-epic.md": closedRefIssue})

	_, _, err := Issues(s, nil).Create(newIssueID, "closed-epic", buildIssue(t, "open"))

	if !errors.Is(err, tree.ErrNotFound) {
		t.Errorf("Create err = %v, want tree.ErrNotFound: issues-closed/ is unread at format 6", err)
	}
}

func TestMove_ClosedRootInUse_SameIDInBothRoots_IsADuplicate(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t,
		map[string]string{"dup-issue.md": refIssue("", "")},
		map[string]string{"dup-issue.md": closedRefIssue},
		nil,
	)

	_, _, err := Issues(s, nil).Move("dup-issue", Destination{ID: "renamed"}, "")

	var problem *tree.Error
	if !errors.As(err, &problem) || !errors.Is(err, tree.ErrDuplicate) {
		t.Fatalf("Move err = %v, want a *tree.Error wrapping ErrDuplicate", err)
	}
	paths := []string{problem.Path, problem.Other}
	slices.Sort(paths)
	if want := []string{".capcom/issues-closed/dup-issue.md", ".capcom/issues/dup-issue.md"}; !slices.Equal(paths, want) {
		t.Errorf("duplicate names %v, want %v", paths, want)
	}
}

func TestMove_ClosedRootInUse_ClosedIssueToTheTop_StaysInTheClosedRoot(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t,
		map[string]string{"epic.md": refIssue("", "")},
		map[string]string{"epic/closed-task.md": closedRefIssue},
		nil,
	)

	moved := mustMove(t, Issues(s, nil), "closed-task", Destination{IsReparented: true})

	if want := ".capcom/issues-closed/closed-task.md"; moved.Path != want {
		t.Errorf("moved path = %q, want %q", moved.Path, want)
	}
	if _, err := os.Stat(filepath.Join(s.IssuesClosedDir(), "epic")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("issues-closed/epic stat err = %v, want it removed once emptied", err)
	}
}

func TestMove_ClosedRootInUse_SubtreeAcrossBothRoots_RewritesNoteRefsUnderEachRoot(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t,
		map[string]string{"epic.md": refIssue("", ""), "epic/open-task.md": refIssue("", "")},
		map[string]string{"epic/closed-task.md": closedRefIssue},
		map[string]string{
			"nref.md": refNote("Refs", "refs: [.capcom/issues/epic/open-task.md, "+
				".capcom/issues-closed/epic/closed-task.md, .capcom/issues-closed/epic]\n", ""),
		},
	)

	moved := mustMove(t, Issues(s, nil), "epic", Destination{ID: "renamed-epic"})

	note := parseNoteAt(t, s.KnowledgeDir(), "nref.md")
	want := []string{
		".capcom/issues/renamed-epic/open-task.md",
		".capcom/issues-closed/renamed-epic/closed-task.md",
		".capcom/issues-closed/renamed-epic",
	}
	if !slices.Equal(note.Refs, want) {
		t.Errorf("nref refs = %v, want %v", note.Refs, want)
	}
	wantDirs := []tree.DirRename{
		{Old: ".capcom/issues/epic", New: ".capcom/issues/renamed-epic"},
		{Old: ".capcom/issues-closed/epic", New: ".capcom/issues-closed/renamed-epic"},
	}
	if !slices.Equal(moved.ChildrenDirs, wantDirs) {
		t.Errorf("ChildrenDirs = %v, want %v", moved.ChildrenDirs, wantDirs)
	}
	closedTask := filepath.Join(s.IssuesClosedDir(), "renamed-epic", "closed-task.md")
	if _, err := os.Stat(closedTask); err != nil {
		t.Errorf("closed-task after the move: %v, want it at %s", err, closedTask)
	}
}

func TestCreate_ClosedRootInUse_OrphanDirectoryInTheOtherRoot_BlocksTheWrite(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t, nil, map[string]string{newIssueID + "/stray.md": closedRefIssue}, nil)

	_, _, err := Issues(s, nil).Create(newIssueID, "", buildIssue(t, "open"))

	var problems tree.Errors
	if !errors.As(err, &problems) || len(problems) != 1 || problems[0].Path != ".capcom/issues-closed/parser-fix" {
		t.Errorf("Create err = %v, want the orphan directory .capcom/issues-closed/parser-fix blocking it", err)
	}
	if files := nodeFiles(t, s.IssuesDir()); len(files) != 0 {
		t.Errorf("issues/ holds %v, want nothing written", files)
	}
}

func TestRelocate_ClosedIssueInTheIssuesDirectory_MovesItAndRewritesNoteRefs(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t,
		map[string]string{"epic.md": refIssue("", ""), "epic/task.md": closedRefIssue},
		nil,
		map[string]string{"nref.md": refNote("Refs", "refs: [.capcom/issues/epic/task.md]\n", "")},
	)
	oldPath := filepath.Join(s.IssuesDir(), "epic", "task.md")

	written, isMoved, err := Issues(s, nil).Relocate(oldPath)

	if err != nil || !isMoved {
		t.Fatalf("Relocate = %+v, %v, %v; want it moved", written, isMoved, err)
	}
	newPath := filepath.Join(s.IssuesClosedDir(), "epic", "task.md")
	if written.ID != "task" || written.Path != ".capcom/issues-closed/epic/task.md" {
		t.Errorf("Written = %+v, want task at .capcom/issues-closed/epic/task.md", written)
	}
	if got := readFile(t, newPath); got != closedRefIssue {
		t.Errorf("moved file = %q, want its bytes kept as %q", got, closedRefIssue)
	}
	assertMissing(t, oldPath)
	if note := parseNoteAt(t, s.KnowledgeDir(), "nref.md"); !slices.Equal(note.Refs, []string{".capcom/issues-closed/epic/task.md"}) {
		t.Errorf("nref refs = %v, want the ref to follow the file", note.Refs)
	}
}

func TestRelocate_OpenIssueInTheClosedRoot_MovesItBack(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t, nil, map[string]string{"task.md": refIssue("", "")}, nil)

	written, isMoved, err := Issues(s, nil).Relocate(filepath.Join(s.IssuesClosedDir(), "task.md"))

	if err != nil || !isMoved || written.Path != ".capcom/issues/task.md" {
		t.Fatalf("Relocate = %+v, %v, %v; want it moved to .capcom/issues/task.md", written, isMoved, err)
	}
	assertMissing(t, filepath.Join(s.IssuesClosedDir(), "task.md"))
}

func TestRelocate_NothingToMove_ReportsFalseAndLeavesTheFile(t *testing.T) {
	t.Parallel()
	undeclared := strings.Replace(closedRefIssue, "status: done", "status: shipped", 1)
	tests := []struct {
		name    string
		format  int
		content string
	}{
		{"an issue already in its root", config.FormatClosedDir, refIssue("", "")},
		{"a status the config does not declare", config.FormatClosedDir, undeclared},
		{"a file that does not parse", config.FormatClosedDir, "---\ntitle: [\n---\n"},
		{"a standing issue that is closed", config.FormatClosedDir, strings.Replace(closedRefIssue, "---\n", "---\nstanding: true\n", 1)},
		{"a closed issue below the closed-root format", config.FormatClosedDir - 1, closedRefIssue},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := storeAt(t, test.format)
			path := writeNodeFile(t, s.IssuesDir(), "task.md", test.content)

			written, isMoved, err := Issues(s, nil).Relocate(path)

			if err != nil || isMoved || written != (Written{}) {
				t.Errorf("Relocate = %+v, %v, %v; want no move and no error", written, isMoved, err)
			}
			if got := readFile(t, path); got != test.content {
				t.Errorf("file = %q, want it left as %q", got, test.content)
			}
		})
	}
}

func TestRelocate_FileGoneSinceTheCallerFoundIt_ReportsFalse(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t, map[string]string{"task.md": closedRefIssue}, nil, nil)
	path := filepath.Join(s.IssuesDir(), "task.md")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	written, isMoved, err := Issues(s, nil).Relocate(path)

	if err != nil || isMoved || written != (Written{}) {
		t.Errorf("Relocate = %+v, %v, %v; want no move and no error", written, isMoved, err)
	}
	assertMissing(t, filepath.Join(s.IssuesClosedDir(), "task.md"))
}

// movingReadFS is the disk, except that right after its first read of the file at path it moves
// the file to to, or removes it when to is "", as another session's close or removal would.
type movingReadFS struct {
	nodefile.Disk
	path    string
	to      string
	isMoved *bool
}

// ReadRegularFile reads path from the disk, then moves or removes it when it is f.path read first.
func (f movingReadFS) ReadRegularFile(path string) ([]byte, error) {
	data, err := nodefile.ReadRegularFile(path)
	if path != f.path || *f.isMoved {
		return data, err
	}
	*f.isMoved = true
	if f.to == "" {
		return data, errors.Join(err, os.Remove(path))
	}
	return data, errors.Join(err, nodefile.MoveFileExclusive(path, f.to))
}

// dependentMovedAfterTheLoad returns the issue Kind of a store at the closed-root format holding
// target and session-work, which depends on it, whose file another session moves to the closed
// root right after the Tree load reads it, or removes when isRemoved; and the path it moves to.
func dependentMovedAfterTheLoad(t *testing.T, target string, isRemoved bool) (*Kind[issue.Issue], string) {
	t.Helper()
	s := newClosedRootStore(t, map[string]string{
		target + ".md":    plainIssue,
		"session-work.md": strings.Replace(plainIssue, "---\n", "---\ndeps: ["+target+"]\n", 1),
	}, nil, nil)
	moved := filepath.Join(s.IssuesClosedDir(), "session-work.md")
	to := moved
	if isRemoved {
		to = ""
	}
	isMoved := false
	fsys := movingReadFS{path: filepath.Join(s.IssuesDir(), "session-work.md"), to: to, isMoved: &isMoved}
	return Issues(s, nil).WithFS(fsys), moved
}

func TestMove_ClosedRootInUse_DependentMovedToTheClosedRootAfterTheLoad_RewritesItThere(t *testing.T) {
	t.Parallel()
	issues, moved := dependentMovedAfterTheLoad(t, "login-flow", false)

	_, _, err := issues.Move("login-flow", Destination{ID: "auth-flow"}, "")

	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if got := readFile(t, moved); !strings.Contains(got, "deps: [auth-flow]\n") {
		t.Errorf("session-work.md in the closed root =\n%s\nwant its deps renamed", got)
	}
}

func TestRemove_ClosedRootInUse_DependentMovedOrRemovedAfterTheLoad(t *testing.T) {
	t.Parallel()
	t.Run("moved to the closed root: its deps dropped there", func(t *testing.T) {
		t.Parallel()
		issues, moved := dependentMovedAfterTheLoad(t, "fix-parser", false)

		removed, _, err := issues.Remove("fix-parser", "", true)

		if err != nil || !slices.Equal(removed.Dropped[RefDeps], []string{"session-work"}) {
			t.Fatalf("Remove = %+v, %v; want session-work's dep dropped", removed, err)
		}
		if got := readFile(t, moved); strings.Contains(got, "fix-parser") {
			t.Errorf("session-work.md in the closed root =\n%s\nwant its dep on fix-parser dropped", got)
		}
	})
	t.Run("gone from both roots: no dependent", func(t *testing.T) {
		t.Parallel()
		issues, _ := dependentMovedAfterTheLoad(t, "fix-parser", true)

		removed, _, err := issues.Remove("fix-parser", "", false)

		if err != nil || len(removed.Dropped) != 0 {
			t.Errorf("Remove = %+v, %v; want it removed with nothing dropped", removed, err)
		}
	})
}

func TestRemove_ClosedRootInUse_ApplyFailsOnTheDependentMovedAfterTheLoad_NamesItWhereItWent(t *testing.T) {
	t.Parallel()
	issues, moved := dependentMovedAfterTheLoad(t, "fix-parser", false)
	issues.applyRemoval = func(*tree.Removal) ([]error, error) {
		return nil, &fs.PathError{Op: "write", Path: moved, Err: fs.ErrPermission}
	}

	_, _, err := issues.Remove("fix-parser", "", true)

	var failure *FileError
	if !errors.As(err, &failure) || failure.Path != ".capcom/issues-closed/session-work.md" ||
		errors.Is(err, tree.ErrChanged) {
		t.Errorf("err = %v, want a *FileError at .capcom/issues-closed/session-work.md", err)
	}
}

// brokenNote is the content of a Note file that does not parse.
const brokenNote = "---\ntitle: [\n---\n"

func TestEdit_ClosedRootInUse_Close_NamesTheNoteThatDoesNotParseOnUncheckedNotes(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t,
		map[string]string{"task.md": refIssue("", "")},
		nil,
		map[string]string{"broken.md": brokenNote, "nref.md": refNote("Refs", "refs: [.capcom/issues/task.md]\n", "")},
	)
	issues := relocatedIssues(s, "task", ".capcom/issues/task.md")

	written, err := issues.Edit("task", "", closeChange(s.Config))

	if err != nil {
		t.Fatalf("Edit: %v", err)
	}
	if want := []string{".capcom/knowledge/broken.md"}; !slices.Equal(written.UncheckedNotes.Paths(), want) {
		t.Errorf("UncheckedNotes = %q, want %v", written.UncheckedNotes, want)
	}
	if got := readFile(t, filepath.Join(s.KnowledgeDir(), "broken.md")); got != brokenNote {
		t.Errorf("broken.md = %q, want it left as it is", got)
	}
}

func TestEdit_ClosedRootInUse_Close_ChecksEveryNote_NamesNoneOnUncheckedNotes(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t,
		map[string]string{"task.md": refIssue("", "")},
		nil,
		map[string]string{"nref.md": refNote("Refs", "refs: [.capcom/issues/task.md]\n", "")},
	)
	issues := relocatedIssues(s, "task", ".capcom/issues/task.md")

	written, err := issues.Edit("task", "", closeChange(s.Config))

	if err != nil || written.UncheckedNotes != "" || written.LeftDirs != "" {
		t.Errorf("Edit = UncheckedNotes %q, LeftDirs %q, %v; want none", written.UncheckedNotes, written.LeftDirs, err)
	}
}

func TestRelocate_ClosedIssue_NamesTheNoteThatDoesNotParseOnUncheckedNotes(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t, map[string]string{"task.md": closedRefIssue}, nil, map[string]string{"broken.md": brokenNote})

	written, isMoved, err := Issues(s, nil).Relocate(filepath.Join(s.IssuesDir(), "task.md"))

	if err != nil || !isMoved {
		t.Fatalf("Relocate = %+v, %v, %v; want it moved", written, isMoved, err)
	}
	if want := []string{".capcom/knowledge/broken.md"}; !slices.Equal(written.UncheckedNotes.Paths(), want) {
		t.Errorf("UncheckedNotes = %q, want %v", written.UncheckedNotes, want)
	}
}

// refusingRemoveDirFS is the disk, a nodefile.Relocator, whose RemoveEmptyDir removes nothing and
// fails with err.
type refusingRemoveDirFS struct {
	nodefile.Disk
	err error
}

// RemoveEmptyDir fails with a *fs.PathError naming dir that wraps f.err.
func (f refusingRemoveDirFS) RemoveEmptyDir(dir string) error {
	return &fs.PathError{Op: "remove", Path: dir, Err: f.err}
}

func TestEdit_ClosedRootInUse_Close_EmptiedDirectoryNotRemoved_IsNamedOnLeftDirs(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t, map[string]string{"epic.md": refIssue("", ""), "epic/task.md": refIssue("", "")}, nil, nil)
	issues := relocatedIssues(s, "task", ".capcom/issues/epic/task.md").
		WithFS(refusingRemoveDirFS{err: fs.ErrPermission})

	written, err := issues.Edit("task", "", closeChange(s.Config))

	if err != nil {
		t.Fatalf("Edit: %v", err)
	}
	reason := "remove " + filepath.Join(".capcom", "issues", "epic") + ": permission denied"
	want := []LeftDir{{Path: ".capcom/issues/epic", Reason: reason}}
	if got := written.LeftDirs.Dirs(); !slices.Equal(got, want) {
		t.Errorf("LeftDirs = %+v, want %+v", got, want)
	}
	if info, err := os.Stat(filepath.Join(s.IssuesDir(), "epic")); err != nil || !info.IsDir() {
		t.Errorf("issues/epic stat: %v, want the directory left in place", err)
	}
}

func TestEdit_ClosedRootInUse_Close_DirectoryNotRemoved_NamesNoneOnLeftDirs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		open  map[string]string
		cause error
	}{
		{
			name:  "a directory still holding a sibling",
			open:  map[string]string{"epic.md": refIssue("", ""), "epic/task.md": refIssue("", ""), "epic/other.md": refIssue("", "")},
			cause: fs.ErrPermission,
		},
		{
			name:  "a removal the FS defers until its writes land",
			open:  map[string]string{"epic.md": refIssue("", ""), "epic/task.md": refIssue("", "")},
			cause: nodefile.ErrRemovalDeferred,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := newClosedRootStore(t, test.open, nil, nil)
			issues := relocatedIssues(s, "task", ".capcom/issues/epic/task.md").
				WithFS(refusingRemoveDirFS{err: test.cause})

			written, err := issues.Edit("task", "", closeChange(s.Config))

			if err != nil || written.LeftDirs != "" {
				t.Errorf("Edit = LeftDirs %q, %v; want none named", written.LeftDirs, err)
			}
		})
	}
}

func TestDirsLeft_Dirs_ListsEachAddedDirectoryInOrder(t *testing.T) {
	t.Parallel()
	var left DirsLeft
	left.add(LeftDir{Path: ".capcom/issues/a", Reason: "remove a: permission denied"})
	left.add(LeftDir{Path: ".capcom/issues/b", Reason: "two\nlines"})

	want := []LeftDir{
		{Path: ".capcom/issues/a", Reason: "remove a: permission denied"},
		{Path: ".capcom/issues/b", Reason: "two lines"},
	}
	if got := left.Dirs(); !slices.Equal(got, want) {
		t.Errorf("Dirs = %+v, want %+v", got, want)
	}
	if got := DirsLeft("").Dirs(); got != nil {
		t.Errorf("Dirs of none = %+v, want nil", got)
	}
}

// linkedPairStore returns a store at the closed-root format holding epic and its child story in the
// issues directory, story's file held under the same name in the closed issues' directory too, as
// a move between the roots stopped after its link leaves it, and the path of that second name.
func linkedPairStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	s := newClosedRootStore(t, map[string]string{"epic.md": plainIssue, "epic/story.md": plainIssue}, nil, nil)
	copyPath := filepath.Join(s.IssuesClosedDir(), "epic", "story.md")
	if err := os.MkdirAll(filepath.Dir(copyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(s.IssuesDir(), "epic", "story.md"), copyPath); err != nil {
		t.Fatal(err)
	}
	return s, copyPath
}

// assertPairRemoved checks that the Remove of story from s's linked pair landed with no warning,
// left neither name nor any directory below epic in either root, and that a fresh load has no story.
func assertPairRemoved(t *testing.T, s *store.Store, removed Removed, err error) {
	t.Helper()
	if err != nil || len(removed.LeftInPlace) > 0 {
		t.Fatalf("Remove = %+v, %v; want it removed with nothing left in place", removed, err)
	}
	for _, path := range []string{
		filepath.Join(s.IssuesDir(), "epic"),
		filepath.Join(s.IssuesClosedDir(), "epic"),
	} {
		if _, statErr := os.Lstat(path); !errors.Is(statErr, fs.ErrNotExist) {
			t.Errorf("%s: %v; want it removed", path, statErr)
		}
	}
	nodes, _, loadErr := Issues(s, nil).load()
	if loadErr != nil {
		t.Fatalf("load: %v", loadErr)
	}
	if node, isFound := nodes.Lookup("story"); isFound {
		t.Errorf("a fresh load has story at %s; want it gone", node.Path)
	}
}

func TestRemove_ClosedRootInUse_FileHeldUnderANameInEachRoot_RemovesBoth(t *testing.T) {
	t.Parallel()
	t.Run("both names there", func(t *testing.T) {
		t.Parallel()
		s, _ := linkedPairStore(t)

		removed, _, err := Issues(s, nil).Remove("story", "", false)

		assertPairRemoved(t, s, removed, err)
	})
	t.Run("the second name gone before the apply", func(t *testing.T) {
		t.Parallel()
		s, copyPath := linkedPairStore(t)
		issues := Issues(s, nil)
		issues.applyRemoval = func(removal *tree.Removal) ([]error, error) {
			if err := os.Remove(copyPath); err != nil {
				return nil, err
			}
			return removal.Apply()
		}

		removed, _, err := issues.Remove("story", "", false)

		assertPairRemoved(t, s, removed, err)
	})
	t.Run("an empty children directory in the closed root", func(t *testing.T) {
		t.Parallel()
		s, copyPath := linkedPairStore(t)
		if err := os.Mkdir(tree.ChildrenDir(copyPath), 0o755); err != nil {
			t.Fatal(err)
		}

		removed, _, err := Issues(s, nil).Remove("story", "", false)

		assertPairRemoved(t, s, removed, err)
	})
}

func TestRemove_ClosedRootInUse_ApplyFailsOnTheSecondName_NamesIt(t *testing.T) {
	t.Parallel()
	s, copyPath := linkedPairStore(t)
	issues := Issues(s, nil)
	issues.applyRemoval = func(*tree.Removal) ([]error, error) {
		return nil, &fs.PathError{Op: "remove", Path: copyPath, Err: fs.ErrPermission}
	}

	_, _, err := issues.Remove("story", "", false)

	var failure *FileError
	if !errors.As(err, &failure) || failure.Path != ".capcom/issues-closed/epic/story.md" {
		t.Errorf("err = %v, want a *FileError at .capcom/issues-closed/epic/story.md", err)
	}
}
