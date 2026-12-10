package ops

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/reflist"
	"github.com/airiclenz/capcom/internal/store"
)

// createdAt is the created time the create tests give.
var createdAt = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

// newIssueFileExists reports whether the issue file of id exists at the top of o's issue tree.
func newIssueFileExists(t *testing.T, o *Ops, id string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(o.store.IssuesDir(), id+".md"))
	return err == nil
}

func TestCreateIssue_OnlyTheTitle_TakesTheDefaultsAndTheGivenCreatedTime(t *testing.T) {
	o, s := newOps(t, config.Default(), nil)

	created, err := o.CreateIssue(NewIssue{ID: "cache-warmup", Title: "Warm the cache", Created: createdAt})

	if err != nil {
		t.Fatalf("CreateIssue: %v", err)
	}
	content := readIssue(t, s, "cache-warmup")
	for _, line := range []string{
		"\nstatus: open\n", "\ntype: task\n", "\npriority: 2\n", "\ncreated: 2001-02-03T04:05:06Z\n",
	} {
		if !strings.Contains(content, line) {
			t.Errorf("file lacks %q:\n%s", line, content)
		}
	}
	if created.ID != "cache-warmup" || created.Path != ".capcom/issues/cache-warmup.md" || created.ETag == "" {
		t.Errorf("written = %+v, want the new file with its etag", created.Written)
	}
	if !created.IsBodyEmpty || created.MissingPlan != "" {
		t.Errorf("IsBodyEmpty = %v, MissingPlan = %q, want true and none", created.IsBodyEmpty, created.MissingPlan)
	}
}

func TestCreateIssue_NoTaskType_DefaultsToTheFirstDeclaredType(t *testing.T) {
	cfg := config.Default()
	cfg.Types = []string{"story", "bug"}
	o, s := newOps(t, cfg, nil)

	_, err := o.CreateIssue(NewIssue{ID: "cache-warmup", Title: "Warm the cache", Created: createdAt})

	if err != nil {
		t.Fatalf("CreateIssue: %v", err)
	}
	if content := readIssue(t, s, "cache-warmup"); !strings.Contains(content, "\ntype: story\n") {
		t.Errorf("file lacks type story:\n%s", content)
	}
}

func TestCreateIssue_FullSpec_WritesEveryFieldAndBuildsTheBody(t *testing.T) {
	o, s := newOps(t, config.Default(), map[string]string{"db-schema": issueText("Design the schema", "open")})
	priority := issue.MinPriority

	created, err := o.CreateIssue(NewIssue{
		ID:         "cache-warmup",
		Title:      "Warm the cache",
		Status:     "active",
		Type:       "bug",
		Priority:   &priority,
		Labels:     []string{"perf", "perf"},
		Plan:       "warmup-plan",
		Deps:       []string{"db-sch", "", "db-schema"},
		Body:       func() (string, error) { return "Deploys start cold.", nil },
		Why:        "The first request times out.",
		Acceptance: []string{"Warm after deploy", ""},
		Created:    createdAt,
	})

	if err != nil {
		t.Fatalf("CreateIssue: %v", err)
	}
	content := readIssue(t, s, "cache-warmup")
	for _, part := range []string{
		"\nstatus: active\n", "\ntype: bug\n", "\npriority: 0\n", "\nlabels: [perf]\n",
		"\nplan: warmup-plan\n", "\ndeps: [db-schema]\n",
		"\nDeploys start cold.\n\n## Why\n\nThe first request times out.\n\n## Acceptance\n\n- Warm after deploy\n",
	} {
		if !strings.Contains(content, part) {
			t.Errorf("file lacks %q:\n%s", part, content)
		}
	}
	if created.IsBodyEmpty || !strings.Contains(created.MissingPlan, `"warmup-plan"`) {
		t.Errorf("IsBodyEmpty = %v, MissingPlan = %q, want false and the plan's message",
			created.IsBodyEmpty, created.MissingPlan)
	}
}

