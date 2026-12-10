package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"

	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/nodefile"
	istore "github.com/airiclenz/capcom/internal/store"
)

// openRoots is the process's registry of open working tree roots.
var openRoots = registry{roots: map[string]*sharedRoot{}}

// registry holds, per working tree root, the state every handle of that root shares, keyed by
// the root's absolute path with symlinks resolved. A root stays in it while any handle of it is
// open or being opened.
type registry struct {
	mu    sync.Mutex
	roots map[string]*sharedRoot
}

// sharedRoot is what every handle of one working tree root shares: the root's mutex, the opened
// store and its index.
type sharedRoot struct {
	// path is the working tree root, absolute with symlinks resolved.
	path string
	// slot is the root's mutex: a one-slot semaphore, so a wait for it can end with its context.
	slot chan struct{}
	// handles counts the open handles and the Opens in flight; the registry's mu guards it.
	handles int

	// The fields below are read and written only while holding slot.

	// store is the opened store, nil until the first successful sync. Its Config is replaced in
	// place when config.yaml changes, so the index, which holds the same *istore.Store, sees it.
	store *istore.Store
	// index is the store's index, nil until the first successful sync.
	index *index.Index
	// config is config.yaml as store.Config was last loaded from; isLoaded is false until then.
	config configSnapshot
}

// configSnapshot is config.yaml's content as last read, to tell whether it changed since.
type configSnapshot struct {
	data      []byte
	isPresent bool
	isLoaded  bool
}

// join returns the shared state of the root at path, creating it on the first handle, and counts
// one more handle of it. Every join is matched by one leave.
func (r *registry) join(path string) *sharedRoot {
	r.mu.Lock()
	defer r.mu.Unlock()
	shared, isKnown := r.roots[path]
	if !isKnown {
		shared = &sharedRoot{path: path, slot: make(chan struct{}, 1)}
		r.roots[path] = shared
	}
	shared.handles++
	return shared
}

// leave counts one handle of shared fewer. The last one forgets the root and closes its index,
// returning the index's close error.
func (r *registry) leave(shared *sharedRoot) error {
	r.mu.Lock()
	shared.handles--
	isLast := shared.handles == 0
	if isLast {
		delete(r.roots, shared.path)
	}
	r.mu.Unlock()

	if !isLast || shared.index == nil {
		return nil
	}
	return shared.index.Close()
}

// abandon leaves shared after a failure to open a handle on it, and returns that failure, joined
// with the index's close error when the leave closed the index and that failed.
func (r *registry) abandon(shared *sharedRoot, failure error) error {
	if err := r.leave(shared); err != nil {
		return errors.Join(failure, err)
	}
	return failure
}

// lock takes the root's mutex, or fails with ctx's error when ctx ends first, including when it
// has already ended.
func (s *sharedRoot) lock(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.slot <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// unlock releases the root's mutex.
func (s *sharedRoot) unlock() {
	<-s.slot
}

// sync brings the shared store in step with the disk before a call: it opens the store on the
// first call, reloads its config whenever config.yaml's bytes changed since the last load, and
// opens the index once the config is loaded. A failed reload keeps the previous config and is
// tried again on the next call. The caller holds the root's mutex.
func (s *sharedRoot) sync() error {
	if s.store == nil {
		opened, err := openExactRoot(s.path)
		if err != nil {
			return err
		}
		s.store = opened
	}
	if err := s.reloadConfig(); err != nil {
		return err
	}
	if s.index != nil {
		return nil
	}
	opened, err := index.Open(s.store, index.ModeRefresh)
	if err != nil {
		return err
	}
	s.index = opened
	return nil
}

// reloadConfig replaces the shared store's config with config.yaml as it is now when its bytes
// differ from the last load. It reads the bytes before the config, so a change landing between
// the two reads is seen as a change by the next call.
func (s *sharedRoot) reloadConfig() error {
	current, isRead := readConfigSnapshot(s.store.ConfigPath())
	if isRead && current.equals(s.config) {
		return nil
	}
	reopened, err := openExactRoot(s.path)
	if err != nil {
		return err
	}
	s.store.Config = reopened.Config
	s.config = current
	return nil
}

// readConfigSnapshot reads config.yaml at path through the guarded reader. isRead is false when
// it cannot be read for any reason but its absence; the reload that follows then reports the
// failure in the store's own words.
func readConfigSnapshot(path string) (snapshot configSnapshot, isRead bool) {
	data, err := nodefile.ReadRegularFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return configSnapshot{isLoaded: true}, true
	}
	if err != nil {
		return configSnapshot{}, false
	}
	return configSnapshot{data: data, isPresent: true, isLoaded: true}, true
}

// equals reports whether two loaded snapshots hold the same config.yaml.
func (c configSnapshot) equals(other configSnapshot) bool {
	return c.isLoaded && other.isLoaded && c.isPresent == other.isPresent &&
		bytes.Equal(c.data, other.data)
}

// openExactRoot opens the store at path, which must be the exact working tree root holding it.
func openExactRoot(path string) (*istore.Store, error) {
	opened, err := istore.Open(path)
	if err != nil {
		return nil, fromInternal(path, err)
	}
	if err := requireExactRoot(path, opened.WorktreeRoot); err != nil {
		return nil, err
	}
	return opened, nil
}

// requireExactRoot refuses path with ErrNotStoreRoot unless it is worktreeRoot itself.
func requireExactRoot(path, worktreeRoot string) error {
	if path == worktreeRoot {
		return nil
	}
	return notStoreRoot(path, fmt.Sprintf("the working tree root is %s", worktreeRoot))
}

// resolveRoot returns root as the registry keys it: absolute, with symlinks resolved. A root that
// cannot be resolved, such as a missing one, fails with ErrNotStoreRoot.
func resolveRoot(root string) (string, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("%s: %w: %w", root, ErrNotStoreRoot, err)
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("%s: %w: %w", root, ErrNotStoreRoot, err)
	}
	return resolved, nil
}
