package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/boardlink"
	"github.com/airiclenz/capcom/internal/briefing"
	"github.com/airiclenz/capcom/internal/lock"
	"github.com/airiclenz/capcom/internal/proc"
	"github.com/airiclenz/capcom/internal/websrv"
)

// primeConfig declares a doing status, so the Briefing has issues in progress to list.
const primeConfig = `statuses:
  open: todo
  active: doing
  parked: waiting
  done: done
  dropped: dropped
`

// primePlan is the plan the planned fixture issue links, under the default plans directory.
const primePlan = "2026-10-11 - 00 - prime-plan"

// newPrimeStore creates a store with planned, unplanned, in-progress and closed issues and a Note
// with one broken Ref.
func newPrimeStore(t *testing.T) string {
	t.Helper()
	root := newIssueStore(t, nil)
	files := map[string]string{
		".capcom/config.yaml":             primeConfig,
		"docs/plans/" + primePlan + ".md": "# Plan\n",
		"go.mod":                          "module example\n",
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	writeIssueFiles(t, root, map[string]string{
		"plan-work.md":   readyIssue("Planned work", "open", 1, "plan: "+primePlan+"\n"),
		"quick-fix.md":   readyIssue("Quick fix", "open", 0, ""),
		"side-quest.md":  readyIssue("Side quest", "open", 3, ""),
		"busy-work.md":   readyIssue("Busy work", "active", 2, ""),
		"waiting-on.md":  readyIssue("Waiting on vendor", "parked", 2, ""),
		"shipped-it.md":  readyIssue("Shipped", "done", 2, ""),
		"blocked-one.md": readyIssue("Blocked one", "open", 2, "deps: [busy-work]\n"),
	})
	writeNoteFiles(t, root, map[string]string{
		"build-notes.md": "---\ntitle: Build notes\nrefs: [go.mod, gone.go]\n---\n",
	})
	return root
}

// primeAgentsBlockLine is the Briefing's line on an AGENTS.md without the capcom block.
const primeAgentsBlockLine = "agent guide: no capcom block in AGENTS.md; run capcom agents so every agent " +
	"learns the commands, or install the capcom Claude Code plugin\n"

func TestPrime_FixtureStore_PrintsTheBriefing(t *testing.T) {
	root := newPrimeStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	want := "ready, planned: 1\n" +
		"  plan-work  open  P1  Planned work\n" +
		"ready, unplanned: 2\n" +
		"  quick-fix  open  P0  Quick fix\n" +
		"  side-quest  open  P3  Side quest\n" +
		"doing: 1\n" +
		"  busy-work  active  P2  Busy work\n" +
		"locks: 0\n" +
		"this worktree: free; before a multi-file change run capcom lock acquire --purpose <text>, " +
		"or capcom start <id> for an issue\n" +
		"broken Note refs: 1\n" +
		"  .capcom/knowledge/build-notes.md:3: ref \"gone.go\": no such file or directory\n" +
		"check: 1 problem; run capcom check\n" +
		primeAgentsBlockLine
	if exitCode != ExitOK || stderr != "" || stdout != want {
		t.Fatalf("prime = %d, stderr %q, stdout:\n%s\nwant:\n%s", exitCode, stderr, stdout, want)
	}
}

func TestPrime_JSON_CarriesEverySection(t *testing.T) {
	root := newPrimeStore(t)

	stdout, _, exitCode := runCLI(t, root, "prime", "--json")

	envelope := decodeEnvelope(t, stdout)
	data, isObject := envelope["data"].(map[string]any)
	if exitCode != ExitOK || envelope["kind"] != kindPrime || !isObject {
		t.Fatalf("prime --json = %d\n%s", exitCode, stdout)
	}
	for _, key := range []string{
		"ready_planned", "ready_unplanned", "doing", "locks", "worktree", "broken_refs", "check_problems",
	} {
		if _, isPresent := data[key]; !isPresent {
			t.Errorf("data lacks %s: %v", key, data)
		}
	}
	if count := data["ready_unplanned"].(map[string]any)["count"]; count != 2.0 {
		t.Errorf("ready_unplanned count = %v, want 2", count)
	}
}

func TestPrime_WithoutTheBlock_NamesTheBlockFileInTextAndJSON(t *testing.T) {
	root := newPrimeStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "prime")
	jsonOut, _, jsonExitCode := runCLI(t, root, "prime", "--json")

	if exitCode != ExitOK || stderr != "" || !strings.HasSuffix(stdout, "check: 1 problem; run capcom check\n"+primeAgentsBlockLine) {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant it to end with the check line, then:\n%s",
			exitCode, stderr, stdout, primeAgentsBlockLine)
	}
	data, _ := decodeEnvelope(t, jsonOut)["data"].(map[string]any)
	if jsonExitCode != ExitOK || data["agents_block"] != "missing" {
		t.Errorf("prime --json = %d, data %v; want agents_block \"missing\"", jsonExitCode, data)
	}
}

