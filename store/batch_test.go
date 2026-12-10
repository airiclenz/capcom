package store_test

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/store"
)

// storeFiles returns every file under root's .capcom directory, keyed by its path below root.
func storeFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(filepath.Join(root, ".capcom"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		files[filepath.ToSlash(relative)] = string(data)
		return err
	})
	if err != nil {
		t.Fatalf("walk .capcom: %v", err)
	}
	return files
}

// mustApply runs operations through handle, failing the test when the batch fails.
func mustApply(t *testing.T, handle *store.Store, operations ...store.Op) store.ApplyResult {
	t.Helper()
	applied, err := handle.Apply(context.Background(), operations)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return applied
}

// assertBatchError fails unless err is a *BatchError at index matching target.
func assertBatchError(t *testing.T, err error, index int, target error) *store.BatchError {
	t.Helper()
	var failed *store.BatchError
	if !errors.As(err, &failed) || failed.Index != index || !errors.Is(err, target) {
		t.Fatalf("Apply = %v, want a *BatchError at op %d matching %v", err, index, target)
	}
	return failed
}

func TestApply_EveryOp_LandsAndReportsEachWrite(t *testing.T) {
	_, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "pour-base", Title: "Pour the base"})
	mustCreate(t, handle, store.NewIssue{ID: "build-wall", Title: "Build the wall", Deps: []string{"pour-base"}})

	applied := mustApply(t, handle,
		store.CreateOp{Issue: store.NewIssue{ID: "paint-wall", Title: "Paint the wall", Body: "White."}},
		store.UpdateOp{Ref: "build-wall", Change: store.IssueUpdate{
			Title:  pointer("Build the garden wall"),
			SetExt: map[string]string{"due": "2026-12-24"},
		}},
		store.DepAddOp{Ref: "paint-wall", Dep: "build-wall"},
		store.LogOp{Ref: "pour-base", Text: "poured"},
		store.CloseOp{Ref: "pour-base", Reason: "set"},
	)

	gotIDs := []string{}
	for _, result := range applied.Ops {
		gotIDs = append(gotIDs, result.ID)
	}
	if want := []string{"paint-wall", "build-wall", "paint-wall", "pour-base", "pour-base"}; !slices.Equal(gotIDs, want) {
		t.Errorf("Ops ids = %v, want %v", gotIDs, want)
	}
	if !slices.Equal(applied.NowReady, []string{"build-wall"}) || applied.Lock != nil {
		t.Errorf("NowReady = %v, Lock = %+v; want build-wall and no warning", applied.NowReady, applied.Lock)
	}
	wall := mustRead(t, handle, "build-wall")
	if wall.Title != "Build the garden wall" || !maps.Equal(wall.Ext, map[string]string{"due": "2026-12-24"}) {
		t.Errorf("build-wall = %+v, want the new title and the due ext", wall)
	}
	paint := mustRead(t, handle, "paint-wall")
	if !slices.Equal(paint.Deps, []string{"build-wall"}) || applied.Ops[2].ETag != paint.ETag {
		t.Errorf("paint-wall = %+v, want a dep on build-wall with the etag of the last op %s", paint, applied.Ops[2].ETag)
	}
	base := mustRead(t, handle, "pour-base")
	if base.Category != store.CategoryDone || applied.Ops[4].Path != base.Path || applied.Ops[4].ETag != base.ETag {
		t.Errorf("pour-base = %+v, want it closed at the path and etag of the close %+v", base, applied.Ops[4])
	}
	if !strings.Contains(base.Body, " "+logAuthor+": poured\n") {
		t.Errorf("pour-base body = %q, want the log entry by git's author", base.Body)
	}
}

func TestApply_ThirdOpFails_WritesNothing(t *testing.T) {
	root, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "pour-base", Title: "Pour the base"})
	before := storeFiles(t, root)
	operations := []store.Op{
		store.CreateOp{Issue: store.NewIssue{ID: "build-wall", Title: "Build the wall"}},
		store.LogOp{Ref: "pour-base", Text: "poured"},
		store.CloseOp{Ref: "no-such-issue", Reason: "done"},
		store.LogOp{Ref: "build-wall", Text: "never runs"},
	}

	_, err := handle.Apply(context.Background(), operations)

	failed := assertBatchError(t, err, 2, store.ErrNotFound)
	if failed.Op != operations[2] || !strings.HasPrefix(err.Error(), "batch op 2 (close): ") {
		t.Errorf("BatchError = %+v (%v), want the close at op 2", failed, err)
	}
	if after := storeFiles(t, root); !maps.Equal(after, before) {
		t.Errorf("the failed batch changed the store's files:\n%v\nwant\n%v", after, before)
	}
}

