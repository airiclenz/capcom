package ops

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/reflist"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// successorNotes are the Notes the superseded-by tests resolve against: git-fixtures claims the
// alias fixtures alone, and two Notes claim shared.
var successorNotes = []index.NoteEntry{
	{ID: "release-flow"},
	{ID: "git-fixtures", Aliases: []string{"fixtures", "shared"}},
	{ID: "cli-tests", Aliases: []string{"shared"}},
}

// successorList returns the superseded-by list of release-flow over successorNotes, resolving an
// argument by exact id or by an Alias exactly one Note claims.
func successorList() reflist.List {
	names := NoteNames(successorNotes)
	return reflist.List{
		Holder: "release-flow",
		Resolve: func(arg string) (string, error) {
			if id, isFound := names(arg); isFound {
				return id, nil
			}
			return "", fmt.Errorf("%s: %w", arg, tree.ErrNotFound)
		},
		Names: names,
	}
}

func TestNoteNames_Entry_NamesAnIDOrAnAliasOneNoteClaims(t *testing.T) {
	cases := []struct {
		name        string
		entry       string
		wantID      string
		wantIsFound bool
	}{
		{name: "an id", entry: "cli-tests", wantID: "cli-tests", wantIsFound: true},
		{name: "an alias one note claims", entry: "fixtures", wantID: "git-fixtures", wantIsFound: true},
		{name: "an alias two notes claim", entry: "shared", wantIsFound: false},
		{name: "no note's name", entry: "absent", wantIsFound: false},
	}

	for _, current := range cases {
		t.Run(current.name, func(t *testing.T) {
			id, isFound := NoteNames(successorNotes)(current.entry)

			if id != current.wantID || isFound != current.wantIsFound {
				t.Errorf("NoteNames(%q) = %q, %v; want %q, %v",
					current.entry, id, isFound, current.wantID, current.wantIsFound)
			}
		})
	}
}

func TestEditSuccessors_AddThenRemoveTheSameSuccessor_RemovesIt(t *testing.T) {
	cases := []struct {
		name    string
		entries []string
	}{
		{name: "not stored", entries: []string{"cli-tests"}},
		{name: "already stored", entries: []string{"git-fixtures", "cli-tests"}},
	}

	for _, current := range cases {
		t.Run(current.name, func(t *testing.T) {
			stored := slices.Clone(current.entries)

			got, err := EditSuccessors(successorList(), []string{"git-fixtures"}, []string{"git-fixtures"}, current.entries)

			if err != nil || !slices.Equal(got, []string{"cli-tests"}) {
				t.Errorf("EditSuccessors = %q, %v; want [cli-tests]", got, err)
			}
			if !slices.Equal(current.entries, stored) {
				t.Errorf("entries changed to %q; want them left at %q", current.entries, stored)
			}
		})
	}
}

func TestEditSuccessors_AddBesideItsAliasSpelling_AddsNothing(t *testing.T) {
	entries := []string{"fixtures"}

	got, err := EditSuccessors(successorList(), []string{"git-fixtures"}, nil, entries)

	if err != nil || !slices.Equal(got, entries) {
		t.Errorf("EditSuccessors = %q, %v; want %q unchanged", got, err, entries)
	}
}

func TestEditSuccessors_AliasArgument_AppendsTheID(t *testing.T) {
	got, err := EditSuccessors(successorList(), []string{"fixtures"}, nil, []string{"cli-tests"})

	if err != nil || !slices.Equal(got, []string{"cli-tests", "git-fixtures"}) {
		t.Errorf("EditSuccessors = %q, %v; want [cli-tests git-fixtures]", got, err)
	}
}

func TestEditSuccessors_RemovalMatchingNothing_ChangesNothing(t *testing.T) {
	entries := []string{"cli-tests"}

	got, err := EditSuccessors(successorList(), nil, []string{"git-fixtures"}, entries)

	if err != nil || !slices.Equal(got, entries) {
		t.Errorf("EditSuccessors = %q, %v; want %q unchanged", got, err, entries)
	}
}

