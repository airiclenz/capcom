package stage_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/ops"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// newCatalogStage returns the Catalog of a stage over a store holding the issues parser-fix,
// lint-rules, token-a, token-b and report, with parser-cleanup, lint-style, token-c, layout-a and
// layout-b staged as creates and report staged active.
func newCatalogStage(t *testing.T) ops.Catalog {
	t.Helper()
	s, x := newIssueStore(t, map[string]string{
		"parser-fix": issueText("Fix the parser", "open"),
		"lint-rules": issueText("Lint rules", "open"),
		"token-a":    issueText("Token A", "open"),
		"token-b":    issueText("Token B", "open"),
		"report":     issueText("Report", "open"),
	})
	staged, overlay := newStaged(s, x)
	for _, id := range []string{"parser-cleanup", "lint-style", "token-c", "layout-a", "layout-b"} {
		if _, err := staged.CreateIssue(ops.NewIssue{ID: id, Title: id, Created: createdAt}); err != nil {
			t.Fatalf("CreateIssue %s: %v", id, err)
		}
	}
	if _, err := staged.Claim("report", ""); err != nil {
		t.Fatalf("Claim: %v", err)
	}
	return overlay.Catalog(x)
}

func TestCatalog_Resolve_FindsTheIssuesAsStaged(t *testing.T) {
	tests := []struct {
		name       string
		ref        string
		wantID     string
		wantStatus string
	}{
		{name: "a staged create by its id", ref: "parser-cleanup", wantID: "parser-cleanup", wantStatus: "open"},
		{name: "a staged create by its citation spelling", ref: "Parser Cleanup", wantID: "parser-cleanup", wantStatus: "open"},
		{name: "a staged create by its prefix", ref: "parser-c", wantID: "parser-cleanup", wantStatus: "open"},
		{name: "an index issue by its prefix", ref: "parser-f", wantID: "parser-fix", wantStatus: "open"},
		{name: "a staged edit through the index", ref: "rep", wantID: "report", wantStatus: "active"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := newCatalogStage(t)

			entry, err := c.Resolve(test.ref)

			if err != nil || entry.ID != test.wantID || entry.Status != test.wantStatus {
				t.Errorf("Resolve(%q) = %s %s, %v; want %s %s", test.ref, entry.ID, entry.Status, err,
					test.wantID, test.wantStatus)
			}
		})
	}
}

func TestCatalog_Resolve_PrefixOfSeveralIssues_IsAmbiguous(t *testing.T) {
	tests := []struct {
		name           string
		ref            string
		wantCandidates []string
	}{
		{name: "one index id and one staged id", ref: "lint", wantCandidates: []string{"lint-rules", "lint-style"}},
		{name: "two index ids and one staged id", ref: "token", wantCandidates: []string{"token-a", "token-b", "token-c"}},
		{name: "two staged ids", ref: "layout", wantCandidates: []string{"layout-a", "layout-b"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := newCatalogStage(t)

			_, err := c.Resolve(test.ref)

			var ambiguous *tree.AmbiguousError
			if !errors.As(err, &ambiguous) || !slices.Equal(ambiguous.Candidates, test.wantCandidates) {
				t.Errorf("Resolve(%q) err = %v, want a *tree.AmbiguousError of %v", test.ref, err, test.wantCandidates)
			}
		})
	}
}

func TestCatalog_Resolve_NoMatch_IsTheIndexNotFound(t *testing.T) {
	c := newCatalogStage(t)

	_, err := c.Resolve("missing")

	var notFound *tree.NotFoundError
	if !errors.As(err, &notFound) {
		t.Errorf("Resolve err = %v, want a *tree.NotFoundError", err)
	}
}

// aliasedIssueText returns the text of an open issue titled title whose aliases line lists
// aliases.
func aliasedIssueText(title string, aliases string) string {
	return strings.Replace(issueText(title, "open"), "\n---\n", "\naliases: ["+aliases+"]\n---\n", 1)
}

