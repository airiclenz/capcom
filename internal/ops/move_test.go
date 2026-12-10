package ops

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/nodestore"
)

// closedIssueText is the content of a valid issue file in the done category.
const closedIssueText = "---\ntitle: Ship the parser\nstatus: done\ntype: task\npriority: 2\n" +
	"created: 2026-10-11T09:00:00Z\nclosed: 2026-10-12T09:00:00Z\nreason: finished\n---\nBody.\n"

// writeIssueFile writes content to the issue file at path, slash-separated below dir, creating the
// directories it lies in.
func writeIssueFile(t *testing.T, dir string, path string, content string) {
	t.Helper()
	file := filepath.Join(dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

// isIssueFilePresent reports whether the issue file at path, slash-separated below dir, exists.
func isIssueFilePresent(t *testing.T, dir string, path string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(path)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Stat: %v", err)
	}
	return err == nil
}

func TestMoveIssue_Rename_KeepsTheOldIDAsAnAliasAndRewritesTheDeps(t *testing.T) {
	o, s := newOps(t, config.Default(), map[string]string{
		"parser-fix": issueText("Fix the parser", "open"),
		"login-flow": issueText("Build the login", "open", "parser-fix"),
	})

	moved, problems, err := o.MoveIssue("parser-fix", nodestore.Destination{ID: "lexer-fix"}, "")

	if err != nil || problems != nil {
		t.Fatalf("MoveIssue = %v, %v; want it moved with no problems", problems, err)
	}
	if moved.OldID != "parser-fix" || moved.ID != "lexer-fix" || moved.Path != ".capcom/issues/lexer-fix.md" {
		t.Errorf("moved = %+v, want parser-fix renamed to .capcom/issues/lexer-fix.md", moved)
	}
	if renamed := readIssue(t, s, "lexer-fix"); !strings.Contains(renamed, "\naliases: [parser-fix]\n") {
		t.Errorf("renamed file keeps no alias:\n%s", renamed)
	}
	if dependent := readIssue(t, s, "login-flow"); !strings.Contains(dependent, "\ndeps: [lexer-fix]\n") {
		t.Errorf("dependent's deps not rewritten:\n%s", dependent)
	}
}

func TestMoveIssue_Reparent_MovesTheFileBelowTheParent(t *testing.T) {
	o, s := newOps(t, config.Default(), map[string]string{
		"auth-epic":  issueText("Authentication", "open"),
		"login-flow": issueText("Build the login", "open"),
	})

	moved, _, err := o.MoveIssue("login", nodestore.Destination{Parent: "auth-epic", IsReparented: true}, "")

	if err != nil {
		t.Fatalf("MoveIssue: %v", err)
	}
	if moved.ID != "login-flow" || moved.Path != ".capcom/issues/auth-epic/login-flow.md" || moved.ETag == "" {
		t.Errorf("moved = %+v, want login-flow below auth-epic with an etag", moved)
	}
	if !isIssueFilePresent(t, s.IssuesDir(), "auth-epic/login-flow.md") {
		t.Errorf("issues/auth-epic/login-flow.md missing after the move")
	}
}

func TestMoveIssue_ClosedIssueToTheTop_StaysInTheClosedRoot(t *testing.T) {
	o, s := newOps(t, config.Default(), map[string]string{"auth-epic": issueText("Authentication", "open")})
	writeIssueFile(t, s.IssuesClosedDir(), "auth-epic/parser-fix.md", closedIssueText)

	moved, _, err := o.MoveIssue("parser-fix", nodestore.Destination{IsReparented: true}, "")

	if err != nil {
		t.Fatalf("MoveIssue: %v", err)
	}
	if want := ".capcom/issues-closed/parser-fix.md"; moved.Path != want {
		t.Errorf("moved path = %q, want %q", moved.Path, want)
	}
	if isIssueFilePresent(t, s.IssuesClosedDir(), "auth-epic") {
		t.Errorf("issues-closed/auth-epic left in place once emptied")
	}
}

func TestRemoveIssue_WithDependents_IsRefusedAndLeavesTheFiles(t *testing.T) {
	files := map[string]string{
		"parser-fix": issueText("Fix the parser", "open"),
		"login-flow": issueText("Build the login", "open", "parser-fix"),
	}
	o, s := newOps(t, config.Default(), files)

	_, _, err := o.RemoveIssue("parser-fix", "", false)

	var dependents *nodestore.DependentsError
	if !errors.As(err, &dependents) || !slices.Equal(dependents.Dependents, []string{"login-flow"}) {
		t.Fatalf("err = %v, want a *nodestore.DependentsError naming login-flow", err)
	}
	for id, content := range files {
		if after := readIssue(t, s, id); after != content {
			t.Errorf("%s changed:\n%s", id, after)
		}
	}
}

func TestRemoveIssue_DropDeps_RemovesTheFileAndTheDepsNamingIt(t *testing.T) {
	o, s := newOps(t, config.Default(), map[string]string{
		"parser-fix": issueText("Fix the parser", "open"),
		"login-flow": issueText("Build the login", "open", "parser-fix"),
	})

	removed, problems, err := o.RemoveIssue("parser", "", true)

	if err != nil || problems != nil {
		t.Fatalf("RemoveIssue = %v, %v; want it removed with no problems", problems, err)
	}
	if removed.ID != "parser-fix" || !slices.Equal(removed.Dropped[nodestore.RefDeps], []string{"login-flow"}) {
		t.Errorf("removed = %+v, want parser-fix with login-flow's dep dropped", removed)
	}
	if isIssueFilePresent(t, s.IssuesDir(), "parser-fix.md") {
		t.Errorf("parser-fix.md still present")
	}
	if dependent := readIssue(t, s, "login-flow"); strings.Contains(dependent, "deps:") {
		t.Errorf("dependent keeps its deps:\n%s", dependent)
	}
}

func TestMoveAndRemoveIssue_StaleIfMatch_FailWithAConflictAndLeaveTheFile(t *testing.T) {
	tests := []struct {
		name  string
		write func(o *Ops) error
	}{
		{name: "move", write: func(o *Ops) error {
			_, _, err := o.MoveIssue("parser-fix", nodestore.Destination{ID: "lexer-fix"}, staleETag)
			return err
		}},
		{name: "remove", write: func(o *Ops) error {
			_, _, err := o.RemoveIssue("parser-fix", staleETag, false)
			return err
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := issueText("Fix the parser", "open")
			o, s := newOps(t, config.Default(), map[string]string{"parser-fix": before})

			err := test.write(o)

			var conflict *nodestore.ConflictError
			if !errors.As(err, &conflict) {
				t.Errorf("err = %v, want a *nodestore.ConflictError", err)
			}
			if after := readIssue(t, s, "parser-fix"); after != before {
				t.Errorf("file changed:\n%s", after)
			}
		})
	}
}
