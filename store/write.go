package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/lock"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/ops"
	"github.com/airiclenz/capcom/internal/proc"
	istore "github.com/airiclenz/capcom/internal/store"
)

// Create writes the new Issue spec describes and returns it as written. It fails with ErrInvalidID
// for an id that is no valid id, with ErrExists for one an Issue already has, with
// ErrInvalidValue for a value the store does not accept, with ErrRefused for a status in the done
// or dropped category or a standing mark the status forbids, with ErrNotFound or an
// *AmbiguousError for a parent or a dependency that names no Issue or several, and with a
// *FormatError for an ext map the store's format does not admit yet; nothing is written then.
func (s *Store) Create(ctx context.Context, spec NewIssue) (WriteResult, error) {
	return s.write(ctx, func(writes *ops.Ops) (nodestore.Written, error) {
		created, err := writes.CreateIssue(newIssueSpec(spec))
		return created.Written, err
	})
}

// Update applies change to the Issue ref names, as Issue resolves a name, and returns it as
// written. It fails with ErrInvalidValue for an update that changes nothing or a value the store
// does not accept, with ErrRefused for a status move the status rules forbid or a replacement
// whose old text is not in the body exactly once, with a *ConflictError when change.IfMatch is no
// longer the file's etag, and with a *FormatError for an ext map the store's format does not
// admit yet; nothing is written then.
func (s *Store) Update(ctx context.Context, ref string, change IssueUpdate) (WriteResult, error) {
	return s.write(ctx, func(writes *ops.Ops) (nodestore.Written, error) {
		return writes.UpdateIssue(ref, change.IfMatch, issueUpdateSpec(change))
	})
}

// Claim moves the Issue ref names to the first status of the doing category, as capcom start does,
// without taking the Tree lock, and returns it as written. It fails with ErrRefused for an Issue
// the status rules keep from moving there, such as a closed or a standing one, or when the config
// declares no doing status, and with a *ConflictError when options.IfMatch is no longer the file's
// etag; nothing is written then.
func (s *Store) Claim(ctx context.Context, ref string, options ClaimOptions) (WriteResult, error) {
	return s.write(ctx, func(writes *ops.Ops) (nodestore.Written, error) {
		return writes.Claim(ref, options.IfMatch)
	})
}

// CloseIssue closes the Issue ref names with reason, which must not be blank, recording now as its
// closed time, and returns it as written with the todo Issues the close made Ready. It fails with
// ErrInvalidValue for a blank reason or an undeclared status, with ErrRefused for a closed or a
// standing Issue or a status outside the done and dropped categories, and with a *ConflictError
// when options.IfMatch is no longer the file's etag; nothing is written then.
func (s *Store) CloseIssue(
	ctx context.Context,
	ref string,
	reason string,
	options CloseOptions,
) (CloseResult, error) {
	var newlyReady []string
	written, err := s.write(ctx, func(writes *ops.Ops) (nodestore.Written, error) {
		status, err := targetStatus(writes.Store().Config, options.Status, config.CategoryDone)
		if err != nil {
			return nodestore.Written{}, err
		}
		closed, err := writes.Close(ref, options.IfMatch, status, reason, now())
		newlyReady = closed.NewlyReady
		return closed.Written, err
	})
	if err != nil {
		return CloseResult{}, err
	}
	return CloseResult{WriteResult: written, NewlyReady: newlyReady}, nil
}

// Reopen moves the closed Issue ref names out of the done and dropped categories with reason,
// which must not be blank, clears its closed time and reason, logs "reopened: <reason>" by
// options.Author, and returns it as written. It fails with ErrInvalidValue for a blank reason, an
// undeclared status or an author a Log entry cannot hold, with ErrRefused for an Issue that is not
// closed or a status in the done or dropped category, and with a *ConflictError when
// options.IfMatch is no longer the file's etag; nothing is written then.
func (s *Store) Reopen(
	ctx context.Context,
	ref string,
	reason string,
	options ReopenOptions,
) (WriteResult, error) {
	return s.write(ctx, func(writes *ops.Ops) (nodestore.Written, error) {
		status, err := targetStatus(writes.Store().Config, options.Status, config.CategoryTodo)
		if err != nil {
			return nodestore.Written{}, err
		}
		return writes.Reopen(ref, options.IfMatch, status, reason, options.Author, time.Now())
	})
}

