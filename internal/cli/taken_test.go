package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/cli/output"
)

// takenKey is the lock key of the linked worktree newTwoWorktrees adds.
const takenKey = "wt-feature"

// newTwoWorktrees creates a start store whose Issues, login-flow (P2) and a less urgent
// other-task (P3), are committed, and a linked worktree of it. It returns both roots.
func newTwoWorktrees(t *testing.T) (root, linked string) {
	t.Helper()
	root = newStartStore(t, map[string]string{"other-task.md": readyIssue("Other task", "open", 3, "")})
	runGit(t, root, "add", ".capcom")
	return root, addWorktree(t, root, "feature")
}

// backdateLock ages the heartbeat of root's own lock past the default TTL.
func backdateLock(t *testing.T, root string) {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal([]byte(readOptionalFile(t, lockRecordPath(root))), &record); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	record["heartbeat"] = time.Now().UTC().Add(-3 * time.Hour).Format(time.RFC3339)
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	writeLockRecord(t, root, "_main", string(data))
}

// assertTaken fails the test unless a start of login-flow in root is refused as taken in the
// worktree key names and leaves the Issue and root's lock as they were.
func assertTaken(t *testing.T, root, key string) {
	t.Helper()
	before := readOptionalFile(t, issueFilePath(root, startIssue+".md"))
	lockBefore := mustRun(t, root, "lock", "status", "--kv")

	stdout, _, exitCode := runCLI(t, root, "start", startIssue, "--json")

	if exitCode != ExitNotFound {
		t.Fatalf("exit = %d, want %d\n%s", exitCode, ExitNotFound, stdout)
	}
	failure := decodeEnvelope(t, stdout)["error"].(map[string]any)
	message, _ := failure["message"].(string)
	if failure["code"] != string(output.CodeLocked) || !strings.Contains(message, "taken in worktree "+key) {
		t.Errorf("error = %v, want locked naming worktree %s", failure, key)
	}
	if after := readOptionalFile(t, issueFilePath(root, startIssue+".md")); after != before {
		t.Errorf("the refused start changed the Issue file:\n%s", after)
	}
	if after := mustRun(t, root, "lock", "status", "--kv"); after != lockBefore {
		t.Errorf("the refused start changed the lock: %q, want %q", after, lockBefore)
	}
}

func TestStart_TakenInAnotherWorktree_IsRefused(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, linked, "start", startIssue)

	assertTaken(t, root, takenKey)
}

func TestStart_TakenByThePrimaryWorktree_IsRefused(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, root, "start", startIssue)

	assertTaken(t, linked, "_main")
}

func TestStart_OwnLockFromPlainAcquire_StillRefusesATakenIssue(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, linked, "start", startIssue)
	mustRun(t, root, "lock", "acquire", "--purpose", startIssue)

	assertTaken(t, root, takenKey)
}

func TestStart_OwnStaleLockOvertakenElsewhere_IsRefused(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, root, "start", startIssue)
	backdateLock(t, root)
	mustRun(t, linked, "start", startIssue)

	assertTaken(t, root, takenKey)
}

func TestStart_DoingHereUnderAPlainAcquire_StillRefusesATakenIssue(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, linked, "start", startIssue)
	mustRun(t, root, "update", startIssue, "--status", "active")
	mustRun(t, root, "lock", "acquire", "--purpose", startIssue)

	assertTaken(t, root, takenKey)
}

func TestStart_OvertakenLockRenewedSince_IsRefused(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	token := kvValue(t, mustRun(t, root, "start", startIssue, "--kv"), "TOKEN")
	backdateLock(t, root)
	mustRun(t, linked, "start", startIssue)
	mustRun(t, root, "lock", "touch", "--token", token)

	assertTaken(t, root, takenKey)
}

func TestFinish_EveryReadyIssueTaken_NamesThemInWarnings(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, linked, "start", startIssue)
	mustRun(t, root, "start", "other-task")

	stdout, stderr, exitCode := runCLI(t, root, "finish", "other-task", "--reason", "done")

	if exitCode != ExitOK || !strings.Contains(stdout+stderr, startIssue+": passed over") {
		t.Errorf("exit = %d stdout = %q stderr = %q, want the taken Issue named", exitCode, stdout, stderr)
	}
}

func TestStart_TakenUnderAnAlias_IsRefused(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, linked, "start", startIssue)
	mustRun(t, root, "mv", startIssue, "sign-in")

	_, stderr, exitCode := runCLI(t, root, "start", "sign-in")

	if exitCode != ExitNotFound || !strings.Contains(stderr, "sign-in is taken in worktree "+takenKey) {
		t.Errorf("exit = %d stderr = %q, want the renamed Issue refused as taken", exitCode, stderr)
	}
}

func TestStart_AlreadyDoingHereAndTakenElsewhere_NamesTheOtherWorktree(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, linked, "start", startIssue)
	mustRun(t, root, "update", startIssue, "--status", "active")

	assertTaken(t, root, takenKey)
}

func TestStart_AgainInTheClaimingWorktree_Resumes(t *testing.T) {
	_, linked := newTwoWorktrees(t)
	first := mustRun(t, linked, "start", startIssue, "--kv")

	again := mustRun(t, linked, "start", startIssue, "--kv")

	if kvValue(t, again, "LOCK") != lockResumed || kvValue(t, again, "TOKEN") != kvValue(t, first, "TOKEN") {
		t.Errorf("second start = %q, want the first one's lock resumed", again)
	}
}