func TestApply_LogOpAuthor_IsRecorded(t *testing.T) {
	_, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "diary", Title: "Diary"})

	mustApply(t, handle,
		store.LogOp{Ref: "diary", Text: "first", Options: store.LogOptions{Author: "ana"}},
		store.LogOp{Ref: "diary", Text: "second"},
	)

	got := mustRead(t, handle, "diary")
	today := time.Now().Format(time.DateOnly)
	for _, entry := range []string{"- " + today + " ana: first\n", "- " + today + " " + logAuthor + ": second\n"} {
		if !strings.Contains(got.Body, entry) {
			t.Errorf("Body = %q, want the entry %q", got.Body, entry)
		}
	}
}

func TestApply_CreateOp_RecordsItsTimeOrTheBatchTime(t *testing.T) {
	_, handle := initWriteStore(t)
	given := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	before := time.Now().UTC().Truncate(time.Second)

	mustApply(t, handle,
		store.CreateOp{Issue: store.NewIssue{ID: "dated", Title: "Dated", Created: given}},
		store.CreateOp{Issue: store.NewIssue{ID: "undated", Title: "Undated"}},
	)

	if got := mustRead(t, handle, "dated").Created; !got.Equal(given) {
		t.Errorf("dated Created = %v, want %v", got, given)
	}
	if got := mustRead(t, handle, "undated").Created; got.Before(before) || got.After(time.Now().UTC()) {
		t.Errorf("undated Created = %v, want the batch's time", got)
	}
}

func TestApply_IfMatch_ComparedWithTheFileBeforeTheBatch(t *testing.T) {
	_, handle := initWriteStore(t)
	created := mustCreate(t, handle, store.NewIssue{ID: "race", Title: "Race"})

	applied := mustApply(t, handle,
		store.LogOp{Ref: "race", Text: "first", Options: store.LogOptions{IfMatch: created.ETag}},
		store.UpdateOp{Ref: "race", Change: store.IssueUpdate{IfMatch: created.ETag, Title: pointer("Race on")}},
	)
	_, staleErr := handle.Apply(context.Background(), []store.Op{
		store.LogOp{Ref: "race", Text: "lost", Options: store.LogOptions{IfMatch: created.ETag}},
	})
	_, createdErr := handle.Apply(context.Background(), []store.Op{
		store.CreateOp{Issue: store.NewIssue{ID: "fresh", Title: "Fresh"}},
		store.CloseOp{Ref: "fresh", Reason: "done", Options: store.CloseOptions{IfMatch: created.ETag}},
	})

	if got := mustRead(t, handle, "race"); got.Title != "Race on" || got.ETag != applied.Ops[1].ETag {
		t.Errorf("race = %+v, want both ops landed with etag %s", got, applied.Ops[1].ETag)
	}
	var conflict *store.ConflictError
	if assertBatchError(t, staleErr, 0, store.ErrConflict); !errors.As(staleErr, &conflict) ||
		conflict.IfMatch != created.ETag {
		t.Errorf("stale if-match = %v, want a *ConflictError naming %s", staleErr, created.ETag)
	}
	assertBatchError(t, createdErr, 1, store.ErrInvalidValue)
	if _, err := handle.Issue(context.Background(), "fresh"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Issue(fresh) = %v, want ErrNotFound: the refused batch wrote its create", err)
	}
}