func TestPrime_WithTheBlock_LeavesTheAgentGuideLineOut(t *testing.T) {
	cases := []struct {
		name   string
		update func(t *testing.T, root string)
	}{
		{"current block", func(*testing.T, string) {}},
		{"stale block", func(t *testing.T, root string) {
			t.Helper()
			mustRun(t, root, "know", "add", "--id", "new-note", "--title", "A new top-level Note")
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newPrimeStore(t)
			mustRun(t, root, "agents")
			testCase.update(t, root)

			stdout, stderr, exitCode := runCLI(t, root, "prime")
			jsonOut, _, jsonExitCode := runCLI(t, root, "prime", "--json")

			if exitCode != ExitOK || stderr != "" || strings.Contains(stdout, "agent guide:") {
				t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant no agent guide line", exitCode, stderr, stdout)
			}
			data, _ := decodeEnvelope(t, jsonOut)["data"].(map[string]any)
			if _, isPresent := data["agents_block"]; jsonExitCode != ExitOK || isPresent {
				t.Errorf("prime --json = %d, data %v; want no agents_block key", jsonExitCode, data)
			}
		})
	}
}

func TestPrime_PlanThatResolvesToNoFile_IsReadyUnplanned(t *testing.T) {
	root := newPrimeStore(t)
	writeIssueFiles(t, root, map[string]string{
		"lost-plan.md": readyIssue("Lost plan", "open", 3, "plan: no-such-plan\n"),
	})

	text, _, textExit := runCLI(t, root, "prime")
	stdout, _, jsonExit := runCLI(t, root, "prime", "--json")

	wantText := "ready, planned: 1\n" +
		"  plan-work  open  P1  Planned work\n" +
		"ready, unplanned: 3\n" +
		"  quick-fix  open  P0  Quick fix\n" +
		"  lost-plan  open  P3  Lost plan\n" +
		"  side-quest  open  P3  Side quest\n"
	if textExit != ExitOK || !strings.HasPrefix(text, wantText) {
		t.Errorf("prime = %d, stdout:\n%s\nwant it to start:\n%s", textExit, text, wantText)
	}
	data, _ := decodeEnvelope(t, stdout)["data"].(map[string]any)
	planned, _ := data["ready_planned"].(map[string]any)
	unplanned, _ := data["ready_unplanned"].(map[string]any)
	if jsonExit != ExitOK || planned["count"] != 1.0 || unplanned["count"] != 3.0 {
		t.Errorf("prime --json = %d, planned %v, unplanned %v; want counts 1 and 3", jsonExit, planned, unplanned)
	}
}

// A broken_refs element is a check problem: exactly path, line, code and message, and the line of
// the broken ref, never 0, since every ref of a Note sits on its own line.
func TestPrime_JSONBrokenRef_IsACheckProblemAtItsLine(t *testing.T) {
	root := newPrimeStore(t)

	stdout, _, exitCode := runCLI(t, root, "prime", "--json")

	envelope := decodeEnvelope(t, stdout)
	data, isObject := envelope["data"].(map[string]any)
	if exitCode != ExitOK || !isObject {
		t.Fatalf("prime --json = %d\n%s", exitCode, stdout)
	}
	want := []any{map[string]any{
		"path":    ".capcom/knowledge/build-notes.md",
		"line":    float64(3),
		"code":    "broken-ref",
		"message": `ref "gone.go": no such file or directory`,
	}}
	if !reflect.DeepEqual(data["broken_refs"], want) {
		t.Errorf("broken_refs = %v, want %v", data["broken_refs"], want)
	}
}

// addUnsharedRef adds to the store at root a Note whose one Ref names a file git ignores.
func addUnsharedRef(t *testing.T, root string) {
	t.Helper()
	files := map[string]string{"logs/.gitignore": "*.log\n", "logs/build.log": "ignored\n"}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	writeNoteFiles(t, root, map[string]string{
		"log-notes.md": "---\ntitle: Log notes\nrefs: [logs/build.log]\n---\n",
	})
}

func TestPrime_UnsharedRef_IsListedAfterTheBrokenRefs(t *testing.T) {
	root := newPrimeStore(t)
	addUnsharedRef(t, root)

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	want := "broken Note refs: 1\n" +
		"  .capcom/knowledge/build-notes.md:3: ref \"gone.go\": no such file or directory\n" +
		"unshared Note refs: 1\n" +
		"  .capcom/knowledge/log-notes.md:3: ref \"logs/build.log\": " +
		"is ignored by git, so a clone does not have it\n" +
		"check: 2 problems; run capcom check\n" +
		primeAgentsBlockLine
	if exitCode != ExitOK || stderr != "" || !strings.HasSuffix(stdout, want) {
		t.Fatalf("prime = %d, stderr %q, stdout:\n%s\nwant it to end with:\n%s", exitCode, stderr, stdout, want)
	}
}

func TestPrime_JSONUnsharedRef_IsACheckProblemBesideTheBrokenRefs(t *testing.T) {
	root := newPrimeStore(t)
	addUnsharedRef(t, root)

	stdout, _, exitCode := runCLI(t, root, "prime", "--json")

	envelope := decodeEnvelope(t, stdout)
	data, isObject := envelope["data"].(map[string]any)
	if exitCode != ExitOK || !isObject {
		t.Fatalf("prime --json = %d\n%s", exitCode, stdout)
	}
	want := []any{map[string]any{
		"path":    ".capcom/knowledge/log-notes.md",
		"line":    float64(3),
		"code":    "unshared-ref",
		"message": `ref "logs/build.log": is ignored by git, so a clone does not have it`,
	}}
	if !reflect.DeepEqual(data["unshared_refs"], want) {
		t.Errorf("unshared_refs = %v, want %v", data["unshared_refs"], want)
	}
	if brokenRefs, isList := data["broken_refs"].([]any); !isList || len(brokenRefs) != 1 {
		t.Errorf("broken_refs = %v, want the one broken ref", data["broken_refs"])
	}
}

