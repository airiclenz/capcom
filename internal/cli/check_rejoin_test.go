package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Log entries of the issue the rejoin tests split across both roots. The closing branch's two are
// long, so git does not pair its move of the file as a rename; they share their date with the
// editing branch's, so the merged Log's order shows which side was ours.
const (
	rejoinBaseEntry    = "- 2026-10-11 Ann: drafted the login copy"
	rejoinClosedEntry1 = "- 2026-10-12 Ann: shipped the new login copy to every locale after the review with design and the support team"
	rejoinClosedEntry2 = "- 2026-10-12 Ann: checked the copy in the staging build on every browser the login page supports today"
	rejoinEditedEntry  = "- 2026-10-12 Bob: reviewed the wording"
)

// rejoinLog returns an issue body holding a Log with entries.
func rejoinLog(entries ...string) string {
	return "\n## Log\n\n" + strings.Join(entries, "\n") + "\n"
}

// rejoinMerge is one merge the rejoin tests run: the issue split across both roots, at the slash
// path rel below each root, and the copies each branch commits.
type rejoinMerge struct {
	rel string
	// open holds the other open issues of the base commit, by slash path below .capcom/issues/.
	open   map[string]string
	base   string
	closed string
	edited string
	// isEditOurs merges the editing branch first, so the close arrives as theirs.
	isEditOurs bool
}

// rejoinIssueFiles returns the copies of the issue login-copy for a rejoin merge: closed with
// closedTitle on one branch, edited with editedTitle and a label on the other.
func rejoinIssueFiles(closedTitle string, editedTitle string) (base string, closed string, edited string) {
	base = readIssue("Login copy", "open", "", rejoinLog(rejoinBaseEntry))
	closed = readIssue(closedTitle, "done", "", rejoinLog(rejoinBaseEntry, rejoinClosedEntry1, rejoinClosedEntry2))
	edited = readIssue(editedTitle, "open", "labels: [copy]\n", rejoinLog(rejoinBaseEntry, rejoinEditedEntry))
	return base, closed, edited
}

// newRejoinStore creates a store at the closed-root format in a repository where a branch that
// closed the issue and one that edited it have been merged, and git, not pairing the close's move
// as a rename, stopped with the issue's old path unmerged and the closed copy in issues-closed/.
func newRejoinStore(t *testing.T, merge rejoinMerge) string {
	t.Helper()
	files := map[string]string{merge.rel: merge.base}
	for name, content := range merge.open {
		files[name] = content
	}
	root := newClosedRootStore(t, files, nil)
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "base")
	runGit(t, root, "branch", "-M", "main")

	runGit(t, root, "checkout", "-q", "-b", "closing")
	if err := os.Remove(filepath.Join(root, ".capcom", "issues", filepath.FromSlash(merge.rel))); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	writeClosedIssueFiles(t, root, map[string]string{merge.rel: merge.closed})
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "close")

	runGit(t, root, "checkout", "-q", "-b", "editing", "main")
	writeIssueFiles(t, root, map[string]string{merge.rel: merge.edited})
	runGit(t, root, "commit", "-q", "-a", "-m", "edit")

	first, second := "closing", "editing"
	if merge.isEditOurs {
		first, second = second, first
	}
	runGit(t, root, "checkout", "-q", "main")
	runGit(t, root, "merge", "-q", first)
	command := exec.Command("git", "merge", "-q", "--no-edit", second)
	command.Dir = root
	if output, err := command.CombinedOutput(); err == nil {
		t.Fatalf("git merge %s merged cleanly, want a modify/delete conflict:\n%s", second, output)
	}
	if unmerged := gitOutput(t, root, "diff", "--name-only", "--diff-filter=U"); unmerged != ".capcom/issues/"+merge.rel {
		t.Fatalf("git left %q unmerged, want only the issue's old path", unmerged)
	}
	return root
}

// rejoinMergedHint is the hint check prints after merging an issue back into one file.
const rejoinMergedHint = "capcom stages nothing: once check reports no conflict, run git add -A .capcom and commit the merge"

