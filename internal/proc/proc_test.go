package proc

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"strconv"
	"testing"
)

// blockingChildEnv, set in a child's environment, makes TestLookupBlockingChild read its stdin
// to the end before it returns, so the parent decides when the child exits.
const blockingChildEnv = "CAPCOM_PROC_TEST_BLOCKING_CHILD"

// fakeReader serves entries by PID and fails for any other PID.
func fakeReader(entries ...entry) reader {
	byPID := make(map[int]entry, len(entries))
	for _, listed := range entries {
		byPID[listed.process.PID] = listed
	}
	return func(pid int) (entry, error) {
		listed, ok := byPID[pid]
		if !ok {
			return entry{}, errors.New("no such process")
		}
		return listed, nil
	}
}

// fakeEntry returns an entry for pid with the given parent and start order.
func fakeEntry(pid, parentPID int, order int64) entry {
	return entry{
		process:   Process{PID: pid, Started: strconv.FormatInt(order, 10), Name: "p" + strconv.Itoa(pid)},
		parentPID: parentPID,
		order:     order,
	}
}

// pids returns the PIDs of chain in order.
func pids(chain []Process) []int {
	var listed []int
	for _, process := range chain {
		listed = append(listed, process.PID)
	}
	return listed
}

func TestAnchor_Chains(t *testing.T) {
	cases := []struct {
		name      string
		names     []string
		wantName  string
		wantFound bool
	}{
		{"shells and wrappers are skipped", []string{"bash", "env", "nohup", "claude", "zsh"}, "claude", true},
		{"the first other name wins", []string{"node", "claude"}, "node", true},
		{"an all-shell chain has no anchor", []string{"sh", "bash", "sudo", "fish"}, "", false},
		{"an empty chain has no anchor", nil, "", false},
		{"case and .exe are ignored", []string{"BASH.EXE", "Pwsh.exe", "Code.exe"}, "Code.exe", true},
		{"a path is matched on its base name", []string{`C:\Windows\System32\cmd.exe`, "/usr/bin/env", "agent"}, "agent", true},
		{"a capcom shim is skipped", []string{"capcom", "claude"}, "claude", true},
		{"a capcom shim is skipped whatever its case and .exe", []string{"CAPCOM.EXE", "bash", "claude"}, "claude", true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			var chain []Process
			for i, name := range tt.names {
				chain = append(chain, Process{PID: 100 + i, Started: "1", Name: name})
			}

			anchor, found := Anchor(chain)

			if found != tt.wantFound || anchor.Name != tt.wantName {
				t.Errorf("Anchor = (%q, %v), want (%q, %v)", anchor.Name, found, tt.wantName, tt.wantFound)
			}
		})
	}
}

func TestAncestry_TestProcess_StartsAtTheParent(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("no process reader on " + runtime.GOOS)
	}

	chain := Ancestry()

	if len(chain) == 0 {
		t.Fatal("Ancestry is empty")
	}
	if chain[0].PID != os.Getppid() || chain[0].Started == "" {
		t.Errorf("first ancestor = %+v, want PID %d with a start stamp", chain[0], os.Getppid())
	}
}

// skipWithoutReader skips a test on a system with no process reader.
func skipWithoutReader(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("no process reader on " + runtime.GOOS)
	}
}

func TestLookup_Parent_MatchesAncestry(t *testing.T) {
	skipWithoutReader(t)
	chain := Ancestry()
	if len(chain) == 0 {
		t.Fatal("Ancestry is empty")
	}

	parent, found := Lookup(os.Getppid())

	if !found || parent.PID != os.Getppid() || parent.Started != chain[0].Started {
		t.Errorf("Lookup(%d) = (%+v, %v), want found with Started %q", os.Getppid(), parent, found, chain[0].Started)
	}
}

func TestLookup_PIDNotAboveZero_NotFound(t *testing.T) {
	for _, pid := range []int{0, -1} {
		t.Run(strconv.Itoa(pid), func(t *testing.T) {
			process, found := Lookup(pid)

			if found {
				t.Errorf("Lookup(%d) = %+v, want not found", pid, process)
			}
		})
	}
}