func TestCreateIssue_ValueNotAccepted_IsAValueErrorAndWritesNothing(t *testing.T) {
	cfg := config.Default()
	outOfRange := issue.MaxPriority + 1
	tests := []struct {
		name      string
		spec      NewIssue
		wantField string
		wantErr   error
		wantValid []string
	}{
		{
			name:      "undeclared type",
			spec:      NewIssue{Type: "epic"},
			wantField: FieldType,
			wantErr:   ErrUndeclaredType,
			wantValid: cfg.Types,
		},
		{
			name:      "undeclared status",
			spec:      NewIssue{Status: "blocked"},
			wantField: FieldStatus,
			wantErr:   ErrUndeclaredStatus,
			wantValid: []string{"open (todo)", "active (doing)", "parked (waiting)", "done (done)", "dropped (dropped)"},
		},
		{
			name:      "priority out of range",
			spec:      NewIssue{Priority: &outOfRange},
			wantField: FieldPriority,
			wantErr:   ErrPriorityRange,
			wantValid: []string{"0", "1", "2", "3", "4"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			o, _ := newOps(t, cfg, nil)
			test.spec.ID, test.spec.Title = "cache-warmup", "Warm the cache"

			_, err := o.CreateIssue(test.spec)

			var refusal *ValueError
			if !errors.As(err, &refusal) || refusal.Field != test.wantField || !errors.Is(err, test.wantErr) {
				t.Fatalf("err = %v, want a *ValueError of %s", err, test.wantField)
			}
			if !slices.Equal(refusal.Valid, test.wantValid) {
				t.Errorf("Valid = %q, want %q", refusal.Valid, test.wantValid)
			}
			if newIssueFileExists(t, o, "cache-warmup") {
				t.Error("the issue file was written")
			}
		})
	}
}

func TestCreateIssue_ClosedStatus_IsAnUnwrappedStatusErrorBeforeTheBodyIsRead(t *testing.T) {
	o, _ := newOps(t, config.Default(), nil)
	isBodyRead := false

	_, err := o.CreateIssue(NewIssue{
		ID:     "cache-warmup",
		Title:  "Warm the cache",
		Status: "done",
		Body:   func() (string, error) { isBodyRead = true; return "", nil },
	})

	var refusal *issue.StatusError
	if !errors.As(err, &refusal) || !errors.Is(err, ErrCreatedClosed) || refusal.Category != config.CategoryDone {
		t.Fatalf("err = %v, want an *issue.StatusError wrapping ErrCreatedClosed", err)
	}
	var change *ChangeError
	if errors.As(err, &change) {
		t.Errorf("err = %v, want no *ChangeError", err)
	}
	if isBodyRead || newIssueFileExists(t, o, "cache-warmup") {
		t.Errorf("body read = %v or the issue file was written", isBodyRead)
	}
}

func TestCreateIssue_StandingInTheDoingCategory_IsAnUnwrappedStatusError(t *testing.T) {
	o, _ := newOps(t, config.Default(), nil)

	_, err := o.CreateIssue(NewIssue{ID: "auth-work", Title: "Group the auth work", Status: "active", IsStanding: true})

	var change *ChangeError
	if !errors.Is(err, issue.ErrStandingNotOpen) || errors.As(err, &change) {
		t.Errorf("err = %v, want an unwrapped refusal wrapping ErrStandingNotOpen", err)
	}
}

func TestCreateIssue_DepNamingNoIssue_IsANotFoundRefusalAndWritesNothing(t *testing.T) {
	tests := []struct {
		name string
		dep  string
	}{
		{name: "unknown dep", dep: "no-such-issue"},
		{name: "self dep", dep: "cache-warmup"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			o, _ := newOps(t, config.Default(), nil)

			_, err := o.CreateIssue(NewIssue{ID: "cache-warmup", Title: "Warm the cache", Deps: []string{test.dep}})

			var refusal *reflist.Refusal
			if !errors.As(err, &refusal) || refusal.Reason != reflist.ReasonNotFound || refusal.Holder != "" {
				t.Errorf("err = %v, want a *reflist.Refusal of reason NotFound with no holder", err)
			}
			if newIssueFileExists(t, o, "cache-warmup") {
				t.Error("the issue file was written")
			}
		})
	}
}