func TestStart_ReleasedElsewhere_Succeeds(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	token := kvValue(t, mustRun(t, linked, "start", startIssue, "--kv"), "TOKEN")
	mustRun(t, linked, "lock", "release", "--token", token)

	stdout, stderr, exitCode := runCLI(t, root, "start", startIssue)

	if exitCode != ExitOK || strings.Contains(stdout+stderr, "warning") {
		t.Errorf("exit = %d stdout = %q stderr = %q, want a start without a warning", exitCode, stdout, stderr)
	}
}

func TestStart_StaleElsewhere_SucceedsWithAWarning(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, linked, "start", startIssue)
	makeLocksStale(t, root)

	stdout, stderr, exitCode := runCLI(t, root, "start", startIssue)

	if exitCode != ExitOK || !strings.Contains(stdout+stderr, "was started in worktree "+takenKey+" too") {
		t.Errorf("exit = %d stdout = %q stderr = %q, want a start that warns", exitCode, stdout, stderr)
	}
}

func TestStart_DamagedRecordElsewhere_SucceedsWithAWarning(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, linked, "start", startIssue)
	writeLockRecord(t, root, takenKey, "not json")

	stdout, stderr, exitCode := runCLI(t, root, "start", startIssue)

	if exitCode != ExitOK || !strings.Contains(stdout+stderr, "cannot tell whether "+startIssue+" is taken") {
		t.Errorf("exit = %d stdout = %q stderr = %q, want a start that warns", exitCode, stdout, stderr)
	}
}

func TestReadyAndPrime_TakenIssue_MarkIt(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, linked, "start", startIssue)

	for _, command := range []string{"ready", "prime"} {
		t.Run(command, func(t *testing.T) {
			text := mustRun(t, root, command)
			data := decodeEnvelope(t, mustRun(t, root, command, "--json"))["data"]

			if !strings.Contains(text, startIssue+"  open  P2  Login flow  -- taken in "+takenKey+" by ") {
				t.Errorf("text does not mark %s:\n%s", startIssue, text)
			}
			if strings.Count(text, "-- taken in") != 1 {
				t.Errorf("text marks more than the taken Issue:\n%s", text)
			}
			issues, isList := data.([]any)
			if !isList {
				issues = data.(map[string]any)["ready_unplanned"].(map[string]any)["issues"].([]any)
			}
			first, second := issues[0].(map[string]any), issues[1].(map[string]any)
			taken, _ := first["taken_by"].(map[string]any)
			if taken["worktree"] != takenKey || taken["branch"] != "branch-feature" {
				t.Errorf("taken_by = %v, want worktree %s", first["taken_by"], takenKey)
			}
			if _, isMarked := second["taken_by"]; isMarked {
				t.Errorf("free Issue carries taken_by: %v", second)
			}
		})
	}
}

func TestReady_InTheClaimingWorktree_MarksNothing(t *testing.T) {
	_, linked := newTwoWorktrees(t)
	mustRun(t, linked, "lock", "acquire", "--purpose", startIssue)

	if text := mustRun(t, linked, "ready"); strings.Contains(text, "taken") {
		t.Errorf("ready marks this worktree's own claim:\n%s", text)
	}
}

func TestNext_TakenIssue_PassesOverItWithAWarning(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, linked, "start", startIssue)

	envelope := decodeEnvelope(t, mustRun(t, root, "next", "--json"))

	if id := envelope["data"].([]any)[0].(map[string]any)["id"]; id != "other-task" {
		t.Errorf("next = %v, want other-task", id)
	}
	warnings := envelope["warnings"].([]any)
	if len(warnings) != 1 || !strings.Contains(warnings[0].(string), startIssue+": passed over: taken in "+takenKey) {
		t.Errorf("warnings = %v, want one naming %s", warnings, startIssue)
	}
}

func TestNext_EveryReadyIssueTaken_ExitsNothingReady(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	mustRun(t, linked, "start", startIssue)
	mustRun(t, root, "close", "other-task", "--reason", "done")

	stdout, stderr, exitCode := runCLI(t, root, "next")

	if exitCode != output.ExitNothingReady || !strings.Contains(stdout+stderr, "passed over") {
		t.Errorf("exit = %d stdout = %q stderr = %q, want nothing ready and the taken Issue named", exitCode, stdout, stderr)
	}
}

func TestFinish_NextIssueTaken_NamesTheOneAfterIt(t *testing.T) {
	root, linked := newTwoWorktrees(t)
	writeIssueFiles(t, root, map[string]string{"third.md": readyIssue("Third", "open", 4, "")})
	mustRun(t, linked, "start", startIssue)
	mustRun(t, root, "start", "other-task")

	stdout := mustRun(t, root, "finish", "other-task", "--reason", "done", "--kv")

	if next := kvValue(t, stdout, "NEXT"); next != "third" {
		t.Errorf("NEXT = %q, want third", next)
	}
}

func TestReady_UnlistableLockDirectory_ListsWithAWarning(t *testing.T) {
	root := newStartStore(t, nil)
	locks := filepath.Join(root, ".git", "capcom", "locks")
	if err := os.MkdirAll(filepath.Dir(locks), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(locks, nil, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	stdout, stderr, exitCode := runCLI(t, root, "ready")

	if exitCode != ExitOK || !strings.Contains(stdout, startIssue) || !strings.Contains(stdout+stderr, "not a directory") {
		t.Errorf("exit = %d stdout = %q stderr = %q, want the list and a warning", exitCode, stdout, stderr)
	}
}
