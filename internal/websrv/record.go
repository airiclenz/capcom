package websrv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/proc"
)

// recordPermissions is the mode of a server record: it holds the token in clear.
const recordPermissions = 0o600

// Instance is the record of one running server: the process that serves, the address it
// listens on and the token a client authenticates with.
type Instance struct {
	// PID is the serving process's id.
	PID int `json:"pid"`
	// Started is the serving process's start stamp as proc.Lookup reports it, so a record whose
	// PID was reused by another process reads as stale.
	Started string `json:"started"`
	// Addr is the address the server listens on, host:port.
	Addr string `json:"addr"`
	// Token is the secret a client authenticates with.
	Token string `json:"token"`
	// Lock is the base name of the lock file beside the record that the server holds while it
	// runs; empty in a record of a capcom before server locks.
	Lock string `json:"lock,omitempty"`
}

// URL renders the address a browser opens: http://<Addr>/?t=<Token>.
func (i Instance) URL() string {
	return "http://" + i.Addr + "/?t=" + i.Token
}

// lookupFunc reads the process with the given PID, as proc.Lookup does; false when it is gone.
type lookupFunc func(pid int) (proc.Process, bool)

// Live reads the server record at recordPath without the network and reports whether the
// server it names still runs: the server holds its lock file. That holds across process tables,
// so a live server's record also stays when a sandbox reads it. A record without a lock file, of
// an older capcom, goes by its PID being alive with the same start stamp. A missing record is
// false with no error. A corrupt record and one whose server has ended are false too, and the
// stale record, as long as it still holds what was read, and its lock file are removed. A file
// that cannot be read, checked or removed is an error naming it, and a record whose server cannot
// be checked stays.
func Live(recordPath string) (Instance, bool, error) {
	return live(recordPath, proc.Lookup)
}

// live is Live with the process lookup given, so a test can stand in a process table.
func live(recordPath string, lookup lookupFunc) (Instance, bool, error) {
	content, err := os.ReadFile(recordPath)
	if errors.Is(err, fs.ErrNotExist) {
		return Instance{}, false, nil
	}
	if err != nil {
		return Instance{}, false, err // a *fs.PathError, which names recordPath
	}

	instance, isValid := parseRecord(recordPath, content)
	if isValid {
		isRunning, err := isServerRunning(recordPath, instance, lookup)
		if err != nil {
			return Instance{}, false, err
		}
		if isRunning {
			return instance, true, nil
		}
	}
	if err := sweep(recordPath, content, instance.Lock); err != nil {
		return Instance{}, false, err
	}
	return Instance{}, false, nil
}

// isServerRunning reports whether the server of instance, the record at recordPath, still runs: by
// its lock, or by lookup for a record that names none.
func isServerRunning(recordPath string, instance Instance, lookup lookupFunc) (bool, error) {
	if instance.Lock != "" {
		return isServerLockHeld(serverLockPath(recordPath, instance.Lock))
	}
	process, isAlive := lookup(instance.PID)
	return isAlive && process.Started == instance.Started, nil
}

// serverLockPath returns where the lock file called lockName of the record at recordPath lives.
func serverLockPath(recordPath, lockName string) string {
	return filepath.Join(filepath.Dir(recordPath), lockName)
}

// sweep removes the stale record at recordPath that held content, and its lock file when lockName
// is not empty. The lock file goes first: a record whose lock file is missing still reads as
// stale, so a sweep cut short is finished by the next reader.
func sweep(recordPath string, content []byte, lockName string) error {
	if lockName != "" {
		if err := removeServerLock(serverLockPath(recordPath, lockName)); err != nil {
			return err
		}
	}
	return removeIfUnchanged(recordPath, content)
}

// parseRecord decodes the content of the record at recordPath; false when it is not JSON of an
// Instance, lacks a PID above 0, an address or a token, or names a lock file that is not one of
// this record's.
func parseRecord(recordPath string, content []byte) (Instance, bool) {
	var instance Instance
	if err := json.Unmarshal(content, &instance); err != nil {
		return Instance{}, false
	}
	if instance.PID <= 0 || instance.Addr == "" || instance.Token == "" {
		return Instance{}, false
	}
	if instance.Lock != "" && !isServerLockName(recordPath, instance.Lock) {
		return Instance{}, false
	}
	return instance, true
}

// removeIfUnchanged removes the stale record at path when it still holds content, so a record a
// new server claimed after the read is never swept. A file already gone counts as removed. A
// file that cannot be read or removed is an error naming path.
func removeIfUnchanged(path string, content []byte) error {
	current, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err // a *fs.PathError, which names path
	}
	if !bytes.Equal(current, content) {
		return nil
	}
	if err := nodefile.RemoveFile(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the stale server record: %w", err) // the *fs.PathError names path
	}
	return nil
}

// claim creates the record of instance at path, exclusively and with mode 0600. When a record
// already exists it fails with an error wrapping fs.ErrExist and leaves that record as it was.
// Errors name path.
func claim(path string, instance Instance) error {
	content, err := json.Marshal(instance)
	if err != nil {
		return fmt.Errorf("%s: encoding the server record: %w", path, err)
	}
	return nodefile.WriteFileExclusiveVerbatim(path, bytes.NewReader(content), recordPermissions)
}

// release removes the record at path when its token is token, so a server never removes a
// record another server claimed. A missing file, a corrupt one and another server's record are
// left alone without an error. A file that cannot be read or removed is an error naming path.
func release(path string, token string) error {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err // a *fs.PathError, which names path
	}
	instance, isValid := parseRecord(path, content)
	if !isValid || instance.Token != token {
		return nil
	}
	if err := nodefile.RemoveFile(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the server record: %w", err) // the *fs.PathError names path
	}
	return nil
}
