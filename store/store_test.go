package store_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/store"
)

// heldWait is how long a call waits for a root another holder keeps locked before its context
// ends.
const heldWait = 50 * time.Millisecond

// newRepo creates an empty git repository in a temp dir, isolated from the user's git config, and
// returns its root.
func newRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	command := exec.Command("git", "init", "-q", root)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}
	return root
}

// initStore creates a store in a new repository and returns its root and a handle on it, closed
// when the test ends unless the test closed it.
func initStore(t *testing.T) (string, *store.Store) {
	t.Helper()
	root := newRepo(t)
	handle, err := store.Init(context.Background(), root)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { closeIfOpen(t, handle) })
	return root, handle
}

// openStore opens root and closes the handle when the test ends unless the test closed it.
func openStore(t *testing.T, root string) *store.Store {
	t.Helper()
	handle, err := store.Open(context.Background(), root)
	if err != nil {
		t.Fatalf("Open(%s): %v", root, err)
	}
	t.Cleanup(func() { closeIfOpen(t, handle) })
	return handle
}

func closeIfOpen(t *testing.T, handle *store.Store) {
	t.Helper()
	if err := handle.Close(); err != nil && !errors.Is(err, store.ErrClosed) {
		t.Errorf("Close: %v", err)
	}
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
}

func writeConfig(t *testing.T, root, content string) {
	t.Helper()
	path := filepath.Join(root, ".capcom", "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func readConfig(t *testing.T, root string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".capcom", "config.yaml"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	return string(data)
}

func tooNewConfig() string {
	return fmt.Sprintf("format: %d\n", config.FormatVersion+1)
}

func TestInit_NewRepository_CreatesBareStoreThatOpens(t *testing.T) {
	root, handle := initStore(t)

	closeErr := handle.Close()
	reopened, openErr := store.Open(context.Background(), root)

	if closeErr != nil || openErr != nil {
		t.Fatalf("Close = %v, Open = %v; want both nil", closeErr, openErr)
	}
	closeIfOpen(t, reopened)
	for _, made := range []string{".capcom/config.yaml", ".capcom/issues", ".capcom/knowledge"} {
		if _, err := os.Stat(filepath.Join(root, made)); err != nil {
			t.Errorf("Init did not create %s: %v", made, err)
		}
	}
	for _, absent := range []string{"AGENTS.md", ".gitattributes", ".git/hooks/pre-commit"} {
		if _, err := os.Lstat(filepath.Join(root, absent)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Init wrote %s (Lstat err = %v); a bare store has none", absent, err)
		}
	}
}

func TestInit_ExistingStore_KeepsItsConfig(t *testing.T) {
	root, first := initStore(t)
	before := readConfig(t, root)

	second, err := store.Init(context.Background(), root)

	if err != nil {
		t.Fatalf("Init on an existing store: %v", err)
	}
	closeIfOpen(t, second)
	closeIfOpen(t, first)
	if after := readConfig(t, root); after != before {
		t.Errorf("config.yaml changed:\n%s\nwant\n%s", after, before)
	}
}

func TestOpen_NotTheStoreRoot_FailsWithErrNotStoreRoot(t *testing.T) {
	root, handle := initStore(t)
	subdirectory := filepath.Join(root, "sub")
	mkdir(t, subdirectory)
	bareRepo := newRepo(t)
	outsideGit := t.TempDir()
	cases := []struct {
		name string
		path string
	}{
		{"a subdirectory of the root", subdirectory},
		{"the store directory itself", filepath.Join(root, ".capcom")},
		{"a root without a store", bareRepo},
		{"a directory outside git", outsideGit},
		{"a missing path", filepath.Join(outsideGit, "missing")},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			opened, err := store.Open(context.Background(), testCase.path)

			if !errors.Is(err, store.ErrNotStoreRoot) {
				t.Errorf("Open(%s) = %v, want ErrNotStoreRoot", testCase.path, err)
			}
			if opened != nil {
				closeIfOpen(t, opened)
			}
		})
	}
	if handles := store.RootHandles(t, subdirectory); handles != 0 {
		t.Errorf("registry still counts %d handles of the refused subdirectory", handles)
	}
	closeIfOpen(t, handle)
}

func TestOpen_DotFromTheRoot_Opens(t *testing.T) {
	root, _ := initStore(t)
	t.Chdir(root)

	handle, err := store.Open(context.Background(), ".")

	if err != nil {
		t.Fatalf("Open(.) from the root: %v", err)
	}
	closeIfOpen(t, handle)
}

func TestInit_NotAWorktreeRoot_FailsAndWritesNothing(t *testing.T) {
	root := newRepo(t)
	subdirectory := filepath.Join(root, "sub")
	mkdir(t, subdirectory)
	outsideGit := t.TempDir()
	cases := []struct {
		name string
		path string
	}{
		{"a subdirectory of the root", subdirectory},
		{"a directory outside git", outsideGit},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			opened, err := store.Init(context.Background(), testCase.path)

			if !errors.Is(err, store.ErrNotStoreRoot) {
				t.Errorf("Init(%s) = %v, want ErrNotStoreRoot", testCase.path, err)
			}
			if opened != nil {
				closeIfOpen(t, opened)
			}
			for _, dir := range []string{root, testCase.path} {
				if _, err := os.Lstat(filepath.Join(dir, ".capcom")); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("Init wrote %s/.capcom (Lstat err = %v)", dir, err)
				}
			}
		})
	}
}