func TestPrime_JSONWithoutUnsharedRefs_LeavesTheKeyOut(t *testing.T) {
	root := newPrimeStore(t)

	stdout, _, exitCode := runCLI(t, root, "prime", "--json")

	data, isObject := decodeEnvelope(t, stdout)["data"].(map[string]any)
	if _, isPresent := data["unshared_refs"]; exitCode != ExitOK || !isObject || isPresent {
		t.Errorf("prime --json = %d, data %v; want no unshared_refs key", exitCode, data)
	}
}

func TestPrime_ManyReadyIssues_CapsEachListAndCountsAll(t *testing.T) {
	root := newIssueStore(t, nil)
	files := map[string]string{}
	for number := range primeListCap + 2 {
		files[fmt.Sprintf("task-%02d.md", number)] = readyIssue("Task", "open", 2, "")
	}
	writeIssueFiles(t, root, files)

	stdout, _, exitCode := runCLI(t, root, "prime")

	_, unplanned, _ := strings.Cut(stdout, "ready, unplanned: 17, first 15 shown\n")
	if exitCode != ExitOK || strings.Count(unplanned, "  task-") != primeListCap {
		t.Errorf("prime = %d, stdout:\n%s\nwant 15 of 17 unplanned issues listed", exitCode, stdout)
	}
}

func TestPrime_Locks_ShowAgeAndStaleFlag(t *testing.T) {
	root := newIssueStore(t, nil)
	mustRun(t, root, "lock", "acquire", "--purpose", "refactor the parser", "--holder", "bob")
	recordPath := filepath.Join(root, ".git", "capcom", "locks", "_main.json")
	ageLockRecord(t, recordPath, 3*time.Hour)

	stdout, _, exitCode := runCLI(t, root, "prime")

	pattern := regexp.MustCompile(`(?m)^locks: 1\n  _main: held by bob for 3h0[0-9]m, heartbeat 3h0[0-9]m ago: refactor the parser \(stale\)$`)
	if exitCode != ExitOK || !pattern.MatchString(stdout) {
		t.Errorf("prime = %d, stdout:\n%s\nwant a stale lock line matching %s", exitCode, stdout, pattern)
	}
	wantAdvice := "this worktree: stale; if it is yours, run the same acquire or start again to resume it " +
		"(or pass --token <token>), otherwise ask the user before editing it"
	if !strings.Contains(stdout, " (stale)\n"+wantAdvice+"\n") {
		t.Errorf("prime stdout:\n%s\nwant the stale advice after the locks list", stdout)
	}
}

func TestPrime_FreshLock_AdvisesItIsHeld(t *testing.T) {
	root := newIssueStore(t, nil)
	mustRun(t, root, "lock", "acquire", "--purpose", "refactor the parser", "--holder", "bob")

	stdout, _, exitCode := runCLI(t, root, "prime")

	wantAdvice := "this worktree: held; if it is yours, run the same capcom lock acquire --purpose <text> " +
		"or capcom start <id> again to resume it (or pass --token <token>), otherwise ask the user before editing it"
	pattern := regexp.MustCompile(`(?m)^  _main: held by bob for [^\n]*: refactor the parser\n` +
		regexp.QuoteMeta(wantAdvice) + `$`)
	if exitCode != ExitOK || !pattern.MatchString(stdout) {
		t.Errorf("prime = %d, stdout:\n%s\nwant the held advice after the locks list", exitCode, stdout)
	}
}

// The holder process of this worktree's lock, live or stale, reads it as its own; a process outside
// it reads the advice of a lock held by another session.
func TestPrime_LockOfTheHolderProcess_SaysThisSessionHoldsIt(t *testing.T) {
	ownAdvice := "this worktree: held by this session (refactor the parser)"
	cases := []struct {
		name       string
		chain      []proc.Process
		lockAge    time.Duration
		wantAdvice string
	}{
		{"held, under the holder process", holderChain, 0, ownAdvice},
		{"stale, under the holder process", holderChain, 3 * time.Hour, ownAdvice},
		{"held, under another process", otherChain, 0, "this worktree: held; if it is yours, run the same " +
			"capcom lock acquire --purpose <text> or capcom start <id> again to resume it " +
			"(or pass --token <token>), otherwise ask the user before editing it"},
		{"stale, under another process", otherChain, 3 * time.Hour, "this worktree: stale; if it is yours, " +
			"run the same acquire or start again to resume it (or pass --token <token>), " +
			"otherwise ask the user before editing it"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newIssueStore(t, nil)
			withAncestry(t, holderChain...)
			mustRun(t, root, "lock", "acquire", "--purpose", "refactor the parser", "--holder", "bob")
			if testCase.lockAge > 0 {
				ageLockRecord(t, filepath.Join(root, ".git", "capcom", "locks", "_main.json"), testCase.lockAge)
			}
			withAncestry(t, testCase.chain...)

			stdout, _, exitCode := runCLI(t, root, "prime")
			envelope := decodeEnvelope(t, mustRun(t, root, "prime", "--json"))

			if exitCode != ExitOK || !strings.Contains(stdout, "\n"+testCase.wantAdvice+"\n") {
				t.Errorf("prime = %d, stdout:\n%s\nwant the advice %q", exitCode, stdout, testCase.wantAdvice)
			}
			data, _ := envelope["data"].(map[string]any)
			worktree, _ := data["worktree"].(map[string]any)
			if worktree["advice"] != testCase.wantAdvice {
				t.Errorf("data.worktree = %v, want the advice %q", worktree, testCase.wantAdvice)
			}
		})
	}
}

