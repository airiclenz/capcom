package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/gitx"
	"github.com/airiclenz/capcom/internal/index"
	istore "github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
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

// ErrNotFound reports a name that no Issue or Note answers to, by id, alias or id prefix, or one
// only a file with problems claims; the error names that file then.
var ErrNotFound = errors.New("not found")

// ErrInvalidID reports a text that is no valid id: a kebab slug of one to four lowercase words or
// numbers, at most 40 characters long.
var ErrInvalidID = errors.New("invalid id")

// AmbiguousError reports a name that is the prefix of several ids, or, for a Note, the title of
// several Notes, so it names none of them.
type AmbiguousError struct {
	// Name is the name as given.
	Name string
	// Candidates are the ids it could mean, in order.
	Candidates []string
}

// Error renders the name and every candidate id.
func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("ambiguous name %q: it matches %s", e.Name, strings.Join(e.Candidates, ", "))
}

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

// fromResolve maps a failure to resolve a name onto this package's errors: an ambiguous prefix or
// Note title onto an *AmbiguousError, a name nothing usable answers to onto ErrNotFound. Any other
// failure, such as a name two files claim, comes back unchanged.
func fromResolve(err error) error {
	var ambiguous *tree.AmbiguousError
	if errors.As(err, &ambiguous) {
		return &AmbiguousError{Name: ambiguous.Arg, Candidates: slices.Clone(ambiguous.Candidates)}
	}
	var titles *index.TitleMatchesError
	if errors.As(err, &titles) {
		return &AmbiguousError{Name: titles.Arg, Candidates: slices.Clone(titles.IDs)}
	}
	if errors.Is(err, tree.ErrNotFound) {
		return &mappedError{sentinel: ErrNotFound, cause: err}
	}
	return err
}

// notStoreRoot is ErrNotStoreRoot for path, with the reason it is not a store root.
func notStoreRoot(path, reason string) error {
	return fmt.Errorf("%s: %w: %s", path, ErrNotStoreRoot, reason)
}
