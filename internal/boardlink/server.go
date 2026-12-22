package boardlink

import (
	"crypto/sha256"
	"encoding/hex"
	"os"

	"github.com/airiclenz/capcom/internal/proc"
)

// processHasEnded reports whether a process has certainly ended, proc.HasEnded unless a test
// swapped it through SwapProcessHasEnded.
var processHasEnded = proc.HasEnded

// processTable names the process table PIDs are read in, proc.Table unless a test swapped it.
var processTable = proc.Table

// SwapProcessHasEnded replaces the check for a process that has ended with fn and returns the
// function that puts the previous one back. It is a test hook for a board served inside the test
// process, which outlives its board: it swaps a package variable, so a test that calls it never
// runs in parallel.
func SwapProcessHasEnded(fn func(process proc.Process) bool) (restore func()) {
	saved := processHasEnded
	processHasEnded = fn
	return func() { processHasEnded = saved }
}

// Server identifies the process that serves a board, so a participant on the same machine can
// tell a board that has ended from one it cannot reach. The zero value is an unknown server.
type Server struct {
	// Machine is the serving machine's key: the first 16 hex digits of the SHA-256 over its
	// hostname, a NUL and the name of the process table the server runs in (proc.Table).
	Machine string `json:"machine"`
	// PID and Started are the serving process's id and start stamp, as proc.Lookup reports them.
	PID     int    `json:"pid"`
	Started string `json:"started"`
}

// thisServer returns the calling process as a Server, or the zero value when its machine key or its
// own entry in the process table cannot be read.
func thisServer() Server {
	machine := machineKey()
	self, isFound := proc.Lookup(os.Getpid())
	if machine == "" || !isFound {
		return Server{}
	}
	return Server{Machine: machine, PID: self.PID, Started: self.Started}
}

// HasEnded reports whether the server ran on this machine and its process has certainly ended. It is
// false for an unknown server, for one on another machine, for one in another process table, as when
// either side runs in a sandbox, and for one whose process the system does not let us check: the
// board may still run.
func (s Server) HasEnded() bool {
	if s.Machine == "" || s.Machine != machineKey() {
		return false
	}
	return processHasEnded(proc.Process{PID: s.PID, Started: s.Started})
}

// machineKey is this machine's key, or "" when the hostname or the process table's name is
// unreadable.
func machineKey() string {
	hostname, err := os.Hostname()
	table, isRead := processTable()
	if err != nil || !isRead {
		return ""
	}
	return shortHash(hostname + "\x00" + table)
}

// shortHash returns the first sessionKeyDigits hex digits of the SHA-256 over text.
func shortHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:sessionKeyDigits]
}
