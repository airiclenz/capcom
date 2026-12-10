package store_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/airiclenz/capcom/internal/index"
	istore "github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/store"
)

// noChanges is what a Refresh reports when nothing changed outside the handle.
var noChanges = store.Changes{
	Added:   store.NodeIDs{Issues: []string{}, Notes: []string{}},
	Changed: store.NodeIDs{Issues: []string{}, Notes: []string{}},
	Removed: store.NodeIDs{Issues: []string{}, Notes: []string{}},
}

// mustRefresh refreshes handle, failing the test when the refresh fails.
func mustRefresh(t *testing.T, handle *store.Store) store.Changes {
	t.Helper()
	changes, err := handle.Refresh(context.Background())
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	return changes
}

// assertChanges fails the test unless got is want.
func assertChanges(t *testing.T, got, want store.Changes) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Refresh changes =\n  %+v\nwant\n  %+v", got, want)
	}
}

// runGit runs git with arguments in the repository at root, failing the test when it fails.
func runGit(t *testing.T, root string, arguments ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, arguments...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", arguments, err, output)
	}
}

// removeFile deletes the file at path, relative to the working tree root.
func removeFile(t *testing.T, root, path string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(path))); err != nil {
		t.Fatalf("Remove: %v", err)
	}
}

// changesFixture creates, through handle, the Issues and Notes the change tests edit behind the
// package's back, and consumes the handle's own writes with one Refresh.
func changesFixture(t *testing.T) (string, *store.Store) {
	t.Helper()
	root, handle := initWriteStore(t)
	createIssues(t, handle, "edit-me", "remove-me", "move-me", "new-parent", "rename-me", "keep-me")
	addNotes(t, handle, "edit-note", "remove-note", "keep-note")
	assertChanges(t, mustRefresh(t, handle), noChanges)
	return root, handle
}

func TestRefreshChanges_FilesChangedBehindThePackage_ReportsExactlyThose(t *testing.T) {
	root, handle := changesFixture(t)
	runGit(t, root, "add", ".capcom")
	mkdir(t, filepath.Join(root, ".capcom", "issues", "new-parent"))

	writeNode(t, root, ".capcom/issues/edit-me.md", openIssue("Edited behind the package", ""))
	writeNode(t, root, ".capcom/issues/added-issue.md", openIssue("Added behind the package", ""))
	removeFile(t, root, ".capcom/issues/remove-me.md")
	runGit(t, root, "mv", ".capcom/issues/move-me.md", ".capcom/issues/new-parent/move-me.md")
	runGit(t, root, "mv", ".capcom/issues/rename-me.md", ".capcom/issues/renamed.md")
	writeNode(t, root, ".capcom/knowledge/edit-note.md", noteFile("Edited note", "", "New body.\n"))
	writeNode(t, root, ".capcom/knowledge/added-note.md", noteFile("Added note", "", ""))
	removeFile(t, root, ".capcom/knowledge/remove-note.md")
	changes := mustRefresh(t, handle)

	assertChanges(t, changes, store.Changes{
		Added:   store.NodeIDs{Issues: []string{"added-issue", "renamed"}, Notes: []string{"added-note"}},
		Changed: store.NodeIDs{Issues: []string{"edit-me", "move-me"}, Notes: []string{"edit-note"}},
		Removed: store.NodeIDs{Issues: []string{"remove-me", "rename-me"}, Notes: []string{"remove-note"}},
	})
	assertChanges(t, mustRefresh(t, handle), noChanges)
}

func TestRefreshChanges_OwnWrites_ReportsNothing(t *testing.T) {
	ctx := context.Background()
	_, handle := changesFixture(t)
	mustAddDep(t, handle, "keep-me", "rename-me")
	mustAddDep(t, handle, "edit-me", "remove-me")
	mustCreate(t, handle, store.NewIssue{ID: "child", Parent: "move-me", Title: "Child"})

	_, renameErr := handle.Move(ctx, "rename-me", store.Destination{ID: "renamed"}, store.MoveOptions{})
	_, moveErr := handle.Move(ctx, "move-me", store.Destination{Parent: "new-parent", IsReparented: true},
		store.MoveOptions{})
	_, removeErr := handle.Remove(ctx, "remove-me", store.RemoveOptions{IsDroppingDeps: true})
	_, closeErr := handle.CloseIssue(ctx, "keep-me", "done", store.CloseOptions{})
	_, reopenErr := handle.Reopen(ctx, "keep-me", "not done", store.ReopenOptions{})
	_, noteMoveErr := handle.MoveNote(ctx, "edit-note", store.Destination{ID: "moved-note"}, store.MoveOptions{})
	_, noteRemoveErr := handle.RemoveNote(ctx, "remove-note", store.NoteRemoveOptions{})
	_, applyErr := handle.Apply(ctx, []store.Op{
		store.CreateOp{Issue: store.NewIssue{ID: "batched", Title: "Batched"}},
		store.LogOp{Ref: "batched", Text: "Landed with the batch."},
	})
	if err := errors.Join(renameErr, moveErr, removeErr, closeErr, reopenErr, noteMoveErr, noteRemoveErr,
		applyErr); err != nil {
		t.Fatalf("own writes: %v", err)
	}
	changes := mustRefresh(t, handle)

	assertChanges(t, changes, noChanges)
}