func TestEditSuccessors_RefusedArgument_ReturnsTheRefusalUnchanged(t *testing.T) {
	cases := []struct {
		name       string
		addArgs    []string
		wantReason reflist.Reason
	}{
		{name: "the holder itself", addArgs: []string{"release-flow"}, wantReason: reflist.ReasonSelf},
		{name: "no note's name", addArgs: []string{"cli-tests", "absent"}, wantReason: reflist.ReasonNotFound},
	}

	for _, current := range cases {
		t.Run(current.name, func(t *testing.T) {
			got, err := EditSuccessors(successorList(), current.addArgs, nil, nil)

			var refusal *reflist.Refusal
			if got != nil || !errors.As(err, &refusal) || refusal.Reason != current.wantReason {
				t.Errorf("EditSuccessors = %q, %v; want no entries and a refusal of reason %v",
					got, err, current.wantReason)
			}
		})
	}
}

// agentsText is the content of the AGENTS.md the Note write tests place at the working tree root.
const agentsText = "# Agents\n\nHand-written.\n"

// noteText returns the content of a valid Note file titled title.
func noteText(title string) string {
	return fmt.Sprintf("---\ntitle: %s\n---\n\nBody.\n", title)
}

// syncCounter is a Notes sync hook that counts its runs and reports every run as a refresh.
type syncCounter struct {
	runs int
}

// sync counts one run and reports the block refreshed.
func (c *syncCounter) sync() (bool, error) {
	c.runs++
	return true, nil
}

