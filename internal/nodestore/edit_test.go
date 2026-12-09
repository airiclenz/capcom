package nodestore

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/knowledge"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// editedIssueID is the id of the issue the Edit tests change; editedIssuePath is its file.
const (
	editedIssueID   = "parser-fix"
	editedIssuePath = ".capcom/issues/parser-fix.md"
)

// fakeResolver resolves an argument by looking it up in its map, failing with tree.ErrNotFound for
// any other argument.
type fakeResolver map[string]Target

// Resolve returns the Target arg maps to.
func (r fakeResolver) Resolve(arg string) (Target, error) {
	target, isFound := r[arg]
	if !isFound {
		return Target{}, fmt.Errorf("%w: %s", tree.ErrNotFound, arg)
	}
	return target, nil
}

// newEditedIssue writes the canonical issue as parser-fix and returns the issue store of s
// resolving it by its id and its alias, and the issue file's path.
func newEditedIssue(t *testing.T) (*Kind[issue.Issue], string) {
	t.Helper()
	s := newStore(t)
	path := writeNodeFile(t, s.IssuesDir(), editedIssueID+".md", canonicalIssue)
	target := Target{ID: editedIssueID, Path: editedIssuePath}
	return Issues(s, fakeResolver{editedIssueID: target, "old-parser": target}), path
}

// retitle returns a change giving an issue title, counting its calls in calls.
func retitle(title string, calls *int) func(issue.Issue) (issue.Issue, error) {
	return func(node issue.Issue) (issue.Issue, error) {
		*calls++
		node.Title = title
		return node, nil
	}
}

// readFile returns the content of the file at path.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEdit_ThroughAnAlias_WritesTheChangeAndReturnsTheNewETag(t *testing.T) {
	t.Parallel()
	issues, path := newEditedIssue(t)
	calls := 0

	written, err := issues.Edit("old-parser", nodefile.ETag([]byte(canonicalIssue)), retitle("Fix the lexer", &calls))

	if err != nil {
		t.Fatalf("Edit: %v", err)
	}
	content := readFile(t, path)
	want := Written{ID: editedIssueID, Path: editedIssuePath, ETag: nodefile.ETag([]byte(content))}
	if written != want {
		t.Errorf("Written = %+v, want %+v", written, want)
	}
	if calls != 1 || !strings.Contains(content, "title: Fix the lexer") {
		t.Errorf("change ran %d times, file =\n%s\nwant one run and the new title", calls, content)
	}
}

func TestEdit_Refusals_WriteNothing(t *testing.T) {
	t.Parallel()
	errChange := errors.New("the change refuses")

	tests := []struct {
		name string
		// content replaces the canonical issue file before the edit when set.
		content     string
		ref         string
		ifMatch     string
		change      func(issue.Issue) (issue.Issue, error)
		wantChanged bool
		assert      func(t *testing.T, err error)
	}{
		{
			name:   "unresolved ref",
			ref:    "missing-issue",
			change: func(node issue.Issue) (issue.Issue, error) { return node, nil },
			assert: assertIs(tree.ErrNotFound),
		},
		{
			name:    "stale etag",
			ref:     editedIssueID,
			ifMatch: "0000000000000000",
			change:  func(node issue.Issue) (issue.Issue, error) { return node, nil },
			assert:  assertConflict("0000000000000000"),
		},
		{
			name:    "unparseable file",
			content: unparseable(canonicalIssue),
			ref:     editedIssueID,
			change:  func(node issue.Issue) (issue.Issue, error) { return node, nil },
			assert:  assertFileError(2, "bogus"),
		},
		{
			name:        "change failure",
			ref:         editedIssueID,
			change:      func(issue.Issue) (issue.Issue, error) { return issue.Issue{}, errChange },
			wantChanged: true,
			assert: func(t *testing.T, err error) {
				t.Helper()
				if err != errChange {
					t.Errorf("err = %v, want the change's error unwrapped", err)
				}
			},
		},
		{
			name: "invalid result",
			ref:  editedIssueID,
			change: func(node issue.Issue) (issue.Issue, error) {
				node.Status = "nonsense"
				node.Type = "nonsense"
				return node, nil
			},
			wantChanged: true,
			assert:      assertFileError(3, `"nonsense"`),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			issues, path := newEditedIssue(t)
			if test.content != "" {
				writeNodeFile(t, issues.roots[0], editedIssueID+".md", test.content)
			}
			before := readFile(t, path)
			isChanged := false

			written, err := issues.Edit(test.ref, test.ifMatch, func(node issue.Issue) (issue.Issue, error) {
				isChanged = true
				return test.change(node)
			})

			test.assert(t, err)
			if isChanged != test.wantChanged {
				t.Errorf("change ran = %t, want %t", isChanged, test.wantChanged)
			}
			if after := readFile(t, path); after != before {
				t.Errorf("file changed:\n%s", after)
			}
			wantLocated := Written{ID: editedIssueID, Path: editedIssuePath}
			if test.ref != editedIssueID {
				wantLocated = Written{}
			}
			if written != wantLocated {
				t.Errorf("Written = %+v, want %+v", written, wantLocated)
			}
		})
	}
}

