package store

import (
	"context"
	"slices"

	"github.com/airiclenz/capcom/internal/knowledge"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/ops"
)

// NewNote describes the Note AddNote writes.
type NewNote struct {
	// ID is the new Note's id, the caller's choice.
	ID string
	// Parent names the Note to add it below, by its id, one of its aliases or a prefix of one id;
	// "" places it at the top of the Knowledge tree.
	Parent string
	Title  string
	// Labels are its labels, kept once each, empty ones dropped.
	Labels []string
	// Refs are the files, directories and symbols it depends on, each a path relative to the
	// working tree root, optionally followed by # and a symbol; kept as given.
	Refs []string
	// Body is the markdown after the frontmatter; "" leaves the body empty.
	Body string
}

// NoteUpdate describes the changes UpdateNote makes to a Note. A nil field or an empty list leaves
// its part of the Note as it is; an update that changes nothing fails with ErrInvalidValue. The
// changes apply in this order: title, labels, Refs, the retired mark, the superseded-by list,
// Body, the replacements and the appends.
type NoteUpdate struct {
	// IfMatch is the etag the Note's file must still have, as Note returned it; "" skips the
	// check.
	IfMatch string
	Title   *string
	// AddLabels are labels to add, kept once each; RemoveLabels are removed after them.
	AddLabels    []string
	RemoveLabels []string
	// AddRefs are Refs to add, each of the form NewNote.Refs takes, kept once each; RemoveRefs are
	// removed after them.
	AddRefs    []string
	RemoveRefs []string
	// IsRetired retires the Note, so it and its subtree leave browsing, when true and clears its
	// retired mark when false.
	IsRetired *bool
	// AddSupersededBy name the Notes to add to its superseded-by list, by id, alias or id prefix;
	// each is written as the id it resolves to, once. RemoveSupersededBy name the entries to remove
	// after them; one matching no entry changes nothing.
	AddSupersededBy    []string
	RemoveSupersededBy []string
	// Body is the whole new body; nil keeps the body and "" empties it.
	Body *string
	// Replacements apply to the body in order, after Body, each to the body the ones before it
	// left.
	Replacements []Replacement
	// Appends are added to the end of the body in order, after the replacements.
	Appends []string
}

// NoteWriteResult is what AddNote and UpdateNote report once the write has landed: the Note's id,
// file and new etag, and, on a handle opened WithLockCheck, the Tree lock's warning.
type NoteWriteResult struct {
	WriteResult
	// UnresolvedRefs are the Refs the write added, and the Note keeps, that do not resolve in the
	// working tree or name a path git ignores, which capcom check fails on; nil when there are
	// none. The write has landed with them.
	UnresolvedRefs []RefWarning
}

// RefWarning is a Ref of a Note that does not resolve or names a path git ignores.
type RefWarning struct {
	// Ref is the Ref as the Note writes it.
	Ref string
	// Message says why it does not resolve.
	Message string
}

// NoteRemoveOptions are the optional parts of a RemoveNote.
type NoteRemoveOptions struct {
	// IfMatch is the etag the Note's file must still have; "" skips the check.
	IfMatch string
}

// NoteRemoveResult is what RemoveNote reports once the removal has landed.
type NoteRemoveResult struct {
	// ID is the id of the Note removed and Path its former file, relative to the working tree
	// root with forward slashes.
	ID   string
	Path string
	// SupersededByDropped are the ids of the Notes whose superseded-by entries naming the removed
	// Note were dropped, in tree order; never nil.
	SupersededByDropped []string
	// Unread are the files of other Notes that do not parse, so their entries naming the removed
	// Note were not checked and were left as they are.
	Unread []string
	// Lock is the warning of the worktree's Tree lock, set only on a handle opened WithLockCheck
	// while another session holds the lock; nil otherwise.
	Lock *LockWarning
}

// AddNote writes the new Note spec describes and returns it as written. None of the Note writes
// touches AGENTS.md or any other file outside the Knowledge tree: capcom agents refreshes the
// capcom block it carries. It fails with ErrInvalidID for an id that is no valid id, with
// ErrExists for one another Note already has as its id or one of its aliases, with ErrInvalidValue
// for a Ref of the wrong form or one inside the git directory, and with ErrNotFound or an
// *AmbiguousError for a parent that names no Note or several; nothing is written then.
func (s *Store) AddNote(ctx context.Context, spec NewNote) (NoteWriteResult, error) {
	if err := checkRefs(spec.Refs); err != nil {
		return NoteWriteResult{}, err
	}
	add := ops.NewNote{
		ID:     spec.ID,
		Parent: spec.Parent,
		Title:  spec.Title,
		Labels: slices.Clone(spec.Labels),
		Refs:   slices.Clone(spec.Refs),
	}
	if spec.Body != "" {
		body := spec.Body
		add.Body = func() (string, error) { return body, nil }
	}
	return s.writeNoteKeeping(ctx, func(notes *ops.Notes) (ops.NoteWritten, error) {
		return notes.Add(add)
	})
}