func TestCreateIssue_Ext_WritesTheMapSorted(t *testing.T) {
	o, s := newOps(t, config.Default(), nil)
	ext := map[string]string{"start": "2026-12-20", "due": "2026-12-24"}

	_, err := o.CreateIssue(NewIssue{ID: "pay-invoice", Title: "Pay the invoice", Ext: ext, Created: createdAt})

	if err != nil {
		t.Fatalf("CreateIssue: %v", err)
	}
	if after := readIssue(t, s, "pay-invoice"); !strings.Contains(after, "ext:\n  due: 2026-12-24\n  start: 2026-12-20\n") {
		t.Errorf("file =\n%s\nwant the ext map written sorted", after)
	}
}

func TestCreateIssue_ExtKeyNotAccepted_IsAValueErrorAndWritesNothing(t *testing.T) {
	o, _ := newOps(t, config.Default(), nil)

	_, err := o.CreateIssue(NewIssue{ID: "pay-invoice", Title: "Pay", Ext: map[string]string{"Due": "x"}, Created: createdAt})

	var refusal *ValueError
	if !errors.As(err, &refusal) || refusal.Field != FieldExt || refusal.Value != "Due" || !errors.Is(err, ErrExtKey) {
		t.Errorf("err = %v, want the *ValueError of ext key Due", err)
	}
	if newIssueFileExists(t, o, "pay-invoice") {
		t.Error("the issue file was written")
	}
}

// listingFS is the disk, counting the directories listed through it.
type listingFS struct {
	nodefile.FS
	listed *atomic.Int64
}

// ReadDir counts dir as listed and lists it on the disk.
func (f listingFS) ReadDir(dir string) ([]fs.DirEntry, error) {
	f.listed.Add(1)
	return f.FS.ReadDir(dir)
}

// treeOnlyCatalog is a Catalog that does not report who holds a name, so a create through it
// loads the tree.
type treeOnlyCatalog struct {
	Catalog
}

// createPaths returns the Ops over s with a freshly refreshed index, reading and writing through a
// listingFS counting on listed, and an Ops over the same store and index whose create loads the
// tree.
func createPaths(t *testing.T, s *store.Store, listed *atomic.Int64) (*Ops, *Ops) {
	t.Helper()
	indexed := reindexedOps(t, s)
	indexed.fsys = listingFS{FS: nodefile.Disk{}, listed: listed}
	loading := New(s, treeOnlyCatalog{Catalog: indexed.catalog})
	return indexed, loading
}

// createRefusalCase is a create refused alike through the index and through the tree load: setup
// writes the store's issue files, and the create of id below parent is refused.
type createRefusalCase struct {
	name   string
	setup  func(t *testing.T, s *store.Store)
	id     string
	parent string
}

// assertRefusedAlike creates test's issue through indexed and through loading, failing unless
// both refuse with the same message and neither writes a file. It returns the index path's error.
func assertRefusedAlike(t *testing.T, test createRefusalCase, indexed *Ops, loading *Ops) error {
	t.Helper()
	spec := NewIssue{ID: test.id, Parent: test.parent, Title: "New", Created: createdAt}
	before := issueFiles(t, indexed.store)
	_, loadErr := loading.CreateIssue(spec)

	_, err := indexed.CreateIssue(spec)

	if err == nil || loadErr == nil || err.Error() != loadErr.Error() {
		t.Errorf("CreateIssue error = %v; want the tree load's %v", err, loadErr)
	}
	if after := issueFiles(t, indexed.store); !slices.Equal(after, before) {
		t.Errorf("issue files = %v, want them unchanged: %v", after, before)
	}
	return err
}

// issueFiles returns every file below the issues directory of s, in walk order.
func issueFiles(t *testing.T, s *store.Store) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(s.IssuesDir(), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatalf("WalkDir: %v", err)
	}
	return files
}

