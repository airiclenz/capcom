package store_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/airiclenz/capcom/store"
)

// createIssues creates one Issue per id through handle, each titled by its id, at the top of the
// tree.
func createIssues(t *testing.T, handle *store.Store, ids ...string) {
	t.Helper()
	for _, id := range ids {
		mustCreate(t, handle, store.NewIssue{ID: id, Title: id})
	}
}

// mustAddDep makes the Issue ref names depend on dep through handle, failing the test when the
// write fails.
func mustAddDep(t *testing.T, handle *store.Store, ref, dep string) store.WriteResult {
	t.Helper()
	written, err := handle.AddDep(context.Background(), ref, dep, store.LinkOptions{})
	if err != nil {
		t.Fatalf("AddDep(%s, %s): %v", ref, dep, err)
	}
	return written
}

// mustAddRelated links the Issue ref names to other through handle, failing the test when the
// write fails.
func mustAddRelated(t *testing.T, handle *store.Store, ref, other string) store.WriteResult {
	t.Helper()
	written, err := handle.AddRelated(context.Background(), ref, other, store.LinkOptions{})
	if err != nil {
		t.Fatalf("AddRelated(%s, %s): %v", ref, other, err)
	}
	return written
}

func TestAddDep_Dependency_IsWrittenAndReadBack(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "pour-base", "build-wall")

	written := mustAddDep(t, handle, "build", "pour")

	got := mustRead(t, handle, "build-wall")
	if !slices.Equal(got.Deps, []string{"pour-base"}) {
		t.Errorf("Deps = %v, want [pour-base]", got.Deps)
	}
	if written.ID != "build-wall" || written.Path != ".capcom/issues/build-wall.md" || written.ETag != got.ETag {
		t.Errorf("AddDep = %+v, want build-wall at its file with etag %s", written, got.ETag)
	}
}

func TestRemoveDep_Dependency_IsDropped(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "pour-base", "build-wall")
	added := mustAddDep(t, handle, "build-wall", "pour-base")

	written, err := handle.RemoveDep(
		context.Background(),
		"build-wall",
		"pour-base",
		store.LinkOptions{IfMatch: added.ETag},
	)

	if err != nil {
		t.Fatalf("RemoveDep: %v", err)
	}
	got := mustRead(t, handle, "build-wall")
	if len(got.Deps) != 0 || written.ETag != got.ETag {
		t.Errorf("after RemoveDep: Deps = %v, result %+v; want no deps and the file's etag", got.Deps, written)
	}
}

func TestAddRelated_Link_IsWrittenOnTheFirstIssue(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "paint-fence", "buy-paint")

	written := mustAddRelated(t, handle, "paint-fence", "buy-paint")

	got := mustRead(t, handle, "paint-fence")
	if !slices.Equal(got.Related, []string{"buy-paint"}) || written.ID != "paint-fence" || written.ETag != got.ETag {
		t.Errorf("after AddRelated: Related = %v, result %+v; want [buy-paint] on paint-fence", got.Related, written)
	}
}

func TestRemoveRelated_NamedFromTheOtherSide_DropsTheLinkFromItsHolder(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "paint-fence", "buy-paint")
	mustAddRelated(t, handle, "paint-fence", "buy-paint")

	written, err := handle.RemoveRelated(context.Background(), "buy-paint", "paint-fence", store.LinkOptions{})

	if err != nil {
		t.Fatalf("RemoveRelated: %v", err)
	}
	got := mustRead(t, handle, "paint-fence")
	if len(got.Related) != 0 || written.ID != "paint-fence" || written.ETag != got.ETag {
		t.Errorf("after RemoveRelated: Related = %v, result %+v; want no link and paint-fence written",
			got.Related, written)
	}
}

