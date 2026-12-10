package store

import (
	"context"
	"errors"
	"slices"

	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/ops"
)

// LinkOptions are the optional parts of AddDep, RemoveDep, AddRelated and RemoveRelated.
type LinkOptions struct {
	// IfMatch is the etag the file of the Issue the write changes must still have; "" skips the
	// check.
	IfMatch string
}

// Destination is where Move takes an Issue: a new id, a new parent, or both.
type Destination struct {
	// ID is the Issue's new id; "" keeps its id.
	ID string
	// Parent names the Issue to move it below, as Issue resolves a name; "" is the top of the
	// Issue tree. It is used only when IsReparented.
	Parent string
	// IsReparented reports whether the Issue moves below Parent; otherwise it keeps its parent.
	IsReparented bool
}

// MoveOptions are the optional parts of a Move.
type MoveOptions struct {
	// IfMatch is the etag the Issue's file must still have; "" skips the check.
	IfMatch string
}

// MoveResult is what Move reports once the move has landed.
type MoveResult struct {
	// WriteResult names the Issue at its new id and file, with its new etag.
	WriteResult
	// OldID is the Issue's id before the move and OldPath its file then, relative to the working
	// tree root with forward slashes.
	OldID   string
	OldPath string
	// RefsRewritten are the Note files whose Refs the move rewrote to the Issue's new file or
	// children directory.
	RefsRewritten []string
	// Unread are the files of other Issues that do not parse, so their deps and related entries
	// naming the Issue were not checked and were left as they are.
	Unread []string
	// UnreadNotes are the Note files whose Refs could not be checked, as they do not parse or
	// cannot be read, and the Knowledge directory itself when it could not be walked.
	UnreadNotes []string
}

// RemoveOptions are the optional parts of a Remove.
type RemoveOptions struct {
	// IfMatch is the etag the Issue's file must still have; "" skips the check.
	IfMatch string
	// IsDroppingDeps removes the deps entries of the Issues that depend on the Issue instead of
	// refusing the removal with a *DependentsError.
	IsDroppingDeps bool
}

// RemoveResult is what Remove reports once the removal has landed.
type RemoveResult struct {
	// ID is the id of the Issue removed and Path its former file, relative to the working tree
	// root with forward slashes.
	ID   string
	Path string
	// DepsDropped are the ids of the Issues whose deps entries naming the removed Issue were
	// dropped, and RelatedDropped those of the Issues whose related entries naming it were, in
	// tree order; never nil.
	DepsDropped    []string
	RelatedDropped []string
	// Unread are the files of other Issues that do not parse, so their entries naming the
	// removed Issue were not checked and were left as they are.
	Unread []string
	// Lock is the warning of the worktree's Tree lock, set only on a handle opened WithLockCheck
	// while another session holds the lock; nil otherwise.
	Lock *LockWarning
}

// errNothingToMove is the failure of a Move given neither a new id nor a new parent.
var errNothingToMove = errors.New("a move needs a new id, a new parent or both")

// AddDep makes the Issue ref names depend on the Issue dep names, each as Issue resolves a name,
// writing dep's id into its deps, and returns it as written; a dep already there leaves the file
// as it is. It fails with a *RefusalError for a dependency on itself, one that would close a
// cycle and a dep naming no Issue, with an *AmbiguousError for a name that is the prefix of
// several ids, and with a *ConflictError when options.IfMatch is no longer the file's etag;
// nothing is written then.
func (s *Store) AddDep(ctx context.Context, ref string, dep string, options LinkOptions) (WriteResult, error) {
	return s.write(ctx, func(writes *ops.Ops) (nodestore.Written, error) {
		return writes.AddDep(ref, options.IfMatch, dep)
	})
}

// RemoveDep removes every deps entry of the Issue ref names that names the Issue dep names, by its
// id or an alias, and returns the Issue as written; a dep naming no Issue is matched by its text.
// It fails with a *RefusalError of reason RefusalNotFound when no entry names it, with an
// *AmbiguousError for a name that is the prefix of several ids, and with a *ConflictError when
// options.IfMatch is no longer the file's etag; nothing is written then.
func (s *Store) RemoveDep(ctx context.Context, ref string, dep string, options LinkOptions) (WriteResult, error) {
	return s.write(ctx, func(writes *ops.Ops) (nodestore.Written, error) {
		return writes.RemoveDep(ref, options.IfMatch, dep)
	})
}