// UpdateNote applies change to the Note ref names, by its id, one of its aliases or a prefix of
// one id, and returns it as written; retiring and unretiring a Note is an update of its retired
// mark. It fails with ErrInvalidValue for an update that changes nothing or an added Ref of the
// wrong form or inside the git directory, with ErrNotFound or an *AmbiguousError for a name that
// names no Note or several, with a *RefusalError for a superseded-by entry naming the Note itself
// or no Note, with ErrRefused for a replacement whose old text is not in the body exactly once,
// with a *ConflictError when change.IfMatch is no longer the file's etag, and with a *FormatError
// for a retired mark or a superseded-by list the store's format does not admit yet; nothing is
// written then.
func (s *Store) UpdateNote(ctx context.Context, ref string, change NoteUpdate) (NoteWriteResult, error) {
	update := noteUpdateSpec(change)
	if isNoNoteChange(update) {
		return NoteWriteResult{}, &mappedError{sentinel: ErrInvalidValue, cause: ops.ErrNoChange}
	}
	if err := checkRefs(change.AddRefs); err != nil {
		return NoteWriteResult{}, err
	}
	return s.writeNoteKeeping(ctx, func(notes *ops.Notes) (ops.NoteWritten, error) {
		return notes.Update(ref, change.IfMatch, update)
	})
}

// MoveNote renames the Note ref names, moves it below another Note, or both, as to says, carrying
// its subtree along, as capcom know mv does: ref, and to.Parent when to.IsReparented, name a Note
// by its id, one of its aliases or a prefix of one id. A rename keeps the old id as an alias, so it
// still resolves, and rewrites every superseded-by entry naming the Note; a rename or a move below
// another Note rewrites every Note Ref naming its file. It fails as Move fails for an Issue;
// nothing is moved then.
func (s *Store) MoveNote(ctx context.Context, ref string, to Destination, options MoveOptions) (MoveResult, error) {
	destination, err := checkDestination(to)
	if err != nil {
		return MoveResult{}, err
	}
	var moved nodestore.Moved
	written, err := s.writeNote(ctx, func(notes *ops.Notes) (nodestore.Written, []string, error) {
		var err error
		// The tree problems beside the move concern other files only; the reads meet them there.
		moved, _, err = notes.Move(ref, destination, options.IfMatch)
		return moved.Written, []string{moved.OldID, moved.ID}, err
	})
	if err != nil {
		return MoveResult{}, err
	}
	return movedResult(written, moved), nil
}

// RemoveNote deletes the file of the Note ref names, by its id, one of its aliases or a prefix of
// one id, as capcom know rm does, and drops every superseded-by entry of another Note naming it;
// its aliases go with the file. It fails with ErrNotFound or an *AmbiguousError for a name that
// names no Note or several, and with a *ConflictError when options.IfMatch is no longer the file's
// etag; a Note with children is refused with an error naming the file. Nothing is removed then.
func (s *Store) RemoveNote(ctx context.Context, ref string, options NoteRemoveOptions) (NoteRemoveResult, error) {
	var removed nodestore.Removed
	written, err := s.writeNote(ctx, func(notes *ops.Notes) (nodestore.Written, []string, error) {
		var err error
		// The tree problems beside the removal concern other files only; the reads meet them there.
		removed, _, err = notes.Remove(ref, options.IfMatch)
		return nodestore.Written{ID: removed.ID, Path: removed.Path}, []string{removed.ID}, err
	})
	if err != nil {
		return NoteRemoveResult{}, err
	}
	return NoteRemoveResult{
		ID:                  written.ID,
		Path:                written.Path,
		SupersededByDropped: append([]string{}, removed.Dropped[nodestore.RefSupersededBy]...),
		Unread:              slices.Clone(removed.Unread),
		Lock:                written.Lock,
	}, nil
}