func TestEdit_InvalidNote_FailsAtTheNoteFileWithEveryProblem(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeNodeFile(t, s.KnowledgeDir(), "quoting.md", canonicalNote)
	notes := Notes(s, fakeResolver{"quoting": {ID: "quoting", Path: ".capcom/knowledge/quoting.md"}})

	_, err := notes.Edit("quoting", "", func(note knowledge.Note) (knowledge.Note, error) {
		note.Title = ""
		note.Labels = []string{""}
		return note, nil
	})

	var failure *FileError
	if !errors.As(err, &failure) || failure.Path != ".capcom/knowledge/quoting.md" ||
		!strings.Contains(failure.Message, problemSeparator) {
		t.Errorf("err = %v, want a *FileError at the Note file listing both problems", err)
	}
}

// TestEdit_FileChangedBeforeTheWrite_FailsWithAConflictAndKeepsTheNewerBytes is not parallel: it
// sets the package-level beforeRecheck hook, which the parallel tests only run after it restores.
func TestEdit_FileChangedBeforeTheWrite_FailsWithAConflictAndKeepsTheNewerBytes(t *testing.T) {
	newer := strings.Replace(canonicalIssue, "title: Fix the parser", "title: Fix the tokenizer", 1)
	tests := []struct {
		name    string
		ifMatch string
	}{
		{name: "without an etag", ifMatch: ""},
		{name: "with the matching etag", ifMatch: nodefile.ETag([]byte(canonicalIssue))},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			issues, path := newEditedIssue(t)
			setBeforeRecheck(t, func(string) {
				writeNodeFile(t, issues.roots[0], editedIssueID+".md", newer)
			})
			calls := 0

			written, err := issues.Edit(editedIssueID, test.ifMatch, retitle("Fix the lexer", &calls))

			var conflict *ConflictError
			if !errors.As(err, &conflict) || conflict.Path != editedIssuePath ||
				conflict.IfMatch != nodefile.ETag([]byte(canonicalIssue)) ||
				conflict.ETag != nodefile.ETag([]byte(newer)) {
				t.Errorf("err = %v, want a *ConflictError naming the first-read etag as stale", err)
			}
			if content := readFile(t, path); content != newer {
				t.Errorf("file =\n%s\nwant the newer bytes kept", content)
			}
			if calls != 1 {
				t.Errorf("change ran %d times, want once", calls)
			}
			if want := (Written{ID: editedIssueID, Path: editedIssuePath}); written != want {
				t.Errorf("Written = %+v, want %+v", written, want)
			}
		})
	}
}

// setBeforeRecheck installs hook as beforeRecheck for the rest of the test.
func setBeforeRecheck(t *testing.T, hook func(path string)) {
	t.Helper()
	previous := beforeRecheck
	beforeRecheck = hook
	t.Cleanup(func() { beforeRecheck = previous })
}

func TestEdit_NoResolver_Fails(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	_, err := Issues(s, nil).Edit(editedIssueID, "", func(node issue.Issue) (issue.Issue, error) { return node, nil })

	if !errors.Is(err, errNoResolver) {
		t.Errorf("err = %v, want errNoResolver", err)
	}
}

// assertConflict asserts a *ConflictError at the edited issue's file refusing ifMatch.
func assertConflict(ifMatch string) func(t *testing.T, err error) {
	return func(t *testing.T, err error) {
		t.Helper()
		var conflict *ConflictError
		if !errors.As(err, &conflict) || conflict.Path != editedIssuePath || conflict.IfMatch != ifMatch ||
			conflict.ETag != nodefile.ETag([]byte(canonicalIssue)) {
			t.Errorf("err = %v, want a *ConflictError at %s refusing %s", err, editedIssuePath, ifMatch)
		}
	}
}