func TestLinkWrites_RefusedEdits_FailWithARefusalErrorAndWriteNothing(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "pour-base", "build-wall", "paint-wall")
	mustAddDep(t, handle, "build-wall", "pour-base")
	mustAddDep(t, handle, "paint-wall", "build-wall")
	ctx := context.Background()
	none := store.LinkOptions{}

	tests := []struct {
		name       string
		write      func() error
		holder     string
		reason     store.RefusalReason
		isNotFound bool
	}{
		{
			name:   "a dependency that closes a cycle",
			write:  func() error { _, err := handle.AddDep(ctx, "pour-base", "paint-wall", none); return err },
			holder: "pour-base",
			reason: store.RefusalCycle,
		},
		{
			name:   "a dependency on itself",
			write:  func() error { _, err := handle.AddDep(ctx, "pour-base", "pour-base", none); return err },
			holder: "pour-base",
			reason: store.RefusalSelf,
		},
		{
			name:       "a dependency naming no Issue",
			write:      func() error { _, err := handle.AddDep(ctx, "pour-base", "nothing-here", none); return err },
			holder:     "pour-base",
			reason:     store.RefusalNotFound,
			isNotFound: true,
		},
		{
			name:       "a removal of a dependency the Issue does not have",
			write:      func() error { _, err := handle.RemoveDep(ctx, "pour-base", "paint-wall", none); return err },
			holder:     "pour-base",
			reason:     store.RefusalNotFound,
			isNotFound: true,
		},
		{
			name:   "a related link to itself",
			write:  func() error { _, err := handle.AddRelated(ctx, "pour-base", "pour-base", none); return err },
			holder: "pour-base",
			reason: store.RefusalSelf,
		},
		{
			name: "a removal of a related link neither Issue holds",
			write: func() error {
				_, err := handle.RemoveRelated(ctx, "pour-base", "paint-wall", none)
				return err
			},
			holder:     "paint-wall",
			reason:     store.RefusalNotFound,
			isNotFound: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := mustRead(t, handle, test.holder)

			err := test.write()

			var refusal *store.RefusalError
			if !errors.As(err, &refusal) || refusal.Reason != test.reason || refusal.Holder != test.holder {
				t.Fatalf("error = %v (%+v), want a *RefusalError of reason %d for %s",
					err, refusal, test.reason, test.holder)
			}
			if errors.Is(err, store.ErrNotFound) != test.isNotFound || errors.Is(err, store.ErrRefused) == test.isNotFound {
				t.Errorf("errors.Is(ErrNotFound) = %t, want %t, and ErrRefused the other",
					errors.Is(err, store.ErrNotFound), test.isNotFound)
			}
			if after := mustRead(t, handle, test.holder); after.ETag != before.ETag {
				t.Errorf("%s changed: etag %s, want %s", test.holder, after.ETag, before.ETag)
			}
		})
	}
}

func TestAddDep_CycleRefused_NamesTheCycle(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "pour-base", "build-wall")
	mustAddDep(t, handle, "build-wall", "pour-base")

	_, err := handle.AddDep(context.Background(), "pour-base", "build-wall", store.LinkOptions{})

	var refusal *store.RefusalError
	if !errors.As(err, &refusal) {
		t.Fatalf("AddDep closing a cycle = %v, want a *RefusalError", err)
	}
	wantCycle := []string{"pour-base", "build-wall", "pour-base"}
	if refusal.Name != "build-wall" || refusal.ID != "build-wall" || !slices.Equal(refusal.Cycle, wantCycle) ||
		refusal.Error() == "" {
		t.Errorf("RefusalError = %+v, want build-wall closing the cycle %v", refusal, wantCycle)
	}
}

func TestLinkWrites_AmbiguousName_FailWithAnAmbiguousError(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "paint-fence", "paint-door", "buy-paint")
	ctx := context.Background()

	_, depErr := handle.AddDep(ctx, "buy-paint", "paint", store.LinkOptions{})
	_, relatedErr := handle.AddRelated(ctx, "buy-paint", "paint", store.LinkOptions{})

	for name, err := range map[string]error{"AddDep": depErr, "AddRelated": relatedErr} {
		var ambiguous *store.AmbiguousError
		if !errors.As(err, &ambiguous) || !slices.Equal(ambiguous.Candidates, []string{"paint-door", "paint-fence"}) {
			t.Errorf("%s naming paint = %v, want an *AmbiguousError naming paint-door and paint-fence", name, err)
		}
	}
}