func TestCatalog_Resolve_AliasTheStageDropped_ResolvesAsTheCommittedTreeWould(t *testing.T) {
	isNotFound := func(err error) bool {
		var notFound *tree.NotFoundError
		return errors.As(err, &notFound)
	}
	isUnusable := func(err error) bool {
		var unusable *tree.UnusableError
		return errors.As(err, &unusable)
	}
	tests := []struct {
		name       string
		indexIDs   []string
		createIDs  []string
		stagedText string
		ref        string
		wantID     string
		isWantErr  func(error) bool
	}{
		{name: "no other match is not found", ref: "old", isWantErr: isNotFound},
		{name: "an index id it prefixes", indexIDs: []string{"older-thing"}, ref: "old", wantID: "older-thing"},
		{name: "a staged create it prefixes", createIDs: []string{"old-new"}, ref: "old", wantID: "old-new"},
		{name: "an alias the edit keeps", ref: "kept", wantID: "x"},
		{
			name:       "an unparsed staged file still listing it",
			stagedText: "---\ntitle: [unclosed\naliases: [old, kept]\n---\n",
			ref:        "old",
			isWantErr:  isUnusable,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			files := map[string]string{"x": aliasedIssueText("X", "old, kept")}
			for _, id := range test.indexIDs {
				files[id] = issueText(id, "open")
			}
			s, x := newIssueStore(t, files)
			staged, overlay := newStaged(s, x)
			for _, id := range test.createIDs {
				if _, err := staged.CreateIssue(ops.NewIssue{ID: id, Title: id, Created: createdAt}); err != nil {
					t.Fatalf("CreateIssue %s: %v", id, err)
				}
			}
			stagedText := test.stagedText
			if stagedText == "" {
				stagedText = aliasedIssueText("X", "kept")
			}
			path := filepath.Join(s.IssuesDir(), "x.md")
			if err := overlay.ReplaceFile(path, strings.NewReader(stagedText)); err != nil {
				t.Fatalf("ReplaceFile: %v", err)
			}

			entry, err := overlay.Catalog(x).Resolve(test.ref)

			if test.isWantErr != nil {
				if !test.isWantErr(err) {
					t.Errorf("Resolve(%q) = %s, %v; want the error of case %q", test.ref, entry.ID, err, test.name)
				}
				return
			}
			if err != nil || entry.ID != test.wantID {
				t.Errorf("Resolve(%q) = %s, %v; want %s", test.ref, entry.ID, err, test.wantID)
			}
		})
	}
}

func TestCatalog_List_MergesTheStagedIssuesInPathOrder(t *testing.T) {
	tests := []struct {
		name    string
		filter  index.Filter
		wantIDs []string
	}{
		{name: "open issues", filter: index.Filter{}, wantIDs: []string{"alpha", "child", "beta", "report"}},
		{
			name:    "closed included",
			filter:  index.Filter{IsClosedIncluded: true},
			wantIDs: []string{"alpha", "child", "beta", "gamma", "report"},
		},
		{name: "limited", filter: index.Filter{Limit: 2}, wantIDs: []string{"alpha", "child"}},
		{name: "by status", filter: index.Filter{Statuses: []string{"active"}}, wantIDs: []string{"report"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s, x := newIssueStore(t, map[string]string{
				"alpha":  issueText("Alpha", "open"),
				"gamma":  issueText("Gamma", "open"),
				"report": issueText("Report", "open"),
			})
			// Below the closed-root format the closed gamma stays at its path, so tree order is
			// path order.
			s.Config.Format = config.FormatClosedDir - 1
			staged, overlay := newStaged(s, x)
			for _, spec := range []ops.NewIssue{
				{ID: "beta", Title: "Beta", Created: createdAt},
				{ID: "child", Parent: "alpha", Title: "Child", Created: createdAt},
			} {
				if _, err := staged.CreateIssue(spec); err != nil {
					t.Fatalf("CreateIssue %s: %v", spec.ID, err)
				}
			}
			if _, err := staged.Close("gamma", "", "done", "shipped", closedAt); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if _, err := staged.Claim("report", ""); err != nil {
				t.Fatalf("Claim: %v", err)
			}

			entries, err := overlay.Catalog(x).List(test.filter)

			ids := make([]string, 0, len(entries))
			for _, entry := range entries {
				ids = append(ids, entry.ID)
			}
			if err != nil || !slices.Equal(ids, test.wantIDs) {
				t.Errorf("List = %v, %v; want %v", ids, err, test.wantIDs)
			}
		})
	}
}

