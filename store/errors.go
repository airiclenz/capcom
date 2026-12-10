package store

import (
	"errors"
	"fmt"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/gitx"
	istore "github.com/airiclenz/capcom/internal/store"
)

// ErrNotStoreRoot reports a path that is not the exact root of a git working tree holding a
// .capcom directory: a missing path, a path outside git, a directory below the root, or, for Open,
// a root without a store, which Init creates.
var ErrNotStoreRoot = errors.New("not the working tree root of a capcom store")

// ErrFormatTooNew reports a store whose config.yaml declares a store format newer than this
// capcom reads; a newer capcom reads it. A handle already open fails every call with it once
// config.yaml is changed to such a format.
var ErrFormatTooNew = errors.New("store format is newer than this capcom reads")

// ErrClosed reports a call on a handle after its Close.
var ErrClosed = errors.New("store is closed")

// mappedError is an internal failure that also matches one of this package's sentinels: it reads
// as the internal failure, which names the file and line at fault.
type mappedError struct {
	sentinel error
	cause    error
}

// Error renders the internal failure's text.
func (e *mappedError) Error() string {
	return e.cause.Error()
}

// Unwrap exposes the sentinel and the internal failure.
func (e *mappedError) Unwrap() []error {
	return []error{e.sentinel, e.cause}
}

// fromInternal maps a failure of the internal packages at root onto this package's sentinels,
// and returns any other failure unchanged.
func fromInternal(root string, err error) error {
	switch {
	case errors.Is(err, config.ErrFormatTooNew):
		return &mappedError{sentinel: ErrFormatTooNew, cause: err}
	case errors.Is(err, istore.ErrNotGitRepository), errors.Is(err, gitx.ErrNotWorkTree):
		return notStoreRoot(root, "not inside a git working tree")
	case errors.Is(err, istore.ErrNotInitialized):
		return notStoreRoot(root, "no .capcom directory; Init creates one")
	default:
		return err
	}
}

// notStoreRoot is ErrNotStoreRoot for path, with the reason it is not a store root.
func notStoreRoot(path, reason string) error {
	return fmt.Errorf("%s: %w: %s", path, ErrNotStoreRoot, reason)
}
