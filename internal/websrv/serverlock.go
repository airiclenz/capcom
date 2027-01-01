package websrv

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/airiclenz/capcom/internal/nodefile"
)

// A server lock file sits beside the record it belongs to and is named after it, with a part of
// its own between the two: `ui-web.json.<random>.lock`.
const (
	serverLockSuffix = ".lock"
	// serverLockDirectoryMode is the mode of the record's directory when the lock creates it.
	serverLockDirectoryMode = 0o755
)

// serverLock is the lock a server holds for as long as it runs. The system frees it when the
// process ends, however it ends, and refuses it to every other process until then, so unlike a
// PID it also tells a live server from an ended one across a sandbox's own process table. Each
// server has a file of its own, so a server whose record was deleted never blocks the next one.
type serverLock struct {
	file *os.File
}

// takeServerLock creates and locks a new server lock file beside recordPath, creating the
// directory when missing. An error names the path.
func takeServerLock(recordPath string) (serverLock, error) {
	directory, recordName := filepath.Split(recordPath)
	if err := os.MkdirAll(filepath.Clean(directory), serverLockDirectoryMode); err != nil {
		return serverLock{}, err
	}
	file, err := os.CreateTemp(filepath.Clean(directory), recordName+".*"+serverLockSuffix) // mode 0600
	if err != nil {
		return serverLock{}, err
	}
	lock := serverLock{file: file}
	isLocked, err := nodefile.TryLockFile(file, false)
	if err == nil && !isLocked {
		err = fmt.Errorf("%s: another process locked the new file", file.Name())
	}
	if err != nil {
		return serverLock{}, errors.Join(err, lock.release())
	}
	return lock, nil
}

// name is the lock file's base name, as the record holds it.
func (l serverLock) name() string {
	return filepath.Base(l.file.Name())
}

// release frees the lock and removes its file. It closes the file first: Windows removes no file
// that is open.
func (l serverLock) release() error {
	return errors.Join(l.file.Close(), removeServerLock(l.file.Name()))
}

// isServerLockName reports whether name is one takeServerLock could have given a lock of the
// record at recordPath: a record never makes capcom open or remove any other file.
func isServerLockName(recordPath, name string) bool {
	return filepath.Base(name) == name &&
		strings.HasPrefix(name, filepath.Base(recordPath)+".") &&
		strings.HasSuffix(name, serverLockSuffix)
}

// isServerLockHeld reports whether a server holds the lock file at path. Only a missing file and a
// lock that is free say that none does; a file that cannot be opened or checked is an error
// naming it. It opens the file for reading only, so it also works on a read-only mount.
func isServerLockHeld(path string) (bool, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	isFree, err := nodefile.TryLockFile(file, true)
	return err == nil && !isFree, errors.Join(err, file.Close())
}

// removeServerLock removes the lock file at path; one already gone is no error.
func removeServerLock(path string) error {
	if err := nodefile.RemoveFile(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the server lock: %w", err) // the *fs.PathError names path
	}
	return nil
}
