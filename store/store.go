package store

import (
	"context"
	"sync/atomic"

	"github.com/airiclenz/capcom/internal/gitx"
	istore "github.com/airiclenz/capcom/internal/store"
)

// Store is an open handle on the capcom store of one working tree root. It is safe for use by
// many goroutines; every handle of the same root in the process shares one mutex, so calls on
// that root run one at a time. Close releases it.
type Store struct {
	shared   *sharedRoot
	settings settings
	isClosed atomic.Bool
	// changes tracks what changed outside the handle, for Refresh; the root's mutex guards it.
	changes changeTracker
}

// Option configures a handle at Open or Init.
type Option func(*settings)

// settings holds what the Options of one handle chose.
type settings struct {
	// isLockChecked makes the handle's writes check the Tree lock.
	isLockChecked bool
}

// WithLockCheck makes every write through the handle look at the worktree's Tree lock and carry,
// as data in its result, the warning a write gets while another session holds the lock. Without
// it the handle never looks at the lock. The lock is signalled, not enforced: a write is never
// refused for it.
func WithLockCheck() Option {
	return func(s *settings) {
		s.isLockChecked = true
	}
}

// Open opens the capcom store whose working tree root is root, relative to the working directory
// or absolute. root must be that root exactly, holding .capcom/: a directory below it, a path
// outside git or a root without a store fails with ErrNotStoreRoot, and a store newer than this
// capcom reads fails with ErrFormatTooNew. It brings the store's index under the git directory up
// to date, creating it when missing. A wait for another call on the same root ends with ctx's
// error when ctx ends.
func Open(ctx context.Context, root string, options ...Option) (*Store, error) {
	return open(ctx, root, options, nil)
}

// Init creates a bare capcom store at root, the exact root of a git working tree, then opens it
// as Open does. It writes only what is missing, so on an existing store it writes nothing:
// .capcom/ with config.yaml at the newest store format, issues/ and knowledge/. It installs no
// git hooks, agent guides, gitattributes or seed Notes, and commits nothing. A directory below
// the working tree root or a path outside git fails with ErrNotStoreRoot.
func Init(ctx context.Context, root string, options ...Option) (*Store, error) {
	return open(ctx, root, options, create)
}

// Close releases the handle; the last handle of a root closes the root's index. A call on the
// handle afterwards fails with ErrClosed, as does a second Close. Close waits for a call running
// on the root to finish.
func (s *Store) Close() error {
	if !s.isClosed.CompareAndSwap(false, true) {
		return ErrClosed
	}
	s.shared.slot <- struct{}{}
	defer s.shared.unlock()
	return openRoots.leave(s.shared)
}

// open opens a handle on root under root's mutex, running prepare on the resolved root first when
// it is set, and takes the index, brought up to date, as the baseline of the handle's Refresh.
func open(
	ctx context.Context,
	root string,
	options []Option,
	prepare func(path string) error,
) (*Store, error) {
	gitx.IsolateLocation()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := resolveRoot(root)
	if err != nil {
		return nil, err
	}

	shared := openRoots.join(path)
	if err := shared.lock(ctx); err != nil {
		return nil, openRoots.abandon(shared, err)
	}
	defer shared.unlock()
	if prepare != nil {
		if err := prepare(path); err != nil {
			return nil, openRoots.abandon(shared, err)
		}
	}
	isIndexOpen := shared.index != nil
	if err := shared.sync(); err != nil {
		return nil, openRoots.abandon(shared, err)
	}
	// A newly opened index is already up to date; one another handle opened may lag the files.
	if isIndexOpen {
		if _, err := shared.index.Refresh(); err != nil {
			return nil, openRoots.abandon(shared, err)
		}
	}
	stamps, err := shared.index.Stamps()
	if err != nil {
		return nil, openRoots.abandon(shared, err)
	}

	handle := &Store{shared: shared}
	handle.changes.adopt(stamps)
	for _, option := range options {
		option(&handle.settings)
	}
	return handle, nil
}

// create writes a bare store at path, which must be the exact working tree root.
func create(path string) error {
	paths, err := gitx.Discover(path)
	if err != nil {
		return fromInternal(path, err)
	}
	if err := requireExactRoot(path, paths.WorktreeRoot); err != nil {
		return err
	}
	if _, _, err := istore.Init(path); err != nil {
		return fromInternal(path, err)
	}
	return nil
}

// call runs fn under the root's mutex, once the shared store is in step with config.yaml. It
// fails with ErrClosed on a closed handle, with ctx's error when ctx ends before the mutex is
// free, and with the reload's failure, such as ErrFormatTooNew, when config.yaml changed to a
// config this capcom cannot use. Every public method on a handle runs through it.
func (s *Store) call(ctx context.Context, fn func(shared *sharedRoot) error) error {
	if s.isClosed.Load() {
		return ErrClosed
	}
	if err := s.shared.lock(ctx); err != nil {
		return err
	}
	defer s.shared.unlock()
	if s.isClosed.Load() {
		return ErrClosed
	}
	if err := s.shared.sync(); err != nil {
		return err
	}
	return fn(s.shared)
}