// assertFileError asserts a *FileError at the edited issue's file, citing line, whose message
// contains text.
func assertFileError(line int, text string) func(t *testing.T, err error) {
	return func(t *testing.T, err error) {
		t.Helper()
		var failure *FileError
		if !errors.As(err, &failure) || failure.Path != editedIssuePath || failure.Line != line ||
			!strings.Contains(failure.Message, text) {
			t.Errorf("err = %v, want a *FileError at %s:%d containing %q", err, editedIssuePath, line, text)
		}
	}
}

func TestEdit_NodeFileBecameASymlink_FailsWithAFileErrorAtItAndWritesNothing(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests do not run on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("symlink tests do not run as root")
	}
	issues, path := newEditedIssue(t)
	target := writeNodeFile(t, t.TempDir(), editedIssueID+".md", canonicalIssue)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatalf("Symlink(%s): %v", path, err)
	}
	calls := 0

	_, err := issues.Edit(editedIssueID, "", retitle("Fix the lexer", &calls))

	var failure *FileError
	if !errors.As(err, &failure) || failure.Path != editedIssuePath ||
		!strings.Contains(failure.Message, "not a regular file") {
		t.Errorf("err = %v, want a *FileError at %s saying it is not a regular file", err, editedIssuePath)
	}
	if calls != 0 {
		t.Errorf("change ran %d times, want none", calls)
	}
	if content := readFile(t, target); content != canonicalIssue {
		t.Errorf("symlink target changed:\n%s", content)
	}
}

// keylessConfig is a config.yaml that declares no store format, so the store is at format 1.
const keylessConfig = "types: [bug, feature, task, chore]\n"

// writeStoreConfig writes content as the config.yaml of the store holding the issue file
// issuePath, a file at the top of its issue tree, and returns the config file's path.
func writeStoreConfig(t *testing.T, issuePath string, content string) string {
	t.Helper()
	return writeNodeFile(t, filepath.Dir(filepath.Dir(issuePath)), "config.yaml", content)
}

// linkDBSchema is a change giving an issue the related entry db-schema and the title title.
func linkDBSchema(title string) func(issue.Issue) (issue.Issue, error) {
	return func(node issue.Issue) (issue.Issue, error) {
		node.Title = title
		node.Related = []string{"db-schema"}
		return node, nil
	}
}

func TestEdit_GainsRelatedBelowFormatTwo_FailsAndLeavesTheFileAlone(t *testing.T) {
	t.Parallel()
	issues, path := newEditedIssue(t)
	issues = issues.WithFormatGate(storeAt(t, config.MissingFormat).RequireFormat)
	configPath := writeStoreConfig(t, path, keylessConfig)

	_, err := issues.Edit(editedIssueID, "", linkDBSchema("Fix the parser"))

	assertFormatRefusal(editedIssuePath, RefRelated, config.FormatRelated, config.MissingFormat)(t, err)
	if content := readFile(t, path); content != canonicalIssue {
		t.Errorf("issue file =\n%s\nwant it unchanged", content)
	}
	if content := readFile(t, configPath); content != keylessConfig {
		t.Errorf("config.yaml = %q, want it unchanged", content)
	}
}

func TestEdit_GainsRelatedAtFormatTwo_WritesTheLink(t *testing.T) {
	t.Parallel()
	issues, path := newEditedIssue(t)
	issues = issues.WithFormatGate(storeAt(t, config.FormatRelated).RequireFormat)

	_, err := issues.Edit(editedIssueID, "", linkDBSchema("Fix the parser"))

	if err != nil {
		t.Fatalf("Edit: %v", err)
	}
	if content := readFile(t, path); !strings.Contains(content, "related: [db-schema]") {
		t.Errorf("issue file =\n%s\nwant the related link written", content)
	}
}