func TestRefreshChanges_FailedBatch_ReportsNothing(t *testing.T) {
	_, handle := changesFixture(t)

	_, err := handle.Apply(context.Background(), []store.Op{
		store.UpdateOp{Ref: "edit-me", Change: store.IssueUpdate{Title: pointer("Staged title")}},
		store.CloseOp{Ref: "no-such-issue", Reason: "done"},
	})
	if err == nil {
		t.Fatal("Apply succeeded, want the close of a missing Issue to fail the batch")
	}
	changes := mustRefresh(t, handle)

	assertChanges(t, changes, noChanges)
}

func TestRefreshChanges_ChangeAReadFoundFirst_AppearsOnce(t *testing.T) {
	root, handle := changesFixture(t)
	writeNode(t, root, ".capcom/issues/edit-me.md", openIssue("Edited behind the package", ""))
	if read := mustRead(t, handle, "edit-me"); read.Title != "Edited behind the package" {
		t.Fatalf("read title = %q, want the edited one", read.Title)
	}

	first := mustRefresh(t, handle)
	second := mustRefresh(t, handle)

	want := noChanges
	want.Changed = store.NodeIDs{Issues: []string{"edit-me"}, Notes: []string{}}
	assertChanges(t, first, want)
	assertChanges(t, second, noChanges)
}

func TestRefreshChanges_IndexRefreshedByACommandInBetween_StillReports(t *testing.T) {
	root, handle := changesFixture(t)
	writeNode(t, root, ".capcom/issues/edit-me.md", openIssue("Edited behind the package", ""))
	refreshAsACommand(t, root)

	changes := mustRefresh(t, handle)

	want := noChanges
	want.Changed = store.NodeIDs{Issues: []string{"edit-me"}, Notes: []string{}}
	assertChanges(t, changes, want)
}

// refreshAsACommand brings the index of the store at root up to date as a capcom command run in
// another process would, through an index of its own.
func refreshAsACommand(t *testing.T, root string) {
	t.Helper()
	opened, err := istore.Open(root)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	refreshed, err := index.Open(opened, index.ModeRefresh)
	if err != nil {
		t.Fatalf("open index: %v", err)
	}
	if err := refreshed.Close(); err != nil {
		t.Fatalf("close index: %v", err)
	}
}

func TestRefreshChanges_WriteThroughAnotherHandle_IsReportedToThisOne(t *testing.T) {
	root, writer := changesFixture(t)
	watcher := openStore(t, root)
	assertChanges(t, mustRefresh(t, watcher), noChanges)

	mustCreate(t, writer, store.NewIssue{ID: "from-writer", Title: "From the writer"})
	watched := mustRefresh(t, watcher)
	written := mustRefresh(t, writer)

	want := noChanges
	want.Added = store.NodeIDs{Issues: []string{"from-writer"}, Notes: []string{}}
	assertChanges(t, watched, want)
	assertChanges(t, written, noChanges)
}

func TestRefreshChanges_OutsideWriteBetweenTwoOwnWrites_IsReportedOnce(t *testing.T) {
	cases := map[string]func(t *testing.T, root string){
		"through another handle": func(t *testing.T, root string) {
			mustCreate(t, openStore(t, root), store.NewIssue{ID: "outside", Title: "Outside"})
		},
		"through a command's index": func(t *testing.T, root string) {
			writeNode(t, root, ".capcom/issues/outside.md", openIssue("Outside", ""))
			refreshAsACommand(t, root)
		},
	}
	for name, writeOutside := range cases {
		t.Run(name, func(t *testing.T) {
			root, handle := changesFixture(t)
			mustCreate(t, handle, store.NewIssue{ID: "own", Title: "Own"})
			writeOutside(t, root)
			_, err := handle.CloseIssue(context.Background(), "keep-me", "done", store.CloseOptions{})
			if err != nil {
				t.Fatalf("CloseIssue: %v", err)
			}

			first := mustRefresh(t, handle)
			second := mustRefresh(t, handle)

			want := noChanges
			want.Added = store.NodeIDs{Issues: []string{"outside"}, Notes: []string{}}
			assertChanges(t, first, want)
			assertChanges(t, second, noChanges)
		})
	}
}

func TestRefreshChanges_NodeCameAndWentBetweenCalls_NetsOut(t *testing.T) {
	root, handle := changesFixture(t)
	writeNode(t, root, ".capcom/issues/brief.md", openIssue("Brief", ""))
	mustRead(t, handle, "brief")
	removeFile(t, root, ".capcom/issues/brief.md")
	removeFile(t, root, ".capcom/issues/keep-me.md")
	mustRead(t, handle, "edit-me")
	writeNode(t, root, ".capcom/issues/keep-me.md", openIssue("Back again", ""))

	changes := mustRefresh(t, handle)

	want := noChanges
	want.Changed = store.NodeIDs{Issues: []string{"keep-me"}, Notes: []string{}}
	assertChanges(t, changes, want)
}

func TestRefreshChanges_ClosedHandle_FailsWithErrClosed(t *testing.T) {
	_, handle := initStore(t)
	if err := handle.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	_, err := handle.Refresh(context.Background())

	if !errors.Is(err, store.ErrClosed) {
		t.Errorf("Refresh on a closed handle = %v, want ErrClosed", err)
	}
}
