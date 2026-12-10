package store_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/airiclenz/capcom/internal/agents"
	istore "github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/store"
)

// mustAddNote adds spec through handle, failing the test when the add fails.
func mustAddNote(t *testing.T, handle *store.Store, spec store.NewNote) store.NoteWriteResult {
	t.Helper()
	added, err := handle.AddNote(context.Background(), spec)
	if err != nil {
		t.Fatalf("AddNote(%s): %v", spec.ID, err)
	}
	return added
}

// mustReadNote reads the Note ref names through handle, failing the test when the read fails.
func mustReadNote(t *testing.T, handle *store.Store, ref string) store.Note {
	t.Helper()
	read, err := handle.Note(context.Background(), ref)
	if err != nil {
		t.Fatalf("Note(%s): %v", ref, err)
	}
	return read
}

// addNotes adds one Note per id through handle, each titled by its id, at the top of the tree.
func addNotes(t *testing.T, handle *store.Store, ids ...string) {
	t.Helper()
	for _, id := range ids {
		mustAddNote(t, handle, store.NewNote{ID: id, Title: id})
	}
}

func TestAddNote_EveryField_IsWrittenAndReadBack(t *testing.T) {
	root, handle := initWriteStore(t)
	writeNode(t, root, "main.go", "package main\n")
	addNotes(t, handle, "house-rules")

	added := mustAddNote(t, handle, store.NewNote{
		ID:     "error-handling",
		Parent: "house",
		Title:  "Error handling",
		Labels: []string{"go", "go", "errors"},
		Refs:   []string{"main.go#main"},
		Body:   "Wrap every error.",
	})

	got := mustReadNote(t, handle, "error-handling")
	if got.ParentID != "house-rules" || got.Title != "Error handling" ||
		!slices.Equal(got.Labels, []string{"go", "errors"}) || !slices.Equal(got.Refs, []string{"main.go#main"}) {
		t.Errorf("Note = %+v, want every field as given", got)
	}
	if got.Body != "\nWrap every error.\n" {
		t.Errorf("Body = %q, want the body after a blank line", got.Body)
	}
	wantPath := ".capcom/knowledge/house-rules/error-handling.md"
	if added.ID != "error-handling" || added.Path != wantPath || added.ETag != got.ETag {
		t.Errorf("AddNote = %+v, want error-handling at %s with etag %s", added, wantPath, got.ETag)
	}
	if added.UnresolvedRefs != nil || added.Lock != nil {
		t.Errorf("AddNote = %+v, want no unresolved refs and no lock warning", added)
	}
}

func TestAddNote_RefNotInTheTree_LandsWithAWarning(t *testing.T) {
	_, handle := initWriteStore(t)

	added := mustAddNote(t, handle, store.NewNote{ID: "gone", Title: "Gone", Refs: []string{"missing.go"}})

	if len(added.UnresolvedRefs) != 1 || added.UnresolvedRefs[0].Ref != "missing.go" ||
		added.UnresolvedRefs[0].Message == "" {
		t.Errorf("UnresolvedRefs = %+v, want missing.go with why", added.UnresolvedRefs)
	}
	mustReadNote(t, handle, "gone")
}

func TestAddNote_RefusedSpecs_FailAndWriteNothing(t *testing.T) {
	_, handle := initWriteStore(t)
	addNotes(t, handle, "taken")

	tests := []struct {
		name string
		spec store.NewNote
		want error
	}{
		{"note id taken", store.NewNote{ID: "taken", Title: "Again"}, store.ErrExists},
		{"invalid id", store.NewNote{ID: "Not An Id", Title: "Bad"}, store.ErrInvalidID},
		{"ref escapes", store.NewNote{ID: "escapes", Title: "Out", Refs: []string{"../outside.go"}}, store.ErrInvalidValue},
		{"ref in git dir", store.NewNote{ID: "git-dir", Title: "In", Refs: []string{".git/config"}}, store.ErrInvalidValue},
		{"no parent", store.NewNote{ID: "orphan", Title: "Orphan", Parent: "nothing-here"}, store.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := handle.AddNote(context.Background(), tt.spec)

			if !errors.Is(err, tt.want) {
				t.Fatalf("AddNote = %v, want %v", err, tt.want)
			}
		})
	}
	if _, err := handle.Note(context.Background(), "escapes"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Note(escapes) = %v, want ErrNotFound: a refused add writes nothing", err)
	}
}