// Acquire fails on a corrupt record of this worktree, so the Briefing calls the worktree invalid,
// never free.
func TestPrime_GarbageLockRecord_AdvisesItIsInvalid(t *testing.T) {
	root := newLockStore(t)
	writeLockRecord(t, root, "_main", "not json")

	stdout, _, exitCode := runCLI(t, root, "prime")

	if exitCode != ExitOK || !strings.Contains(stdout, "locks: 0\n"+worktreeLockInvalid+"\n") {
		t.Errorf("prime = %d, stdout:\n%s\nwant the invalid advice after the locks list", exitCode, stdout)
	}
	warning := regexp.MustCompile(`(?m)^warning: locks: [^\n]*_main\.json: invalid lock record: `)
	if !warning.MatchString(stdout) {
		t.Errorf("stdout:\n%s\nwant the invalid record warning", stdout)
	}
}

func TestPrime_DirectoryAtTheLockRecord_AdvisesItIsUnreadable(t *testing.T) {
	root := newLockStore(t)
	recordPath := filepath.Join(root, ".git", "capcom", "locks", "_main.json")
	if err := os.MkdirAll(recordPath, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	stdout, _, exitCode := runCLI(t, root, "prime")

	if exitCode != ExitOK || !strings.Contains(stdout, "locks: 0\n"+worktreeLockUnreadable+"\n") {
		t.Errorf("prime = %d, stdout:\n%s\nwant the unreadable advice after the locks list", exitCode, stdout)
	}
	warnings := regexp.MustCompile(`(?m)^warning: locks: [^\n]*_main\.json: `).FindAllString(stdout, -1)
	if len(warnings) != 1 {
		t.Errorf("stdout:\n%s\nwant exactly one warning naming the record", stdout)
	}
}

func TestPrime_UnreadableForeignLockRecord_ListsTheOtherLocksWithOneWarning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an unreadable file test does not run on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("an unreadable file test does not run as root")
	}
	root := newLockStore(t)
	mustRun(t, root, "lock", "acquire", "--purpose", "refactor the parser", "--holder", "bob")
	writeLockRecord(t, root, "wt-ghost", "{}")
	foreignPath := filepath.Join(root, ".git", "capcom", "locks", "wt-ghost.json")
	if err := os.Chmod(foreignPath, 0o000); err != nil {
		t.Fatalf("Chmod: %v", err)
	}

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	pattern := regexp.MustCompile(`(?m)^locks: 1\n  _main: held by bob for [^\n]*: refactor the parser\n` +
		regexp.QuoteMeta(worktreeLockHeldWithStart) + `$`)
	if exitCode != ExitOK || stderr != "" || !pattern.MatchString(stdout) {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant the held lock and its advice", exitCode, stderr, stdout)
	}
	warnings := regexp.MustCompile(`(?m)^warning: .*$`).FindAllString(stdout, -1)
	if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "warning: locks: ") ||
		!strings.Contains(warnings[0], "wt-ghost.json: ") {
		t.Errorf("warnings = %q, want one locks warning naming wt-ghost.json", warnings)
	}
}

func TestPrime_LockHeldInMainWorktree_AdvisesALinkedWorktreeItIsFree(t *testing.T) {
	root := newLockStore(t)
	worktree := addWorktree(t, root, "feature")
	mustRun(t, root, "lock", "acquire", "--purpose", "refactor the parser", "--holder", "bob")

	stdout, _, exitCode := runCLI(t, worktree, "prime")

	pattern := regexp.MustCompile(`(?m)^locks: 1\n  _main: held by bob for [^\n]*: refactor the parser\n` +
		regexp.QuoteMeta(worktreeLockFreeWithStart) + `$`)
	if exitCode != ExitOK || !pattern.MatchString(stdout) {
		t.Errorf("prime = %d, stdout:\n%s\nwant the free advice after the locks list", exitCode, stdout)
	}
}

// noDoingConfig is a config.yaml that declares no doing status, so capcom start cannot claim.
const noDoingConfig = "statuses:\n  open: todo\n  closed: done\n"

func TestPrime_NoDoingStatus_AdvisesAcquireWithoutStart(t *testing.T) {
	cases := []struct {
		name       string
		lockAge    time.Duration
		isLocked   bool
		wantAdvice string
	}{
		{"free", 0, false, "this worktree: free; before a multi-file change run " +
			"capcom lock acquire --purpose <text>"},
		{"held", 0, true, "this worktree: held; if it is yours, run the same " +
			"capcom lock acquire --purpose <text> again to resume it (or pass --token <token>), " +
			"otherwise ask the user before editing it"},
		{"stale", 3 * time.Hour, true, "this worktree: stale; if it is yours, run the same acquire again to " +
			"resume it (or pass --token <token>), otherwise ask the user before editing it"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newIssueStore(t, nil)
			configPath := filepath.Join(root, ".capcom", "config.yaml")
			if err := os.WriteFile(configPath, []byte(noDoingConfig), 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			if testCase.isLocked {
				mustRun(t, root, "lock", "acquire", "--purpose", "refactor the parser", "--holder", "bob")
			}
			if testCase.lockAge > 0 {
				ageLockRecord(t, filepath.Join(root, ".git", "capcom", "locks", "_main.json"), testCase.lockAge)
			}

			stdout, _, exitCode := runCLI(t, root, "prime")

			if exitCode != ExitOK || !strings.Contains(stdout, "\n"+testCase.wantAdvice+"\n") {
				t.Errorf("prime = %d, stdout:\n%s\nwant the advice %q", exitCode, stdout, testCase.wantAdvice)
			}
			if strings.Contains(stdout, "capcom start") {
				t.Errorf("prime stdout:\n%s\nwant no capcom start without a doing status", stdout)
			}
		})
	}
}