// AppendLog appends text, which must not be blank, to the Log of the Issue ref names, dated today
// in the local time zone, as capcom log dates it, and attributed to options.Author, and returns the Issue as written. It fails with
// ErrInvalidValue for a blank text or an author a Log entry cannot hold, and with a
// *ConflictError when options.IfMatch is no longer the file's etag; nothing is written then.
func (s *Store) AppendLog(
	ctx context.Context,
	ref string,
	text string,
	options LogOptions,
) (WriteResult, error) {
	return s.write(ctx, func(writes *ops.Ops) (nodestore.Written, error) {
		return writes.AppendLog(ref, options.IfMatch, text, options.Author, time.Now())
	})
}

// write runs op, one write of an Issue, under the root's mutex once the shared index is up to
// date with the files on disk, and returns the Issue op wrote; writeOnRoot brings the index up to
// date again after it. On a handle opened WithLockCheck the result carries the Tree lock's
// warning. A failure of op maps onto this package's errors (fromWrite).
func (s *Store) write(
	ctx context.Context,
	op func(writes *ops.Ops) (nodestore.Written, error),
) (WriteResult, error) {
	return s.writeNaming(ctx, func(writes *ops.Ops) (nodestore.Written, []string, error) {
		written, err := op(writes)
		return written, []string{written.ID}, err
	})
}

// writeNaming runs op as write runs it, op returning beside the Issue it wrote the ids the write
// names for the Tree lock's warning: a move names the Issue's old id and its new one, as the
// capcom command notes a move.
func (s *Store) writeNaming(
	ctx context.Context,
	op func(writes *ops.Ops) (nodestore.Written, []string, error),
) (WriteResult, error) {
	return s.writeShared(ctx, func(shared *sharedRoot) (nodestore.Written, []string, error) {
		return op(ops.New(shared.store, shared.index))
	})
}

// writeShared runs op, one write of an Issue or a Note on the root's open store and index, as
// writeNaming runs a write of an Issue: through writeOnRoot, its failure mapped by fromWrite, the
// result carrying the Tree lock's warning on a handle opened WithLockCheck for the ids op returns.
func (s *Store) writeShared(
	ctx context.Context,
	op func(shared *sharedRoot) (nodestore.Written, []string, error),
) (WriteResult, error) {
	var result WriteResult
	warning, err := s.writeOnRoot(ctx, func(shared *sharedRoot) ([][]string, error) {
		written, ids, err := op(shared)
		if err != nil {
			return nil, fromWrite(err)
		}
		result = WriteResult{ID: written.ID, Path: written.Path, ETag: written.ETag}
		return [][]string{ids}, nil
	})
	if err != nil {
		return WriteResult{}, err
	}
	result.Lock = warning
	return result, nil
}

// writeOnRoot runs op, the writes of one call, on the root's open store and index under the
// root's mutex once the shared index is up to date with the files on disk and the handle has noted
// the outside changes that refresh found. After op, failed or not, it brings the index up to date
// again, straight through the index's write pass when op succeeded, and takes it as the baseline
// of the handle's Refresh, so the handle never reports its own writes: a rename's rewritten
// dependents, a moved subtree and the files an all-or-none batch put back included. op returns,
// for each write it made, the ids that write names, and its failure as the caller is to see it. On
// a handle opened WithLockCheck, a successful op gets the Tree lock's warning for those writes,
// nil otherwise.
func (s *Store) writeOnRoot(
	ctx context.Context,
	op func(shared *sharedRoot) ([][]string, error),
) (*LockWarning, error) {
	var warning *LockWarning
	err := s.read(ctx, func(shared *sharedRoot) error {
		writes, err := op(shared)
		s.changes.rebaseline(shared.index, err == nil)
		if err != nil {
			return err
		}
		if s.settings.isLockChecked {
			warning = lockWarning(shared.store, writes)
		}
		return nil
	})
	return warning, err
}

