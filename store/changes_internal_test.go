package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/index"
	istore "github.com/airiclenz/capcom/internal/store"
)

// trackerFixture creates a store with two Issues in a new repository and returns its root and a
// handle whose tracker has taken them as seen.
func trackerFixture(t *testing.T) (string, *Store) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	if output, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}
	handle, err := Init(context.Background(), root)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() {
		if err := handle.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	writeIssueFile(t, root, "first")
	writeIssueFile(t, root, "second")
	if _, err := handle.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	return root, handle
}

// writeIssueFile writes an open Issue with id behind the handle.
func writeIssueFile(t *testing.T, root, id string) {
	t.Helper()
	content := "---\ntitle: " + id + "\nstatus: open\ntype: task\npriority: 2\n" +
		"created: 2026-12-10T10:00:00Z\n---\n"
	path := filepath.Join(root, ".capcom", "issues", id+".md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

// refreshThroughAnotherIndex brings the index of the store at root up to date through an index of
// its own, as a capcom command run in another process would, and returns the generation it left.
func refreshThroughAnotherIndex(t *testing.T, root string) string {
	t.Helper()
	opened, err := istore.Open(root)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	other, err := index.Open(opened, index.ModeRefresh)
	if err != nil {
		t.Fatalf("open index: %v", err)
	}
	defer func() {
		if err := other.Close(); err != nil {
			t.Errorf("close index: %v", err)
		}
	}()
	generation, err := other.Generation()
	if err != nil {
		t.Fatalf("Generation: %v", err)
	}
	return generation
}

// waitOutRacyClean sleeps into the next second, so the files written so far read as clean to every
// refresh that starts from then on, rather than racily clean and read again.
func waitOutRacyClean() {
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)))
}

// rebaselineHolding runs the handle's rebaseline under the root's mutex, as a write does, and
// returns the stamps the tracker then holds as seen and the index's own.
func rebaselineHolding(t *testing.T, handle *Store) (seen, indexed index.Stamps) {
	t.Helper()
	if err := handle.shared.lock(context.Background()); err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer handle.shared.unlock()
	handle.changes.rebaseline(handle.shared.index, false)
	indexed, err := handle.shared.index.Stamps()
	if err != nil {
		t.Fatalf("Stamps: %v", err)
	}
	tracker := handle.changes
	seen = index.Stamps{
		Generation: tracker.generation,
		Issues:     tracker.issues.seen,
		Notes:      tracker.notes.seen,
	}
	return seen, indexed
}

func TestChangeTrackerRebaseline_AnotherIndexWroteFirst_TakesEveryStamp(t *testing.T) {
	cases := map[string]struct {
		isOwnRefreshWriting bool
	}{
		"own refresh writes too":     {isOwnRefreshWriting: true},
		"own refresh writes nothing": {isOwnRefreshWriting: false},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			root, handle := trackerFixture(t)
			writeIssueFile(t, root, "outside")
			waitOutRacyClean()
			left := refreshThroughAnotherIndex(t, root)
			if test.isOwnRefreshWriting {
				writeIssueFile(t, root, "own")
			}

			seen, indexed := rebaselineHolding(t, handle)

			if isWritten := indexed.Generation != left; isWritten != test.isOwnRefreshWriting {
				t.Fatalf("own refresh wrote = %v, want %v", isWritten, test.isOwnRefreshWriting)
			}
			if !reflect.DeepEqual(seen, indexed) {
				t.Errorf("stamps seen = %+v, want the index's %+v", seen, indexed)
			}
		})
	}
}

func TestChangeTrackerRebaseline_OwnWritesOnly_ReadsBackTheChangedStamps(t *testing.T) {
	root, handle := trackerFixture(t)
	writeIssueFile(t, root, "own")
	writeIssueFile(t, root, "first")
	if err := os.Rename(
		filepath.Join(root, ".capcom", "issues", "second.md"),
		filepath.Join(root, ".capcom", "issues", "renamed.md"),
	); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if err := handle.shared.lock(context.Background()); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := handle.shared.index.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	isPatched, err := handle.changes.patch(handle.shared.index)
	handle.shared.unlock()

	if err != nil || !isPatched {
		t.Fatalf("patch = %v, %v; want it patched", isPatched, err)
	}
	seen, indexed := rebaselineHolding(t, handle)
	if !reflect.DeepEqual(seen, indexed) {
		t.Errorf("stamps seen = %+v, want the index's %+v", seen, indexed)
	}
}
