package store_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/lock"
	istore "github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/store"
)

// logAuthor is the author git records in the write tests that name none.
const logAuthor = "git-author"

// initWriteStore creates a store as initStore does, with logAuthor as the author git records.
func initWriteStore(t *testing.T) (string, *store.Store) {
	t.Helper()
	t.Setenv("GIT_AUTHOR_NAME", logAuthor)
	return initStore(t)
}

// mustCreate creates spec through handle, failing the test when the create fails.
func mustCreate(t *testing.T, handle *store.Store, spec store.NewIssue) store.WriteResult {
	t.Helper()
	created, err := handle.Create(context.Background(), spec)
	if err != nil {
		t.Fatalf("Create(%s): %v", spec.ID, err)
	}
	return created
}

// mustRead reads the Issue ref names through handle, failing the test when the read fails.
func mustRead(t *testing.T, handle *store.Store, ref string) store.Issue {
	t.Helper()
	read, err := handle.Issue(context.Background(), ref)
	if err != nil {
		t.Fatalf("Issue(%s): %v", ref, err)
	}
	return read
}

// pointer returns a pointer to a copy of value.
func pointer[T any](value T) *T {
	return &value
}

func TestCreate_EveryField_IsWrittenAndReadBack(t *testing.T) {
	_, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "trip", Title: "Trip"})
	mustCreate(t, handle, store.NewIssue{ID: "book-flights", Title: "Book flights"})
	created := time.Date(2026, 12, 10, 9, 30, 15, 0, time.UTC)

	result := mustCreate(t, handle, store.NewIssue{
		ID:         "plan-trip",
		Parent:     "trip",
		Title:      "Plan the trip",
		Status:     "open",
		Type:       "feature",
		Priority:   pointer(1),
		Labels:     []string{"travel", "travel"},
		Plan:       "trip-plan",
		Deps:       []string{"book-flights", "book"},
		IsStanding: true,
		Ext:        map[string]string{"due": "2026-12-24"},
		Body:       "Pick the dates.",
		Created:    created.Add(400 * time.Millisecond),
	})

	got := mustRead(t, handle, "plan-trip")
	if result.ID != "plan-trip" || result.Path != ".capcom/issues/trip/plan-trip.md" ||
		result.ETag != got.ETag || result.Lock != nil {
		t.Errorf("result = %+v, want plan-trip at .capcom/issues/trip/plan-trip.md with etag %s", result, got.ETag)
	}
	want := store.Issue{
		ID:         "plan-trip",
		Path:       ".capcom/issues/trip/plan-trip.md",
		ParentID:   "trip",
		Title:      "Plan the trip",
		Status:     "open",
		Category:   store.CategoryTodo,
		Type:       "feature",
		Priority:   1,
		Labels:     []string{"travel"},
		Deps:       []string{"book-flights"},
		Plan:       "trip-plan",
		IsStanding: true,
		Created:    created,
		Ext:        map[string]string{"due": "2026-12-24"},
		Body:       "\nPick the dates.\n",
		ETag:       got.ETag,
	}
	if !equalIssues(got, want) {
		t.Errorf("Issue = %+v\nwant %+v", got, want)
	}
}

func TestCreate_NoOptionalField_TakesTheDefaults(t *testing.T) {
	_, handle := initWriteStore(t)
	before := time.Now().UTC().Truncate(time.Second)

	mustCreate(t, handle, store.NewIssue{ID: "bare", Title: "Bare"})

	got := mustRead(t, handle, "bare")
	if got.Status != "open" || got.Type != "task" || got.Priority != 2 || got.Body != "" || got.Ext != nil {
		t.Errorf("Issue = %+v, want an open task at priority 2 with no body or ext", got)
	}
	if got.Created.Before(before) || got.Created.After(time.Now().UTC()) {
		t.Errorf("Created = %v, want now", got.Created)
	}
}

