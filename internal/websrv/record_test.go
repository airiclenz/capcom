package websrv

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/proc"
)

// testInstance is the record the tests claim and read back.
var testInstance = Instance{PID: 4242, Started: "1734512345", Addr: "127.0.0.1:53817", Token: "c2VjcmV0LXRva2Vu"}

// processTable stands in for proc.Lookup: the processes it holds are alive.
func processTable(processes ...proc.Process) lookupFunc {
	return func(pid int) (proc.Process, bool) {
		for _, process := range processes {
			if process.PID == pid {
				return process, true
			}
		}
		return proc.Process{}, false
	}
}

// writeRecord writes content to a record file in a fresh directory and returns its path.
func writeRecord(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ui-web.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestInstanceURL_RendersAddressAndToken(t *testing.T) {
	t.Parallel()

	got := testInstance.URL()

	if want := "http://127.0.0.1:53817/?t=c2VjcmV0LXRva2Vu"; got != want {
		t.Fatalf("URL() = %q, want %q", got, want)
	}
}

func TestLive_MissingFile_FalseWithoutError(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "ui-web.json")

	instance, isLive, err := live(path, processTable())

	if err != nil || isLive || instance != (Instance{}) {
		t.Fatalf("live = %+v, %v, %v; want zero, false, nil", instance, isLive, err)
	}
}

func TestLive_SamePIDAndStamp_TrueAndKeepsFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "ui-web.json")
	if err := claim(path, testInstance); err != nil {
		t.Fatalf("claim: %v", err)
	}

	instance, isLive, err := live(path, processTable(proc.Process{PID: 4242, Started: "1734512345"}))

	if err != nil || !isLive || instance != testInstance {
		t.Fatalf("live = %+v, %v, %v; want %+v, true, nil", instance, isLive, err, testInstance)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("record gone after a live read: %v", err)
	}
}

func TestLive_StaleRecord_FalseAndRemovesFile(t *testing.T) {
	cases := []struct {
		name    string
		content string
		table   lookupFunc
	}{
		{
			name:    "PID gone",
			content: `{"pid":4242,"started":"1734512345","addr":"127.0.0.1:53817","token":"t"}`,
			table:   processTable(proc.Process{PID: 7, Started: "1"}),
		},
		{
			name:    "same PID, another start stamp",
			content: `{"pid":4242,"started":"1734512345","addr":"127.0.0.1:53817","token":"t"}`,
			table:   processTable(proc.Process{PID: 4242, Started: "1734599999"}),
		},
		{
			name:    "corrupt JSON",
			content: `{"pid":4242,"started":`,
			table:   processTable(proc.Process{PID: 4242, Started: "1734512345"}),
		},
		{
			name:    "trailing data after the record",
			content: `{"pid":4242,"started":"1734512345","addr":"127.0.0.1:53817","token":"t"} x`,
			table:   processTable(proc.Process{PID: 4242, Started: "1734512345"}),
		},
		{
			name:    "no token",
			content: `{"pid":4242,"started":"1734512345","addr":"127.0.0.1:53817"}`,
			table:   processTable(proc.Process{PID: 4242, Started: "1734512345"}),
		},
		{
			name:    "PID 0",
			content: `{"pid":0,"started":"","addr":"127.0.0.1:53817","token":"t"}`,
			table:   processTable(proc.Process{PID: 0}),
		},
		{
			name:    "empty file",
			content: ``,
			table:   processTable(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := writeRecord(t, tc.content)

			instance, isLive, err := live(path, tc.table)

			if err != nil || isLive || instance != (Instance{}) {
				t.Fatalf("live = %+v, %v, %v; want zero, false, nil", instance, isLive, err)
			}
			if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("stale record still there: Stat = %v", err)
			}
		})
	}
}

func TestLive_UnreadableFile_ErrorNamingPath(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "ui-web.json")
	if err := os.Mkdir(path, 0o700); err != nil { // a directory where the record belongs
		t.Fatalf("Mkdir: %v", err)
	}

	_, isLive, err := live(path, processTable())

	if err == nil || isLive || !strings.Contains(err.Error(), path) {
		t.Fatalf("live = %v, %v; want false and an error naming %s", isLive, err, path)
	}
}

func TestLive_RealLookupOfThisProcess_True(t *testing.T) {
	t.Parallel()
	self, isFound := proc.Lookup(os.Getpid())
	if !isFound {
		t.Skip("proc.Lookup cannot read processes on " + runtime.GOOS)
	}
	path := filepath.Join(t.TempDir(), "ui-web.json")
	instance := Instance{PID: self.PID, Started: self.Started, Addr: "127.0.0.1:1", Token: "t"}
	if err := claim(path, instance); err != nil {
		t.Fatalf("claim: %v", err)
	}

	got, isLive, err := Live(path)

	if err != nil || !isLive || got != instance {
		t.Fatalf("Live = %+v, %v, %v; want %+v, true, nil", got, isLive, err, instance)
	}
}

func TestRemoveIfUnchanged_FileChangedSinceRead_KeepsIt(t *testing.T) {
	t.Parallel()
	path := writeRecord(t, `{"pid":1,"started":"new","addr":"127.0.0.1:2","token":"new"}`)

	err := removeIfUnchanged(path, []byte(`{"pid":1,"started":"old"`))

	if err != nil {
		t.Fatalf("removeIfUnchanged: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("a record claimed after the read was swept: Stat = %v", err)
	}
}

func TestClaim_FreePath_WritesRecordWithMode0600(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "capcom", "ui-web.json")

	if err := claim(path, testInstance); err != nil {
		t.Fatalf("claim: %v", err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	want := `{"pid":4242,"started":"1734512345","addr":"127.0.0.1:53817","token":"c2VjcmV0LXRva2Vu"}`
	if string(content) != want {
		t.Fatalf("record = %s, want %s", content, want)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("Stat = %v, %v; want mode 0600", info, err)
		}
	}
}

func TestClaim_RecordExists_FailsWithErrExistAndKeepsFirst(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "ui-web.json")
	if err := claim(path, testInstance); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	before, _ := os.ReadFile(path)
	second := Instance{PID: 99, Started: "2", Addr: "127.0.0.1:2", Token: "other"}

	err := claim(path, second)

	if !errors.Is(err, fs.ErrExist) || !strings.Contains(err.Error(), path) {
		t.Fatalf("second claim = %v, want fs.ErrExist naming %s", err, path)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatalf("record changed to %s, want the first %s", after, before)
	}
}

func TestRelease_AnotherToken_RemovesNothing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "ui-web.json")
	if err := claim(path, testInstance); err != nil {
		t.Fatalf("claim: %v", err)
	}

	err := release(path, "another-token")

	if err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("another server's record removed: Stat = %v", err)
	}
}

func TestRelease_OwnToken_RemovesRecord(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "ui-web.json")
	if err := claim(path, testInstance); err != nil {
		t.Fatalf("claim: %v", err)
	}

	err := release(path, testInstance.Token)

	if err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("own record still there: Stat = %v", err)
	}
}

func TestRelease_MissingOrCorruptRecord_NoErrorAndCorruptFileKept(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "ui-web.json")
	if err := release(missing, "t"); err != nil {
		t.Fatalf("release of a missing record = %v, want nil", err)
	}
	corrupt := writeRecord(t, `{"token":`)

	err := release(corrupt, "t")

	if err != nil {
		t.Fatalf("release of a corrupt record = %v, want nil", err)
	}
	if _, err := os.Stat(corrupt); err != nil {
		t.Fatalf("corrupt record removed by release: Stat = %v", err)
	}
}