func TestAddNote_TopLevelNote_LeavesASeededAgentsGuideAsItIs(t *testing.T) {
	root, handle := initWriteStore(t)
	addNotes(t, handle, "first-note")
	opened, err := istore.Open(root)
	if err != nil {
		t.Fatalf("open the store: %v", err)
	}
	shape := agents.ShapeOf(opened)
	if _, err := agents.Sync(root, "AGENTS.md", opened.KnowledgeDir(), shape, agents.ModeWrite); err != nil {
		t.Fatalf("seed AGENTS.md: %v", err)
	}
	guide := filepath.Join(root, "AGENTS.md")
	seeded, err := os.ReadFile(guide)
	if err != nil {
		t.Fatalf("read AGENTS.md: %v", err)
	}

	mustAddNote(t, handle, store.NewNote{ID: "second-note", Title: "Second note"})

	after, err := os.ReadFile(guide)
	if err != nil {
		t.Fatalf("read AGENTS.md: %v", err)
	}
	if !bytes.Equal(after, seeded) {
		t.Errorf("AGENTS.md changed:\n%s\nwant it as seeded:\n%s", after, seeded)
	}
	status, err := agents.Sync(root, "AGENTS.md", opened.KnowledgeDir(), shape, agents.ModeInspect)
	if err != nil || status.State != agents.StateStale {
		t.Errorf("block after the add = %+v, %v; want stale, so a refresh would have rewritten it", status, err)
	}
}

func TestUpdateNote_EveryChange_IsWrittenAndReadBack(t *testing.T) {
	root, handle := initWriteStore(t)
	writeNode(t, root, "a.go", "package a\n")
	writeNode(t, root, "b.go", "package b\n")
	added := mustAddNote(t, handle, store.NewNote{
		ID:     "style",
		Title:  "Style",
		Labels: []string{"old"},
		Refs:   []string{"a.go"},
		Body:   "Keep it short.",
	})
	addNotes(t, handle, "style-v2")

	written, err := handle.UpdateNote(context.Background(), "style", store.NoteUpdate{
		IfMatch:         added.ETag,
		Title:           pointer("House style"),
		AddLabels:       []string{"new"},
		RemoveLabels:    []string{"old"},
		AddRefs:         []string{"b.go"},
		RemoveRefs:      []string{"a.go"},
		AddSupersededBy: []string{"style-v2"},
		Replacements:    []store.Replacement{{Old: "short", New: "brief"}},
		Appends:         []string{"Say it once."},
	})

	if err != nil {
		t.Fatalf("UpdateNote: %v", err)
	}
	got := mustReadNote(t, handle, "style")
	if got.Title != "House style" || !slices.Equal(got.Labels, []string{"new"}) ||
		!slices.Equal(got.Refs, []string{"b.go"}) || !slices.Equal(got.SupersededBy, []string{"style-v2"}) {
		t.Errorf("Note = %+v, want every change applied", got)
	}
	if got.Body != "\nKeep it brief.\n\nSay it once.\n" {
		t.Errorf("Body = %q, want the replacement and the append", got.Body)
	}
	if written.ID != "style" || written.ETag != got.ETag || written.UnresolvedRefs != nil {
		t.Errorf("UpdateNote = %+v, want style with etag %s and no unresolved refs", written, got.ETag)
	}
}

func TestUpdateNote_RetireThenUnretire_SetsAndClearsTheMark(t *testing.T) {
	_, handle := initWriteStore(t)
	addNotes(t, handle, "old-way")

	if _, err := handle.UpdateNote(context.Background(), "old-way", store.NoteUpdate{IsRetired: pointer(true)}); err != nil {
		t.Fatalf("retire: %v", err)
	}
	if got := mustReadNote(t, handle, "old-way"); !got.IsRetired {
		t.Errorf("after retire: IsRetired = false, want true")
	}
	if _, err := handle.UpdateNote(context.Background(), "old-way", store.NoteUpdate{IsRetired: pointer(false)}); err != nil {
		t.Fatalf("unretire: %v", err)
	}
	if got := mustReadNote(t, handle, "old-way"); got.IsRetired {
		t.Errorf("after unretire: IsRetired = true, want false")
	}
}

func TestUpdateNote_Body_ReplacesTheWholeBody(t *testing.T) {
	_, handle := initWriteStore(t)
	mustAddNote(t, handle, store.NewNote{ID: "scratch", Title: "Scratch", Body: "First draft."})

	if _, err := handle.UpdateNote(context.Background(), "scratch", store.NoteUpdate{Body: pointer("Final text.")}); err != nil {
		t.Fatalf("UpdateNote: %v", err)
	}

	if got := mustReadNote(t, handle, "scratch"); got.Body != "\nFinal text.\n" {
		t.Errorf("Body = %q, want the new body", got.Body)
	}
}