// The JSON worktree state is the one the text names, and its advice is the text's line, for every
// state the Briefing tells apart.
func TestPrime_JSONWorktree_MatchesTheTextAdvice(t *testing.T) {
	cases := []struct {
		state string
		setUp func(t *testing.T, root string)
	}{
		{"free", func(*testing.T, string) {}},
		{"held", func(t *testing.T, root string) {
			mustRun(t, root, "lock", "acquire", "--purpose", "refactor the parser", "--holder", "bob")
		}},
		{"stale", func(t *testing.T, root string) {
			mustRun(t, root, "lock", "acquire", "--purpose", "refactor the parser", "--holder", "bob")
			ageLockRecord(t, filepath.Join(root, ".git", "capcom", "locks", "_main.json"), 3*time.Hour)
		}},
		{"invalid", func(t *testing.T, root string) {
			writeLockRecord(t, root, "_main", "not json")
		}},
		{"unreadable", func(t *testing.T, root string) {
			recordPath := filepath.Join(root, ".git", "capcom", "locks", "_main.json")
			if err := os.MkdirAll(recordPath, 0o755); err != nil {
				t.Fatalf("MkdirAll: %v", err)
			}
		}},
	}
	advicePattern := regexp.MustCompile(`(?m)^this worktree: [^\n]*$`)
	for _, testCase := range cases {
		t.Run(testCase.state, func(t *testing.T) {
			root := newLockStore(t)
			testCase.setUp(t, root)

			text, _, _ := runCLI(t, root, "prime")
			stdout, _, exitCode := runCLI(t, root, "prime", "--json")

			wantAdvice := advicePattern.FindString(text)
			if !strings.HasPrefix(wantAdvice, "this worktree: "+testCase.state+";") {
				t.Fatalf("prime stdout:\n%s\nwant a this worktree: %s line", text, testCase.state)
			}
			envelope := decodeEnvelope(t, stdout)
			data, _ := envelope["data"].(map[string]any)
			worktree, isObject := data["worktree"].(map[string]any)
			if exitCode != ExitOK || envelope["schema"] != 1.0 || !isObject {
				t.Fatalf("prime --json = %d\n%s\nwant schema 1 and a worktree object", exitCode, stdout)
			}
			want := map[string]any{"key": "_main", "state": testCase.state, "advice": wantAdvice}
			if !reflect.DeepEqual(worktree, want) {
				t.Errorf("data.worktree = %v, want %v", worktree, want)
			}
		})
	}
}

// A Briefing whose lock section failed has no worktree state in its data.
func TestPrime_WithoutLockOverview_LeavesTheWorktreeOut(t *testing.T) {
	result := renderBriefing(briefing.Briefing{}, time.Now(), func() []proc.Process { return nil })

	data, isPrimeData := result.Data.(primeData)
	if !isPrimeData || data.Worktree != nil {
		t.Errorf("data = %#v, want primeData without a worktree", result.Data)
	}
}

// primeWebURL is the URL of the web UI the prime tests' server record names.
const primeWebURL = "http://127.0.0.1:43210/?t=secret-token"

// A Briefing with a live web UI names it right after the worktree's line, and in that line's place
// when the lock section is left out.
func TestPrime_RenderWebUI_FollowsTheWorktreeLineOrTakesItsPlace(t *testing.T) {
	noAncestry := func() []proc.Process { return nil }
	overview := &lock.Overview{Key: lock.MainWorktreeKey, State: lock.StateFree}
	cases := []struct {
		name     string
		overview *lock.Overview
		wantText string
	}{
		{"after the worktree line", overview, "locks: 0\n" + worktreeLockFree + "\nweb ui: " + primeWebURL + "\n"},
		{"without a lock overview", nil, "web ui: " + primeWebURL + "\n"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			composed := briefing.Briefing{LockOverview: testCase.overview, WebUI: primeWebURL}

			result := renderBriefing(composed, time.Now(), noAncestry)

			data, isPrimeData := result.Data.(primeData)
			if result.Text != testCase.wantText || !isPrimeData || data.WebUI != primeWebURL {
				t.Errorf("text %q, data %#v; want text %q and web_ui %q",
					result.Text, result.Data, testCase.wantText, primeWebURL)
			}
		})
	}
}

// writeWebRecord writes the web UI's server record of the store at root with pid and started, and
// returns its path.
func writeWebRecord(t *testing.T, root string, pid int, started string) string {
	t.Helper()
	path := filepath.Join(root, ".git", "capcom", "ui-web.json")
	content := fmt.Sprintf(`{"pid":%d,"started":%q,"addr":"127.0.0.1:43210","token":"secret-token"}`, pid, started)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestPrime_LiveWebUI_NamesItAfterTheWorktreeLineAndInJSON(t *testing.T) {
	self, isFound := proc.Lookup(os.Getpid())
	if !isFound {
		t.Skip("proc.Lookup cannot read processes on " + runtime.GOOS)
	}
	root := newPrimeStore(t)
	writeWebRecord(t, root, self.PID, self.Started)

	stdout, stderr, exitCode := runCLI(t, root, "prime")
	envelope := decodeEnvelope(t, mustRun(t, root, "prime", "--json"))

	wantLines := worktreeLockFreeWithStart + "\nweb ui: " + primeWebURL + "\n"
	if exitCode != ExitOK || stderr != "" || !strings.Contains(stdout, "\n"+wantLines) {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant the web ui line after the worktree line",
			exitCode, stderr, stdout)
	}
	if data, _ := envelope["data"].(map[string]any); data["web_ui"] != primeWebURL {
		t.Errorf("data = %v, want web_ui %q", data, primeWebURL)
	}
}

