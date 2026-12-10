package store

import (
	"context"
	"testing"
)

// HoldRoot takes the mutex of the working tree root at root, as a call on one of its handles
// would, counting as one handle of it, until the returned release runs.
func HoldRoot(t *testing.T, root string) (release func()) {
	t.Helper()
	path, err := resolveRoot(root)
	if err != nil {
		t.Fatalf("resolve %s: %v", root, err)
	}
	shared := openRoots.join(path)
	if err := shared.lock(context.Background()); err != nil {
		t.Fatalf("lock %s: %v", root, err)
	}
	return func() {
		shared.unlock()
		if err := openRoots.leave(shared); err != nil {
			t.Errorf("leave %s: %v", root, err)
		}
	}
}

// RootHandles reports how many handles the registry counts for the working tree root at root, 0
// when it holds no entry for it.
func RootHandles(t *testing.T, root string) int {
	t.Helper()
	path, err := resolveRoot(root)
	if err != nil {
		t.Fatalf("resolve %s: %v", root, err)
	}
	openRoots.mu.Lock()
	defer openRoots.mu.Unlock()
	shared, isKnown := openRoots.roots[path]
	if !isKnown {
		return 0
	}
	return shared.handles
}

// SharedIndex returns the index the handle's root shares, as an opaque value for identity checks.
func SharedIndex(t *testing.T, s *Store) any {
	t.Helper()
	if err := s.shared.lock(context.Background()); err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer s.shared.unlock()
	return s.shared.index
}

// Check runs the gate every public method on a handle goes through, with nothing inside it.
func Check(ctx context.Context, s *Store) error {
	return s.call(ctx, func(*sharedRoot) error { return nil })
}
