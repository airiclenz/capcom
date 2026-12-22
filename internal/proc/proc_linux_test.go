package proc

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestParseStat_CommWithSpacesAndParentheses_ReadsTheFieldsAfterIt(t *testing.T) {
	stat := "4242 (my (odd) name) S 4241 4242 4242 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 987654 1000 10"

	parsed, err := parseStat(4242, stat)

	if err != nil {
		t.Fatalf("parseStat: %v", err)
	}
	want := entry{
		process:   Process{PID: 4242, Started: "987654", Name: "my (odd) name"},
		parentPID: 4241,
		order:     987654,
		state:     "S",
	}
	if parsed != want {
		t.Errorf("parseStat = %+v, want %+v", parsed, want)
	}
}

func TestParseStat_Truncated_Fails(t *testing.T) {
	_, err := parseStat(7, "7 (cut) S 6 7")

	if err == nil {
		t.Error("parseStat of a truncated stat succeeded")
	}
}

func TestLookup_ExitedChildNotWaitedFor_NotFound(t *testing.T) {
	child := exec.Command(os.Args[0], "-test.run=^$")
	if err := child.Start(); err != nil {
		t.Fatalf("start child %s: %v", os.Args[0], err)
	}
	pid := child.Process.Pid
	t.Cleanup(func() {
		if err := child.Wait(); err != nil {
			t.Errorf("wait for child %d: %v", pid, err)
		}
	})

	started, _ := Lookup(pid)
	deadline := time.Now().Add(10 * time.Second)
	for _, found := Lookup(pid); found; _, found = Lookup(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("Lookup(%d) still finds the child 10s after it started", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if ended := HasEnded(Process{PID: pid, Started: started.Started}); !ended {
		t.Errorf("HasEnded(%d) of a zombie = false, want true", pid)
	}
	zombie, err := readStat(pid)
	if err != nil || zombie.state != zombieState {
		t.Errorf("readStat(%d) = (%+v, %v), want state %q", pid, zombie, err, zombieState)
	}
}

func TestTable_NamesThePIDAndTimeNamespaces(t *testing.T) {
	name, isRead := Table()

	if !isRead || !strings.HasPrefix(name, "pid:[") {
		t.Errorf("Table() = (%q, %v), want the PID namespace", name, isRead)
	}
	if _, err := os.Lstat("/proc/self/ns/time"); err == nil && !strings.Contains(name, "time:[") {
		t.Errorf("Table() = %q, want the time namespace too", name)
	}
}