// TestEdit_ConflictBelowFormatTwo_LeavesTheFormatAlone is not parallel: it sets the package-level
// beforeRecheck hook, which the parallel tests only run after it restores.
func TestEdit_ConflictBelowFormatTwo_LeavesTheFormatAlone(t *testing.T) {
	issues, path := newEditedIssue(t)
	issues = issues.WithFormatGate(storeAt(t, config.MissingFormat).RequireFormat)
	const formatOne = "format: 1\n"
	configPath := writeStoreConfig(t, path, formatOne)
	newer := strings.Replace(canonicalIssue, "title: Fix the parser", "title: Fix the tokenizer", 1)
	setBeforeRecheck(t, func(string) {
		writeNodeFile(t, issues.roots[0], editedIssueID+".md", newer)
	})

	written, err := issues.Edit(editedIssueID, "", linkDBSchema("Fix the parser"))

	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Errorf("Written = %+v err = %v, want a *ConflictError, the re-check refusing first", written, err)
	}
	if content := readFile(t, configPath); content != formatOne {
		t.Errorf("config.yaml = %q, want it unchanged", content)
	}
}

func TestEdit_InvalidResult_LeavesTheFormatAlone(t *testing.T) {
	t.Parallel()
	issues, path := newEditedIssue(t)
	issues = issues.WithFormatGate(storeAt(t, config.MissingFormat).RequireFormat)
	configPath := writeStoreConfig(t, path, keylessConfig)

	written, err := issues.Edit(editedIssueID, "", linkDBSchema(""))

	var failure *FileError
	if !errors.As(err, &failure) || failure.Path != editedIssuePath {
		t.Errorf("Written = %+v err = %v, want a *FileError at the issue file, validation refusing first",
			written, err)
	}
	if content := readFile(t, configPath); content != keylessConfig {
		t.Errorf("config.yaml = %q, want it unchanged", content)
	}
	if content := readFile(t, path); content != canonicalIssue {
		t.Errorf("issue file =\n%s\nwant it unchanged", content)
	}
}

func TestEdit_UnreadableConfig_GatesOnTheOpenedFormatWithoutReadingIt(t *testing.T) {
	t.Parallel()
	issues, path := newEditedIssue(t)
	configPath := filepath.Join(filepath.Dir(filepath.Dir(path)), "config.yaml")
	if err := os.Mkdir(configPath, 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := issues.Edit(editedIssueID, "", linkDBSchema("Fix the parser"))

	if err != nil {
		t.Fatalf("Edit: %v, want the store's opened format, which allows related, to decide", err)
	}
	if content := readFile(t, path); !strings.Contains(content, "related: [db-schema]") {
		t.Errorf("issue file =\n%s\nwant the related link written", content)
	}
}

func TestEdit_FrontmatterComment_NamesTheFileOnDroppedComments(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	commented := strings.Replace(canonicalIssue, "status: open\n", "# why: customer outage\nstatus: open\n", 1)
	path := writeNodeFile(t, s.IssuesDir(), editedIssueID+".md", commented)
	issues := Issues(s, fakeResolver{editedIssueID: {ID: editedIssueID, Path: editedIssuePath}})
	calls := 0

	written, err := issues.Edit(editedIssueID, "", retitle("Fix the lexer", &calls))

	if err != nil {
		t.Fatalf("Edit: %v", err)
	}
	if got := written.DroppedComments.Paths(); len(got) != 1 || got[0] != editedIssuePath {
		t.Errorf("DroppedComments = %q, want [%s]", got, editedIssuePath)
	}
	if content := readFile(t, path); strings.Contains(content, "#") {
		t.Errorf("issue file =\n%s\nwant the frontmatter in canonical form", content)
	}
}

func TestEdit_CommentFreeFrontmatter_DropsNoComments(t *testing.T) {
	t.Parallel()
	issues, _ := newEditedIssue(t)
	calls := 0

	written, err := issues.Edit(editedIssueID, "", retitle("Fix the lexer", &calls))

	if err != nil || written.DroppedComments != "" {
		t.Errorf("Edit = DroppedComments %q, %v; want none dropped", written.DroppedComments, err)
	}
}

func TestCommentDrops_Paths_ListsEachAddedPathInOrder(t *testing.T) {
	t.Parallel()
	var drops CommentDrops
	if got := drops.Paths(); got != nil {
		t.Errorf("empty Paths = %q, want nil", got)
	}

	drops.add(".capcom/issues/a.md")
	drops.add(".capcom/knowledge/b.md")

	want := []string{".capcom/issues/a.md", ".capcom/knowledge/b.md"}
	if got := drops.Paths(); !slices.Equal(got, want) {
		t.Errorf("Paths = %q, want %q", got, want)
	}
}

// relocatedAt is the time the relocation tests close and reopen their issue at.
var relocatedAt = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

// closeChange returns a change closing an issue as done under cfg.
func closeChange(cfg config.Config) func(issue.Issue) (issue.Issue, error) {
	return func(node issue.Issue) (issue.Issue, error) {
		return issue.Close(node, cfg, "done", "finished", relocatedAt)
	}
}

// reopenChange returns a change reopening a closed issue as open under cfg.
func reopenChange(cfg config.Config) func(issue.Issue) (issue.Issue, error) {
	return func(node issue.Issue) (issue.Issue, error) {
		author := func() (string, error) { return "tester", nil }
		return issue.Reopen(node, cfg, "open", "not done", author, relocatedAt)
	}
}

// relocatedIssues returns the issue store of s resolving id to its file at path, a slash path
// relative to the working tree root.
func relocatedIssues(s *store.Store, id string, path string) *Kind[issue.Issue] {
	return Issues(s, fakeResolver{id: Target{ID: id, Path: path}})
}

// assertMissing fails t unless nothing is at path.
func assertMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Lstat(%s) err = %v, want nothing there", path, err)
	}
}