func TestCreateIssue_CleanStore_RefusesAsTheTreeLoadDoesListingNoDirectory(t *testing.T) {
	tests := []createRefusalCase{
		{
			name: "id held by an issue",
			setup: func(t *testing.T, s *store.Store) {
				writeIssueFile(t, s.IssuesDir(), "parser-fix.md", issueText("Fix", "open"))
			},
			id: "parser-fix",
		},
		{
			name: "id held as an alias",
			setup: func(t *testing.T, s *store.Store) {
				writeIssueFile(t, s.IssuesDir(), "schema.md", schemaWithAlias)
			},
			id: "schema-v1",
		},
		{
			name: "parent's children path a regular file",
			setup: func(t *testing.T, s *store.Store) {
				writeIssueFile(t, s.IssuesDir(), "parser-epic.md", issueText("Epic", "open"))
				writeIssueFile(t, s.IssuesDir(), "parser-epic", "x\n")
			},
			id:     "parser-fix",
			parent: "parser-epic",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, s := newOps(t, config.Default(), nil)
			test.setup(t, s)
			var listed atomic.Int64
			indexed, loading := createPaths(t, s, &listed)

			assertRefusedAlike(t, test, indexed, loading)

			if listed.Load() != 0 {
				t.Errorf("%d directories listed, want none on a clean store", listed.Load())
			}
		})
	}
}

func TestCreateIssue_CleanStore_WritesBelowTheParentListingNoDirectory(t *testing.T) {
	_, s := newOps(t, config.Default(), nil)
	writeIssueFile(t, s.IssuesDir(), "schema.md", schemaWithAlias)
	var listed atomic.Int64
	indexed, _ := createPaths(t, s, &listed)
	spec := NewIssue{ID: "parser-fix", Parent: "schema-v1", Title: "Fix", Created: createdAt}

	created, err := indexed.CreateIssue(spec)

	if err != nil || created.Path != ".capcom/issues/schema/parser-fix.md" || created.Problems != nil {
		t.Fatalf("CreateIssue = %+v, %v; want the new file below schema and no problem", created, err)
	}
	if listed.Load() != 0 {
		t.Errorf("%d directories listed, want none on a clean store", listed.Load())
	}
}

func TestCreateIssue_StoreWithAProblem_LoadsTheTreeAndRefusesAsToday(t *testing.T) {
	tests := []struct {
		createRefusalCase
		want string
	}{
		{
			createRefusalCase: createRefusalCase{
				name: "below an orphan directory",
				setup: func(t *testing.T, s *store.Store) {
					writeIssueFile(t, s.IssuesDir(), "stray-dir/parser-fix.md", issueText("Fix", "open"))
				},
				id: "parser-fix",
			},
			want: "inside the orphan directory",
		},
		{
			createRefusalCase: createRefusalCase{
				name: "by a repeated-id file",
				setup: func(t *testing.T, s *store.Store) {
					writeIssueFile(t, s.IssuesDir(), "parser-fix.md", issueText("Fix", "open"))
					writeIssueFile(t, s.IssuesDir(), "epic.md", issueText("Epic", "open"))
					writeIssueFile(t, s.IssuesDir(), "epic/parser-fix.md", issueText("Fix again", "open"))
				},
				id: "parser-fix",
			},
			want: "left out for the duplicate id",
		},
		{
			createRefusalCase: createRefusalCase{
				name: "by an unparsed alias",
				setup: func(t *testing.T, s *store.Store) {
					unparsed := strings.Replace(schemaWithAlias, "---\n", "---\nbogus: value\n", 1)
					writeIssueFile(t, s.IssuesDir(), "schema.md", unparsed)
				},
				id: "schema-v1",
			},
			want: "whose file does not parse",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, s := newOps(t, config.Default(), nil)
			test.setup(t, s)
			var listed atomic.Int64
			indexed, loading := createPaths(t, s, &listed)

			err := assertRefusedAlike(t, test.createRefusalCase, indexed, loading)

			var refusal *nodestore.ExistsError
			if !errors.As(err, &refusal) || !strings.Contains(refusal.Message, test.want) {
				t.Errorf("CreateIssue error = %v, want an *ExistsError saying %q", err, test.want)
			}
			if listed.Load() == 0 {
				t.Error("no directory listed, want the tree loaded on a store with a problem")
			}
		})
	}
}