func TestLinkWrites_StaleETag_FailWithAConflict(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "pour-base", "build-wall", "paint-wall")
	stale := mustRead(t, handle, "build-wall").ETag
	mustAddRelated(t, handle, "build-wall", "paint-wall")
	ctx := context.Background()
	options := store.LinkOptions{IfMatch: stale}

	writes := map[string]func() error{
		"AddDep":     func() error { _, err := handle.AddDep(ctx, "build-wall", "pour-base", options); return err },
		"RemoveDep":  func() error { _, err := handle.RemoveDep(ctx, "build-wall", "pour-base", options); return err },
		"AddRelated": func() error { _, err := handle.AddRelated(ctx, "build-wall", "pour-base", options); return err },
		"RemoveRelated": func() error {
			_, err := handle.RemoveRelated(ctx, "build-wall", "paint-wall", options)
			return err
		},
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			err := write()

			var conflict *store.ConflictError
			if !errors.As(err, &conflict) || !errors.Is(err, store.ErrConflict) || conflict.IfMatch != stale {
				t.Errorf("%s with a stale etag = %v, want a *ConflictError for %s", name, err, stale)
			}
		})
	}
}

func TestMove_Rename_KeepsTheOldIDResolvableAndRewritesDeps(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "pour-base", "build-wall")
	mustAddDep(t, handle, "build-wall", "pour-base")
	before := mustRead(t, handle, "pour-base")
	ctx := context.Background()

	moved, err := handle.Move(
		ctx,
		"pour-base",
		store.Destination{ID: "pour-slab"},
		store.MoveOptions{IfMatch: before.ETag},
	)

	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	got := mustRead(t, handle, "pour-slab")
	if moved.ID != "pour-slab" || moved.Path != ".capcom/issues/pour-slab.md" || moved.ETag != got.ETag ||
		moved.OldID != "pour-base" || moved.OldPath != ".capcom/issues/pour-base.md" || moved.Lock != nil {
		t.Errorf("Move = %+v, want pour-base renamed to pour-slab with the file's etag", moved)
	}
	if resolved, err := handle.Resolve(ctx, "pour-base"); err != nil || resolved != "pour-slab" {
		t.Errorf("Resolve(pour-base) = %q, %v; want pour-slab", resolved, err)
	}
	if deps := mustRead(t, handle, "build-wall").Deps; !slices.Equal(deps, []string{"pour-slab"}) {
		t.Errorf("build-wall Deps = %v, want [pour-slab]", deps)
	}
}

func TestMove_Reparent_MovesBelowTheParentAndBackToTheTop(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "garden", "mow-lawn")
	ctx := context.Background()

	toGarden := store.Destination{Parent: "garden", IsReparented: true}
	below, err := handle.Move(ctx, "mow-lawn", toGarden, store.MoveOptions{})
	if err != nil {
		t.Fatalf("Move below garden: %v", err)
	}
	top, err := handle.Move(ctx, "mow-lawn", store.Destination{IsReparented: true}, store.MoveOptions{})
	if err != nil {
		t.Fatalf("Move to the top: %v", err)
	}

	if below.ID != "mow-lawn" || below.Path != ".capcom/issues/garden/mow-lawn.md" {
		t.Errorf("Move below garden = %+v, want mow-lawn in garden's children directory", below)
	}
	got := mustRead(t, handle, "mow-lawn")
	if top.Path != ".capcom/issues/mow-lawn.md" || got.ParentID != "" || top.OldPath != below.Path {
		t.Errorf("Move to the top = %+v, parent %q; want mow-lawn at the top", top, got.ParentID)
	}
}

func TestMove_NoteRefsTheFile_RewritesTheRef(t *testing.T) {
	root, handle := initWriteStore(t)
	createIssues(t, handle, "pour-base")
	writeNode(t, root, ".capcom/knowledge/concrete.md",
		"---\ntitle: Concrete\nrefs: [.capcom/issues/pour-base.md]\n---\nMix it well.\n")

	moved, err := handle.Move(context.Background(), "pour-base", store.Destination{ID: "pour-slab"}, store.MoveOptions{})

	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if !slices.Equal(moved.RefsRewritten, []string{".capcom/knowledge/concrete.md"}) {
		t.Errorf("RefsRewritten = %v, want the concrete Note", moved.RefsRewritten)
	}
	note, err := handle.Note(context.Background(), "concrete")
	if err != nil || !slices.Equal(note.Refs, []string{".capcom/issues/pour-slab.md"}) {
		t.Errorf("concrete Refs = %v, %v; want the renamed file", note.Refs, err)
	}
}

