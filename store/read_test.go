package store_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/store"
)

// writeNode writes content to the node file at path, relative to the working tree root, creating
// its directory.
func writeNode(t *testing.T, root, path, content string) {
	t.Helper()
	absolute := filepath.Join(root, filepath.FromSlash(path))
	mkdir(t, filepath.Dir(absolute))
	if err := os.WriteFile(absolute, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

// openIssue returns the file of an open Issue titled title, with body as its body.
func openIssue(title, body string) string {
	return "---\ntitle: " + title + "\nstatus: open\ntype: task\npriority: 2\n" +
		"created: 2026-12-10T10:00:00Z\n---\n\n" + body
}

func TestIssue_IssueWithExt_ReturnsEveryField(t *testing.T) {
	root, handle := initStore(t)
	writeNode(t, root, ".capcom/issues/plan-trip.md", "---\ntitle: Plan the trip\nstatus: open\n"+
		"type: feature\npriority: 1\nlabels: [travel]\ndeps: [book-flights]\nrelated: [pack-bags]\n"+
		"aliases: [trip]\ncreated: 2026-12-10T10:00:00Z\next:\n  due: 2026-12-24\n  owner: ana\n"+
		"---\n\nPick the dates.\n")
	writeNode(t, root, ".capcom/issues/plan-trip/book-flights.md", openIssue("Book flights", ""))
	writeNode(t, root, ".capcom/issues/pack-bags.md", openIssue("Pack bags", ""))

	got, err := handle.Issue(context.Background(), "trip")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	want := store.Issue{
		ID:       "plan-trip",
		Path:     ".capcom/issues/plan-trip.md",
		Title:    "Plan the trip",
		Status:   "open",
		Category: store.CategoryTodo,
		Type:     "feature",
		Priority: 1,
		Labels:   []string{"travel"},
		Deps:     []string{"book-flights"},
		Related:  []string{"pack-bags"},
		Aliases:  []string{"trip"},
		Created:  time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC),
		Ext:      map[string]string{"due": "2026-12-24", "owner": "ana"},
		Body:     "\nPick the dates.\n",
		ETag:     got.ETag,
	}
	if got.ETag == "" {
		t.Error("ETag is empty")
	}
	if !equalIssues(got, want) {
		t.Errorf("Issue = %+v\nwant %+v", got, want)
	}

	child, err := handle.Issue(context.Background(), "book-flights")
	if err != nil {
		t.Fatalf("Issue(child): %v", err)
	}
	if child.ParentID != "plan-trip" || child.Ext != nil {
		t.Errorf("child ParentID = %q, Ext = %v; want plan-trip and nil", child.ParentID, child.Ext)
	}
}

// equalIssues reports whether two Issues hold the same values.
func equalIssues(a, b store.Issue) bool {
	return a.ID == b.ID && a.Path == b.Path && a.ParentID == b.ParentID && a.Title == b.Title &&
		a.Status == b.Status && a.Category == b.Category && a.Type == b.Type &&
		a.Priority == b.Priority && slices.Equal(a.Labels, b.Labels) && slices.Equal(a.Deps, b.Deps) &&
		slices.Equal(a.Related, b.Related) && a.Plan == b.Plan && a.IsStanding == b.IsStanding &&
		slices.Equal(a.Aliases, b.Aliases) && a.Created.Equal(b.Created) && a.Closed.Equal(b.Closed) &&
		a.Reason == b.Reason && equalExt(a.Ext, b.Ext) && a.Body == b.Body && a.ETag == b.ETag
}

func equalExt(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if other, isSet := b[key]; !isSet || other != value {
			return false
		}
	}
	return true
}

func TestNote_ByIDAndByTitle_ReturnsEveryField(t *testing.T) {
	root, handle := initStore(t)
	writeNode(t, root, ".capcom/knowledge/house-rules.md", "---\ntitle: \"House rules: how we work\"\n---\n\nRules.\n")
	writeNode(t, root, ".capcom/knowledge/house-rules/quiet-hours.md", "---\ntitle: Quiet hours\n"+
		"labels: [home]\nrefs: [README.md]\nretired: true\nsuperseded-by: [house-rules]\n"+
		"aliases: [quiet]\n---\n\nAfter ten.\n")

	got, err := handle.Note(context.Background(), "quiet")
	if err != nil {
		t.Fatalf("Note: %v", err)
	}
	if got.ID != "quiet-hours" || got.Path != ".capcom/knowledge/house-rules/quiet-hours.md" ||
		got.ParentID != "house-rules" || got.Title != "Quiet hours" ||
		!slices.Equal(got.Labels, []string{"home"}) || !slices.Equal(got.Refs, []string{"README.md"}) ||
		!got.IsRetired || !slices.Equal(got.SupersededBy, []string{"house-rules"}) ||
		!slices.Equal(got.Aliases, []string{"quiet"}) || got.Body != "\nAfter ten.\n" || got.ETag == "" {
		t.Errorf("Note = %+v", got)
	}

	byTitle, err := handle.Note(context.Background(), "House rules")
	if err != nil {
		t.Fatalf("Note(title): %v", err)
	}
	if byTitle.ID != "house-rules" {
		t.Errorf("Note(title).ID = %q, want house-rules", byTitle.ID)
	}
}

