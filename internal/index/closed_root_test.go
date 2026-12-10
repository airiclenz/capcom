package index

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/store"
)

// closedIssueText is the content of a valid issue file in the done category.
func closedIssueText(title string) string {
	return fmt.Sprintf(
		"---\ntitle: %s\nstatus: done\ntype: task\npriority: 2\ncreated: 2026-10-11T09:00:00Z\n"+
			"closed: 2026-10-12T09:00:00Z\nreason: finished\n---\n",
		title,
	)
}

// newClosedRootStore returns newStore at the store format that keeps closed issues apart.
func newClosedRootStore(t *testing.T) *store.Store {
	t.Helper()
	s := newStore(t)
	s.Config.Format = config.FormatClosedDir
	return s
}

// writeClosedIssue writes content to the issue file at name, a slash path below the closed issues'
// root.
func writeClosedIssue(t *testing.T, s *store.Store, name, content string) {
	t.Helper()
	path := filepath.Join(s.IssuesClosedDir(), filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func TestRefresh_ClosedRootInUse_IndexesAClosedChildOfAnOpenParent(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t)
	writeIssue(t, s, "parent-issue.md", issueText("Parent", "open", ""))
	writeClosedIssue(t, s, "parent-issue/closed-child.md", closedIssueText("Closed child"))
	x := openIndex(t, s, laterClock())

	report := refresh(t, x)

	if len(report.Warnings) != 0 {
		t.Errorf("warnings = %q, want none", warningStrings(report))
	}
	child := mustIssue(t, x, "closed-child")
	if want := ".capcom/issues-closed/parent-issue/closed-child.md"; child.Path != want {
		t.Errorf("closed-child path = %q, want %q", child.Path, want)
	}
	if child.ParentID != "parent-issue" {
		t.Errorf("closed-child parent = %q, want parent-issue", child.ParentID)
	}
}

func TestRefresh_BelowTheClosedFormat_IgnoresTheClosedRoot(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	s.Config.Format = config.FormatClosedDir - 1
	writeIssue(t, s, "parent-issue.md", issueText("Parent", "open", ""))
	writeClosedIssue(t, s, "parent-issue/closed-child.md", closedIssueText("Closed child"))
	x := openIndex(t, s, laterClock())

	report := refresh(t, x)

	if len(report.Warnings) != 0 {
		t.Errorf("warnings = %q, want none", warningStrings(report))
	}
	if isIndexed(t, x, "closed-child") {
		t.Error("closed-child indexed at format 6, want issues-closed/ unread")
	}
}

func TestRefresh_ClosedRootInUse_SameIDInBothRoots_WarnsAndExcludesBoth(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t)
	writeIssue(t, s, "dup-issue.md", issueText("Open dup", "open", ""))
	writeClosedIssue(t, s, "dup-issue.md", closedIssueText("Closed dup"))
	x := openIndex(t, s, laterClock())

	report := refresh(t, x)

	if isIndexed(t, x, "dup-issue") {
		t.Error("dup-issue indexed, want both files excluded")
	}
	warnings := strings.Join(warningStrings(report), "\n")
	for _, path := range []string{".capcom/issues/dup-issue.md", ".capcom/issues-closed/dup-issue.md"} {
		// Each file is warned about and named in the other's warning.
		if strings.Count(warnings, path) != 2 {
			t.Errorf("warnings do not name %s on both sides:\n%s", path, warnings)
		}
	}
}

func TestRefresh_ClosedRootInUse_RepeatedIDsChildrenInTheOtherRoot_AreLeftOut(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t)
	writeIssue(t, s, "a.md", issueText("A", "open", ""))
	writeIssue(t, s, "a/x.md", issueText("X one", "open", ""))
	writeIssue(t, s, "b.md", issueText("B", "open", ""))
	writeIssue(t, s, "b/x.md", issueText("X two", "open", ""))
	writeClosedIssue(t, s, "b/x/closed-c.md", closedIssueText("Closed C"))
	x := openIndex(t, s, laterClock())

	report := refresh(t, x)

	if isIndexed(t, x, "closed-c") {
		t.Error("closed-c indexed, want it left out below the repeated id x")
	}
	want := diagnose.Finding{
		Code:    diagnose.OrphanDirectory,
		Path:    ".capcom/issues-closed/b/x",
		Message: "directory left out: its node file x.md has a duplicate id",
	}
	if !slices.Contains(report.Warnings, want) {
		t.Errorf("warnings = %q, want %q", warningStrings(report), want.String())
	}
}