// noRelocatorFS is a nodefile.FS reading and writing the disk that is no nodefile.Relocator.
type noRelocatorFS struct {
	nodefile.FS
}

func TestEdit_ClosedRootInUse_Close_MovesTheFileRemovesEmptiedDirsAndRewritesNoteRefs(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t,
		map[string]string{"epic.md": refIssue("", ""), "epic/task.md": refIssue("", "")},
		nil,
		map[string]string{"nref.md": refNote("Refs", "refs: [.capcom/issues/epic/task.md#Body]\n", "")},
	)
	issues := relocatedIssues(s, "task", ".capcom/issues/epic/task.md")

	written, err := issues.Edit("task", "", closeChange(s.Config))

	if err != nil {
		t.Fatalf("Edit: %v", err)
	}
	newPath := filepath.Join(s.IssuesClosedDir(), "epic", "task.md")
	want := Written{ID: "task", Path: ".capcom/issues-closed/epic/task.md", ETag: nodefile.ETag([]byte(readFile(t, newPath)))}
	if written != want {
		t.Errorf("Written = %+v, want %+v", written, want)
	}
	if got := parseIssueAt(t, filepath.Join(s.IssuesClosedDir(), "epic"), "task.md"); got.Status != "done" {
		t.Errorf("moved issue status = %q, want done", got.Status)
	}
	assertMissing(t, filepath.Join(s.IssuesDir(), "epic"))
	if note := parseNoteAt(t, s.KnowledgeDir(), "nref.md"); !slices.Equal(note.Refs, []string{".capcom/issues-closed/epic/task.md#Body"}) {
		t.Errorf("nref refs = %v, want the ref to follow the file", note.Refs)
	}
}

func TestEdit_ClosedRootInUse_Reopen_MovesTheFileBackAndRemovesEmptiedDirs(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t,
		map[string]string{"epic.md": refIssue("", "")},
		map[string]string{"epic/task.md": closedRefIssue},
		map[string]string{"nref.md": refNote("Refs", "refs: [.capcom/issues-closed/epic/task.md]\n", "")},
	)
	issues := relocatedIssues(s, "task", ".capcom/issues-closed/epic/task.md")

	written, err := issues.Edit("task", "", reopenChange(s.Config))

	if err != nil {
		t.Fatalf("Edit: %v", err)
	}
	if want := ".capcom/issues/epic/task.md"; written.Path != want {
		t.Errorf("Written.Path = %q, want %q", written.Path, want)
	}
	if got := parseIssueAt(t, filepath.Join(s.IssuesDir(), "epic"), "task.md"); got.Status != "open" {
		t.Errorf("moved issue status = %q, want open", got.Status)
	}
	assertMissing(t, filepath.Join(s.IssuesClosedDir(), "epic"))
	if _, err := os.Stat(s.IssuesClosedDir()); err != nil {
		t.Errorf("issues-closed/ stat: %v, want the root itself kept", err)
	}
	if note := parseNoteAt(t, s.KnowledgeDir(), "nref.md"); !slices.Equal(note.Refs, []string{".capcom/issues/epic/task.md"}) {
		t.Errorf("nref refs = %v, want the ref to follow the file", note.Refs)
	}
}