func TestUpdateNote_Refused_FailsAndWritesNothing(t *testing.T) {
	_, handle := initWriteStore(t)
	added := mustAddNote(t, handle, store.NewNote{ID: "fixed", Title: "Fixed", Body: "Text."})
	if _, err := handle.UpdateNote(context.Background(), "fixed", store.NoteUpdate{Title: pointer("Moved on")}); err != nil {
		t.Fatalf("UpdateNote: %v", err)
	}
	current := mustReadNote(t, handle, "fixed")

	tests := []struct {
		name   string
		ref    string
		change store.NoteUpdate
		want   error
	}{
		{"no change", "fixed", store.NoteUpdate{}, store.ErrInvalidValue},
		{"stale etag", "fixed", store.NoteUpdate{IfMatch: added.ETag, Title: pointer("Late")}, store.ErrConflict},
		{"ref escapes", "fixed", store.NoteUpdate{AddRefs: []string{"/abs.go"}}, store.ErrInvalidValue},
		{"ref in git dir", "fixed", store.NoteUpdate{AddRefs: []string{".git/HEAD"}}, store.ErrInvalidValue},
		{"replacement missing", "fixed", store.NoteUpdate{Replacements: []store.Replacement{{Old: "absent", New: "x"}}}, store.ErrRefused},
		{"superseded by itself", "fixed", store.NoteUpdate{AddSupersededBy: []string{"fixed"}}, store.ErrRefused},
		{"successor not found", "fixed", store.NoteUpdate{AddSupersededBy: []string{"nothing-here"}}, store.ErrNotFound},
		{"note not found", "nothing-here", store.NoteUpdate{Title: pointer("X")}, store.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := handle.UpdateNote(context.Background(), tt.ref, tt.change)

			if !errors.Is(err, tt.want) {
				t.Fatalf("UpdateNote = %v, want %v", err, tt.want)
			}
		})
	}
	if got := mustReadNote(t, handle, "fixed"); got.ETag != current.ETag {
		t.Errorf("etag = %s, want %s: a refused update writes nothing", got.ETag, current.ETag)
	}
}

func TestUpdateNote_SupersededByItself_FailsWithARefusalError(t *testing.T) {
	_, handle := initWriteStore(t)
	addNotes(t, handle, "loop")

	_, err := handle.UpdateNote(context.Background(), "loop", store.NoteUpdate{AddSupersededBy: []string{"loop"}})

	var refusal *store.RefusalError
	if !errors.As(err, &refusal) {
		t.Fatalf("UpdateNote = %v, want a *RefusalError", err)
	}
	if refusal.Reason != store.RefusalSelf || refusal.Holder != "loop" {
		t.Errorf("refusal = %+v, want RefusalSelf held by loop", refusal)
	}
}

func TestMoveNote_Rename_KeepsTheOldIDResolvable(t *testing.T) {
	_, handle := initWriteStore(t)
	addNotes(t, handle, "draft-name", "successor")
	if _, err := handle.UpdateNote(
		context.Background(),
		"successor",
		store.NoteUpdate{AddSupersededBy: []string{"draft-name"}},
	); err != nil {
		t.Fatalf("UpdateNote: %v", err)
	}

	moved, err := handle.MoveNote(context.Background(), "draft-name", store.Destination{ID: "final-name"}, store.MoveOptions{})

	if err != nil {
		t.Fatalf("MoveNote: %v", err)
	}
	if moved.ID != "final-name" || moved.OldID != "draft-name" ||
		moved.Path != ".capcom/knowledge/final-name.md" || moved.OldPath != ".capcom/knowledge/draft-name.md" {
		t.Errorf("MoveNote = %+v, want draft-name renamed to final-name", moved)
	}
	got := mustReadNote(t, handle, "draft-name")
	if got.ID != "final-name" || !slices.Contains(got.Aliases, "draft-name") || got.ETag != moved.ETag {
		t.Errorf("Note(draft-name) = %+v, want final-name with its old id as an alias", got)
	}
	if successor := mustReadNote(t, handle, "successor"); !slices.Equal(successor.SupersededBy, []string{"final-name"}) {
		t.Errorf("successor SupersededBy = %v, want [final-name]", successor.SupersededBy)
	}
}

func TestMoveNote_Reparent_MovesItBelowTheParent(t *testing.T) {
	_, handle := initWriteStore(t)
	addNotes(t, handle, "testing", "fixtures")

	moved, err := handle.MoveNote(
		context.Background(),
		"fixtures",
		store.Destination{Parent: "testing", IsReparented: true},
		store.MoveOptions{},
	)

	if err != nil {
		t.Fatalf("MoveNote: %v", err)
	}
	got := mustReadNote(t, handle, "fixtures")
	if got.ParentID != "testing" || moved.Path != ".capcom/knowledge/testing/fixtures.md" {
		t.Errorf("after MoveNote: parent %q, result %+v; want it below testing", got.ParentID, moved)
	}
}

