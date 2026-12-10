package store_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/airiclenz/capcom/store"
)

const (
	// concurrentWorkers is how many goroutines the mixed test runs, alternating between two
	// handles of one root.
	concurrentWorkers = 8
	// concurrentSteps is how many calls each worker of the mixed test makes.
	concurrentSteps = 50
	// handoffStep is the step at which workers 0 to 3 hand an Issue over: one closes or moves it,
	// the next writes it through the other handle with no read between.
	handoffStep = 10
	// conflictRounds is how many times two writes race with one etag.
	conflictRounds = 10
)

// handoffs are the signals the closing and the moving worker give once their write returned.
type handoffs struct {
	closed chan struct{}
	moved  chan struct{}
}

// workerIssue is the id of the Issue worker owns in the mixed test.
func workerIssue(worker int) string {
	return fmt.Sprintf("worker-%d", worker)
}

// workerTitle is the title worker gives its own Issue at step.
func workerTitle(worker, step int) string {
	return fmt.Sprintf("Worker %d step %d", worker, step)
}

// sharedEntry is the Log text worker appends to the shared Issue at step.
func sharedEntry(worker, step int) string {
	return fmt.Sprintf("worker %d step %d", worker, step)
}

// createdIssue is the id of the Issue worker creates at step.
func createdIssue(worker, step int) string {
	return fmt.Sprintf("w%d-s%d", worker, step)
}

// isLogStep reports whether a worker's call at step appends to the shared Issue's Log.
func isLogStep(worker, step int) bool {
	return step%6 == 0 && !isHandoffStep(worker, step)
}

// isCreateStep reports whether a worker's call at step creates an Issue.
func isCreateStep(worker, step int) bool {
	return step%6 == 3 && !isHandoffStep(worker, step)
}

// isHandoffStep reports whether a worker's call at step is its part in a handoff.
func isHandoffStep(worker, step int) bool {
	return step == handoffStep && worker < 4
}

// mixedStep makes worker's call at step through handle: a write of the shared Issue's Log, of the
// worker's own Issue or of a new one, a read, or the worker's part in a handoff.
func mixedStep(ctx context.Context, handle *store.Store, worker, step int, signals handoffs) error {
	own := workerIssue(worker)
	author := store.LogOptions{Author: own}
	switch {
	case isHandoffStep(worker, step):
		return handoffStepOf(ctx, handle, worker, signals)
	case isLogStep(worker, step) && step%12 == 0:
		_, err := handle.AppendLog(ctx, "shared-log", sharedEntry(worker, step), author)
		return err
	case isLogStep(worker, step):
		_, err := handle.Apply(ctx, []store.Op{
			store.LogOp{Ref: "shared-log", Text: sharedEntry(worker, step), Options: author},
		})
		return err
	case step%6 == 1:
		title := workerTitle(worker, step)
		_, err := handle.Update(ctx, own, store.IssueUpdate{Title: &title})
		return err
	case step%6 == 2:
		if _, err := handle.Issue(ctx, own); err != nil {
			return err
		}
		_, err := handle.Ready(ctx, store.ReadyOptions{})
		return err
	case isCreateStep(worker, step):
		created := createdIssue(worker, step)
		if _, err := handle.Create(ctx, store.NewIssue{ID: created, Title: "Created " + created}); err != nil {
			return err
		}
		_, err := handle.Claim(ctx, created, store.ClaimOptions{})
		return err
	case step%6 == 4:
		if _, err := handle.Search(ctx, "worker", store.SearchOptions{}); err != nil {
			return err
		}
		_, err := handle.Tree(ctx, store.TreeOptions{IsClosedIncluded: true})
		return err
	case step%12 == 5:
		_, err := handle.CloseIssue(ctx, own, "closed by its worker", store.CloseOptions{})
		return err
	default:
		_, err := handle.Reopen(ctx, own, "reopened by its worker", store.ReopenOptions{})
		return err
	}
}

// handoffStepOf makes worker's part in a handoff: worker 0 closes an Issue that worker 1 then logs
// to, and worker 2 moves an Issue that worker 3 then updates. The closing and the moving worker
// signal once their write returned, whether or not it failed.
func handoffStepOf(ctx context.Context, handle *store.Store, worker int, signals handoffs) error {
	switch worker {
	case 0:
		defer close(signals.closed)
		_, err := handle.CloseIssue(ctx, "closed-then-logged", "closed by worker 0", store.CloseOptions{})
		return err
	case 1:
		<-signals.closed
		_, err := handle.AppendLog(ctx, "closed-then-logged", "logged after the close", store.LogOptions{})
		return err
	case 2:
		defer close(signals.moved)
		to := store.Destination{Parent: "new-home", IsReparented: true}
		_, err := handle.Move(ctx, "moved-then-updated", to, store.MoveOptions{})
		return err
	default:
		<-signals.moved
		title := "Updated after the move"
		_, err := handle.Update(ctx, "moved-then-updated", store.IssueUpdate{Title: &title})
		return err
	}
}