func TestMove_RefusedMoves_FailWithTheirErrorAndMoveNothing(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "pour-base", "build-wall")
	stale := mustRead(t, handle, "pour-base").ETag
	if _, err := handle.AppendLog(context.Background(), "pour-base", "mixed", store.LogOptions{}); err != nil {
		t.Fatalf("AppendLog: %v", err)
	}
	ctx := context.Background()

	tests := []struct {
		name    string
		ref     string
		to      store.Destination
		ifMatch string
		want    error
	}{
		{name: "nothing to move", ref: "pour-base", want: store.ErrInvalidValue},
		{name: "an invalid new id", ref: "pour-base", to: store.Destination{ID: "Pour Base"}, want: store.ErrInvalidID},
		{name: "a taken new id", ref: "pour-base", to: store.Destination{ID: "build-wall"}, want: store.ErrExists},
		{name: "an unknown Issue", ref: "nothing-here", to: store.Destination{ID: "fresh"}, want: store.ErrNotFound},
		{
			name: "an unknown parent",
			ref:  "pour-base",
			to:   store.Destination{Parent: "nothing-here", IsReparented: true},
			want: store.ErrNotFound,
		},
		{
			name:    "a stale etag",
			ref:     "pour-base",
			to:      store.Destination{ID: "pour-slab"},
			ifMatch: stale,
			want:    store.ErrConflict,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := handle.Move(ctx, test.ref, test.to, store.MoveOptions{IfMatch: test.ifMatch})

			if !errors.Is(err, test.want) {
				t.Errorf("Move = %v, want %v", err, test.want)
			}
			if got := mustRead(t, handle, "pour-base"); got.ID != "pour-base" || got.ParentID != "" {
				t.Errorf("pour-base moved to %s below %q", got.Path, got.ParentID)
			}
		})
	}
}

func TestRemove_Dependents_RefusedAsADependentsError(t *testing.T) {
	root, handle := initWriteStore(t)
	createIssues(t, handle, "pour-base", "build-wall")
	mustAddDep(t, handle, "build-wall", "pour-base")

	_, err := handle.Remove(context.Background(), "pour-base", store.RemoveOptions{})

	var dependents *store.DependentsError
	if !errors.As(err, &dependents) || !errors.Is(err, store.ErrRefused) {
		t.Fatalf("Remove with dependents = %v, want a *DependentsError", err)
	}
	if dependents.ID != "pour-base" || dependents.Path != ".capcom/issues/pour-base.md" ||
		!slices.Equal(dependents.Dependents, []string{"build-wall"}) || dependents.Message == "" {
		t.Errorf("DependentsError = %+v, want pour-base with its dependent build-wall", dependents)
	}
	if _, err := os.Stat(filepath.Join(root, ".capcom", "issues", "pour-base.md")); err != nil {
		t.Errorf("pour-base's file after the refusal: %v", err)
	}
}

func TestRemove_DroppingDeps_RemovesTheIssueAndEveryEntryNamingIt(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "pour-base", "build-wall", "buy-cement")
	mustAddDep(t, handle, "build-wall", "pour-base")
	mustAddRelated(t, handle, "buy-cement", "pour-base")
	ctx := context.Background()
	etag := mustRead(t, handle, "pour-base").ETag

	removed, err := handle.Remove(ctx, "pour-base", store.RemoveOptions{IfMatch: etag, IsDroppingDeps: true})

	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if removed.ID != "pour-base" || removed.Path != ".capcom/issues/pour-base.md" || removed.Lock != nil ||
		!slices.Equal(removed.DepsDropped, []string{"build-wall"}) ||
		!slices.Equal(removed.RelatedDropped, []string{"buy-cement"}) {
		t.Errorf("Remove = %+v, want pour-base removed with build-wall's dep and buy-cement's link", removed)
	}
	if _, err := handle.Issue(ctx, "pour-base"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Issue(pour-base) after Remove = %v, want ErrNotFound", err)
	}
	if deps := mustRead(t, handle, "build-wall").Deps; len(deps) != 0 {
		t.Errorf("build-wall Deps = %v, want none", deps)
	}
}