func TestOpen_TwoHandlesOfOneRoot_ShareItsState(t *testing.T) {
	root, first := initStore(t)
	second := openStore(t, root)

	handlesWithBoth := store.RootHandles(t, root)
	isIndexShared := store.SharedIndex(t, first) == store.SharedIndex(t, second)
	closeIfOpen(t, first)
	handlesWithOne := store.RootHandles(t, root)
	closeIfOpen(t, second)
	handlesWithNone := store.RootHandles(t, root)

	if handlesWithBoth != 2 || handlesWithOne != 1 || handlesWithNone != 0 {
		t.Errorf("handles counted = %d, %d, %d; want 2, 1, 0",
			handlesWithBoth, handlesWithOne, handlesWithNone)
	}
	if !isIndexShared {
		t.Error("the two handles hold different indexes; want one shared index")
	}
}

func TestOpen_RootHeldUntilContextEnds_ReturnsTheContextError(t *testing.T) {
	root, handle := initStore(t)
	release := store.HoldRoot(t, root)
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), heldWait)
	defer cancel()

	opened, openErr := store.Open(ctx, root)
	callErr := store.Check(ctx, handle)

	if !errors.Is(openErr, context.DeadlineExceeded) || opened != nil {
		t.Errorf("Open = %v, %v; want nil, context.DeadlineExceeded", opened, openErr)
	}
	if !errors.Is(callErr, context.DeadlineExceeded) {
		t.Errorf("call = %v, want context.DeadlineExceeded", callErr)
	}
	if handles := store.RootHandles(t, root); handles != 2 {
		t.Errorf("handles counted = %d, want 2: the handle and the holder", handles)
	}
}

func TestOpen_ContextAlreadyCancelled_ReturnsItsError(t *testing.T) {
	root, _ := initStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	opened, err := store.Open(ctx, root)

	if err != context.Canceled || opened != nil {
		t.Errorf("Open = %v, %v; want nil, context.Canceled", opened, err)
	}
}

func TestOpen_StoreFormatTooNew_FailsWithErrFormatTooNew(t *testing.T) {
	root, handle := initStore(t)
	closeIfOpen(t, handle)
	writeConfig(t, root, tooNewConfig())

	opened, err := store.Open(context.Background(), root)

	if !errors.Is(err, store.ErrFormatTooNew) || opened != nil {
		t.Errorf("Open = %v, %v; want nil, ErrFormatTooNew", opened, err)
	}
	if handles := store.RootHandles(t, root); handles != 0 {
		t.Errorf("handles counted = %d after the refused Open, want 0", handles)
	}
}

func TestOpen_ConfigRaisedPastFormatVersionAfterOpen_RefusesTheRoot(t *testing.T) {
	root, first := initStore(t)
	original := readConfig(t, root)
	writeConfig(t, root, tooNewConfig())

	second, openErr := store.Open(context.Background(), root)
	callErr := store.Check(context.Background(), first)
	writeConfig(t, root, original)
	recoveredErr := store.Check(context.Background(), first)

	if !errors.Is(openErr, store.ErrFormatTooNew) || second != nil {
		t.Errorf("second Open = %v, %v; want nil, ErrFormatTooNew", second, openErr)
	}
	if !errors.Is(callErr, store.ErrFormatTooNew) {
		t.Errorf("call on the first handle = %v, want ErrFormatTooNew", callErr)
	}
	if recoveredErr != nil {
		t.Errorf("call after config.yaml was restored = %v, want nil", recoveredErr)
	}
}

func TestClose_ClosedHandle_FailsWithErrClosed(t *testing.T) {
	_, handle := initStore(t)

	firstErr := handle.Close()
	secondErr := handle.Close()
	callErr := store.Check(context.Background(), handle)

	if firstErr != nil {
		t.Errorf("first Close = %v, want nil", firstErr)
	}
	if !errors.Is(secondErr, store.ErrClosed) || !errors.Is(callErr, store.ErrClosed) {
		t.Errorf("second Close = %v, call = %v; want ErrClosed for both", secondErr, callErr)
	}
}

func TestInit_GitLocationVariablesInherited_UsesTheRootGiven(t *testing.T) {
	other := newRepo(t)
	root := newRepo(t)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)

	handle, err := store.Init(context.Background(), root)

	if err != nil {
		t.Fatalf("Init with GIT_DIR set elsewhere: %v", err)
	}
	closeIfOpen(t, handle)
	if _, err := os.Stat(filepath.Join(root, ".capcom", "config.yaml")); err != nil {
		t.Errorf("Init did not create the store at the root given: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(other, ".capcom")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Init wrote a store where GIT_DIR points (Lstat err = %v)", err)
	}
}

func TestWithLockCheck_OpensAHandle(t *testing.T) {
	root, _ := initStore(t)

	handle, err := store.Open(context.Background(), root, store.WithLockCheck())

	if err != nil {
		t.Fatalf("Open with WithLockCheck: %v", err)
	}
	closeIfOpen(t, handle)
}