// lockWarning returns the warning of the writes whose ids writes lists, one list per write, while
// another session holds the worktree's Tree lock, or nil when the writes stay silent: the lock is
// free or orphaned, every write names its purpose, or the process descends from its holder
// process. Unlike the capcom command, it never renews the holder's heartbeat: the package never
// takes, renews or breaks a lock. A record that cannot be read gives a warning carrying the
// failure.
func lockWarning(opened *istore.Store, writes [][]string) *LockWarning {
	worktree := lock.ForWorktree(opened)
	_, err := worktree.Check("")
	if err == nil {
		return nil
	}
	var held *lock.HeldError
	if !errors.As(err, &held) {
		return &LockWarning{RecordPath: worktree.RecordPath(), Err: err}
	}
	record := held.Status.Record
	if namesOnly(writes, record.Purpose) {
		return nil
	}
	if record.Process != nil && held.Status.HeldBy(proc.Ancestry()) {
		return nil
	}
	return &LockWarning{
		RecordPath:   held.Path,
		Holder:       record.Holder,
		Purpose:      record.Purpose,
		Age:          held.Age,
		HeartbeatAge: held.HeartbeatAge,
		IsStale:      held.Status.IsStale,
	}
}

// namesOnly reports whether every write in writes names the Issue whose id is purpose, as the
// capcom command judges its writes against the Tree lock.
func namesOnly(writes [][]string, purpose string) bool {
	for _, ids := range writes {
		if !slices.Contains(ids, purpose) {
			return false
		}
	}
	return true
}

// targetStatus returns the status a close or reopen moves an Issue to: given when it is set, which
// must be declared, else the first status of category. Whether given lies in the right category
// is judged by the close or reopen itself.
func targetStatus(cfg config.Config, given string, category config.Category) (string, error) {
	if given == "" {
		status, _ := cfg.DefaultStatus(category) // config guarantees a todo and a done status
		return status, nil
	}
	if err := ops.CheckStatus(cfg, given); err != nil {
		return "", err
	}
	return given, nil
}

// newIssueSpec is the ops.NewIssue of spec, created now when spec names no time.
func newIssueSpec(spec NewIssue) ops.NewIssue {
	created := spec.Created.UTC().Truncate(time.Second)
	if spec.Created.IsZero() {
		created = now()
	}
	converted := ops.NewIssue{
		ID:         spec.ID,
		Parent:     spec.Parent,
		Title:      spec.Title,
		Status:     spec.Status,
		Type:       spec.Type,
		Priority:   spec.Priority,
		Labels:     slices.Clone(spec.Labels),
		Plan:       spec.Plan,
		Deps:       slices.Clone(spec.Deps),
		IsStanding: spec.IsStanding,
		Ext:        spec.Ext,
		Created:    created,
	}
	if spec.Body != "" {
		body := spec.Body
		converted.Body = func() (string, error) { return body, nil }
	}
	return converted
}

// issueUpdateSpec is the ops.IssueUpdate of change.
func issueUpdateSpec(change IssueUpdate) ops.IssueUpdate {
	replacements := make([]ops.Replacement, 0, len(change.Replacements))
	for _, replacement := range change.Replacements {
		replacements = append(replacements, ops.Replacement{Old: replacement.Old, New: replacement.New})
	}
	return ops.IssueUpdate{
		Title:        change.Title,
		Status:       change.Status,
		Type:         change.Type,
		Priority:     change.Priority,
		Plan:         change.Plan,
		IsStanding:   change.IsStanding,
		AddLabels:    change.AddLabels,
		RemoveLabels: change.RemoveLabels,
		Replacements: replacements,
		Appends:      change.Appends,
		SetExt:       change.SetExt,
		UnsetExt:     change.UnsetExt,
	}
}

// now is the current time in UTC to the second, as capcom stores the times it records.
func now() time.Time {
	return time.Now().UTC().Truncate(time.Second)
}