func TestConcurrent_MixedCallsOverTwoHandlesOfOneRoot_LoseNoWrite(t *testing.T) {
	root, first := initWriteStore(t)
	second := openStore(t, root)
	handles := []*store.Store{first, second}
	for _, id := range []string{"shared-log", "closed-then-logged", "moved-then-updated", "new-home"} {
		mustCreate(t, first, store.NewIssue{ID: id, Title: "Issue " + id})
	}
	for worker := range concurrentWorkers {
		mustCreate(t, first, store.NewIssue{ID: workerIssue(worker), Title: "Worker"})
	}
	ctx := context.Background()
	signals := handoffs{closed: make(chan struct{}), moved: make(chan struct{})}
	failures := make(chan error, concurrentWorkers*concurrentSteps)
	var waitGroup sync.WaitGroup

	for worker := range concurrentWorkers {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			for step := range concurrentSteps {
				if err := mixedStep(ctx, handles[worker%2], worker, step, signals); err != nil {
					failures <- fmt.Errorf("worker %d step %d: %w", worker, step, err)
				}
			}
		}()
	}
	waitGroup.Wait()
	close(failures)

	for err := range failures {
		t.Errorf("concurrent call failed: %v", err)
	}
	sharedLog := mustRead(t, second, "shared-log")
	for worker := range concurrentWorkers {
		for step := range concurrentSteps {
			if isLogStep(worker, step) && !strings.Contains(sharedLog.Body, ": "+sharedEntry(worker, step)+"\n") {
				t.Errorf("shared-log Log lacks the entry %q", sharedEntry(worker, step))
			}
			if isCreateStep(worker, step) && mustRead(t, first, createdIssue(worker, step)).Category != store.CategoryDoing {
				t.Errorf("%s is not claimed", createdIssue(worker, step))
			}
		}
		lastTitle := workerTitle(worker, concurrentSteps-1)
		if got := mustRead(t, second, workerIssue(worker)).Title; got != lastTitle {
			t.Errorf("%s title = %q, want %q", workerIssue(worker), got, lastTitle)
		}
	}
	closed := mustRead(t, first, "closed-then-logged")
	if closed.Category != store.CategoryDone || !strings.Contains(closed.Body, ": logged after the close\n") {
		t.Errorf("closed-then-logged = category %s, body %q; want closed with the entry logged after the close",
			closed.Category, closed.Body)
	}
	moved := mustRead(t, first, "moved-then-updated")
	if moved.ParentID != "new-home" || moved.Title != "Updated after the move" {
		t.Errorf("moved-then-updated = parent %q, title %q; want under new-home with the title of the update",
			moved.ParentID, moved.Title)
	}
}

func TestConcurrent_TwoWritesWithOneETag_OneSucceedsAndOneConflicts(t *testing.T) {
	root, first := initWriteStore(t)
	second := openStore(t, root)
	mustCreate(t, first, store.NewIssue{ID: "contested", Title: "Contested"})
	ctx := context.Background()

	for round := range conflictRounds {
		etag := mustRead(t, first, "contested").ETag
		title := fmt.Sprintf("Round %d", round)
		writes := []func() error{
			func() error {
				_, err := first.Update(ctx, "contested", store.IssueUpdate{IfMatch: etag, Title: &title})
				return err
			},
			func() error {
				_, err := second.AppendLog(ctx, "contested", title, store.LogOptions{IfMatch: etag})
				return err
			},
		}
		start := make(chan struct{})
		results := make(chan error, len(writes))
		for _, write := range writes {
			go func() {
				<-start
				results <- write()
			}()
		}
		close(start)

		var successes, conflicts int
		for range writes {
			err := <-results
			var conflict *store.ConflictError
			switch {
			case err == nil:
				successes++
			case errors.Is(err, store.ErrConflict) && errors.As(err, &conflict):
				conflicts++
			default:
				t.Errorf("round %d: write failed with %v, want success or a *ConflictError", round, err)
			}
		}
		if successes != 1 || conflicts != 1 {
			t.Errorf("round %d: %d successes and %d conflicts, want one of each", round, successes, conflicts)
		}
	}
}
