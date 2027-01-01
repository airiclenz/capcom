package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/lock"
	"github.com/airiclenz/capcom/internal/ops"
)

// kindStart is the --json kind of capcom start.
const kindStart = "start"

// The help text of capcom start.
const (
	startLong = "Claim a Ready Issue and this worktree's Tree lock in one step, then print the Issue in full " +
		"and the Lock token.\n\n" +
		"The Issue moves to the first doing status and the lock is held with the Issue id as its " +
		"purpose.\n\n" +
		"capcom keeps the Lock token for the session in a token file under the git directory, so " +
		"starting the same Issue again resumes your lock, even after a restart, and finish releases " +
		"it; --token is optional and, when given, is used in place of the kept token.\n\n" +
		"Starting an Issue already in doing under your own lock changes nothing in its file and " +
		"resumes the lock.\n\n" +
		"It refuses, writing nothing, an Issue that is Closed, standing, not Ready or already in doing " +
		"without your lock, and a lock another session holds (locked, exit code 3); each refusal names " +
		"the command that resolves it.\n\n" +
		"It refuses the same way (locked, exit code 3) an Issue taken in another worktree of the clone: " +
		"one whose live Tree lock has the Issue as its purpose. A stale lock there gives a warning " +
		"instead. The claim ends when that lock is released, as finish does, not when the branch is " +
		"merged.\n\n" +
		"A lock this session holds under another purpose, as finish --keep-lock leaves it, is " +
		"resumed for the Issue with --token, and the kept token moves to the Issue.\n\n" +
		"--kv adds LOCK= and TOKEN= to show's record, and --json adds a lock object to show's data."
	startExample = "  capcom start login-timeout-race                   # prints the Issue, then the Lock token\n" +
		"  capcom start login-timeout-race                   # again after a restart: resumes the lock\n" +
		"  capcom start login-timeout-race --kv              # TOKEN= carries the Lock token"
)

// startData is the --json data of capcom start: the Issue as show gives it, and the lock it holds,
// with the caller's token.
type startData struct {
	showData
	Lock lockData `json:"lock"`
}

// beforeStartClaim runs in start between the acquire of the lock and the claim of the Issue. It is
// nil in production; tests set it to change the Issue file at that moment.
var beforeStartClaim func(entry index.Entry)

// newStartCommand claims a Ready Issue and holds this worktree's Tree lock for it. Every refusal
// comes before any write; a claim that fails after a fresh acquire releases that lock again.
func (a *app) newStartCommand() *cobra.Command {
	var token string
	cmd := &cobra.Command{
		Use:               "start <id|alias|prefix>",
		Short:             "Claim a Ready Issue and this worktree's Tree lock",
		Long:              startLong,
		Example:           startExample,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeIssueIDs(1),
		Annotations:       map[string]string{annotationIndex: indexRefresh},
		RunE: runE(func(cmd *cobra.Command, args []string) error {
			return a.start(cmd, args[0], token)
		}),
	}
	cmd.Flags().StringVar(&token, flagToken, "", "your token from an earlier start or lock acquire, used in place of the kept one")
	return a.withKV(cmd)
}

// start resolves arg, refuses an Issue start cannot claim, a lock another session holds or an Issue
// another worktree's live lock has claimed, then acquires the lock, or resumes it with token or the
// Lock token kept for the Issue id, claims the Issue unless it is already in doing, and prints
// both.
func (a *app) start(cmd *cobra.Command, arg string, token string) error {
	entry, err := a.resolveIssue(arg)
	if err != nil {
		return err
	}
	isDoing := entry.Category == config.CategoryDoing
	if !isDoing {
		if err := a.refuseUnstartable(entry); err != nil {
			return err
		}
	}

	target := a.openLockTarget()
	token, err = target.lock.SessionToken(token, entry.ID)
	if err != nil {
		return err
	}
	checked, err := target.lock.Check(token)
	names := issueNames(entry)
	if isDoing && err == nil && !checked.IsHeld {
		if err := target.lock.CheckTaken(names); err != nil {
			return startLockFailure(target.lock.RecordPath(), entry.ID, err)
		}
	}
	if err := a.refuseLock(target.lock.RecordPath(), entry, isDoing, checked, err); err != nil {
		return err
	}

	claim, err := lock.CurrentClaim(target.store.WorktreeRoot, entry.ID, "")
	if err != nil {
		return err
	}
	claim.Process = a.holderProcess()
	acquired, err := target.lock.AcquireIssue(claim, names, token)
	if err != nil {
		return startLockFailure(target.lock.RecordPath(), entry.ID, err)
	}
	state := lockAcquired
	if acquired.IsResumed {
		state = lockResumed
	}

	if !isDoing {
		if err := a.claimForStart(target.lock, entry, acquired.Status.Token, acquired.IsResumed); err != nil {
			return err
		}
	}
	return a.emitStarted(
		cmd, entry.ID, newLockData(state, acquired.Status, acquired.Status.Token), claimWarnings(entry.ID, acquired),
	)
}