func TestUpdate_CreatedIssue_AppliesEveryChange(t *testing.T) {
	_, handle := initWriteStore(t)
	created := mustCreate(t, handle, store.NewIssue{
		ID:     "tidy",
		Title:  "Tidy",
		Labels: []string{"home", "old"},
		Ext:    map[string]string{"owner": "ana", "room": "attic"},
		Body:   "Sort the boxes.",
	})

	updated, err := handle.Update(context.Background(), "tidy", store.IssueUpdate{
		IfMatch:      created.ETag,
		Title:        pointer("Tidy the attic"),
		Status:       pointer("active"),
		Type:         pointer("chore"),
		Priority:     pointer(0),
		Plan:         pointer("house-plan"),
		AddLabels:    []string{"weekend"},
		RemoveLabels: []string{"old"},
		SetExt:       map[string]string{"due": "2026-12-20", "owner": "ben"},
		UnsetExt:     []string{"room"},
		Replacements: []store.Replacement{{Old: "boxes", New: "crates"}},
		Appends:      []string{"Keep the photos."},
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	got := mustRead(t, handle, "tidy")
	if updated.ETag != got.ETag || updated.ETag == created.ETag {
		t.Errorf("Update etag = %s, want the file's new etag %s", updated.ETag, got.ETag)
	}
	wantExt := map[string]string{"due": "2026-12-20", "owner": "ben"}
	if got.Title != "Tidy the attic" || got.Status != "active" || got.Type != "chore" ||
		got.Priority != 0 || got.Plan != "house-plan" || !slices.Equal(got.Labels, []string{"home", "weekend"}) ||
		!maps.Equal(got.Ext, wantExt) || got.Body != "\nSort the crates.\n\nKeep the photos.\n" {
		t.Errorf("Issue = %+v, want every change applied", got)
	}
}

func TestUpdate_StandingMark_IsSetAndCleared(t *testing.T) {
	_, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "epic", Title: "Epic"})

	for _, isStanding := range []bool{true, false} {
		if _, err := handle.Update(context.Background(), "epic", store.IssueUpdate{IsStanding: pointer(isStanding)}); err != nil {
			t.Fatalf("Update(IsStanding %v): %v", isStanding, err)
		}
		if got := mustRead(t, handle, "epic"); got.IsStanding != isStanding {
			t.Errorf("IsStanding = %v, want %v", got.IsStanding, isStanding)
		}
	}
}

func TestUpdate_ExtUnsetToEmpty_DropsTheMap(t *testing.T) {
	root, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "note-it", Title: "Note it", Ext: map[string]string{"due": "soon"}})

	if _, err := handle.Update(context.Background(), "note-it", store.IssueUpdate{UnsetExt: []string{"due"}}); err != nil {
		t.Fatalf("Update: %v", err)
	}

	if got := mustRead(t, handle, "note-it"); got.Ext != nil {
		t.Errorf("Ext = %v, want nil", got.Ext)
	}
	file, err := os.ReadFile(filepath.Join(root, ".capcom", "issues", "note-it.md"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(file), "ext:") {
		t.Errorf("file still holds an ext key:\n%s", file)
	}
}