func TestEdit_BelowTheClosedFormat_Close_StaysInTheIssuesDirectory(t *testing.T) {
	t.Parallel()
	s := newRefStore(t, map[string]string{"task.md": refIssue("", "")},
		map[string]string{"nref.md": refNote("Refs", "refs: [.capcom/issues/task.md]\n", "")})
	s.Config.Format = config.FormatClosedDir - 1
	issues := relocatedIssues(s, "task", ".capcom/issues/task.md")

	written, err := issues.Edit("task", "", closeChange(s.Config))

	if err != nil || written.Path != ".capcom/issues/task.md" {
		t.Fatalf("Edit = %+v, %v; want it written in place", written, err)
	}
	assertMissing(t, s.IssuesClosedDir())
	if note := parseNoteAt(t, s.KnowledgeDir(), "nref.md"); !slices.Equal(note.Refs, []string{".capcom/issues/task.md"}) {
		t.Errorf("nref refs = %v, want them untouched", note.Refs)
	}
}

func TestEdit_ClosedRootInUse_DoneToDropped_StaysInTheClosedRoot(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t, nil, map[string]string{"task.md": closedRefIssue}, nil)
	issues := relocatedIssues(s, "task", ".capcom/issues-closed/task.md")

	written, err := issues.Edit("task", "", func(node issue.Issue) (issue.Issue, error) {
		node.Status = "dropped"
		return node, nil
	})

	if err != nil || written.Path != ".capcom/issues-closed/task.md" {
		t.Fatalf("Edit = %+v, %v; want it written in place", written, err)
	}
	if got := parseIssueAt(t, s.IssuesClosedDir(), "task.md"); got.Status != "dropped" {
		t.Errorf("status = %q, want dropped", got.Status)
	}
	assertMissing(t, filepath.Join(s.IssuesDir(), "task.md"))
}

func TestEdit_ClosedRootInUse_Close_LeavesRefsToTheChildrenThatStayPut(t *testing.T) {
	t.Parallel()
	refs := "refs: [.capcom/issues/task.md, .capcom/issues/task, .capcom/issues/task/sub.md]\n"
	s := newClosedRootStore(t,
		map[string]string{"task.md": refIssue("", ""), "task/sub.md": refIssue("", "")},
		nil,
		map[string]string{"nref.md": refNote("Refs", refs, "")},
	)
	issues := relocatedIssues(s, "task", ".capcom/issues/task.md")

	if _, err := issues.Edit("task", "", closeChange(s.Config)); err != nil {
		t.Fatalf("Edit: %v", err)
	}

	want := []string{".capcom/issues-closed/task.md", ".capcom/issues/task", ".capcom/issues/task/sub.md"}
	if note := parseNoteAt(t, s.KnowledgeDir(), "nref.md"); !slices.Equal(note.Refs, want) {
		t.Errorf("nref refs = %v, want %v", note.Refs, want)
	}
	if _, err := os.Stat(filepath.Join(s.IssuesDir(), "task", "sub.md")); err != nil {
		t.Errorf("sub.md stat: %v, want the child left in issues/task/", err)
	}
}

func TestEdit_ClosedRootInUse_CommentedIssue_NamesTheNewPathOnDroppedComments(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t,
		map[string]string{"task.md": refIssue("labels: [cli] # kept by hand\n", "")},
		nil,
		map[string]string{"nref.md": refNote("Refs", "# a comment\nrefs: [.capcom/issues/task.md]\n", "")},
	)
	issues := relocatedIssues(s, "task", ".capcom/issues/task.md")

	written, err := issues.Edit("task", "", closeChange(s.Config))

	if err != nil {
		t.Fatalf("Edit: %v", err)
	}
	want := []string{".capcom/issues-closed/task.md", ".capcom/knowledge/nref.md"}
	if got := written.DroppedComments.Paths(); !slices.Equal(got, want) {
		t.Errorf("DroppedComments = %v, want %v", got, want)
	}
}