// refuseUnstartable refuses an Issue that is not in doing and cannot be claimed: Closed, standing,
// outside the todo category, not Ready, or in a store whose config.yaml declares no doing status.
// Each refusal's hint names the command that resolves it.
func (a *app) refuseUnstartable(entry index.Entry) error {
	id := entry.ID
	todoStatus, _ := a.store.Config.DefaultStatus(config.CategoryTodo) // config.yaml always declares one
	switch {
	case entry.Category.IsClosed():
		return &output.Error{
			Code:    output.CodeInvalid,
			Message: fmt.Sprintf("%s is closed (%s)", id, entry.Status),
			Hint:    fmt.Sprintf("capcom reopen %s --%s <text>", id, flagReason),
		}
	case entry.IsStanding:
		return &output.Error{
			Code:    output.CodeInvalid,
			Message: fmt.Sprintf("%s is standing: it only groups its children and is never claimed; pick one of them", id),
			Hint:    fmt.Sprintf("capcom list --%s %s", flagTree, id),
		}
	case entry.Category != config.CategoryTodo:
		return &output.Error{
			Code:    output.CodeConflict,
			Message: fmt.Sprintf("%s is not Ready: status %q is not in the todo category", id, entry.Status),
			Hint:    fmt.Sprintf("capcom update %s --%s %s", id, flagStatus, todoStatus),
		}
	}

	verdict, err := a.readiness(id)
	if err != nil {
		return err
	}
	if !verdict.IsReady {
		return &output.Error{
			Code:    output.CodeConflict,
			Message: fmt.Sprintf("%s is not Ready: %s", id, notReadyReasons(verdict)),
			Hint:    strings.Join(readinessResolvers(verdict), ", then "),
		}
	}
	if _, isDeclared := a.store.Config.DefaultStatus(config.CategoryDoing); !isDeclared {
		return output.Errorf(output.CodeInvalid, "%s; add one to statuses", ops.ErrNoDoingStatus.Error())
	}
	return nil
}

// readiness returns the ready rules' verdict on the todo Issue with id, judged against the whole
// issue tree in the index.
func (a *app) readiness(id string) (issue.Readiness, error) {
	nodes, err := a.issueNodes()
	if err != nil {
		return issue.Readiness{}, err
	}
	for _, verdict := range issue.Ready(nodes, a.store.Config) {
		if verdict.ID == id {
			return verdict, nil
		}
	}
	return issue.Readiness{}, &output.Error{
		Code:    output.CodeConflict,
		Message: fmt.Sprintf("%s has no readiness verdict", id),
		Hint:    "capcom show " + id,
	}
}

// readinessResolvers names the command that resolves each reason verdict is not Ready, in the
// order notReadyReasons gives the reasons.
func readinessResolvers(verdict issue.Readiness) []string {
	var resolvers []string
	if len(verdict.Blocking) > 0 {
		resolvers = append(resolvers, "capcom dep list "+verdict.ID)
	}
	if len(verdict.OpenChildren) > 0 {
		resolvers = append(resolvers, "capcom list --tree "+verdict.ID)
	}
	if verdict.HeldBy != "" {
		resolvers = append(resolvers, "capcom show "+verdict.HeldBy)
	}
	return resolvers
}