// A record whose PID no process can hold is stale on every platform.
func TestPrime_StaleWebUIRecord_LeavesItOutAndRemovesTheRecord(t *testing.T) {
	root := newPrimeStore(t)
	path := writeWebRecord(t, root, math.MaxInt32, "gone")

	stdout, stderr, exitCode := runCLI(t, root, "prime", "--json")

	data, _ := decodeEnvelope(t, stdout)["data"].(map[string]any)
	if _, isPresent := data["web_ui"]; exitCode != ExitOK || stderr != "" || isPresent {
		t.Errorf("prime --json = %d, stderr %q, data %v; want 0 and no web_ui", exitCode, stderr, data)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("Stat(%s) = %v, want the stale record removed", path, err)
	}
	if text, _, _ := runCLI(t, root, "prime"); strings.Contains(text, "web ui:") {
		t.Errorf("stdout:\n%s\nwant no web ui line", text)
	}
}

func TestPrime_DirectoryAtTheWebUIRecord_ExitsZeroWithOneWarning(t *testing.T) {
	root := newPrimeStore(t)
	path := filepath.Join(root, ".git", "capcom", "ui-web.json")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	warning := regexp.MustCompile(`(?m)^warning: web ui: [^\n]*ui-web\.json`)
	if exitCode != ExitOK || stderr != "" || len(warning.FindAllString(stdout, -1)) != 1 ||
		strings.Count(stdout, "warning: ") != 1 {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant 0 and one warning naming %s", exitCode, stderr, stdout, path)
	}
}

// writeHostedBoardRecord writes instance as the hosted board record of the worktree at root. The
// test board keeps its lock file beside its own record elsewhere, so the copy names none and goes
// by the PID of the test process.
func writeHostedBoardRecord(t *testing.T, root string, instance websrv.Instance) {
	t.Helper()
	instance.Lock = ""
	content, err := json.Marshal(instance)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	path := filepath.Join(root, ".git", "capcom", "board.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

// primeJoinAddress is the address of the join record the prime tests write: nobody listens there.
const primeJoinAddress = "http://127.0.0.1:1/?t=join-token"

// recordPrimeJoin writes the join record of the worktree at root for lead on primeJoinAddress,
// with no network call.
func recordPrimeJoin(t *testing.T, root string) {
	t.Helper()
	if err := boardlink.NewSession(joinRecordPath(root)).Record(primeJoinAddress, "lead"); err != nil {
		t.Fatalf("Record: %v", err)
	}
}

func TestPrime_HostedBoard_NamesItsAddressInTextAndJSON(t *testing.T) {
	if _, isFound := proc.Lookup(os.Getpid()); !isFound {
		t.Skip("proc.Lookup cannot read processes on " + runtime.GOOS)
	}
	root := newPrimeStore(t)
	instance, _ := startTestBoard(t)
	writeHostedBoardRecord(t, root, instance)

	stdout, stderr, exitCode := runCLI(t, root, "prime")
	envelope := decodeEnvelope(t, mustRun(t, root, "prime", "--json"))

	wantLine := "board: hosting " + instance.URL() + "\n"
	if exitCode != ExitOK || stderr != "" || !strings.Contains(stdout, "\n"+wantLine) ||
		strings.Count(stdout, "board: ") != 1 {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant exactly the line %q",
			exitCode, stderr, stdout, wantLine)
	}
	data, _ := envelope["data"].(map[string]any)
	board, _ := data["board"].(map[string]any)
	if _, isJoined := board["joined"]; board["hosting"] != instance.URL() || isJoined {
		t.Errorf("data.board = %v, want hosting %q and no joined", data["board"], instance.URL())
	}
}

// The board lines follow the web ui line: the hosting line, then the joined line with the default
// name, its last-seen unread count and its age, the address on the hosting line only.
func TestPrime_RenderBoard_FollowsTheWebUILine(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	composed := briefing.Briefing{
		WebUI: primeWebURL,
		Board: &briefing.Board{
			Hosting: "http://127.0.0.1:43211/?t=host-token",
			Joined:  &briefing.BoardJoin{Name: "lead", Unread: 3, Seen: now.Add(-65 * time.Minute)},
		},
	}

	result := renderBriefing(composed, now, func() []proc.Process { return nil })

	wantText := "web ui: " + primeWebURL + "\n" +
		"board: hosting http://127.0.0.1:43211/?t=host-token\n" +
		"board: joined as lead, 3 unread (seen 1h05m ago)\n"
	data, _ := result.Data.(primeData)
	wantBoard := &primeBoard{
		Hosting: "http://127.0.0.1:43211/?t=host-token",
		Joined:  &primeBoardJoined{Name: "lead", Unread: 3, Seen: now.Add(-65 * time.Minute)},
	}
	if result.Text != wantText || !reflect.DeepEqual(data.Board, wantBoard) {
		t.Errorf("text %q, board %+v; want text %q and board %+v",
			result.Text, data.Board, wantText, wantBoard)
	}
}

func TestPrime_JoinRecord_NamesTheJoinedBoardInTextAndJSON(t *testing.T) {
	root := newPrimeStore(t)
	recordPrimeJoin(t, root)

	stdout, stderr, exitCode := runCLI(t, root, "prime")
	envelope := decodeEnvelope(t, mustRun(t, root, "prime", "--json"))

	joinedLine := regexp.MustCompile(`(?m)^board: joined as lead, 0 unread \(seen \d+m ago\)$`)
	if exitCode != ExitOK || stderr != "" || !joinedLine.MatchString(stdout) ||
		strings.Contains(stdout, "join-token") {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant the joined line without the address",
			exitCode, stderr, stdout)
	}
	data, _ := envelope["data"].(map[string]any)
	board, _ := data["board"].(map[string]any)
	joined, _ := board["joined"].(map[string]any)
	_, isHosting := board["hosting"]
	if isHosting || joined["name"] != "lead" || joined["unread"] != 0.0 || joined["seen"] == nil {
		t.Errorf("data.board = %v, want joined lead with 0 unread and a seen time, and no hosting",
			data["board"])
	}
}

