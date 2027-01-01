package nodefile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTryLockFile_AgainstAHeldLock(t *testing.T) {
	cases := []struct {
		name                   string
		isHeldShared, isShared bool
		wantLocked             bool
	}{
		{name: "exclusive refuses shared", isShared: true},
		{name: "exclusive refuses exclusive"},
		{name: "shared refuses exclusive", isHeldShared: true},
		{name: "shared allows shared", isHeldShared: true, isShared: true, wantLocked: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "server.lock")
			holder := openForLock(t, path, os.O_RDWR|os.O_CREATE)
			if isLocked, err := TryLockFile(holder, tc.isHeldShared); err != nil || !isLocked {
				t.Fatalf("first lock = %v, %v; want true, nil", isLocked, err)
			}

			isLocked, err := TryLockFile(openForLock(t, path, os.O_RDWR), tc.isShared)

			if err != nil || isLocked != tc.wantLocked {
				t.Errorf("second lock = %v, %v; want %v, nil", isLocked, err, tc.wantLocked)
			}
		})
	}
}

func TestTryLockFile_HolderClosed_LocksAReadOnlyOpen(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "server.lock")
	holder := openForLock(t, path, os.O_RDWR|os.O_CREATE)
	if isLocked, err := TryLockFile(holder, false); err != nil || !isLocked {
		t.Fatalf("first lock = %v, %v; want true, nil", isLocked, err)
	}
	if err := holder.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	isLocked, err := TryLockFile(openForLock(t, path, os.O_RDONLY), true)

	if err != nil || !isLocked {
		t.Errorf("lock after the holder closed = %v, %v; want true, nil", isLocked, err)
	}
}

func TestTryLockFile_ClosedFile_ErrorNamingIt(t *testing.T) {
	t.Parallel()
	file := openForLock(t, filepath.Join(t.TempDir(), "server.lock"), os.O_RDWR|os.O_CREATE)
	if err := file.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	isLocked, err := TryLockFile(file, true)

	if err == nil || isLocked {
		t.Errorf("lock of a closed file = %v, %v; want false and an error", isLocked, err)
	}
}

// openForLock opens the file at path with flag and closes it when the test ends.
func openForLock(t *testing.T, path string, flag int) *os.File {
	t.Helper()
	file, err := os.OpenFile(path, flag, 0o600)
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	t.Cleanup(func() { _ = file.Close() }) // a test may have closed it already
	return file
}