func TestCheck_ClosedRootInUse_MergeLeftACloseAndAnEditInBothRoots_MergesThemIntoTheClosedRoot(t *testing.T) {
	cases := []struct {
		name       string
		isEditOurs bool
		wantLog    string
	}{
		{
			name:    "the close is ours",
			wantLog: rejoinLog(rejoinBaseEntry, rejoinClosedEntry1, rejoinClosedEntry2, rejoinEditedEntry),
		},
		{
			name:       "the edit is ours",
			isEditOurs: true,
			wantLog:    rejoinLog(rejoinBaseEntry, rejoinEditedEntry, rejoinClosedEntry1, rejoinClosedEntry2),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base, closed, edited := rejoinIssueFiles("Login copy", "Login copy")
			root := newRejoinStore(t, rejoinMerge{
				rel: "login-copy.md", base: base, closed: closed, edited: edited, isEditOurs: tc.isEditOurs,
			})

			stdout, stderr, exitCode := runCLI(t, root, "check")

			want := "merged: login-copy -> .capcom/issues-closed/login-copy.md\nhint: " + rejoinMergedHint + "\n" +
				"check: no problems (1 config, 1 issue, 0 Notes)\n"
			if exitCode != ExitOK || stdout != want || stderr != "" {
				t.Fatalf("check = %d, stdout:\n%s\nstderr %q; want 0 and\n%s", exitCode, stdout, stderr, want)
			}
			wantFile := readIssue("Login copy", "done", "labels: [copy]\n", tc.wantLog)
			if got, _ := readRootFile(t, root, ".capcom/issues-closed/login-copy.md"); got != wantFile {
				t.Errorf("merged file:\n%s\nwant\n%s", got, wantFile)
			}
			if _, isFound := readRootFile(t, root, ".capcom/issues/login-copy.md"); isFound {
				t.Error(".capcom/issues/login-copy.md is still there, want the edited copy deleted")
			}
			if unmerged := gitOutput(t, root, "diff", "--name-only", "--diff-filter=U"); unmerged != ".capcom/issues/login-copy.md" {
				t.Errorf("git holds %q unmerged, want the old path left for the user to stage", unmerged)
			}
			if again := mustRun(t, root, "check"); !isCleanCheck(again, "") {
				t.Errorf("second check = %q, want the verdict alone once merged", again)
			}
			runGit(t, root, "add", "-A", ".capcom")
			runGit(t, root, "commit", "-q", "--no-edit")
			if status := gitOutput(t, root, "status", "--porcelain"); status != "" {
				t.Errorf("git status after staging and committing = %q, want clean", status)
			}
		})
	}
}

func TestCheck_ClosedRootInUse_RejoinedNestedIssue_RemovesTheEmptiedChildrenDirectory(t *testing.T) {
	base, closed, edited := rejoinIssueFiles("Login copy", "Login copy")
	root := newRejoinStore(t, rejoinMerge{
		rel:    "login/login-copy.md",
		open:   map[string]string{"login.md": readIssue("Login", "open", "", acceptanceSection)},
		base:   base,
		closed: closed,
		edited: edited,
	})

	stdout, _, exitCode := runCLI(t, root, "check")

	if exitCode != ExitOK || !strings.HasPrefix(stdout, "merged: login-copy -> .capcom/issues-closed/login/login-copy.md\n") {
		t.Fatalf("check = %d, stdout:\n%s\nwant 0 and the merged line", exitCode, stdout)
	}
	if _, err := os.Stat(filepath.Join(root, ".capcom", "issues", "login")); !os.IsNotExist(err) {
		t.Errorf("stat .capcom/issues/login = %v, want the emptied directory removed", err)
	}
	if _, isFound := readRootFile(t, root, ".capcom/issues/login.md"); !isFound {
		t.Error(".capcom/issues/login.md is gone, want the parent left in place")
	}
}

func TestCheck_ClosedRootInUse_RejoinThatConflicts_KeepsTheMarkersInTheClosedRootAndTheLogOutside(t *testing.T) {
	base, closed, edited := rejoinIssueFiles("Login copy shipped", "Login wording")
	root := newRejoinStore(t, rejoinMerge{rel: "login-copy.md", base: base, closed: closed, edited: edited})

	stdout, _, exitCode := runCLI(t, root, "check")

	if exitCode != ExitError || !strings.HasPrefix(stdout, "merged: login-copy -> .capcom/issues-closed/login-copy.md\nhint: ") ||
		!strings.Contains(stdout, ".capcom/issues-closed/login-copy.md:2: git conflict marker") ||
		strings.Contains(stdout, "duplicate id") {
		t.Fatalf("check = %d, stdout:\n%s\nwant 1, the merged line and conflict problems in the closed copy", exitCode, stdout)
	}
	merged, _ := readRootFile(t, root, ".capcom/issues-closed/login-copy.md")
	wantLog := rejoinLog(rejoinBaseEntry, rejoinClosedEntry1, rejoinClosedEntry2, rejoinEditedEntry)
	if !strings.HasSuffix(merged, "---\n"+wantLog) {
		t.Errorf("merged file:\n%s\nwant it to end in the frontmatter's close and the whole Log:\n%s", merged, wantLog)
	}
	if _, isFound := readRootFile(t, root, ".capcom/issues/login-copy.md"); isFound {
		t.Error(".capcom/issues/login-copy.md is still there, want the edited copy deleted")
	}
}

func TestCheck_ClosedRootInUse_JSON_CarriesTheMergeAndTheHintAsWarnings(t *testing.T) {
	base, closed, edited := rejoinIssueFiles("Login copy", "Login copy")
	root := newRejoinStore(t, rejoinMerge{rel: "login-copy.md", base: base, closed: closed, edited: edited})

	stdout, _, exitCode := runCLI(t, root, "check", "--json")

	var envelope struct {
		Data     json.RawMessage `json:"data"`
		Warnings []string        `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("Unmarshal: %v\n%s", err, stdout)
	}
	want := []string{"merged: login-copy -> .capcom/issues-closed/login-copy.md", rejoinMergedHint}
	if exitCode != ExitOK || string(envelope.Data) != "[]" || !reflect.DeepEqual(envelope.Warnings, want) {
		t.Errorf("check --json = %d: %s\nwant 0, no problem and the warnings %q", exitCode, stdout, want)
	}
}
