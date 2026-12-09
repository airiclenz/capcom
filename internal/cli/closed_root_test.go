package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
)

// newClosedRootStore creates a store, raised by capcom upgrade to the store format that keeps
// closed issues apart, holding open (slash paths below .capcom/issues/ to content) and closed
// (slash paths below .capcom/issues-closed/ to content), written after the upgrade.
func newClosedRootStore(t *testing.T, open map[string]string, closed map[string]string) string {
	t.Helper()
	root := newIssueStore(t, nil)
	mustRun(t, root, "upgrade", "--format", strconv.Itoa(config.FormatClosedDir))
	writeIssueFiles(t, root, open)
	writeClosedIssueFiles(t, root, closed)
	return root
}

// writeClosedIssueFiles writes issue files, named by slash paths below .capcom/issues-closed/,
// creating their directories.
func writeClosedIssueFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, ".capcom", "issues-closed", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
}

// newEpicWithClosedTask creates a store at the closed-root format holding the open epic, its open
// child open-task and its closed child closed-task, under .capcom/issues-closed/epic/.
func newEpicWithClosedTask(t *testing.T) string {
	t.Helper()
	return newClosedRootStore(t,
		map[string]string{
			"epic.md":           readIssue("Epic", "open", "", ""),
			"epic/open-task.md": readIssue("Open task", "open", "", ""),
		},
		map[string]string{"epic/closed-task.md": readIssue("Closed task", "done", "", "")},
	)
}

func TestList_ClosedRootInUse_IndentsAClosedChildByItsDepth(t *testing.T) {
	root := newEpicWithClosedTask(t)

	flat := mustRun(t, root, "list", "--all")
	outline := mustRun(t, root, "list", "--tree", "--all")

	for name, stdout := range map[string]string{"list --all": flat, "list --tree --all": outline} {
		if !strings.Contains(stdout, "\n  closed-task  done  P2  Closed task") {
			t.Errorf("%s = %q; want closed-task indented one level below epic", name, stdout)
		}
	}
}

func TestShow_ClosedRootInUse_NamesThePathInTheClosedRoot(t *testing.T) {
	root := newEpicWithClosedTask(t)

	stdout := mustRun(t, root, "show", "closed-task")

	if !strings.Contains(stdout, "path: .capcom/issues-closed/epic/closed-task.md\n") {
		t.Errorf("show = %q; want the path below .capcom/issues-closed/", stdout)
	}
}

func TestSearch_ClosedRootInUse_FindsAClosedIssue(t *testing.T) {
	root := newEpicWithClosedTask(t)

	stdout := mustRun(t, root, "search", "closed")

	if !strings.Contains(stdout, "closed-task") {
		t.Errorf("search = %q; want it to find closed-task", stdout)
	}
}

func TestCreate_ClosedRootInUse_ChildOfAClosedParent_LandsInTheIssuesDirectory(t *testing.T) {
	root := newClosedRootStore(t, nil, map[string]string{"closed-epic.md": readIssue("Closed epic", "done", "", "")})

	stdout := mustRun(t, root, "create", "--id", "follow-up", "--title", "Follow up", "--parent", "closed-epic")

	if !strings.Contains(stdout, ".capcom/issues/closed-epic/follow-up.md") {
		t.Errorf("create = %q; want the new file below .capcom/issues/closed-epic/", stdout)
	}
	readStoreFile(t, root, "closed-epic/follow-up.md")
}

func TestList_BelowTheClosedFormat_IgnoresTheClosedRoot(t *testing.T) {
	root := newIssueStore(t, map[string]string{"epic.md": readIssue("Epic", "open", "", "")})
	writeStoreConfig(t, root, "format: 6\n")
	writeClosedIssueFiles(t, root, map[string]string{"epic/closed-task.md": readIssue("Closed task", "done", "", "")})

	stdout, stderr, exitCode := runCLI(t, root, "list", "--all")

	if exitCode != ExitOK || strings.Contains(stdout+stderr, "closed-task") {
		t.Errorf("list --all = %d\nstdout = %q\nstderr = %q; want closed-task unread at format 6", exitCode, stdout, stderr)
	}
}

func TestMv_ClosedRootInUse_ClosedIssue_StaysInTheClosedRoot(t *testing.T) {
	root := newEpicWithClosedTask(t)

	stdout := mustRun(t, root, "mv", "closed-task", "--parent", ".")

	if !strings.Contains(stdout, ".capcom/issues-closed/closed-task.md") {
		t.Errorf("mv = %q; want the new path below .capcom/issues-closed/", stdout)
	}
	if _, err := os.Stat(filepath.Join(root, ".capcom", "issues-closed", "closed-task.md")); err != nil {
		t.Errorf("closed-task after the move: %v", err)
	}
}

func TestMv_ClosedRootInUse_SubtreeAcrossBothRoots_RewritesRefsAndWarnsAtTheNewPaths(t *testing.T) {
	root := newEpicWithClosedTask(t)
	writeClosedIssueFiles(t, root, map[string]string{"epic/Bad_Name.md": validIssue})
	writeNoteFiles(t, root, map[string]string{
		"epic-notes.md": "---\ntitle: Epic notes\n" +
			"refs: [.capcom/issues/epic/open-task.md, .capcom/issues-closed/epic/closed-task.md]\n---\n",
	})

	stdout, stderr, exitCode := runCLI(t, root, "mv", "epic", "renamed-epic")

	if exitCode != ExitOK {
		t.Fatalf("exit = %d\nstdout = %q\nstderr = %q", exitCode, stdout, stderr)
	}
	want := "refs: [.capcom/issues/renamed-epic/open-task.md, .capcom/issues-closed/renamed-epic/closed-task.md]\n"
	if note := readNoteFile(t, root, "epic-notes.md"); !strings.Contains(note, want) {
		t.Errorf("epic-notes.md = %q; want it to contain %q", note, want)
	}
	if count := strings.Count(stdout+stderr, ".capcom/issues-closed/epic/Bad_Name.md"); count != 0 {
		t.Errorf("old path named %d times, want 0\nstdout = %q\nstderr = %q", count, stdout, stderr)
	}
	if count := strings.Count(stdout+stderr, ".capcom/issues-closed/renamed-epic/Bad_Name.md"); count != 1 {
		t.Errorf("new path named %d times, want once\nstdout = %q\nstderr = %q", count, stdout, stderr)
	}
}
