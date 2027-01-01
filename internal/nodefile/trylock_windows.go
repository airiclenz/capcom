package nodefile

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// tryLockBytes is the length of the byte range TryLockFile locks; any one byte serves.
const tryLockBytes = 1

// TryLockFile takes a lock on file without waiting and reports whether it got it: an exclusive
// one, or with isShared one that only excludes an exclusive one. False with no error means that
// another open of the file holds it, in this process or any other. The system frees the lock when
// file is closed or its process ends, however it ends. A shared lock needs file open for reading
// only. An error names the file.
func TryLockFile(file *os.File, isShared bool) (bool, error) {
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if !isShared {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	err := windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, tryLockBytes, 0, new(windows.Overlapped))
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, windows.ERROR_LOCK_VIOLATION), errors.Is(err, windows.ERROR_IO_PENDING):
		return false, nil
	default:
		return false, &os.PathError{Op: "lock", Path: file.Name(), Err: err}
	}
}
