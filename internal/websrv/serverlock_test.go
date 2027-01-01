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

// claimLocked claims a record at a fresh path for a server that holds its lock, and returns the
// path, the record and the lock.
func claimLocked(t *testing.T) (string, Instance, serverLock) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "capcom", "ui-web.json")
	lock, err := takeServerLock(path)
	if err != nil {
		t.Fatalf("takeServerLock: %v", err)
	}
	t.Cleanup(func() { _ = lock.file.Close() }) // a test may have ended the server already
	instance := testInstance
	instance.Lock = lock.name()
	if err := claim(path, instance); err != nil {
		t.Fatalf("claim: %v", err)
	}
	return path, instance, lock
}

// A sandbox with a process table of its own finds no process for a server that runs outside it.
func TestLive_LockHeldButProcessNotFound_TrueAndKeepsFiles(t *testing.T) {
	t.Parallel()
	path, want, lock := claimLocked(t)

	instance, isLive, err := live(path, processTable())

	if err != nil || !isLive || instance != want {
		t.Fatalf("live = %+v, %v, %v; want %+v, true, nil", instance, isLive, err, want)
	}
	for _, kept := range []string{path, lock.file.Name()} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("file of a live server gone: %v", err)
		}
	}
}

// The lookup still finds the process: only the lock decides, as the PID may be another one's.
func TestLive_LockFreeOrMissing_FalseAndRemovesFiles(t *testing.T) {
	cases := []struct {
		name string
		end  func(lock serverLock) error
	}{
		{"server ended without cleaning up", func(lock serverLock) error { return lock.file.Close() }},
		{"lock file missing", serverLock.release},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path, _, lock := claimLocked(t)
			if err := tc.end(lock); err != nil {
				t.Fatalf("ending the server: %v", err)
			}

			_, isLive, err := live(path, processTable(proc.Process{PID: testInstance.PID, Started: testInstance.Started}))

			if err != nil || isLive {
				t.Fatalf("live = %v, %v; want false, nil", isLive, err)
			}
			for _, stale := range []string{path, lock.file.Name()} {
				if _, err := os.Stat(stale); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("%s still there: Stat = %v", stale, err)
				}
			}
		})
	}
}

func TestLive_LockFileUnreadable_ErrorNamingItAndKeepsRecord(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("file modes deny this user nothing")
	}
	path, _, lock := claimLocked(t)
	if err := os.Chmod(lock.file.Name(), 0); err != nil {
		t.Fatalf("Chmod: %v", err)
	}

	_, isLive, err := live(path, processTable())

	if err == nil || isLive || !strings.Contains(err.Error(), lock.file.Name()) {
		t.Errorf("live = %v, %v; want false and an error naming %s", isLive, err, lock.file.Name())
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("record of a server that may run is gone: %v", err)
	}
}

// A record never makes capcom remove a file that is not one of its own locks.
func TestLive_LockNamesAnotherFile_CorruptAndKeepsThatFile(t *testing.T) {
	for _, name := range []string{"../victim.lock", "index.db", "ui-web.json", "ui-web.json.x/../../victim.lock"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			directory := filepath.Join(t.TempDir(), "capcom")
			path := filepath.Join(directory, "ui-web.json")
			instance := testInstance
			instance.Lock = name
			if err := claim(path, instance); err != nil {
				t.Fatalf("claim: %v", err)
			}
			victims := []string{filepath.Join(directory, "index.db"), filepath.Join(directory, "..", "victim.lock")}
			for _, victim := range victims {
				if err := os.WriteFile(victim, nil, 0o600); err != nil {
					t.Fatalf("WriteFile: %v", err)
				}
			}

			_, isLive, err := live(path, processTable(proc.Process{PID: testInstance.PID, Started: testInstance.Started}))

			if err != nil || isLive {
				t.Errorf("live = %v, %v; want false, nil", isLive, err)
			}
			for _, victim := range victims {
				if _, err := os.Stat(victim); err != nil {
					t.Errorf("file the record named is gone: %v", err)
				}
			}
		})
	}
}