func TestIssue_HandEditAfterARead_IsSeenByTheNextRead(t *testing.T) {
	root, handle := initStore(t)
	writeNode(t, root, ".capcom/issues/water-plants.md", openIssue("Water plants", ""))
	first, err := handle.Issue(context.Background(), "water-plants")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	writeNode(t, root, ".capcom/issues/water-plants.md", openIssue("Water the plants twice", "Weekly.\n"))
	second, err := handle.Issue(context.Background(), "water-plants")
	if err != nil {
		t.Fatalf("Issue after edit: %v", err)
	}

	if second.Title != "Water the plants twice" || second.ETag == first.ETag {
		t.Errorf("after edit Title = %q, ETag %q (was %q); want the new title and etag",
			second.Title, second.ETag, first.ETag)
	}
	writeNode(t, root, ".capcom/issues/feed-cat.md", openIssue("Feed the cat", ""))
	if id, err := handle.Resolve(context.Background(), "feed-cat"); err != nil || id != "feed-cat" {
		t.Errorf("Resolve(new issue) = %q, %v; want feed-cat", id, err)
	}
}

func TestResolve_Names_ResolveAsTheCommandDoes(t *testing.T) {
	root, handle := initStore(t)
	writeNode(t, root, ".capcom/issues/paint-fence.md", openIssue("Paint the fence", ""))
	writeNode(t, root, ".capcom/issues/paint-door.md", openIssue("Paint the door", ""))
	writeNode(t, root, ".capcom/issues/mow-lawn.md",
		"---\ntitle: Mow\nstatus: open\ntype: task\naliases: [grass]\ncreated: 2026-12-10T10:00:00Z\n---\n")

	tests := []struct {
		name string
		arg  string
		want string
	}{
		{name: "exact id", arg: "paint-door", want: "paint-door"},
		{name: "alias", arg: "grass", want: "mow-lawn"},
		{name: "unique prefix", arg: "mow", want: "mow-lawn"},
		{name: "unique prefix of two words", arg: "paint-f", want: "paint-fence"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := handle.Resolve(context.Background(), test.arg)
			if err != nil || got != test.want {
				t.Errorf("Resolve(%q) = %q, %v; want %q", test.arg, got, err, test.want)
			}
		})
	}
}

func TestResolve_AmbiguousPrefix_FailsWithItsCandidates(t *testing.T) {
	root, handle := initStore(t)
	writeNode(t, root, ".capcom/issues/paint-fence.md", openIssue("Paint the fence", ""))
	writeNode(t, root, ".capcom/issues/paint-door.md", openIssue("Paint the door", ""))

	_, err := handle.Resolve(context.Background(), "paint")

	var ambiguous *store.AmbiguousError
	if !errors.As(err, &ambiguous) {
		t.Fatalf("Resolve(paint) error = %v, want an *AmbiguousError", err)
	}
	if ambiguous.Name != "paint" || !slices.Equal(ambiguous.Candidates, []string{"paint-door", "paint-fence"}) {
		t.Errorf("AmbiguousError = %+v, want paint with paint-door, paint-fence", ambiguous)
	}
	if _, err := handle.Issue(context.Background(), "paint"); !errors.As(err, &ambiguous) {
		t.Errorf("Issue(paint) error = %v, want an *AmbiguousError", err)
	}
}