// filterIssueText returns the content of a valid issue file with title, status, type and
// priority, the fields line holds before the frontmatter closes (labels, a plan, a closed time
// and reason), each on its own line.
func filterIssueText(title string, status string, issueType string, priority int, fields string) string {
	return fmt.Sprintf(
		"---\ntitle: %s\nstatus: %s\ntype: %s\npriority: %d\ncreated: 2026-10-11T09:00:00Z\n%s---\nBody.\n",
		title, status, issueType, priority, fields,
	)
}

// newFullyStagedCatalog returns the Catalog of a stage that holds every issue of a store in place
// of the index's entry, each staged with its own bytes, and the index of that store. The issues
// differ in status, type, priority, labels, plan and parent, so every index.Filter field selects
// a different set of them.
func newFullyStagedCatalog(t *testing.T) (ops.Catalog, *index.Index) {
	t.Helper()
	const closing = "closed: 2026-10-20T09:00:00Z\nreason: settled\n"
	s, x := newIssueStore(t, map[string]string{
		"alpha":   filterIssueText("Alpha", "open", "task", 1, "labels: [ui, backend]\nplan: parity-plan\n"),
		"beta":    filterIssueText("Beta", "parked", "feature", 3, "plan: other-plan\n"),
		"gamma":   filterIssueText("Gamma", "done", "chore", 0, "labels: [backend]\nplan: Big-Plan\n"+closing),
		"delta":   filterIssueText("Delta", "dropped", "task", 4, "labels: [ui]\n"+closing),
		"epsilon": filterIssueText("Epsilon", "open", "feature", 2, "labels: [docs]\n"),
	})
	childDir := filepath.Join(s.IssuesDir(), "alpha")
	if err := os.Mkdir(childDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(childDir, "child.md"), filterIssueText("Child", "active", "bug", 2, "labels: [ui]\n"))
	if _, err := x.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	_, overlay := newStaged(s, x)
	paths := []string{filepath.Join(childDir, "child.md")}
	for _, id := range []string{"alpha", "beta", "gamma", "delta", "epsilon"} {
		paths = append(paths, filepath.Join(s.IssuesDir(), id+".md"))
	}
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := overlay.ReplaceFile(path, bytes.NewReader(content)); err != nil {
			t.Fatalf("ReplaceFile %s: %v", path, err)
		}
	}
	return overlay.Catalog(x), x
}

// entryIDs returns the ids of entries, in order.
func entryIDs(entries []index.Entry) []string {
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	return ids
}

