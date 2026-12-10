package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/airiclenz/capcom/internal/batch"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/ops"
	"github.com/airiclenz/capcom/internal/stage"
)

// Op is one write of the batch Apply runs: a CreateOp, an UpdateOp, a DepAddOp, a CloseOp or a
// LogOp, the writes capcom apply takes. Pass each op by value; no other type is an Op.
type Op interface {
	isOp()
}

// CreateOp creates the Issue Issue describes, as Create does. A zero Issue.Created records the
// batch's time.
type CreateOp struct {
	Issue NewIssue
}

// UpdateOp applies Change to the Issue Ref names, as Update does; Change.IfMatch is its if-match
// etag. A Change that changes nothing fails the batch with ErrInvalidValue.
type UpdateOp struct {
	Ref    string
	Change IssueUpdate
}

// DepAddOp makes the Issue Ref names depend on the Issue Dep names, as AddDep does.
type DepAddOp struct {
	Ref     string
	Dep     string
	Options LinkOptions
}

// CloseOp closes the Issue Ref names with Reason, which must not be blank, as CloseIssue does,
// recording the batch's time as its closed time.
type CloseOp struct {
	Ref     string
	Reason  string
	Options CloseOptions
}

// LogOp appends Text, which must not be blank, to the Log of the Issue Ref names, as AppendLog
// does, dated the batch's day in the local time zone and attributed to Options.Author.
type LogOp struct {
	Ref     string
	Text    string
	Options LogOptions
}

func (CreateOp) isOp() {}
func (UpdateOp) isOp() {}
func (DepAddOp) isOp() {}
func (CloseOp) isOp()  {}
func (LogOp) isOp()    {}

// ApplyResult is what Apply reports once every write of the batch has landed.
type ApplyResult struct {
	// Ops holds one result per op, in the order of the ops: the Issue the op wrote, at the path and
	// with the etag the op left it. A later op of the batch on the same Issue moves or rewrites it
	// further, so the last op on an Issue gives its file as written.
	Ops []OpResult
	// NowReady are the ids of the Issues that existed before the batch, were not Ready then and
	// are Ready after it, in tree order; never nil.
	NowReady []string
	// Lock is the warning of the worktree's Tree lock, set only on a handle opened WithLockCheck
	// while another session holds the lock and an op of the batch writes an Issue other than the
	// lock's purpose; nil otherwise.
	Lock *LockWarning
}

// OpResult is the Issue one op of a batch wrote.
type OpResult struct {
	// ID is the id of the Issue written.
	ID string
	// Path is the Issue's file as the op left it, relative to the working tree root with forward
	// slashes.
	Path string
	// ETag identifies the file's content as the op left it.
	ETag string
}

// BatchError is the failure of one op of a batch Apply ran; nothing of the batch is written. It
// matches what Err matches: the failure the op's own write method gives, such as ErrNotFound, an
// *AmbiguousError, a *ConflictError, a *RefusalError or a *FormatError.
type BatchError struct {
	// Index is the op's place in the ops Apply was given, counted from 0, and Op the op itself.
	Index int
	Op    Op
	// Err is the op's failure.
	Err error
}

// Error renders "batch op <index> (<op>): <failure>", the op named as capcom apply names it.
func (e *BatchError) Error() string {
	return fmt.Sprintf("batch op %d (%s): %v", e.Index, kindOf(e.Op), e.Err)
}

// Unwrap returns the op's failure, so errors.Is and errors.As see through to it.
func (e *BatchError) Unwrap() error {
	return e.Err
}

// Apply runs operations in order as one batch, as capcom apply runs an apply file, and writes all
// of them or none: each op is staged in memory against the Issues as the ops before it left them,
// and the files land together only once every op has passed. The first op that fails stops the
// batch with a *BatchError naming it, and nothing is written. An op that is no Op Apply knows, or
// an UpdateOp that changes nothing, fails the same way before any op runs.
//
// One time serves the whole batch: a create and a close record it in UTC to the second, a log
// dates its entry with it in the local time zone. An if-match etag is compared with the etag the
// Issue's file had before the batch, even after an earlier op changed or moved it, a mismatch
// failing with a *ConflictError; one on an Issue an earlier op created fails with
// ErrInvalidValue. Closing an Issue already closed, by the batch or before it, fails with
// ErrRefused, as does a CloseOp status outside the done and dropped categories.
//
// Once every op has passed, a context that has ended writes nothing and returns its error. A file
// that changed on disk between the ops and the landing, outside this process, fails the batch
// with a *ConflictError, and a file that appeared where the batch creates one with ErrExists;
// nothing is written then either.
func (s *Store) Apply(ctx context.Context, operations []Op) (ApplyResult, error) {
	staged, err := batchOps(operations)
	if err != nil {
		return ApplyResult{}, err
	}
	var outcome batch.Outcome
	warning, err := s.writeOnRoot(ctx, func(shared *sharedRoot) ([][]string, error) {
		ran, runErr := runBatch(ctx, shared, operations, staged)
		if runErr != nil {
			return nil, runErr
		}
		outcome = ran
		writes := make([][]string, 0, len(ran.Results))
		for _, result := range ran.Results {
			writes = append(writes, []string{result.ID})
		}
		return writes, nil
	})
	if err != nil {
		return ApplyResult{}, err
	}
	return applyResult(outcome, warning), nil
}

