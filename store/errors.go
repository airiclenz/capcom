package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/gitx"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/ops"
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

// ErrConflict reports a write refused because the file it changes changed since it was read: the
// write's if-match etag is no longer the file's, or another writer changed the file while the
// write ran. Every such failure is a *ConflictError.
var ErrConflict = errors.New("the file changed since it was read")

// ErrExists reports a Create whose id an Issue, open or closed, or a Note already has as its id or
// one of its aliases.
var ErrExists = errors.New("the id is taken")

// ErrInvalidValue reports a write given a value it does not accept, before anything is read: an
// undeclared status or type, a priority out of range, a plan that is no bare basename, an ext key
// or value the ext map does not accept, an author a Log entry cannot hold, a blank reason or Log
// text, or an update that changes nothing. The error names the field and the value.
var ErrInvalidValue = errors.New("invalid value")

// ErrRefused reports a change the rules of an Issue refuse, so nothing is written: a status move
// the status rules forbid, such as closing a closed Issue, reopening an open one, claiming or
// closing a standing one or creating a closed one, a claim on a store whose config declares no
// status in the doing category, or a body replacement whose old text is not in the body exactly
// once.
var ErrRefused = errors.New("refused by the rules of the issue")

// ConflictError is the failure of a write whose file changed since it was read. It matches
// ErrConflict.
type ConflictError struct {
	// Path is the file, relative to the working tree root with forward slashes.
	Path string
	// IfMatch is the etag the write was given and ETag the file's etag now; both are "" when
	// another writer changed the file while the write ran, between its own read and its write.
	IfMatch string
	ETag    string
	// Message says what changed and what to do.
	Message string
}

// Error renders the file and the message.
func (e *ConflictError) Error() string {
	return e.Path + ": " + e.Message
}

// Unwrap returns ErrConflict, so errors.Is matches it.
func (e *ConflictError) Unwrap() error {
	return ErrConflict
}

// FormatError is the failure of a write that would put a key line in a file that the store's
// format does not admit yet, such as the ext map below store format 8. Nothing is written. Only
// the capcom upgrade command raises a store's format, which every older capcom then cannot read:
// raising it is the user's decision.
type FormatError struct {
	// Path is the file the write was refused for, relative to the working tree root with forward
	// slashes; "" when unknown.
	Path string
	// Key is the key whose line needs the newer format.
	Key string
	// Needed is the store format the key needs and Declared the one config.yaml declares.
	Needed   int
	Declared int
}

// Error renders the file, the key, both formats and the capcom upgrade command that raises the
// store's format, as the capcom command words the refusal.
func (e *FormatError) Error() string {
	internal := istore.FormatError{Path: e.Path, Key: e.Key, Needed: e.Needed, Declared: e.Declared}
	return internal.Error()
}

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

// fromWrite maps a failure of a write onto this package's errors: a changed file onto a
// *ConflictError, a format refusal onto a *FormatError, and a taken id, an invalid id, a refused
// value and a refused change onto ErrExists, ErrInvalidID, ErrInvalidValue and ErrRefused, each
// keeping the internal failure's text. A name that resolves to nothing or to several Issues maps
// as fromResolve maps it; any other failure comes back unchanged.
func fromWrite(err error) error {
	var conflict *nodestore.ConflictError
	if errors.As(err, &conflict) {
		return &ConflictError{
			Path:    conflict.Path,
			IfMatch: conflict.IfMatch,
			ETag:    conflict.ETag,
			Message: conflict.Message,
		}
	}
	var format *istore.FormatError
	if errors.As(err, &format) {
		return &FormatError{Path: format.Path, Key: format.Key, Needed: format.Needed, Declared: format.Declared}
	}
	if sentinel := writeSentinel(err); sentinel != nil {
		return &mappedError{sentinel: sentinel, cause: err}
	}
	return fromResolve(err)
}

// writeSentinel returns the sentinel of this package that err, the failure of a write, matches
// beyond a conflict, a format refusal or a name that does not resolve; nil when there is none.
func writeSentinel(err error) error {
	var exists *nodestore.ExistsError
	var value *ops.ValueError
	var change *ops.ChangeError
	var status *issue.StatusError
	switch {
	case errors.As(err, &exists):
		return ErrExists
	case errors.Is(err, tree.ErrInvalidID):
		return ErrInvalidID
	case errors.As(err, &value), errors.Is(err, ops.ErrBlankReason), errors.Is(err, ops.ErrBlankLog),
		errors.Is(err, ops.ErrNoChange):
		return ErrInvalidValue
	case errors.As(err, &change), errors.As(err, &status), errors.Is(err, ops.ErrNoDoingStatus):
		return ErrRefused
	}
	return nil
}

// notStoreRoot is ErrNotStoreRoot for path, with the reason it is not a store root.
func notStoreRoot(path, reason string) error {
	return fmt.Errorf("%s: %w: %s", path, ErrNotStoreRoot, reason)
}