func TestReads_NameNothingAnswersTo_FailWithErrNotFound(t *testing.T) {
	root, handle := initStore(t)
	writeNode(t, root, ".capcom/issues/broken.md", "---\ntitle: [unclosed\n---\n")
	ctx := context.Background()

	reads := map[string]func() error{
		"Issue":           func() error { _, err := handle.Issue(ctx, "missing"); return err },
		"Note":            func() error { _, err := handle.Note(ctx, "missing"); return err },
		"Resolve":         func() error { _, err := handle.Resolve(ctx, "missing"); return err },
		"Issue unusable":  func() error { _, err := handle.Issue(ctx, "broken"); return err },
		"Issue as a Note": func() error { _, err := handle.Note(ctx, "broken"); return err },
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			if err := read(); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("error = %v, want ErrNotFound", err)
			}
		})
	}
}

func TestIDTaken_Names_ReportWhetherAnyFileClaimsThem(t *testing.T) {
	root, handle := initStore(t)
	writeNode(t, root, ".capcom/issues-closed/old-roof.md", "---\ntitle: Fix the roof\nstatus: done\ntype: task\n"+
		"aliases: [roof-leak]\ncreated: 2026-12-01T10:00:00Z\nclosed: 2026-12-02T10:00:00Z\nreason: fixed\n---\n")
	writeNode(t, root, ".capcom/issues/open-item.md", openIssue("Open item", ""))
	writeNode(t, root, ".capcom/knowledge/garden.md", "---\ntitle: Garden\naliases: [yard]\n---\n")
	writeNode(t, root, ".capcom/issues/broken.md", "---\ntitle: [unclosed\n---\n")
	if closed, err := handle.Issue(context.Background(), "roof-leak"); err != nil ||
		closed.ID != "old-roof" || closed.Category != store.CategoryDone {
		t.Fatalf("Issue(roof-leak) = %+v, %v; want the closed old-roof", closed, err)
	}

	tests := []struct {
		id   string
		want bool
	}{
		{id: "old-roof", want: true},
		{id: "roof-leak", want: true},
		{id: "open-item", want: true},
		{id: "garden", want: true},
		{id: "yard", want: true},
		{id: "broken", want: true},
		{id: "open", want: false},
		{id: "new-id", want: false},
	}
	for _, test := range tests {
		t.Run(test.id, func(t *testing.T) {
			got, err := handle.IDTaken(context.Background(), test.id)
			if err != nil || got != test.want {
				t.Errorf("IDTaken(%q) = %v, %v; want %v", test.id, got, err, test.want)
			}
		})
	}
}

func TestValidID_Texts_CheckTheIDRules(t *testing.T) {
	tests := []struct {
		text      string
		isInvalid bool
	}{
		{text: "plan-the-trip", isInvalid: false},
		{text: "adr-0022", isInvalid: false},
		{text: "", isInvalid: true},
		{text: "Plan", isInvalid: true},
		{text: "one-two-three-four-five", isInvalid: true},
		{text: "has space", isInvalid: true},
	}
	for _, test := range tests {
		t.Run(test.text, func(t *testing.T) {
			err := store.ValidID(test.text)
			if test.isInvalid != errors.Is(err, store.ErrInvalidID) || (!test.isInvalid && err != nil) {
				t.Errorf("ValidID(%q) = %v, want invalid %v", test.text, err, test.isInvalid)
			}
		})
	}
}

func TestConfig_DefaultStore_ReturnsStatusesAndTypes(t *testing.T) {
	_, handle := initStore(t)

	got, err := handle.Config(context.Background())
	if err != nil {
		t.Fatalf("Config: %v", err)
	}

	defaults := config.Default()
	if len(got.Statuses) != len(defaults.Statuses) {
		t.Fatalf("Statuses = %+v, want %+v", got.Statuses, defaults.Statuses)
	}
	for i, status := range defaults.Statuses {
		if got.Statuses[i] != (store.Status{Name: status.Name, Category: store.Category(status.Category)}) {
			t.Errorf("Statuses[%d] = %+v, want %+v", i, got.Statuses[i], status)
		}
	}
	if !slices.Equal(got.Types, defaults.Types) {
		t.Errorf("Types = %v, want %v", got.Types, defaults.Types)
	}
}

func TestReads_ClosedHandle_FailWithErrClosed(t *testing.T) {
	_, handle := initStore(t)
	if err := handle.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if _, err := handle.Issue(context.Background(), "any"); !errors.Is(err, store.ErrClosed) {
		t.Errorf("Issue on a closed handle = %v, want ErrClosed", err)
	}
	if _, err := handle.IDTaken(context.Background(), "any"); !errors.Is(err, store.ErrClosed) {
		t.Errorf("IDTaken on a closed handle = %v, want ErrClosed", err)
	}
}