// prime reads the board records only: with a dial that fails and counts, a hosted record and a join
// record whose address nobody listens on still print both lines, and nothing is dialled.
func TestPrime_BoardRecords_NeverDialTheBoard(t *testing.T) {
	self, isFound := proc.Lookup(os.Getpid())
	if !isFound {
		t.Skip("proc.Lookup cannot read processes on " + runtime.GOOS)
	}
	var dials atomic.Int32
	t.Cleanup(websrv.SwapDial(func(context.Context, string, string) (net.Conn, error) {
		dials.Add(1)
		return nil, errors.New("dial refused by the test")
	}))
	root := newPrimeStore(t)
	writeHostedBoardRecord(t, root, websrv.Instance{
		PID: self.PID, Started: self.Started, Addr: "127.0.0.1:1", Token: "host-token",
	})
	recordPrimeJoin(t, root)

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	wantHosting := "\nboard: hosting http://127.0.0.1:1/?t=host-token\n"
	if exitCode != ExitOK || stderr != "" || !strings.Contains(stdout, wantHosting) ||
		!strings.Contains(stdout, "\nboard: joined as lead, 0 unread (seen ") {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant 0 and both board lines", exitCode, stderr, stdout)
	}
	if count := dials.Load(); count != 0 {
		t.Errorf("prime dialled %d times, want 0", count)
	}
}

// ageLockRecord moves the since and heartbeat of the lock record at path back by age.
func ageLockRecord(t *testing.T, path string, age time.Duration) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var record map[string]any
	if err := json.Unmarshal(content, &record); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	past := time.Now().Add(-age).UTC().Format(time.RFC3339Nano)
	record["since"], record["heartbeat"] = past, past
	if content, err = json.Marshal(record); err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func TestPrime_BrokenConfig_ExitsZeroWithOneWarning(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	configPath := filepath.Join(root, ".capcom", "config.yaml")
	if err := os.WriteFile(configPath, []byte("statuses:\n  open: nonsense\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	if exitCode != ExitOK || stderr != "" || !strings.HasPrefix(stdout, "warning: store: .capcom/config.yaml:2: ") ||
		strings.Count(stdout, "\n") != 1 {
		t.Errorf("prime = %d, stderr %q, stdout %q; want 0 and one config warning line", exitCode, stderr, stdout)
	}
}

func TestPrime_NewerStoreFormat_ExitsZeroWithOneWarning(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	writeNewerFormatConfig(t, root)

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	if exitCode != ExitOK || stderr != "" || stdout != "warning: store: "+newerFormatMessage+"\n" {
		t.Errorf("prime = %d, stderr %q, stdout %q; want 0 and one too-new store warning", exitCode, stderr, stdout)
	}
}

func TestPrime_GarbageIndex_ExitsZeroWithOneWarningLine(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	mustRun(t, root, "reindex")
	indexPath := filepath.Join(root, ".git", "capcom", "index.db")
	if err := os.WriteFile(indexPath, []byte(strings.Repeat("not a database ", 512)), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	warnings := regexp.MustCompile(`(?m)^warning: `).FindAllString(stdout, -1)
	if exitCode != ExitOK || stderr != "" || len(warnings) != 1 || !strings.Contains(stdout, "warning: index: ") {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant 0 and exactly one index warning", exitCode, stderr, stdout)
	}
	if !strings.Contains(stdout, "locks: 0\n") || !strings.Contains(stdout, "check: no problems\n") {
		t.Errorf("stdout:\n%s\nwant the sections that do not need the index", stdout)
	}
}

func TestPrime_UnparseableIssue_CountsItInCheckWithoutAWarningLine(t *testing.T) {
	root := newIssueStore(t, map[string]string{
		"valid-issue.md":  validIssue,
		"broken-issue.md": "no frontmatter here\n",
	})

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	warnings := regexp.MustCompile(`(?m)^warning: `).FindAllString(stdout, -1)
	if exitCode != ExitOK || stderr != "" || len(warnings) != 0 {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant 0 and no warning line", exitCode, stderr, stdout)
	}
	if !strings.Contains(stdout, "check: 1 problem; run capcom check\n") {
		t.Errorf("stdout:\n%s\nwant the broken issue counted in the check line", stdout)
	}
}

func TestPrime_RepeatedID_CountsBothFilesInCheck(t *testing.T) {
	root := newIssueStore(t, map[string]string{"x.md": validIssue, "a.md": validIssue})
	writeIssueFiles(t, root, map[string]string{"a/x.md": validIssue})

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	if exitCode != ExitOK || stderr != "" || !strings.Contains(stdout, "check: 2 problems; run capcom check\n") {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant 0 and both files of the repeated id counted",
			exitCode, stderr, stdout)
	}
}

func TestPrime_OversizedAgentsGuide_ExitsZeroCountingIt(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	guide := filepath.Join(root, "AGENTS.md")
	if err := os.WriteFile(guide, []byte(strings.Repeat("x", 1<<20+1)), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	if exitCode != ExitOK || stderr != "" || !strings.Contains(stdout, "check: 1 problem; run capcom check\n") {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant 0 and the oversized guide counted in the check line",
			exitCode, stderr, stdout)
	}
}

func TestPrime_WithoutStore_ExitsZeroWithAWarning(t *testing.T) {
	root := newGitRepo(t)

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	if exitCode != ExitOK || stderr != "" || !strings.HasPrefix(stdout, "warning: store: ") {
		t.Errorf("prime = %d, stderr %q, stdout %q; want 0 and a store warning", exitCode, stderr, stdout)
	}
}

// prime lists neither standing Parent in its Ready lists, only the open child of one.
func TestPrime_StandingParents_ListOnlyTheOpenChild(t *testing.T) {
	root := newStandingParentStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "prime")

	ready, _, _ := strings.Cut(stdout, "doing: ")
	want := "ready, planned: 0\n" +
		"ready, unplanned: 1\n" +
		"  child-task  open  P2  Child task\n"
	if exitCode != ExitOK || stderr != "" || ready != want {
		t.Errorf("prime = %d, stderr %q, stdout:\n%s\nwant the Ready lists:\n%s", exitCode, stderr, stdout, want)
	}
}

// decodeAdditionalContext decodes stdout as prime --additional-context's one JSON object, refusing
// any member but additionalContext, and returns its string.
func decodeAdditionalContext(t *testing.T, stdout string) string {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(stdout))
	decoder.DisallowUnknownFields()
	var decoded struct {
		AdditionalContext *string `json:"additionalContext"`
	}
	if err := decoder.Decode(&decoded); err != nil || decoded.AdditionalContext == nil {
		t.Fatalf("stdout is not one additionalContext object (%v):\n%s", err, stdout)
	}
	return *decoded.AdditionalContext
}