func TestMoveNote_Refused_FailsAndMovesNothing(t *testing.T) {
	_, handle := initWriteStore(t)
	addNotes(t, handle, "stays", "other")
	stays := mustReadNote(t, handle, "stays")

	tests := []struct {
		name    string
		to      store.Destination
		options store.MoveOptions
		want    error
	}{
		{"nothing to move", store.Destination{}, store.MoveOptions{}, store.ErrInvalidValue},
		{"invalid id", store.Destination{ID: "Bad Id"}, store.MoveOptions{}, store.ErrInvalidID},
		{"id taken", store.Destination{ID: "other"}, store.MoveOptions{}, store.ErrExists},
		{"stale etag", store.Destination{ID: "renamed"}, store.MoveOptions{IfMatch: "stale"}, store.ErrConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := handle.MoveNote(context.Background(), "stays", tt.to, tt.options)

			if !errors.Is(err, tt.want) {
				t.Fatalf("MoveNote = %v, want %v", err, tt.want)
			}
		})
	}
	if got := mustReadNote(t, handle, "stays"); got.Path != stays.Path || got.ETag != stays.ETag {
		t.Errorf("Note = %+v, want it as it was: a refused move moves nothing", got)
	}
}

func TestRemoveNote_SupersededNote_DropsTheEntriesNamingIt(t *testing.T) {
	root, handle := initWriteStore(t)
	addNotes(t, handle, "replaced", "replacer")
	if _, err := handle.UpdateNote(
		context.Background(),
		"replacer",
		store.NoteUpdate{AddSupersededBy: []string{"replaced"}},
	); err != nil {
		t.Fatalf("UpdateNote: %v", err)
	}
	replaced := mustReadNote(t, handle, "replaced")

	removed, err := handle.RemoveNote(context.Background(), "replaced", store.NoteRemoveOptions{IfMatch: replaced.ETag})

	if err != nil {
		t.Fatalf("RemoveNote: %v", err)
	}
	if removed.ID != "replaced" || removed.Path != ".capcom/knowledge/replaced.md" ||
		!slices.Equal(removed.SupersededByDropped, []string{"replacer"}) {
		t.Errorf("RemoveNote = %+v, want replaced removed and replacer's entry dropped", removed)
	}
	if _, err := os.Stat(filepath.Join(root, ".capcom", "knowledge", "replaced.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat the removed file: %v, want it gone", err)
	}
	if replacer := mustReadNote(t, handle, "replacer"); len(replacer.SupersededBy) != 0 {
		t.Errorf("replacer SupersededBy = %v, want none", replacer.SupersededBy)
	}
}

func TestRemoveNote_Refused_FailsAndRemovesNothing(t *testing.T) {
	_, handle := initWriteStore(t)
	addNotes(t, handle, "keeper")

	tests := []struct {
		name    string
		ref     string
		options store.NoteRemoveOptions
		want    error
	}{
		{"not found", "nothing-here", store.NoteRemoveOptions{}, store.ErrNotFound},
		{"stale etag", "keeper", store.NoteRemoveOptions{IfMatch: "stale"}, store.ErrConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := handle.RemoveNote(context.Background(), tt.ref, tt.options)

			if !errors.Is(err, tt.want) {
				t.Fatalf("RemoveNote = %v, want %v", err, tt.want)
			}
		})
	}
	mustReadNote(t, handle, "keeper")
}

func TestNoteWrites_ClosedHandle_FailWithErrClosed(t *testing.T) {
	_, handle := initWriteStore(t)
	addNotes(t, handle, "kept")
	if err := handle.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	ctx := context.Background()

	_, addErr := handle.AddNote(ctx, store.NewNote{ID: "late", Title: "Late"})
	_, updateErr := handle.UpdateNote(ctx, "kept", store.NoteUpdate{Title: pointer("Late")})
	_, moveErr := handle.MoveNote(ctx, "kept", store.Destination{ID: "late"}, store.MoveOptions{})
	_, removeErr := handle.RemoveNote(ctx, "kept", store.NoteRemoveOptions{})

	for name, err := range map[string]error{"AddNote": addErr, "UpdateNote": updateErr, "MoveNote": moveErr, "RemoveNote": removeErr} {
		if !errors.Is(err, store.ErrClosed) {
			t.Errorf("%s = %v, want ErrClosed", name, err)
		}
	}
}