// runBatch runs staged, the batch ops of operations, on the root's store over a fresh overlay and,
// unless ctx has ended by then, lands every staged write as one plan. A failure maps onto this
// package's errors: an op's onto a *BatchError (fromBatch), the landing's as nodestore types a
// batch's commit failure.
func runBatch(
	ctx context.Context,
	shared *sharedRoot,
	operations []Op,
	staged []batch.Op,
) (batch.Outcome, error) {
	overlay := stage.New(shared.store)
	writes := ops.Staged(shared.store, overlay, shared.store.RequireFormat, overlay.Catalog(shared.index))
	outcome, err := batch.Run(writes, overlay, staged, time.Now())
	if err != nil {
		return batch.Outcome{}, fromBatch(operations, err)
	}
	if err := ctx.Err(); err != nil {
		return batch.Outcome{}, err
	}
	// The plan's warnings are cleanups that failed once every file landed, such as an emptied
	// directory left in place; like the effects of a single write, the package does not report them.
	if _, err := overlay.Plan().Apply(); err != nil {
		var created []nodestore.Written
		for _, result := range outcome.Results {
			if result.Kind == batch.KindCreate {
				created = append(created, result.Written)
			}
		}
		return batch.Outcome{}, fromWrite(nodestore.Issues(shared.store, nil).CommitFailure(err, created))
	}
	return outcome, nil
}

// batchOps converts operations into the ops batch.Run runs, each at its place counted from 1. An
// op of a type Apply does not know, and an UpdateOp that changes nothing, is a *BatchError.
func batchOps(operations []Op) ([]batch.Op, error) {
	converted := make([]batch.Op, 0, len(operations))
	for index, op := range operations {
		staged, err := batchOp(op)
		if err != nil {
			return nil, &BatchError{Index: index, Op: op, Err: err}
		}
		staged.Position = index + 1
		converted = append(converted, staged)
	}
	return converted, nil
}

// batchOp converts op into the batch op that runs it.
func batchOp(op Op) (batch.Op, error) {
	converted := batch.Op{Kind: kindOf(op)}
	switch op := op.(type) {
	case CreateOp:
		converted.ID = op.Issue.ID
		converted.Create = newIssueSpec(op.Issue)
		if op.Issue.Created.IsZero() {
			converted.Create.Created = time.Time{} // batch.Run records the batch's time
		}
	case UpdateOp:
		converted.ID, converted.IfMatch = op.Ref, op.Change.IfMatch
		converted.Update = issueUpdateSpec(op.Change)
		if converted.Update.IsEmpty() {
			return batch.Op{}, &mappedError{sentinel: ErrInvalidValue, cause: ops.ErrNoChange}
		}
	case DepAddOp:
		converted.ID, converted.IfMatch, converted.Dep = op.Ref, op.Options.IfMatch, op.Dep
	case CloseOp:
		converted.ID, converted.IfMatch = op.Ref, op.Options.IfMatch
		converted.Status, converted.Reason = op.Options.Status, op.Reason
	case LogOp:
		converted.ID, converted.IfMatch = op.Ref, op.Options.IfMatch
		converted.Text, converted.Author = op.Text, op.Options.Author
	default:
		return batch.Op{}, fmt.Errorf("%w: %T is no batch op; pass each op by value", ErrInvalidValue, op)
	}
	return converted, nil
}

// kindOf names the write op is, as capcom apply's op key names it; "" for no Op Apply knows.
func kindOf(op Op) batch.Kind {
	switch op.(type) {
	case CreateOp:
		return batch.KindCreate
	case UpdateOp:
		return batch.KindUpdate
	case DepAddOp:
		return batch.KindDepAdd
	case CloseOp:
		return batch.KindClose
	case LogOp:
		return batch.KindLog
	}
	return ""
}

// fromBatch maps err, the failure of batch.Run over operations, onto this package's errors: an
// op's failure onto a *BatchError wrapping it as fromBatchOp maps it, any other failure as
// fromWrite maps it.
func fromBatch(operations []Op, err error) error {
	var failed *batch.OpError
	if !errors.As(err, &failed) {
		return fromWrite(err)
	}
	index := failed.Index - 1
	return &BatchError{Index: index, Op: operations[index], Err: fromBatchOp(failed.Err)}
}

// fromBatchOp maps the failure of one op of a batch: an if-match on an Issue the batch created
// onto ErrInvalidValue, a close to a status outside the closed categories onto ErrRefused, and any
// other failure as fromWrite maps a single write's.
func fromBatchOp(err error) error {
	var category *batch.CategoryError
	switch {
	case errors.Is(err, batch.ErrIfMatchCreated):
		return &mappedError{sentinel: ErrInvalidValue, cause: err}
	case errors.As(err, &category):
		return &mappedError{sentinel: ErrRefused, cause: err}
	}
	return fromWrite(err)
}

// applyResult is the ApplyResult of outcome, carrying warning as its Tree lock warning.
func applyResult(outcome batch.Outcome, warning *LockWarning) ApplyResult {
	results := make([]OpResult, 0, len(outcome.Results))
	for _, result := range outcome.Results {
		results = append(results, OpResult{ID: result.ID, Path: result.Path, ETag: result.ETag})
	}
	return ApplyResult{Ops: results, NowReady: outcome.NowReady, Lock: warning}
}