func TestWrites_StaleETag_FailWithAConflictAndWriteNothing(t *testing.T) {
	_, handle := initWriteStore(t)
	created := mustCreate(t, handle, store.NewIssue{ID: "race", Title: "Race"})
	if _, err := handle.Update(context.Background(), "race", store.IssueUpdate{Title: pointer("Race on")}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	current := mustRead(t, handle, "race")
	ctx := context.Background()
	stale := created.ETag

	writes := map[string]func() error{
		"Update": func() error {
			_, err := handle.Update(ctx, "race", store.IssueUpdate{IfMatch: stale, Title: pointer("Lost")})
			return err
		},
		"Claim": func() error {
			_, err := handle.Claim(ctx, "race", store.ClaimOptions{IfMatch: stale})
			return err
		},
		"CloseIssue": func() error {
			_, err := handle.CloseIssue(ctx, "race", "done", store.CloseOptions{IfMatch: stale})
			return err
		},
		"AppendLog": func() error {
			_, err := handle.AppendLog(ctx, "race", "lost", store.LogOptions{IfMatch: stale})
			return err
		},
	}
	for name, write := range writes {
		err := write()
		var conflict *store.ConflictError
		if !errors.Is(err, store.ErrConflict) || !errors.As(err, &conflict) {
			t.Errorf("%s with a stale etag = %v, want a *ConflictError matching ErrConflict", name, err)
			continue
		}
		if conflict.IfMatch != stale || conflict.ETag != current.ETag || conflict.Path != current.Path ||
			!strings.HasPrefix(err.Error(), current.Path+": ") {
			t.Errorf("%s conflict = %+v, want if-match %s and etag %s at %s", name, conflict, stale, current.ETag, current.Path)
		}
	}
	if got := mustRead(t, handle, "race"); got.ETag != current.ETag {
		t.Errorf("a refused write changed the file: etag %s, want %s", got.ETag, current.ETag)
	}
}

func TestReopen_StaleETag_FailsWithAConflict(t *testing.T) {
	_, handle := initWriteStore(t)
	created := mustCreate(t, handle, store.NewIssue{ID: "redo", Title: "Redo"})
	if _, err := handle.CloseIssue(context.Background(), "redo", "done", store.CloseOptions{}); err != nil {
		t.Fatalf("CloseIssue: %v", err)
	}

	_, err := handle.Reopen(context.Background(), "redo", "again", store.ReopenOptions{IfMatch: created.ETag})

	if !errors.Is(err, store.ErrConflict) {
		t.Errorf("Reopen with a stale etag = %v, want ErrConflict", err)
	}
}

func TestClaim_OpenIssue_MovesItToTheFirstDoingStatus(t *testing.T) {
	_, handle := initWriteStore(t)
	created := mustCreate(t, handle, store.NewIssue{ID: "start-me", Title: "Start me"})

	claimed, err := handle.Claim(context.Background(), "start", store.ClaimOptions{IfMatch: created.ETag})
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}

	got := mustRead(t, handle, "start-me")
	if got.Status != "active" || got.Category != store.CategoryDoing || claimed.ETag != got.ETag {
		t.Errorf("claimed Issue = %+v with result etag %s, want active at the file's etag", got, claimed.ETag)
	}
}

func TestCloseIssue_DependencyClosed_ListsItsDependentAsNewlyReady(t *testing.T) {
	_, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "issue-a", Title: "A"})
	mustCreate(t, handle, store.NewIssue{ID: "issue-b", Title: "B", Deps: []string{"issue-a"}})

	closed, err := handle.CloseIssue(context.Background(), "issue-a", "shipped", store.CloseOptions{})
	if err != nil {
		t.Fatalf("CloseIssue: %v", err)
	}

	if !slices.Equal(closed.NewlyReady, []string{"issue-b"}) {
		t.Errorf("NewlyReady = %v, want [issue-b]", closed.NewlyReady)
	}
	got := mustRead(t, handle, "issue-a")
	if got.Status != "done" || got.Reason != "shipped" || got.Closed.IsZero() ||
		closed.Path != got.Path || closed.ETag != got.ETag || closed.ID != "issue-a" {
		t.Errorf("closed Issue = %+v, result %+v; want done for shipped at the result's path and etag", got, closed)
	}
}

func TestCloseIssue_NothingWaitsOnIt_ReportsNoneNewlyReady(t *testing.T) {
	_, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "alone", Title: "Alone"})

	closed, err := handle.CloseIssue(context.Background(), "alone", "dropped it", store.CloseOptions{Status: "dropped"})
	if err != nil {
		t.Fatalf("CloseIssue: %v", err)
	}

	if closed.NewlyReady == nil || len(closed.NewlyReady) != 0 {
		t.Errorf("NewlyReady = %#v, want empty and not nil", closed.NewlyReady)
	}
	if got := mustRead(t, handle, "alone"); got.Category != store.CategoryDropped {
		t.Errorf("Category = %s, want dropped", got.Category)
	}
}