func TestList_ClosedRootInUse_PutsAClosedIssueInTreeOrder(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t)
	writeIssue(t, s, "epic.md", issueText("Epic", "open", ""))
	writeIssue(t, s, "epic/open-task.md", issueText("Open task", "open", ""))
	writeClosedIssue(t, s, "epic/closed-task.md", closedIssueText("Closed task"))
	writeIssue(t, s, "later.md", issueText("Later", "open", ""))
	x := openIndex(t, s, laterClock())
	refresh(t, x)

	for name, filter := range map[string]Filter{
		"every issue":  {IsClosedIncluded: true},
		"with a limit": {IsClosedIncluded: true, Limit: 10},
	} {
		entries, err := x.List(filter)
		if err != nil {
			t.Fatalf("%s: List: %v", name, err)
		}
		ids := make([]string, 0, len(entries))
		for _, entry := range entries {
			ids = append(ids, entry.ID)
		}
		if want := []string{"epic", "closed-task", "open-task", "later"}; !slices.Equal(ids, want) {
			t.Errorf("%s: List ids = %v, want %v", name, ids, want)
		}
	}
}

// linkedPairWarning is the warning the index refresh gives about the issue file at path under a
// second name, other.
func linkedPairWarning(path, other string) string {
	return path + ": the same file as " + other + ", under a second name, as a move stopped after its link " +
		"leaves it; run capcom check"
}

func TestRefresh_ClosedRootInUse_MoveStoppedAfterItsLink_WarnsOnceTheChangeTimeIsFiveSecondsOld(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		offset   time.Duration
		warnings []string
	}{
		{"a pair linked now, as a move under way leaves it", 0, nil},
		{
			"a pair linked ten seconds before the refresh", 10 * time.Second,
			[]string{linkedPairWarning(".capcom/issues-closed/task.md", ".capcom/issues/task.md")},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := newClosedRootStore(t)
			from := writeIssue(t, s, "task.md", issueText("Task", "open", ""))
			if err := os.MkdirAll(s.IssuesClosedDir(), 0o755); err != nil {
				t.Fatalf("MkdirAll: %v", err)
			}
			// A close killed between its link and its removal leaves the file under both names.
			if err := os.Link(from, filepath.Join(s.IssuesClosedDir(), "task.md")); err != nil {
				t.Skipf("no hard links here: %v", err)
			}
			x := openIndex(t, s, withClock(func() time.Time { return time.Now().Add(test.offset) }))

			report := refresh(t, x)

			if warnings := warningStrings(report); !slices.Equal(warnings, test.warnings) {
				t.Errorf("warnings = %q, want %q", warnings, test.warnings)
			}
			if !isIndexed(t, x, "task") {
				t.Error("task not indexed, want the file indexed once, under the name the walk kept")
			}
		})
	}
}

func TestRefresh_NoteMoveStoppedAfterItsLink_GivesNoWarning(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeNote(t, s, "testing-rules.md", "---\ntitle: Testing rules\n---\nTests use real temp dirs.\n")
	writeNote(t, s, "no-parallel-cli.md", "---\ntitle: No parallel CLI tests\n---\nrunCLI swaps globals.\n")
	from := filepath.Join(s.KnowledgeDir(), "no-parallel-cli.md")
	to := filepath.Join(s.KnowledgeDir(), "testing-rules", "no-parallel-cli.md")
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	// A know mv killed between its link and its removal leaves the Note under both names.
	if err := os.Link(from, to); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	x := openIndex(t, s, laterClock())

	report := refresh(t, x)

	if len(report.Warnings) != 0 {
		t.Errorf("warnings = %q, want none: a Note's second name is not the index's to warn about", warningStrings(report))
	}
}