// writeNote runs op, one write of a Note, as writeNaming runs a write of an Issue, op returning
// the ids the write names for the Tree lock's warning. The Note writes run no sync hook, so none of
// them touches AGENTS.md.
func (s *Store) writeNote(
	ctx context.Context,
	op func(notes *ops.Notes) (nodestore.Written, []string, error),
) (WriteResult, error) {
	return s.writeShared(ctx, func(shared *sharedRoot) (nodestore.Written, []string, error) {
		return op(ops.NewNotes(shared.store, shared.index, nil))
	})
}

// writeNoteKeeping runs op, an add or an update of one Note, through writeNote and returns the
// Note as written with the added Refs it keeps that do not resolve.
func (s *Store) writeNoteKeeping(
	ctx context.Context,
	op func(notes *ops.Notes) (ops.NoteWritten, error),
) (NoteWriteResult, error) {
	var findings []knowledge.Finding
	written, err := s.writeNote(ctx, func(notes *ops.Notes) (nodestore.Written, []string, error) {
		noteWritten, err := op(notes)
		findings = noteWritten.Unresolved
		return noteWritten.Written, []string{noteWritten.ID}, err
	})
	if err != nil {
		return NoteWriteResult{}, err
	}
	result := NoteWriteResult{WriteResult: written}
	for _, finding := range findings {
		result.UnresolvedRefs = append(result.UnresolvedRefs, RefWarning{Ref: finding.Ref, Message: finding.Message})
	}
	return result, nil
}

// checkDestination returns the nodestore.Destination of to, failing with ErrInvalidValue when to
// names neither a new id nor a new parent and with ErrInvalidID for a new id that is no valid id.
func checkDestination(to Destination) (nodestore.Destination, error) {
	if to.ID == "" && !to.IsReparented {
		return nodestore.Destination{}, &mappedError{sentinel: ErrInvalidValue, cause: errNothingToMove}
	}
	if to.ID != "" {
		if err := ValidID(to.ID); err != nil {
			return nodestore.Destination{}, err
		}
	}
	return nodestore.Destination{ID: to.ID, Parent: to.Parent, IsReparented: to.IsReparented}, nil
}

// movedResult is the MoveResult of moved, a node the move took to the file written names.
func movedResult(written WriteResult, moved nodestore.Moved) MoveResult {
	return MoveResult{
		WriteResult:   written,
		OldID:         moved.OldID,
		OldPath:       moved.OldPath,
		RefsRewritten: slices.Clone(moved.RefsRewritten),
		Unread:        slices.Clone(moved.Unread),
		UnreadNotes:   slices.Clone(moved.UnreadNotes),
	}
}

// checkRefs checks the form of every one of refs, failing with ErrInvalidValue on the first of the
// wrong form: an empty path, or one that is absolute or climbs out of the working tree.
func checkRefs(refs []string) error {
	for _, ref := range refs {
		if err := knowledge.ValidateRef(ref); err != nil {
			return &mappedError{sentinel: ErrInvalidValue, cause: err}
		}
	}
	return nil
}

// noteUpdateSpec is the ops.NoteUpdate of change.
func noteUpdateSpec(change NoteUpdate) ops.NoteUpdate {
	replacements := make([]ops.Replacement, 0, len(change.Replacements))
	for _, replacement := range change.Replacements {
		replacements = append(replacements, ops.Replacement{Old: replacement.Old, New: replacement.New})
	}
	return ops.NoteUpdate{
		Title:            change.Title,
		AddLabels:        change.AddLabels,
		RemoveLabels:     change.RemoveLabels,
		AddRefs:          change.AddRefs,
		RemoveRefs:       change.RemoveRefs,
		IsRetired:        change.IsRetired,
		AddSuccessors:    change.AddSupersededBy,
		RemoveSuccessors: change.RemoveSupersededBy,
		Body:             change.Body,
		Replacements:     replacements,
		Appends:          change.Appends,
	}
}

// isNoNoteChange reports whether update names no change at all.
func isNoNoteChange(update ops.NoteUpdate) bool {
	return update.Title == nil && update.IsRetired == nil && update.Body == nil &&
		len(update.AddLabels) == 0 && len(update.RemoveLabels) == 0 &&
		len(update.AddRefs) == 0 && len(update.RemoveRefs) == 0 &&
		len(update.AddSuccessors) == 0 && len(update.RemoveSuccessors) == 0 &&
		len(update.Replacements) == 0 && len(update.Appends) == 0
}