func TestApply_RefusedOps_FailWithTheirErrorAndWriteNothing(t *testing.T) {
	root, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "alpha", Title: "Alpha"})
	mustCreate(t, handle, store.NewIssue{ID: "beta", Title: "Beta", Deps: []string{"alpha"}})
	before := storeFiles(t, root)

	cases := []struct {
		name   string
		op     store.Op
		target error
	}{
		{"unknown op", nil, store.ErrInvalidValue},
		{"op by pointer", &store.LogOp{Ref: "alpha", Text: "lost"}, store.ErrInvalidValue},
		{"empty update", store.UpdateOp{Ref: "alpha"}, store.ErrInvalidValue},
		{"taken id", store.CreateOp{Issue: store.NewIssue{ID: "beta", Title: "Again"}}, store.ErrExists},
		{"blank reason", store.CloseOp{Ref: "alpha", Reason: " "}, store.ErrInvalidValue},
		{"open status close", store.CloseOp{Ref: "alpha", Reason: "x", Options: store.CloseOptions{Status: "open"}}, store.ErrRefused},
		{"blank log", store.LogOp{Ref: "alpha", Text: ""}, store.ErrInvalidValue},
		{"dep cycle", store.DepAddOp{Ref: "alpha", Dep: "beta"}, store.ErrRefused},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			_, err := handle.Apply(context.Background(), []store.Op{
				store.LogOp{Ref: "beta", Text: "runs first"},
				tt.op,
			})

			assertBatchError(t, err, 1, tt.target)
			if after := storeFiles(t, root); !maps.Equal(after, before) {
				t.Errorf("the refused batch changed the store's files")
			}
		})
	}
}

func TestApply_CycleRefused_IsARefusalError(t *testing.T) {
	_, handle := initWriteStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "alpha", Title: "Alpha"})
	mustCreate(t, handle, store.NewIssue{ID: "beta", Title: "Beta", Deps: []string{"alpha"}})

	_, err := handle.Apply(context.Background(), []store.Op{store.DepAddOp{Ref: "alpha", Dep: "beta"}})

	var refusal *store.RefusalError
	if !errors.As(err, &refusal) || refusal.Reason != store.RefusalCycle {
		t.Errorf("Apply = %v, want a *RefusalError for a cycle", err)
	}
}

func TestApply_EndedContext_WritesNothing(t *testing.T) {
	root, handle := initWriteStore(t)
	before := storeFiles(t, root)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := handle.Apply(ctx, []store.Op{store.CreateOp{Issue: store.NewIssue{ID: "late", Title: "Late"}}})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Apply with an ended context = %v, want context.Canceled", err)
	}
	if after := storeFiles(t, root); !maps.Equal(after, before) {
		t.Errorf("the cancelled batch changed the store's files")
	}
}

func TestApply_NoOps_WritesNothingAndReportsNone(t *testing.T) {
	root, handle := initWriteStore(t)
	before := storeFiles(t, root)

	applied := mustApply(t, handle)

	if len(applied.Ops) != 0 || applied.NowReady == nil || len(applied.NowReady) != 0 {
		t.Errorf("Apply() = %+v, want no results and an empty NowReady", applied)
	}
	if after := storeFiles(t, root); !maps.Equal(after, before) {
		t.Errorf("an empty batch changed the store's files")
	}
}

func TestApply_LockHeldElsewhere_WarnsUnlessEveryOpNamesThePurpose(t *testing.T) {
	root, unchecked := initWriteStore(t)
	checked, err := store.Open(context.Background(), root, store.WithLockCheck())
	if err != nil {
		t.Fatalf("Open WithLockCheck: %v", err)
	}
	t.Cleanup(func() { closeIfOpen(t, checked) })
	mustCreate(t, unchecked, store.NewIssue{ID: "mine", Title: "Mine"})
	mustCreate(t, unchecked, store.NewIssue{ID: "other", Title: "Other"})
	holdLock(t, root, "mine")

	silent := mustApply(t, unchecked, store.LogOp{Ref: "other", Text: "unchecked"})
	purpose := mustApply(t, checked, store.LogOp{Ref: "mine", Text: "a"}, store.LogOp{Ref: "mine", Text: "b"})
	warned := mustApply(t, checked, store.LogOp{Ref: "mine", Text: "c"}, store.LogOp{Ref: "other", Text: "d"})

	if silent.Lock != nil || purpose.Lock != nil {
		t.Errorf("Lock = %+v without the check, %+v on the purpose only; want no warning", silent.Lock, purpose.Lock)
	}
	if warned.Lock == nil || warned.Lock.Holder != "other-session" || warned.Lock.Purpose != "mine" {
		t.Errorf("Lock = %+v, want other-session's lock for mine", warned.Lock)
	}
}

func TestApply_ClosedHandle_FailsWithErrClosed(t *testing.T) {
	_, handle := initWriteStore(t)
	if err := handle.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	_, err := handle.Apply(context.Background(), []store.Op{store.LogOp{Ref: "any", Text: "lost"}})

	if !errors.Is(err, store.ErrClosed) {
		t.Errorf("Apply on a closed handle = %v, want ErrClosed", err)
	}
}