func TestReopen_ClosedIssue_ReopensAndLogsTheAuthor(t *testing.T) {
	_, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "flaky", Title: "Flaky"})
	if _, err := handle.CloseIssue(context.Background(), "flaky", "fixed", store.CloseOptions{}); err != nil {
		t.Fatalf("CloseIssue: %v", err)
	}

	reopened, err := handle.Reopen(context.Background(), "flaky", "came back", store.ReopenOptions{Author: "ana"})
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}

	got := mustRead(t, handle, "flaky")
	if got.Status != "open" || !got.Closed.IsZero() || got.Reason != "" || reopened.Path != got.Path {
		t.Errorf("reopened Issue = %+v, result %+v; want it open at the result's path", got, reopened)
	}
	if !strings.Contains(got.Body, " ana: reopened: came back\n") {
		t.Errorf("Body = %q, want a Log entry by ana", got.Body)
	}
}

func TestReopen_Status_ReopensWithIt(t *testing.T) {
	_, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "parked", Title: "Parked"})
	if _, err := handle.CloseIssue(context.Background(), "parked", "later", store.CloseOptions{}); err != nil {
		t.Fatalf("CloseIssue: %v", err)
	}

	if _, err := handle.Reopen(context.Background(), "parked", "now", store.ReopenOptions{Status: "active"}); err != nil {
		t.Fatalf("Reopen: %v", err)
	}

	if got := mustRead(t, handle, "parked"); got.Status != "active" {
		t.Errorf("Status = %s, want active", got.Status)
	}
}

func TestAppendLog_Author_IsRecordedOrTakenFromGit(t *testing.T) {
	_, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "diary", Title: "Diary"})

	if _, err := handle.AppendLog(context.Background(), "diary", "first", store.LogOptions{Author: "ana"}); err != nil {
		t.Fatalf("AppendLog by ana: %v", err)
	}
	logged, err := handle.AppendLog(context.Background(), "diary", "second", store.LogOptions{})
	if err != nil {
		t.Fatalf("AppendLog by git's author: %v", err)
	}

	got := mustRead(t, handle, "diary")
	today := time.Now().Format(time.DateOnly)
	for _, entry := range []string{"- " + today + " ana: first\n", "- " + today + " " + logAuthor + ": second\n"} {
		if !strings.Contains(got.Body, entry) {
			t.Errorf("Body = %q, want the entry %q", got.Body, entry)
		}
	}
	if logged.ETag != got.ETag {
		t.Errorf("AppendLog etag = %s, want %s", logged.ETag, got.ETag)
	}
}