func TestCatalog_List_EveryIssueStaged_SelectsAsTheIndexDoes(t *testing.T) {
	tests := []struct {
		name    string
		filter  index.Filter
		wantIDs []string
	}{
		{name: "no filter", filter: index.Filter{}, wantIDs: []string{"alpha", "child", "beta", "epsilon"}},
		{
			name:    "statuses",
			filter:  index.Filter{Statuses: []string{"active", "parked"}},
			wantIDs: []string{"child", "beta"},
		},
		{
			name:    "a closed status with closed included",
			filter:  index.Filter{Statuses: []string{"done"}, IsClosedIncluded: true},
			wantIDs: []string{"gamma"},
		},
		{
			name:    "categories",
			filter:  index.Filter{Categories: []config.Category{config.CategoryTodo}},
			wantIDs: []string{"alpha", "epsilon"},
		},
		{name: "types", filter: index.Filter{Types: []string{"feature"}}, wantIDs: []string{"beta", "epsilon"}},
		{
			name:    "priorities",
			filter:  index.Filter{Priorities: []int{1, 2}},
			wantIDs: []string{"alpha", "child", "epsilon"},
		},
		{name: "parent", filter: index.Filter{ParentID: "alpha"}, wantIDs: []string{"child"}},
		{name: "plan set", filter: index.Filter{Plan: index.PlanSet}, wantIDs: []string{"alpha", "beta"}},
		{
			name:    "plan set with closed included",
			filter:  index.Filter{Plan: index.PlanSet, IsClosedIncluded: true},
			wantIDs: []string{"alpha", "beta", "gamma"},
		},
		{name: "plan unset", filter: index.Filter{Plan: index.PlanUnset}, wantIDs: []string{"child", "epsilon"}},
		{
			name:    "plan contains, case-sensitively",
			filter:  index.Filter{PlanContains: "-plan", IsClosedIncluded: true},
			wantIDs: []string{"alpha", "beta"},
		},
		{name: "one label", filter: index.Filter{Labels: []string{"ui"}}, wantIDs: []string{"alpha", "child"}},
		{name: "every label", filter: index.Filter{Labels: []string{"ui", "backend"}}, wantIDs: []string{"alpha"}},
		{name: "no label", filter: index.Filter{NoLabels: []string{"ui"}}, wantIDs: []string{"beta", "epsilon"}},
		{name: "none of the labels", filter: index.Filter{NoLabels: []string{"ui", "docs"}}, wantIDs: []string{"beta"}},
		{
			name:    "closed included",
			filter:  index.Filter{IsClosedIncluded: true},
			wantIDs: []string{"alpha", "child", "beta", "delta", "epsilon", "gamma"},
		},
		{
			name:    "fields combined",
			filter:  index.Filter{Labels: []string{"ui"}, Types: []string{"task"}, IsClosedIncluded: true},
			wantIDs: []string{"alpha", "delta"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, x := newFullyStagedCatalog(t)

			staged, stagedErr := c.List(test.filter)
			indexed, indexErr := x.List(test.filter)

			stagedIDs, indexIDs := entryIDs(staged), entryIDs(indexed)
			if stagedErr != nil || indexErr != nil || !slices.Equal(stagedIDs, indexIDs) {
				t.Errorf("Catalog.List = %v, %v; index.List = %v, %v; want the same ids",
					stagedIDs, stagedErr, indexIDs, indexErr)
			}
			if !slices.Equal(indexIDs, test.wantIDs) {
				t.Errorf("index.List = %v, want %v", indexIDs, test.wantIDs)
			}
		})
	}
}

