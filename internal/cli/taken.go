package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/airiclenz/capcom/internal/briefing"
	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/lock"
)

// takenHint is the hint of a start refused because another worktree has claimed the Issue.
const takenHint = "capcom ready marks the taken Issues; if that claim is yours, run capcom finish or " +
	"capcom lock release in that worktree" + askUserHint

// takenData is the --json form of the claim another worktree's live Tree lock holds on an Issue.
type takenData struct {
	Worktree  string `json:"worktree"`
	Holder    string `json:"holder"`
	Branch    string `json:"branch,omitempty"`
	Heartbeat string `json:"heartbeat"`
}

// issueNames returns the names entry's Issue answers to, its id first, then its aliases: a lock
// taken on a branch that still knows the Issue by an old id has that as its purpose.
func issueNames(entry index.Entry) []string {
	return slices.Concat([]string{entry.ID}, entry.Aliases)
}

// takenBy returns the claim another worktree holds on entry's Issue, nil when there is none.
func takenBy(overview lock.Overview, entry index.Entry) *takenData {
	status, isTaken := overview.TakenBy(issueNames(entry)...)
	if !isTaken {
		return nil
	}
	return &takenData{
		Worktree:  status.Key,
		Holder:    status.Record.Holder,
		Branch:    status.Record.Branch,
		Heartbeat: formatTimestamp(status.Record.Heartbeat),
	}
}

// text describes the claim, e.g. `taken in wt-login by claude@devbox`.
func (t *takenData) text() string {
	return fmt.Sprintf("taken in %s by %s", t.Worktree, flatten(t.Holder))
}

// takenSuffix is what an issue line ends with when the Issue is taken, "" when taken is nil.
func takenSuffix(taken *takenData) string {
	if taken == nil {
		return ""
	}
	return "  -- " + taken.text()
}

// lockOverview returns the Lock overview of the clone for marking taken Issues. When the lock
// directory cannot be listed, no Issue counts as taken and the failure is returned as a warning.
func (a *app) lockOverview() (lock.Overview, []string) {
	overview, err := a.openLockTarget().lock.Overview()
	if err != nil {
		return lock.Overview{}, []string{err.Error()}
	}
	return overview, nil
}

// firstFree returns the first of listed that no other worktree has claimed, false when there is
// none, and one warning per Issue passed over before it.
func firstFree(listed []briefing.ReadyItem, overview lock.Overview) (index.Entry, bool, []string) {
	var warnings []string
	for _, item := range listed {
		taken := takenBy(overview, item.Entry)
		if taken == nil {
			return item.Entry, true, warnings
		}
		warnings = append(warnings, fmt.Sprintf("%s: passed over: %s", item.Entry.ID, taken.text()))
	}
	return index.Entry{}, false, warnings
}

// takenFailure types err, when it is a *lock.TakenError, as the locked refusal of a start of the
// Issue id; it reports false for any other error.
func takenFailure(id string, err error) (*output.Error, bool) {
	var taken *lock.TakenError
	if !errors.As(err, &taken) {
		return nil, false
	}
	return &output.Error{
		Code:    output.CodeLocked,
		Message: id + " is " + taken.Message(),
		Path:    taken.Held.Path,
		Hint:    takenHint,
	}, true
}

// claimWarnings warns of what a start of the Issue id saw in the other worktrees without being
// refused: a stale lock for the same Issue, and a lock record that cannot be read.
func claimWarnings(id string, claim lock.IssueClaim) []string {
	var warnings []string
	for _, stale := range claim.Stale {
		warnings = append(warnings, fmt.Sprintf(
			"%s: %s was started in worktree %s too, and its lock is stale: %s; make sure nobody still works on it there",
			stale.Path, id, stale.Status.Key, stale.Message(),
		))
	}
	for _, problem := range claim.Problems {
		warnings = append(warnings, fmt.Sprintf(
			"%s; cannot tell whether %s is taken in worktree %s", flatten(problem.Error()), id, problem.Key,
		))
	}
	return warnings
}