func TestWrites_RefusedInput_FailWithTheirSentinelAndWriteNothing(t *testing.T) {
	_, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "taken", Title: "Taken"})
	mustCreate(t, handle, store.NewIssue{ID: "shut", Title: "Shut"})
	if _, err := handle.CloseIssue(context.Background(), "shut", "done", store.CloseOptions{}); err != nil {
		t.Fatalf("CloseIssue: %v", err)
	}
	ctx := context.Background()

	tests := []struct {
		name  string
		write func() error
		want  error
	}{
		{"create a taken id", func() error {
			_, err := handle.Create(ctx, store.NewIssue{ID: "taken", Title: "Again"})
			return err
		}, store.ErrExists},
		{"create an invalid id", func() error {
			_, err := handle.Create(ctx, store.NewIssue{ID: "Not An ID", Title: "Bad"})
			return err
		}, store.ErrInvalidID},
		{"create an undeclared type", func() error {
			_, err := handle.Create(ctx, store.NewIssue{ID: "typo", Title: "Typo", Type: "bogus"})
			return err
		}, store.ErrInvalidValue},
		{"create a closed Issue", func() error {
			_, err := handle.Create(ctx, store.NewIssue{ID: "born-done", Title: "Born done", Status: "done"})
			return err
		}, store.ErrRefused},
		{"create below a missing parent", func() error {
			_, err := handle.Create(ctx, store.NewIssue{ID: "orphan", Title: "Orphan", Parent: "missing"})
			return err
		}, store.ErrNotFound},
		{"update nothing", func() error {
			_, err := handle.Update(ctx, "taken", store.IssueUpdate{})
			return err
		}, store.ErrInvalidValue},
		{"update a priority out of range", func() error {
			_, err := handle.Update(ctx, "taken", store.IssueUpdate{Priority: pointer(9)})
			return err
		}, store.ErrInvalidValue},
		{"update an ext key", func() error {
			_, err := handle.Update(ctx, "taken", store.IssueUpdate{SetExt: map[string]string{"Bad Key": "x"}})
			return err
		}, store.ErrInvalidValue},
		{"update a replacement not found", func() error {
			_, err := handle.Update(ctx, "taken", store.IssueUpdate{Replacements: []store.Replacement{{Old: "absent"}}})
			return err
		}, store.ErrRefused},
		{"update a missing Issue", func() error {
			_, err := handle.Update(ctx, "missing", store.IssueUpdate{Title: pointer("x")})
			return err
		}, store.ErrNotFound},
		{"claim a closed Issue", func() error {
			_, err := handle.Claim(ctx, "shut", store.ClaimOptions{})
			return err
		}, store.ErrRefused},
		{"close with a blank reason", func() error {
			_, err := handle.CloseIssue(ctx, "taken", " ", store.CloseOptions{})
			return err
		}, store.ErrInvalidValue},
		{"close with an undeclared status", func() error {
			_, err := handle.CloseIssue(ctx, "taken", "why", store.CloseOptions{Status: "bogus"})
			return err
		}, store.ErrInvalidValue},
		{"close with an open status", func() error {
			_, err := handle.CloseIssue(ctx, "taken", "why", store.CloseOptions{Status: "open"})
			return err
		}, store.ErrRefused},
		{"close a closed Issue", func() error {
			_, err := handle.CloseIssue(ctx, "shut", "again", store.CloseOptions{})
			return err
		}, store.ErrRefused},
		{"reopen an open Issue", func() error {
			_, err := handle.Reopen(ctx, "taken", "why", store.ReopenOptions{})
			return err
		}, store.ErrRefused},
		{"reopen with an undeclared status", func() error {
			_, err := handle.Reopen(ctx, "shut", "why", store.ReopenOptions{Status: "bogus"})
			return err
		}, store.ErrInvalidValue},
		{"reopen with a blank reason", func() error {
			_, err := handle.Reopen(ctx, "shut", "", store.ReopenOptions{})
			return err
		}, store.ErrInvalidValue},
		{"log a blank text", func() error {
			_, err := handle.AppendLog(ctx, "taken", "\n", store.LogOptions{})
			return err
		}, store.ErrInvalidValue},
		{"log an author with a colon", func() error {
			_, err := handle.AppendLog(ctx, "taken", "text", store.LogOptions{Author: "a: b"})
			return err
		}, store.ErrInvalidValue},
	}
	before := mustRead(t, handle, "taken")
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.write(); !errors.Is(err, test.want) {
				t.Errorf("err = %v, want %v", err, test.want)
			}
		})
	}
	if after := mustRead(t, handle, "taken"); after.ETag != before.ETag {
		t.Errorf("a refused write changed taken: etag %s, want %s", after.ETag, before.ETag)
	}
}

func TestWrites_ExtOnAFormat7Store_FailWithAFormatError(t *testing.T) {
	root, handle := initWriteStore(t)
	format := config.FormatExt - 1
	writeConfig(t, root, "format: "+strconv.Itoa(format)+"\n")
	mustCreate(t, handle, store.NewIssue{ID: "plain", Title: "Plain"})

	_, createErr := handle.Create(context.Background(), store.NewIssue{
		ID: "tagged", Title: "Tagged", Ext: map[string]string{"due": "soon"},
	})
	_, updateErr := handle.Update(context.Background(), "plain", store.IssueUpdate{SetExt: map[string]string{"due": "soon"}})

	for name, err := range map[string]error{"Create": createErr, "Update": updateErr} {
		var refusal *store.FormatError
		if !errors.As(err, &refusal) {
			t.Errorf("%s with ext = %v, want a *FormatError", name, err)
			continue
		}
		if refusal.Key != "ext" || refusal.Needed != config.FormatExt || refusal.Declared != format ||
			!strings.Contains(err.Error(), "capcom upgrade") {
			t.Errorf("%s refusal = %+v (%v), want ext needing format %d over %d, naming capcom upgrade",
				name, refusal, err, config.FormatExt, format)
		}
	}
	if taken, err := handle.IDTaken(context.Background(), "tagged"); err != nil || taken {
		t.Errorf("IDTaken(tagged) = %v, %v; want false: nothing written", taken, err)
	}
}