// newNotes writes the Notes release-steps and git-fixtures at the top of the Knowledge tree of a
// fresh store, and an AGENTS.md at its working tree root, and returns the Note writes over it with
// sync as their hook and their index open. The index needs no git, so GitDir is a plain directory.
func newNotes(t *testing.T, sync nodestore.SyncFunc) (*Notes, *store.Store) {
	t.Helper()
	root := t.TempDir()
	opened := &store.Store{
		Root:         filepath.Join(root, ".capcom"),
		WorktreeRoot: root,
		GitDir:       filepath.Join(root, ".git"),
		GitCommonDir: filepath.Join(root, ".git"),
		Config:       config.Default(),
	}
	if err := os.MkdirAll(opened.IssuesDir(), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	writeIssueFile(t, opened.KnowledgeDir(), "release-steps.md", noteText("How a release is cut"))
	writeIssueFile(t, opened.KnowledgeDir(), "git-fixtures.md", noteText("Git fixtures"))
	writeIssueFile(t, root, "AGENTS.md", agentsText)
	x, err := index.Open(opened, index.ModeRefresh)
	if err != nil {
		t.Fatalf("index.Open: %v", err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return NewNotes(opened, x, sync), opened
}

// readNote returns the content of the Note file at path, slash-separated below the Knowledge
// directory of s.
func readNote(t *testing.T, s *store.Store, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(s.KnowledgeDir(), filepath.FromSlash(path)))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	return string(data)
}

// initGitRepo makes root a git repository, with git run hermetically for the rest of the test: no
// global or system config, and no repository found above root.
func initGitRepo(t *testing.T, root string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	command := exec.Command("git", "init", "-q")
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}
}

// noteWrite runs one Note write and returns the Effects of the write that landed.
type noteWrite func(n *Notes) (nodestore.Effects, error)

// noteWrites are the four Note writes, each landing at the top of the Knowledge tree.
var noteWrites = map[string]noteWrite{
	"add": func(n *Notes) (nodestore.Effects, error) {
		written, err := n.Add(NewNote{ID: "release-gate", Title: "The release gate"})
		return written.Effects, err
	},
	"update": func(n *Notes) (nodestore.Effects, error) {
		title := "Cutting a release"
		written, err := n.Update("release-steps", "", NoteUpdate{Title: &title})
		return written.Effects, err
	},
	"move": func(n *Notes) (nodestore.Effects, error) {
		moved, _, err := n.Move("release-steps", nodestore.Destination{ID: "release-flow"}, "")
		return moved.Effects, err
	},
	"remove": func(n *Notes) (nodestore.Effects, error) {
		removed, _, err := n.Remove("git-fixtures", "")
		return removed.Effects, err
	},
}

func TestNotesWrites_WithASync_RunItOnceAndReportTheRefresh(t *testing.T) {
	for name, write := range noteWrites {
		t.Run(name, func(t *testing.T) {
			counter := &syncCounter{}
			n, _ := newNotes(t, counter.sync)

			effects, err := write(n)

			if err != nil {
				t.Fatalf("write: %v", err)
			}
			if counter.runs != 1 || !effects.IsSynced {
				t.Errorf("sync ran %d times, IsSynced = %v; want once and true", counter.runs, effects.IsSynced)
			}
		})
	}
}

func TestNotesWrites_NilSync_LeaveAGENTSmdUntouched(t *testing.T) {
	for name, write := range noteWrites {
		t.Run(name, func(t *testing.T) {
			n, s := newNotes(t, nil)

			effects, err := write(n)

			if err != nil {
				t.Fatalf("write: %v", err)
			}
			if effects.IsSynced || effects.SyncFailure != nil {
				t.Errorf("effects = %+v, want no sync outcome", effects)
			}
			data, err := os.ReadFile(filepath.Join(s.WorktreeRoot, "AGENTS.md"))
			if err != nil || string(data) != agentsText {
				t.Errorf("AGENTS.md = %q, %v; want it untouched", data, err)
			}
		})
	}
}

func TestNotesAdd_BelowAParent_WritesTheNoteAndRunsNoSync(t *testing.T) {
	counter := &syncCounter{}
	n, s := newNotes(t, counter.sync)

	written, err := n.Add(NewNote{
		ID:     "release-tags",
		Parent: "release-steps",
		Title:  "Tagging a release",
		Labels: []string{"release", "", "release"},
		Body:   func() (string, error) { return "Tag after the gate.\r\n", nil },
	})

	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if written.Path != ".capcom/knowledge/release-steps/release-tags.md" || counter.runs != 0 {
		t.Errorf("written at %s with %d syncs, want below release-steps with none", written.Path, counter.runs)
	}
	want := "---\ntitle: Tagging a release\nlabels: [release]\n---\n\nTag after the gate.\n"
	if got := readNote(t, s, "release-steps/release-tags.md"); got != want {
		t.Errorf("Note file =\n%s\nwant\n%s", got, want)
	}
}

func TestNotesAdd_TakenIDWithAFailingBody_ReportsTheTakenID(t *testing.T) {
	n, _ := newNotes(t, nil)
	isBodyRead := false

	_, err := n.Add(NewNote{
		ID:    "release-steps",
		Title: "Another release Note",
		Body: func() (string, error) {
			isBodyRead = true
			return "", errors.New("no such body file")
		},
	})

	var exists *nodestore.ExistsError
	if !errors.As(err, &exists) || isBodyRead {
		t.Errorf("Add = %v (body read: %v), want an *ExistsError before the body is read", err, isBodyRead)
	}
}

func TestNotesAdd_MalformedRef_IsRefusedBeforeTheID(t *testing.T) {
	n, _ := newNotes(t, nil)

	_, err := n.Add(NewNote{ID: "release-steps", Title: "Escaping", Refs: []string{"../outside.md"}})

	var exists *nodestore.ExistsError
	if err == nil || errors.As(err, &exists) {
		t.Errorf("Add = %v, want the ref refused before the taken id", err)
	}
}

func TestNotesAdd_RefInsideTheGitDir_FailsAndWritesNoNote(t *testing.T) {
	n, s := newNotes(t, nil)

	_, err := n.Add(NewNote{ID: "git-config", Title: "Git config", Refs: []string{".git/config#x"}})

	var gitDir *GitDirRefError
	if !errors.As(err, &gitDir) || gitDir.Ref != ".git/config#x" {
		t.Fatalf("Add = %v, want a *GitDirRefError naming .git/config#x", err)
	}
	if _, err := os.Stat(filepath.Join(s.KnowledgeDir(), "git-config.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Stat of the Note file = %v, want it absent", err)
	}
}

func TestNotesAdd_MissingAndIgnoredRefs_WritesTheNoteAndReportsBothUnresolved(t *testing.T) {
	n, s := newNotes(t, nil)
	initGitRepo(t, s.WorktreeRoot)
	writeIssueFile(t, s.WorktreeRoot, ".gitignore", "*.log\n")
	writeIssueFile(t, s.WorktreeRoot, "build.log", "built\n")

	written, err := n.Add(NewNote{
		ID:    "build-output",
		Title: "Build output",
		Refs:  []string{"docs/missing.md", "build.log"},
	})

	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if written.Path != ".capcom/knowledge/build-output.md" {
		t.Errorf("written at %s, want .capcom/knowledge/build-output.md", written.Path)
	}
	want := []struct {
		ref  string
		code diagnose.Kind
	}{{"docs/missing.md", diagnose.BrokenRef}, {"build.log", diagnose.UnsharedRef}}
	if len(written.Unresolved) != len(want) {
		t.Fatalf("Unresolved = %+v, want %d entries", written.Unresolved, len(want))
	}
	for i, finding := range written.Unresolved {
		if finding.Ref != want[i].ref || finding.Code != want[i].code {
			t.Errorf("Unresolved[%d] = %s %s, want %s %s", i, finding.Ref, finding.Code, want[i].ref, want[i].code)
		}
	}
}

func TestNotesUpdate_EveryField_WritesThemAndUnretireClearsTheMark(t *testing.T) {
	n, s := newNotes(t, nil)
	title := "Cutting a release"
	body := "Run the gate.\nTag v1."
	isRetired := true

	_, err := n.Update("release-steps", "", NoteUpdate{
		Title:         &title,
		AddLabels:     []string{"release"},
		IsRetired:     &isRetired,
		AddSuccessors: []string{"git-fix"},
		Body:          &body,
		Replacements:  []Replacement{{Old: "v1", New: "v2"}},
		Appends:       []string{"Push the tag."},
	})

	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	want := "---\ntitle: Cutting a release\nlabels: [release]\nretired: true\nsuperseded-by: [git-fixtures]\n---\n\n" +
		"Run the gate.\nTag v2.\n\nPush the tag.\n"
	if got := readNote(t, s, "release-steps.md"); got != want {
		t.Errorf("Note file =\n%s\nwant\n%s", got, want)
	}
	isRetired = false
	if _, err := n.Update("release-steps", "", NoteUpdate{IsRetired: &isRetired}); err != nil {
		t.Fatalf("Update (unretire): %v", err)
	}
	if got := readNote(t, s, "release-steps.md"); strings.Contains(got, "retired:") {
		t.Errorf("unretired Note file keeps its mark:\n%s", got)
	}
}

func TestNotesUpdate_SupersededByItself_IsAChangeErrorWrappingTheRefusal(t *testing.T) {
	n, s := newNotes(t, nil)

	written, err := n.Update("release-steps", "", NoteUpdate{AddSuccessors: []string{"release-steps"}})

	var change *ChangeError
	var refusal *reflist.Refusal
	if !errors.As(err, &change) || !errors.As(err, &refusal) || refusal.Reason != reflist.ReasonSelf {
		t.Fatalf("Update = %v, want a *ChangeError wrapping a self refusal", err)
	}
	if change.Path != ".capcom/knowledge/release-steps.md" || written.ID != "release-steps" {
		t.Errorf("change at %s, written %+v; want both at release-steps", change.Path, written.Written)
	}
	if got := readNote(t, s, "release-steps.md"); got != noteText("How a release is cut") {
		t.Errorf("Note file changed:\n%s", got)
	}
}

func TestNotesUpdate_SuccessorEditOnAnUnknownNote_FailsNotFoundUnlocated(t *testing.T) {
	n, _ := newNotes(t, nil)

	written, err := n.Update("no-such-note", "", NoteUpdate{AddSuccessors: []string{"git-fixtures"}})

	if !errors.Is(err, tree.ErrNotFound) || written.ID != "" {
		t.Errorf("Update = %+v, %v; want an unlocated tree.ErrNotFound", written.Written, err)
	}
}

func TestNotesUpdate_RefInsideTheGitDir_IsAChangeErrorAndLeavesTheFile(t *testing.T) {
	n, s := newNotes(t, nil)

	_, err := n.Update("release-steps", "", NoteUpdate{AddRefs: []string{".git/config#x"}})

	var change *ChangeError
	var gitDir *GitDirRefError
	if !errors.As(err, &change) || !errors.As(err, &gitDir) || gitDir.Ref != ".git/config#x" {
		t.Fatalf("Update = %v, want a *ChangeError wrapping a *GitDirRefError naming .git/config#x", err)
	}
	if got := readNote(t, s, "release-steps.md"); got != noteText("How a release is cut") {
		t.Errorf("Note file changed:\n%s", got)
	}
}

func TestNotesUpdate_AddAndRemoveTheSameUnresolvedRef_ReportsNothingUnresolved(t *testing.T) {
	n, _ := newNotes(t, nil)

	written, err := n.Update("release-steps", "", NoteUpdate{
		AddRefs:    []string{"docs/missing.md"},
		RemoveRefs: []string{"docs/missing.md"},
	})

	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(written.Unresolved) != 0 {
		t.Errorf("Unresolved = %+v, want none", written.Unresolved)
	}
}

func TestNotesWrites_StaleIfMatch_FailWithAConflictAndLeaveTheFile(t *testing.T) {
	writes := map[string]func(n *Notes) error{
		"update": func(n *Notes) error {
			title := "Cutting a release"
			_, err := n.Update("release-steps", staleETag, NoteUpdate{Title: &title})
			return err
		},
		"move": func(n *Notes) error {
			_, _, err := n.Move("release-steps", nodestore.Destination{ID: "release-flow"}, staleETag)
			return err
		},
		"remove": func(n *Notes) error {
			_, _, err := n.Remove("release-steps", staleETag)
			return err
		},
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			n, s := newNotes(t, nil)

			err := write(n)

			var conflict *nodestore.ConflictError
			if !errors.As(err, &conflict) {
				t.Errorf("err = %v, want a *nodestore.ConflictError", err)
			}
			if got := readNote(t, s, "release-steps.md"); got != noteText("How a release is cut") {
				t.Errorf("Note file changed:\n%s", got)
			}
		})
	}
}

func TestNotesMove_Rename_KeepsTheOldIDAsAnAlias(t *testing.T) {
	n, s := newNotes(t, nil)

	moved, problems, err := n.Move("release-steps", nodestore.Destination{ID: "release-flow"}, "")

	if err != nil || problems != nil {
		t.Fatalf("Move = %v, %v; want it moved with no problems", problems, err)
	}
	if moved.ID != "release-flow" || moved.Path != ".capcom/knowledge/release-flow.md" {
		t.Errorf("moved = %+v, want release-steps renamed to release-flow.md", moved)
	}
	if renamed := readNote(t, s, "release-flow.md"); !strings.Contains(renamed, "\naliases: [release-steps]\n") {
		t.Errorf("renamed file keeps no alias:\n%s", renamed)
	}
}

func TestNotesRemove_LeafNote_DeletesTheFile(t *testing.T) {
	n, s := newNotes(t, nil)

	removed, _, err := n.Remove("git-fixtures", "")

	if err != nil || removed.ID != "git-fixtures" {
		t.Fatalf("Remove = %+v, %v; want git-fixtures removed", removed, err)
	}
	if isIssueFilePresent(t, s.KnowledgeDir(), "git-fixtures.md") {
		t.Error("the Note file is still there")
	}
}
