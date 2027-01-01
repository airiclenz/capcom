//go:build unix

package nodefile

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// TryLockFile takes a lock on file without waiting and reports whether it got it: an exclusive
// one, or with isShared one that only excludes an exclusive one. False with no error means that
// another open of the file holds it, in this process or any other, also one in another PID
// namespace. The system frees the lock when file is closed or its process ends, however it ends.
// A shared lock needs file open for reading only. An error names the file.
func TryLockFile(file *os.File, isShared bool) (bool, error) {
	operation := unix.LOCK_EX
	if isShared {
		operation = unix.LOCK_SH
	}
	for {
		err := unix.Flock(int(file.Fd()), operation|unix.LOCK_NB)
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, unix.EWOULDBLOCK):
			return false, nil
		case !errors.Is(err, unix.EINTR):
			return false, &os.PathError{Op: "lock", Path: file.Name(), Err: err}
		}
	}
}
