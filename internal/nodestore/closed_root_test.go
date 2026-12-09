package nodestore

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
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
	s := newStore(t)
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