func TestEdit_ClosedRootInUse_FileAlreadyAtTheNewPath_FailsAndChangesNothing(t *testing.T) {
	t.Parallel()
	open := refIssue("", "")
	s := newClosedRootStore(t,
		map[string]string{"task.md": open},
		map[string]string{"task.md": closedRefIssue},
		nil,
	)
	issues := relocatedIssues(s, "task", ".capcom/issues/task.md")

	_, err := issues.Edit("task", "", closeChange(s.Config))

	var failure *FileError
	if !errors.As(err, &failure) || failure.Path != ".capcom/issues-closed/task.md" {
		t.Fatalf("Edit err = %v, want a *FileError at the closed root's file", err)
	}
	if got := readFile(t, filepath.Join(s.IssuesDir(), "task.md")); got != open {
		t.Errorf("open file = %q, want it unchanged", got)
	}
	if got := readFile(t, filepath.Join(s.IssuesClosedDir(), "task.md")); got != closedRefIssue {
		t.Errorf("closed file = %q, want it unchanged", got)
	}
}

func TestEdit_ClosedRootInUse_FSWithoutRelocator_FailsANeededMoveClearly(t *testing.T) {
	t.Parallel()
	open := refIssue("", "")
	s := newClosedRootStore(t, map[string]string{"task.md": open}, nil, nil)
	issues := relocatedIssues(s, "task", ".capcom/issues/task.md").WithFS(noRelocatorFS{FS: nodefile.Disk{}})

	_, err := issues.Edit("task", "", closeChange(s.Config))

	var failure *FileError
	if !errors.As(err, &failure) || failure.Path != ".capcom/issues/task.md" ||
		!strings.Contains(failure.Message, "cannot move a node file to another root") {
		t.Fatalf("Edit err = %v, want a *FileError at the issue saying it cannot move", err)
	}
	if got := readFile(t, filepath.Join(s.IssuesDir(), "task.md")); got != open {
		t.Errorf("issue file = %q, want it unchanged", got)
	}
	assertMissing(t, s.IssuesClosedDir())
}

func TestEdit_ClosedRootInUse_FSWithoutRelocator_WritesAnEditThatStaysInPlace(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t, map[string]string{"task.md": refIssue("", "")}, nil, nil)
	issues := relocatedIssues(s, "task", ".capcom/issues/task.md").WithFS(noRelocatorFS{FS: nodefile.Disk{}})
	calls := 0

	written, err := issues.Edit("task", "", retitle("Renamed", &calls))

	if err != nil || written.Path != ".capcom/issues/task.md" {
		t.Errorf("Edit = %+v, %v; want it written in place", written, err)
	}
}

// failingReplaceFS is the disk, a nodefile.Relocator, whose ReplaceFile fails at failPath.
type failingReplaceFS struct {
	nodefile.Disk
	failPath string
}

// ReplaceFile fails at failPath and replaces any other file on the disk.
func (f failingReplaceFS) ReplaceFile(path string, content io.Reader) error {
	if path == f.failPath {
		return &fs.PathError{Op: "replace", Path: path, Err: fs.ErrPermission}
	}
	return f.Disk.ReplaceFile(path, content)
}

func TestEdit_ClosedRootInUse_NoteRewriteFails_TakesTheRelocationBack(t *testing.T) {
	t.Parallel()
	open, note := refIssue("", ""), refNote("Refs", "refs: [.capcom/issues/epic/task.md]\n", "")
	s := newClosedRootStore(t,
		map[string]string{"epic.md": refIssue("", ""), "epic/task.md": open},
		nil,
		map[string]string{"nref.md": note},
	)
	failing := failingReplaceFS{failPath: filepath.Join(s.KnowledgeDir(), "nref.md")}
	issues := relocatedIssues(s, "task", ".capcom/issues/epic/task.md").WithFS(failing)

	_, err := issues.Edit("task", "", closeChange(s.Config))

	var failure *FileError
	if !errors.As(err, &failure) || failure.Path != ".capcom/issues/epic/task.md" {
		t.Fatalf("Edit err = %v, want a *FileError at the issue", err)
	}
	if got := readFile(t, filepath.Join(s.IssuesDir(), "epic", "task.md")); got != open {
		t.Errorf("issue file = %q, want it back unchanged", got)
	}
	assertMissing(t, filepath.Join(s.IssuesClosedDir(), "epic"))
	if got := readFile(t, filepath.Join(s.KnowledgeDir(), "nref.md")); got != note {
		t.Errorf("nref = %q, want it unchanged", got)
	}
}