func TestPrime_AdditionalContext_CarriesThePlainBriefingOnOneLine(t *testing.T) {
	root := newPrimeStore(t)
	plain, _, _ := runCLI(t, root, "prime")

	stdout, stderr, exitCode := runCLI(t, root, "prime", "--"+flagAdditionalContext)

	if exitCode != ExitOK || stderr != "" {
		t.Fatalf("prime --additional-context = %d, stderr %q", exitCode, stderr)
	}
	if strings.Count(stdout, "\n") != 1 || !strings.HasSuffix(stdout, "\n") {
		t.Errorf("stdout %q, want one line ending in a line break", stdout)
	}
	if !strings.Contains(stdout, "--purpose <text>") {
		t.Errorf("stdout %q, want the text's < and > unescaped", stdout)
	}
	if text := decodeAdditionalContext(t, stdout); text != plain {
		t.Errorf("additionalContext:\n%s\nwant plain prime's stdout:\n%s", text, plain)
	}
	if text := decodeAdditionalContext(t, stdout); !strings.HasSuffix(text, primeAgentsBlockLine) {
		t.Errorf("additionalContext:\n%s\nwant it to end with:\n%s", text, primeAgentsBlockLine)
	}
}

func TestPrime_AdditionalContextGarbageIndex_ExitsZeroWithTheWarningInside(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	mustRun(t, root, "reindex")
	indexPath := filepath.Join(root, ".git", "capcom", "index.db")
	if err := os.WriteFile(indexPath, []byte(strings.Repeat("not a database ", 512)), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	stdout, stderr, exitCode := runCLI(t, root, "prime", "--"+flagAdditionalContext)

	if exitCode != ExitOK || stderr != "" {
		t.Fatalf("prime --additional-context = %d, stderr %q", exitCode, stderr)
	}
	if text := decodeAdditionalContext(t, stdout); !strings.HasPrefix(text, "warning: index: ") {
		t.Errorf("additionalContext:\n%s\nwant it to start with the index warning", text)
	}
}

func TestPrime_AdditionalContextWithJSON_IsAUsageErrorNamingBoth(t *testing.T) {
	root := newPrimeStore(t)

	stdout, _, exitCode := runCLI(t, root, "prime", "--"+flagAdditionalContext, "--json")

	envelope := decodeEnvelope(t, stdout)
	failure, _ := envelope["error"].(map[string]any)
	message, _ := failure["message"].(string)
	if exitCode != ExitUsage || !strings.Contains(message, "--additional-context") ||
		!strings.Contains(message, "--json") {
		t.Errorf("prime --additional-context --json = %d, stdout %q; want 2 naming both flags", exitCode, stdout)
	}
}

func TestPrime_ClosedRootInUse_MisplacedIssues_MovesNothing(t *testing.T) {
	root := newMisplacedStore(t)

	mustRun(t, root, "prime")

	for _, name := range []string{".capcom/issues/shipped.md", ".capcom/issues-closed/back.md"} {
		if _, isFound := readRootFile(t, root, name); !isFound {
			t.Errorf("%s is gone, want prime to leave every file where it is", name)
		}
	}
}