func TestFormatError_Fields_RenderTheFileKeyAndUpgrade(t *testing.T) {
	refusal := &store.FormatError{Path: ".capcom/issues/a.md", Key: "ext", Needed: 8, Declared: 7}

	want := ".capcom/issues/a.md: ext needs store format 8, but the store declares format 7; " +
		"ask the user before raising it for everyone: capcom upgrade --format 8"
	if got := refusal.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// holdLock takes root's Tree lock for another session whose purpose is the Issue id purpose, with
// no holder process.
func holdLock(t *testing.T, root, purpose string) {
	t.Helper()
	opened, err := istore.Open(root)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	claim := lock.Claim{Purpose: purpose, Holder: "other-session", Process: nil}
	if _, _, err := lock.ForWorktree(opened).Acquire(claim, "", false); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
}

func TestWrites_LockHeldElsewhere_WarnOnlyWithLockCheck(t *testing.T) {
	root, unchecked := initWriteStore(t)
	checked, err := store.Open(context.Background(), root, store.WithLockCheck())
	if err != nil {
		t.Fatalf("Open WithLockCheck: %v", err)
	}
	t.Cleanup(func() { closeIfOpen(t, checked) })
	mustCreate(t, unchecked, store.NewIssue{ID: "other", Title: "Other"})
	mustCreate(t, unchecked, store.NewIssue{ID: "mine", Title: "Mine"})
	holdLock(t, root, "other")
	ctx := context.Background()

	silent, err := unchecked.AppendLog(ctx, "mine", "unchecked", store.LogOptions{})
	if err != nil || silent.Lock != nil {
		t.Errorf("AppendLog without the lock check = %+v, %v; want no warning", silent, err)
	}
	warned, err := checked.AppendLog(ctx, "mine", "checked", store.LogOptions{})
	if err != nil {
		t.Fatalf("AppendLog with the lock check: %v", err)
	}
	warning := warned.Lock
	if warning == nil || warning.Holder != "other-session" || warning.Purpose != "other" ||
		warning.IsStale || warning.Err != nil || warning.RecordPath == "" {
		t.Errorf("Lock = %+v, want other-session's live lock for other", warning)
	}
	purpose, err := checked.AppendLog(ctx, "other", "the purpose", store.LogOptions{})
	if err != nil || purpose.Lock != nil {
		t.Errorf("AppendLog of the lock's purpose = %+v, %v; want no warning", purpose, err)
	}
}

func TestWrites_LockFree_CarryNoWarning(t *testing.T) {
	root, _ := initWriteStore(t)
	checked, err := store.Open(context.Background(), root, store.WithLockCheck())
	if err != nil {
		t.Fatalf("Open WithLockCheck: %v", err)
	}
	t.Cleanup(func() { closeIfOpen(t, checked) })

	created, err := checked.Create(context.Background(), store.NewIssue{ID: "free", Title: "Free"})

	if err != nil || created.Lock != nil {
		t.Errorf("Create on a free lock = %+v, %v; want no warning", created, err)
	}
}

func TestWrites_ClosedHandle_FailWithErrClosed(t *testing.T) {
	_, handle := initWriteStore(t)
	if err := handle.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if _, err := handle.Create(context.Background(), store.NewIssue{ID: "late", Title: "Late"}); !errors.Is(err, store.ErrClosed) {
		t.Errorf("Create on a closed handle = %v, want ErrClosed", err)
	}
}