// AddRelated links the Issue ref names to the Issue other names, writing other's id into the
// related list of the first, and returns the first as written; a link already there, on either
// Issue, leaves the file as it is. It fails with a *RefusalError for a link to itself and an other
// naming no Issue, with an *AmbiguousError for a name that is the prefix of several ids, and with
// a *ConflictError when options.IfMatch is no longer the file's etag; nothing is written then.
func (s *Store) AddRelated(ctx context.Context, ref string, other string, options LinkOptions) (WriteResult, error) {
	return s.write(ctx, func(writes *ops.Ops) (nodestore.Written, error) {
		return writes.AddRelated(ref, options.IfMatch, other)
	})
}

// RemoveRelated removes the link between the Issues ref and other name from the Issue holding it,
// the first, or failing that the other, and returns the holder as written; options.IfMatch is
// checked against the holder's file. It fails with a *RefusalError of reason RefusalNotFound when
// neither Issue holds the link, with an *AmbiguousError for a name that is the prefix of several
// ids, and with a *ConflictError when options.IfMatch is no longer the holder file's etag; nothing
// is written then.
func (s *Store) RemoveRelated(
	ctx context.Context,
	ref string,
	other string,
	options LinkOptions,
) (WriteResult, error) {
	return s.write(ctx, func(writes *ops.Ops) (nodestore.Written, error) {
		return writes.RemoveRelated(ref, options.IfMatch, other)
	})
}

// Move renames the Issue ref names, moves it below another Issue, or both, as to says, carrying
// its children along, as capcom mv does: a rename keeps the old id as an alias, so it still
// resolves, and rewrites every deps and related entry naming the Issue; a rename or a move below
// another Issue rewrites every Note Ref naming its file. On a handle opened WithLockCheck the
// Tree lock's warning is silent when the lock's purpose is the old id or the new one. It fails
// with ErrInvalidValue when to names neither a new id nor a new parent, with ErrInvalidID for a
// new id that is no valid id, with ErrExists for one another Issue or a Note already has, with
// ErrNotFound or an *AmbiguousError for an Issue or a parent that names no Issue or several, and
// with a *ConflictError when options.IfMatch is no longer the file's etag; any other refusal, such
// as a parent inside the Issue's own subtree, is an error naming the file. Nothing is moved then.
func (s *Store) Move(ctx context.Context, ref string, to Destination, options MoveOptions) (MoveResult, error) {
	if to.ID == "" && !to.IsReparented {
		return MoveResult{}, &mappedError{sentinel: ErrInvalidValue, cause: errNothingToMove}
	}
	if to.ID != "" {
		if err := ValidID(to.ID); err != nil {
			return MoveResult{}, err
		}
	}
	destination := nodestore.Destination{ID: to.ID, Parent: to.Parent, IsReparented: to.IsReparented}
	var moved nodestore.Moved
	written, err := s.writeNaming(ctx, func(writes *ops.Ops) (nodestore.Written, []string, error) {
		var err error
		// The tree problems beside the move concern other files only; the reads meet them there.
		moved, _, err = writes.MoveIssue(ref, destination, options.IfMatch)
		return moved.Written, []string{moved.OldID, moved.ID}, err
	})
	if err != nil {
		return MoveResult{}, err
	}
	return MoveResult{
		WriteResult:   written,
		OldID:         moved.OldID,
		OldPath:       moved.OldPath,
		RefsRewritten: slices.Clone(moved.RefsRewritten),
		Unread:        slices.Clone(moved.Unread),
		UnreadNotes:   slices.Clone(moved.UnreadNotes),
	}, nil
}

// Remove deletes the file of the Issue ref names, as capcom rm does, and drops every related entry
// of another Issue naming it; its aliases go with the file. It fails with a *DependentsError while
// other Issues depend on it, unless options.IsDroppingDeps, which drops their deps entries too,
// with ErrNotFound or an *AmbiguousError for a name that names no Issue or several, and with a
// *ConflictError when options.IfMatch is no longer the file's etag; an Issue with children is
// refused with an error naming the file. Nothing is removed then.
func (s *Store) Remove(ctx context.Context, ref string, options RemoveOptions) (RemoveResult, error) {
	var removed nodestore.Removed
	written, err := s.writeNaming(ctx, func(writes *ops.Ops) (nodestore.Written, []string, error) {
		var err error
		// The tree problems beside the removal concern other files only; the reads meet them there.
		removed, _, err = writes.RemoveIssue(ref, options.IfMatch, options.IsDroppingDeps)
		return nodestore.Written{ID: removed.ID, Path: removed.Path}, []string{removed.ID}, err
	})
	if err != nil {
		return RemoveResult{}, err
	}
	return RemoveResult{
		ID:             written.ID,
		Path:           written.Path,
		DepsDropped:    append([]string{}, removed.Dropped[nodestore.RefDeps]...),
		RelatedDropped: append([]string{}, removed.Dropped[nodestore.RefRelated]...),
		Unread:         slices.Clone(removed.Unread),
		Lock:           written.Lock,
	}, nil
}