// newClosedRootIssueStore is newIssueStore at the store format that keeps closed issues apart, its
// files keyed by their slash path below the issues directory without the extension, so a child
// sits below its parent.
func newClosedRootIssueStore(t *testing.T, files map[string]string) (*store.Store, *index.Index) {
	t.Helper()
	root := t.TempDir()
	s := &store.Store{
		Root:         filepath.Join(root, ".capcom"),
		WorktreeRoot: root,
		GitDir:       filepath.Join(root, ".git"),
		GitCommonDir: filepath.Join(root, ".git"),
		Config:       config.Default(),
	}
	s.Config.Format = config.FormatClosedDir
	for name, content := range files {
		path := filepath.Join(s.IssuesDir(), filepath.FromSlash(name)+".md")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, content)
	}
	x, err := index.Open(s, index.ModeRefresh)
	if err != nil {
		t.Fatalf("index.Open: %v", err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return s, x
}

// newClosedStage returns the Catalog of a stage over a format-7 store holding release-notes at the
// top of the tree and parent-task with its child-task, with release-notes and child-task staged
// closed, so both moved to the closed issues' directory.
func newClosedStage(t *testing.T) ops.Catalog {
	t.Helper()
	s, x := newClosedRootIssueStore(t, map[string]string{
		"release-notes":          issueText("Release notes", "open"),
		"parent-task":            issueText("Parent task", "open"),
		"parent-task/child-task": issueText("Child task", "open"),
	})
	staged, overlay := newStaged(s, x)
	for _, id := range []string{"release-notes", "child-task"} {
		if _, err := staged.Close(id, "", "done", "shipped", closedAt); err != nil {
			t.Fatalf("Close %s: %v", id, err)
		}
	}
	return overlay.Catalog(x)
}

func TestCatalog_Resolve_StagedClose_IsTheIssueAtItsMovedPath(t *testing.T) {
	tests := []struct {
		name       string
		ref        string
		wantID     string
		wantPath   string
		wantParent string
	}{
		{
			name:     "a top-level issue by its id",
			ref:      "release-notes",
			wantID:   "release-notes",
			wantPath: ".capcom/issues-closed/release-notes.md",
		},
		{
			name:     "a top-level issue by its prefix",
			ref:      "release-n",
			wantID:   "release-notes",
			wantPath: ".capcom/issues-closed/release-notes.md",
		},
		{
			name:       "a child by its prefix",
			ref:        "child-t",
			wantID:     "child-task",
			wantPath:   ".capcom/issues-closed/parent-task/child-task.md",
			wantParent: "parent-task",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := newClosedStage(t)

			entry, err := c.Resolve(test.ref)

			if err != nil {
				t.Fatalf("Resolve(%q): %v", test.ref, err)
			}
			if entry.ID != test.wantID || entry.Path != test.wantPath || entry.ParentID != test.wantParent {
				t.Errorf(
					"Resolve(%q) = %s at %s below %q; want %s at %s below %q",
					test.ref, entry.ID, entry.Path, entry.ParentID, test.wantID, test.wantPath, test.wantParent,
				)
			}
			if entry.Status != "done" {
				t.Errorf("Resolve(%q) status = %q, want the staged close's done", test.ref, entry.Status)
			}
		})
	}
}

func TestCatalog_List_StagedClose_ListsTheIssueOnceAtItsMovedPath(t *testing.T) {
	c := newClosedStage(t)

	entries, err := c.List(index.Filter{IsClosedIncluded: true})

	if err != nil {
		t.Fatalf("List: %v", err)
	}
	var got []string
	for _, entry := range entries {
		got = append(got, entry.ID+"@"+entry.Path)
	}
	// Tree order takes a closed issue at the path it mirrors below the issues directory, so the
	// closed child follows its open parent and the closed release-notes sorts among the open ones.
	want := []string{
		"parent-task@.capcom/issues/parent-task.md",
		"child-task@.capcom/issues-closed/parent-task/child-task.md",
		"release-notes@.capcom/issues-closed/release-notes.md",
	}
	if !slices.Equal(got, want) {
		t.Errorf("List = %v, want %v", got, want)
	}
}

func TestCatalog_List_StagedCloses_AreInTheOrderTheIndexListsOnceApplied(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", authorName)
	s, x := newClosedRootIssueStore(t, map[string]string{
		"alpha":            issueText("Alpha", "open"),
		"alpha/alpha-kid":  issueText("Alpha kid", "open"),
		"beta":             issueText("Beta", "open"),
		"issue-zeta":       issueText("Issue zeta", "open"),
		"issue-zeta/inner": issueText("Inner", "open"),
	})
	staged, overlay := newStaged(s, x)
	for _, id := range []string{"alpha-kid", "issue-zeta", "beta"} {
		if _, err := staged.Close(id, "", "done", "shipped", closedAt); err != nil {
			t.Fatalf("Close %s: %v", id, err)
		}
	}
	filter := index.Filter{IsClosedIncluded: true}

	stagedEntries, err := overlay.Catalog(x).List(filter)
	if err != nil {
		t.Fatalf("staged List: %v", err)
	}
	if _, err := overlay.Plan().Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, err := x.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	indexEntries, err := x.List(filter)

	if err != nil {
		t.Fatalf("index List: %v", err)
	}
	got, want := entryPaths(stagedEntries), entryPaths(indexEntries)
	if !slices.Equal(got, want) {
		t.Errorf("staged List = %v, want the index's order once applied %v", got, want)
	}
}

// entryPaths returns the path of each of entries, in order.
func entryPaths(entries []index.Entry) []string {
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		paths = append(paths, entry.Path)
	}
	return paths
}