// refuseLock refuses on the lock as Check found it at recordPath (checked, or checkErr): an Issue
// already in doing is started only under the caller's own held lock, and any other Issue only when
// the lock is free or the caller's. A record that holds no valid lock refuses every start.
func (a *app) refuseLock(recordPath string, entry index.Entry, isDoing bool, checked lock.Status, checkErr error) error {
	id := entry.ID
	var held *lock.HeldError
	isHeldByOther := errors.As(checkErr, &held)
	if checkErr != nil && !isHeldByOther {
		return startLockFailure(recordPath, id, checkErr)
	}
	if !isDoing {
		if isHeldByOther {
			return startLockFailure(recordPath, id, checkErr)
		}
		return nil
	}
	switch {
	case isHeldByOther:
		return &output.Error{
			Code: output.CodeConflict,
			Message: fmt.Sprintf(
				"%s is already in doing (%s) and the Tree lock is held without your token; "+
					"if the lock is yours, start it again with its token",
				id, entry.Status,
			),
			Path: held.Path,
			Hint: fmt.Sprintf("capcom start %s --%s <token>", id, flagToken),
		}
	case !checked.IsHeld:
		todoStatus, _ := a.store.Config.DefaultStatus(config.CategoryTodo) // config.yaml always declares one
		return &output.Error{
			Code: output.CodeConflict,
			Message: fmt.Sprintf(
				"%s is already in doing (%s) and the Tree lock is free; hold the lock, "+
					"or move the issue back to todo to start it again",
				id, entry.Status,
			),
			Hint: fmt.Sprintf(
				"capcom lock acquire --%s %s, or capcom update %s --%s %s",
				flagPurpose, id, id, flagStatus, todoStatus,
			),
		}
	}
	return nil
}

// startLockFailure types a lock another session holds as locked, its hint as startHeldHint gives
// it, and an Issue taken in another worktree as takenFailure does; a record at recordPath that
// holds no valid lock is typed as corruptLockFailure does, and any other failure passes through.
func startLockFailure(recordPath string, id string, err error) error {
	if taken, isTaken := takenFailure(id, err); isTaken {
		return taken
	}
	if errors.Is(err, lock.ErrCorruptRecord) {
		return corruptLockFailure(recordPath, err)
	}
	var held *lock.HeldError
	if !errors.As(err, &held) {
		return err
	}
	return &output.Error{
		Code:    output.CodeLocked,
		Message: held.Message(),
		Path:    held.Path,
		Hint:    startHeldHint(id, held),
	}
}

// startHeldHint is the hint of a start of the Issue id refused by held, a lock another session
// holds: the start with --token, for a session that holds the lock under another purpose; for a
// stale lock also the acquire --take-stale for id, then the start, that take it over; for a live
// one, to ask the user.
func startHeldHint(id string, held *lock.HeldError) string {
	resume := fmt.Sprintf("capcom start %s --%s <token>", id, flagToken) + ifLockIsYoursHint
	if !held.Status.IsStale {
		return resume + askUserHint
	}
	return fmt.Sprintf(
		"%s, or %s, then capcom start %s,%s",
		resume, takeOverCommand(fmt.Sprintf("%q", id)), id, takeItOverSuffix,
	)
}

// claimForStart claims entry's Issue through ops after the lock was taken with token. A claim that
// fails releases a lock this start acquired fresh, so a refusal leaves no lock behind; a resumed
// lock stays held.
func (a *app) claimForStart(worktree lock.Worktree, entry index.Entry, token string, isResumed bool) error {
	if beforeStartClaim != nil {
		beforeStartClaim(entry)
	}
	claimed, claimErr := a.ops().Claim(entry.ID, "")
	_, claimErr = a.written(issueIDs, claimed, claimErr)
	if claimErr == nil {
		return nil
	}
	if !isResumed {
		if _, err := worktree.Release(token); err != nil {
			return errors.Join(claimErr, err)
		}
	}
	return claimErr
}

// emitStarted renders the started Issue with id as show prints it, read after the claim, then the
// lock in held, with warnings. The index is refreshed first, since the claim wrote the file through
// ops.
func (a *app) emitStarted(cmd *cobra.Command, id string, held lockData, warnings []string) error {
	if _, err := a.issueIndex.Refresh(); err != nil {
		return err
	}
	shown, _, err := a.showResult(cmd, []string{id}, bodyView{}, nil)
	if err != nil {
		return err
	}
	if shown.Failure != nil {
		return shown.Failure
	}
	record := shown.KV[0]
	record.Pairs = append(
		record.Pairs,
		output.KVPair{Key: kvKeyLock, Value: held.Lock},
		output.KVPair{Key: kvKeyToken, Value: held.Token},
	)
	return a.emit(cmd, output.Result{
		Kind:     kindStart,
		Data:     startData{showData: shown.Data.([]showData)[0], Lock: held},
		Text:     shown.Text + "\n" + lockText(held),
		KV:       []output.KVRecord{record},
		Warnings: warnings,
	})
}
