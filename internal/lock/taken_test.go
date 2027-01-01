package lock

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

// raceRounds is how often the racing test repeats its race: one round can pass by luck.
const raceRounds = 20

// issueClaim returns testClaim with the Issue id as its purpose.
func issueClaim(id string) Claim {
	claim := testClaim
	claim.Purpose = id
	return claim
}

func TestAcquireIssue_RacingWorktrees_ExactlyOneWins(t *testing.T) {
	t.Parallel()
	for round := range raceRounds {
		locks, _ := openTest(t)
		worktrees := make([]Worktree, racerCount)
		for i := range worktrees {
			worktrees[i] = Worktree{locks: locks, key: fmt.Sprintf("wt-%d", i)}
			makeLinkedGitDir(t, locks, worktrees[i].key)
		}
		results := make([]error, racerCount)
		start := make(chan struct{})
		var racers sync.WaitGroup
		for i, worktree := range worktrees {
			racers.Go(func() {
				<-start
				_, results[i] = worktree.AcquireIssue(issueClaim("job"), []string{"job"}, "")
			})
		}

		close(start)
		racers.Wait()

		winners := 0
		for _, err := range results {
			var taken *TakenError
			switch {
			case err == nil:
				winners++
			case !errors.As(err, &taken):
				t.Errorf("round %d: unexpected error: %v", round, err)
			}
		}
		if winners != 1 {
			t.Fatalf("round %d: winners = %d, want exactly 1", round, winners)
		}
	}
}

func TestAcquireIssue_DifferentIssues_BothSucceed(t *testing.T) {
	t.Parallel()
	locks, _ := openTest(t)
	makeLinkedGitDir(t, locks, foreignKey)
	primary := Worktree{locks: locks, key: MainWorktreeKey}
	linked := Worktree{locks: locks, key: foreignKey}

	_, firstErr := primary.AcquireIssue(issueClaim("one"), []string{"one"}, "")
	_, secondErr := linked.AcquireIssue(issueClaim("two"), []string{"two"}, "")

	if firstErr != nil || secondErr != nil {
		t.Errorf("errors = %v, %v, want none", firstErr, secondErr)
	}
}