func TestLookup_WaitedChild_NotFoundOrReused(t *testing.T) {
	skipWithoutReader(t)
	child := exec.Command(os.Args[0], "-test.run=^TestLookupBlockingChild$")
	child.Env = append(os.Environ(), blockingChildEnv+"=1")
	stdin, err := child.StdinPipe()
	if err != nil {
		t.Fatalf("stdin of child %s: %v", os.Args[0], err)
	}
	if err := child.Start(); err != nil {
		t.Fatalf("start child %s: %v", os.Args[0], err)
	}
	pid := child.Process.Pid
	alive, found := Lookup(pid)
	if err := stdin.Close(); err != nil {
		t.Fatalf("close stdin of child %d: %v", pid, err)
	}
	if err := child.Wait(); err != nil {
		t.Fatalf("wait for child %d: %v", pid, err)
	}
	if !found {
		t.Fatalf("Lookup(%d) of the running child: not found", pid)
	}

	if !HasEnded(alive) {
		t.Errorf("HasEnded(%+v) after wait = false, want true", alive)
	}
	after, foundAfter := Lookup(pid)

	if foundAfter && after.Started == alive.Started {
		t.Errorf("Lookup(%d) after wait = %+v, want not found or another Started than %q", pid, after, alive.Started)
	}
}

func TestHasEnded_OnlyWhenCertain(t *testing.T) {
	skipWithoutReader(t)
	self, isFound := Lookup(os.Getpid())
	if !isFound {
		t.Fatal("Lookup of the test process: not found")
	}
	otherStart := self
	otherStart.Started = "0"
	cases := []struct {
		name    string
		process Process
		want    bool
	}{
		{"running", self, false},
		{"its PID belongs to another process", otherStart, true},
		{"unknown PID", Process{}, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := HasEnded(testCase.process); got != testCase.want {
				t.Errorf("HasEnded(%+v) = %v, want %v", testCase.process, got, testCase.want)
			}
		})
	}
}

// The kernel denies an unprivileged signal to PID 1, and a denied check proves nothing.
func TestHasEnded_DeniedCheck_IsNotProof(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no PID 1 on " + runtime.GOOS)
	}
	first, isFound := Lookup(1)
	if !isFound {
		t.Skip("PID 1 cannot be read here")
	}

	if HasEnded(first) {
		t.Errorf("HasEnded(%+v) of the running PID 1 = true, want false", first)
	}
}

// TestLookupBlockingChild is the child of TestLookup_WaitedChild_NotFoundOrReused: with
// blockingChildEnv set it reads its stdin to the end; without, it does nothing.
func TestLookupBlockingChild(t *testing.T) {
	if os.Getenv(blockingChildEnv) == "" {
		return
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		t.Fatalf("read stdin: %v", err)
	}
}

func TestAncestry_TwoCalls_ReturnEqualChains(t *testing.T) {
	first := Ancestry()

	second := Ancestry()

	if !reflect.DeepEqual(first, second) {
		t.Errorf("Ancestry changed between calls:\n%+v\n%+v", first, second)
	}
}

func TestWalk_StopRules(t *testing.T) {
	cases := []struct {
		name    string
		entries []entry
		want    []int
	}{
		{"stops before PID 1", []entry{fakeEntry(10, 9, 5), fakeEntry(9, 1, 4), fakeEntry(1, 0, 0)}, []int{9}},
		{"stops at an unreadable parent", []entry{fakeEntry(10, 9, 5), fakeEntry(9, 8, 4)}, []int{9}},
		{"stops at a parent that started after its child", []entry{fakeEntry(10, 9, 5), fakeEntry(9, 8, 4), fakeEntry(8, 7, 6)}, []int{9}},
		{"an unreadable caller has no ancestry", nil, nil},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			chain := walk(10, fakeReader(tt.entries...))

			if got := pids(chain); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("walk PIDs = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWalk_LongChain_StopsAfterTheLimit(t *testing.T) {
	var entries []entry
	for pid := 2; pid <= maxAncestry+10; pid++ {
		entries = append(entries, fakeEntry(pid, pid+1, int64(1000-pid)))
	}

	chain := walk(2, fakeReader(entries...))

	if len(chain) != maxAncestry {
		t.Errorf("walk returned %d ancestors, want %d", len(chain), maxAncestry)
	}
}