func TestRemove_RefusedRemovals_FailAndRemoveNothing(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "garden", "pour-base")
	mustCreate(t, handle, store.NewIssue{ID: "mow-lawn", Parent: "garden", Title: "Mow"})
	stale := mustRead(t, handle, "pour-base").ETag
	if _, err := handle.AppendLog(context.Background(), "pour-base", "mixed", store.LogOptions{}); err != nil {
		t.Fatalf("AppendLog: %v", err)
	}
	ctx := context.Background()

	_, unknown := handle.Remove(ctx, "nothing-here", store.RemoveOptions{})
	_, conflict := handle.Remove(ctx, "pour-base", store.RemoveOptions{IfMatch: stale})
	_, parent := handle.Remove(ctx, "garden", store.RemoveOptions{})

	if !errors.Is(unknown, store.ErrNotFound) {
		t.Errorf("Remove of an unknown Issue = %v, want ErrNotFound", unknown)
	}
	if !errors.Is(conflict, store.ErrConflict) {
		t.Errorf("Remove with a stale etag = %v, want ErrConflict", conflict)
	}
	if parent == nil {
		t.Errorf("Remove of an Issue with children succeeded, want a refusal")
	}
	mustReadEach(t, handle, "garden", "mow-lawn", "pour-base")
}

// mustReadEach reads every Issue ids names through handle, failing the test when a read fails.
func mustReadEach(t *testing.T, handle *store.Store, ids ...string) {
	t.Helper()
	for _, id := range ids {
		mustRead(t, handle, id)
	}
}

func TestLinkWrites_LockHeldElsewhere_WarnUnlessTheyNameThePurpose(t *testing.T) {
	root, unchecked := initWriteStore(t)
	checked, err := store.Open(context.Background(), root, store.WithLockCheck())
	if err != nil {
		t.Fatalf("Open WithLockCheck: %v", err)
	}
	t.Cleanup(func() { closeIfOpen(t, checked) })
	createIssues(t, unchecked, "pour-base", "build-wall", "paint-wall", "old-shed")
	holdLock(t, root, "pour-base")
	ctx := context.Background()

	renamed, err := checked.Move(ctx, "pour-base", store.Destination{ID: "pour-slab"}, store.MoveOptions{})
	if err != nil {
		t.Fatalf("Move of the purpose: %v", err)
	}
	other, err := checked.Move(ctx, "paint-wall", store.Destination{ID: "paint-walls"}, store.MoveOptions{})
	if err != nil {
		t.Fatalf("Move of another Issue: %v", err)
	}
	linked, err := checked.AddDep(ctx, "build-wall", "pour-slab", store.LinkOptions{})
	if err != nil {
		t.Fatalf("AddDep: %v", err)
	}
	removed, err := checked.Remove(ctx, "old-shed", store.RemoveOptions{})
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}

	if renamed.Lock != nil {
		t.Errorf("Move of the lock's purpose warned: %+v", renamed.Lock)
	}
	for name, warning := range map[string]*store.LockWarning{
		"Move": other.Lock, "AddDep": linked.Lock, "Remove": removed.Lock,
	} {
		if warning == nil || warning.Purpose != "pour-base" || warning.Holder != "other-session" {
			t.Errorf("%s of another Issue: Lock = %+v, want other-session's lock for pour-base", name, warning)
		}
	}
}

func TestLinkWrites_ClosedHandle_FailWithErrClosed(t *testing.T) {
	_, handle := initWriteStore(t)
	createIssues(t, handle, "pour-base", "build-wall")
	if err := handle.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	ctx := context.Background()
	none := store.LinkOptions{}

	writes := map[string]func() error{
		"AddDep":        func() error { _, err := handle.AddDep(ctx, "build-wall", "pour-base", none); return err },
		"RemoveDep":     func() error { _, err := handle.RemoveDep(ctx, "build-wall", "pour-base", none); return err },
		"AddRelated":    func() error { _, err := handle.AddRelated(ctx, "build-wall", "pour-base", none); return err },
		"RemoveRelated": func() error { _, err := handle.RemoveRelated(ctx, "build-wall", "pour-base", none); return err },
		"Move": func() error {
			_, err := handle.Move(ctx, "build-wall", store.Destination{ID: "build-walls"}, store.MoveOptions{})
			return err
		},
		"Remove": func() error { _, err := handle.Remove(ctx, "build-wall", store.RemoveOptions{}); return err },
	}
	for name, write := range writes {
		if err := write(); !errors.Is(err, store.ErrClosed) {
			t.Errorf("%s on a closed handle = %v, want ErrClosed", name, err)
		}
	}
}
