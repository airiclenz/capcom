package lock

import (
	"fmt"
	"slices"
	"time"
)

// claimsGuardKey names the guard file AcquireIssue holds across every worktree of the clone. No
// worktree has this key: theirs are MainWorktreeKey and `wt-<name>`.
const claimsGuardKey = "_claims"

// TakenError reports an Issue claimed in another worktree of the clone: a live lock there has the
// Issue as its purpose.
type TakenError struct {
	// Held is that worktree's lock.
	Held *HeldError
}

// Error names the record file, then gives Message.
func (e *TakenError) Error() string {
	return e.Held.Path + ": " + e.Message()
}

// Message names the worktree, then the holder, purpose and age of its lock.
func (e *TakenError) Message() string {
	return fmt.Sprintf("taken in worktree %s: %s", e.Held.Status.Key, e.Held.Message())
}

// Unwrap returns Held.
func (e *TakenError) Unwrap() error {
	return e.Held
}

// IssueClaim is the lock AcquireIssue took and what it saw in the other worktrees without refusing.
type IssueClaim struct {
	// Status is this worktree's lock, with its Token.
	Status Status
	// IsResumed reports that the lock was resumed rather than freshly acquired.
	IsResumed bool
	// Stale is every stale lock of another worktree with the Issue as its purpose, ordered by key.
	Stale []*HeldError
	// Problems holds one entry per record of another worktree that could not be read as a lock, so
	// it is unknown whether the Issue is claimed there.
	Problems []RecordProblem
}

// TakenBy returns the live lock of a worktree other than o.Key whose purpose is one of names, the
// id and the aliases of one Issue, and false when there is none. A stale lock takes nothing.
func (o Overview) TakenBy(names ...string) (Status, bool) {
	for _, status := range o.claimsElsewhere(names) {
		if !status.IsStale {
			return status, true
		}
	}
	return Status{}, false
}

// claimsElsewhere returns every held lock, stale or not, of a worktree other than o.Key whose
// purpose is one of names, ordered by key.
func (o Overview) claimsElsewhere(names []string) []Status {
	var claims []Status
	for _, status := range o.Locks {
		if status.Key != o.Key && slices.Contains(names, status.Record.Purpose) {
			claims = append(claims, status)
		}
	}
	return claims
}

// AcquireIssue takes this worktree's lock for claim as Acquire does, without taking over a stale
// one, unless another worktree of the clone has claimed the Issue that answers to names, its id and
// aliases: a live lock there with one of them as its purpose fails with a *TakenError and nothing is
// written. The look at the other worktrees and the acquire run under one guard for the whole clone,
// so of several AcquireIssue calls for one Issue at the same moment only one succeeds.
//
// The look comes before a resume too: a lock a plain Acquire took never looked, and one that went
// stale and was renewed may have been overtaken while it was.
func (w Worktree) AcquireIssue(claim Claim, names []string, token string) (IssueClaim, error) {
	var acquired IssueClaim
	err := w.locks.withGuard(claimsGuardKey, func(now time.Time) error {
		overview, err := w.Overview()
		if err != nil {
			return err
		}
		if acquired.Stale, err = w.locks.refuseTaken(overview, names, now); err != nil {
			return err
		}
		for _, problem := range overview.Problems {
			if problem.Key != w.key {
				acquired.Problems = append(acquired.Problems, problem)
			}
		}
		acquired.Status, acquired.IsResumed, err = w.Acquire(claim, token, false)
		return err
	})
	return acquired, err
}

// refuseTaken fails with a *TakenError when a live lock of another worktree in overview has one of
// names as its purpose, and otherwise returns the stale ones that do.
func (l *Locks) refuseTaken(overview Overview, names []string, now time.Time) ([]*HeldError, error) {
	if taken, isTaken := overview.TakenBy(names...); isTaken {
		return nil, &TakenError{Held: l.heldError(taken, now)}
	}
	var stale []*HeldError
	for _, status := range overview.claimsElsewhere(names) {
		stale = append(stale, l.heldError(status, now))
	}
	return stale, nil
}

// CheckTaken fails with a *TakenError when another worktree of the clone has claimed the Issue that
// answers to names, as AcquireIssue does, and creates nothing.
func (w Worktree) CheckTaken(names []string) error {
	overview, err := w.Overview()
	if err != nil {
		return err
	}
	_, err = w.locks.refuseTaken(overview, names, time.Now().UTC())
	return err
}
