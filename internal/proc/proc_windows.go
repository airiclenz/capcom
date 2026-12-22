package proc

import (
	"errors"
	"fmt"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

// stillActive is STILL_ACTIVE, the exit code GetExitCodeProcess reports for a process that is
// still running; golang.org/x/sys/windows exports it only as STATUS_PENDING.
const stillActive = uint32(windows.STATUS_PENDING)

// listedProcess is one process of a toolhelp snapshot.
type listedProcess struct {
	parentPID uint32
	name      string
}

// openReader takes one toolhelp snapshot of every process and returns a reader over it, which
// adds each process's creation time from GetProcessTimes.
func openReader() (reader, error) {
	listed, err := snapshotProcesses()
	if err != nil {
		return nil, err
	}
	read := func(pid int) (entry, error) {
		process, ok := listed[uint32(pid)]
		if !ok {
			return entry{}, fmt.Errorf("process %d: not in the snapshot", pid)
		}
		created, err := creationTime(uint32(pid))
		if err != nil {
			return entry{}, fmt.Errorf("process %d: creation time: %w", pid, err)
		}
		return entry{
			process:   Process{PID: pid, Started: strconv.FormatInt(created, 10), Name: process.name},
			parentPID: int(process.parentPID),
			order:     created,
		}, nil
	}
	return read, nil
}

// snapshotProcesses lists every process by PID from a toolhelp snapshot.
func snapshotProcesses() (map[uint32]listedProcess, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("process snapshot: %w", err)
	}
	// The snapshot is only read: a failure to close it changes nothing it listed.
	defer windows.CloseHandle(snapshot)
	listed := make(map[uint32]listedProcess)
	var current windows.ProcessEntry32
	current.Size = uint32(unsafe.Sizeof(current))
	err = windows.Process32First(snapshot, &current)
	for err == nil {
		listed[current.ProcessID] = listedProcess{
			parentPID: current.ParentProcessID,
			name:      windows.UTF16ToString(current.ExeFile[:]),
		}
		err = windows.Process32Next(snapshot, &current)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, fmt.Errorf("process snapshot: %w", err)
	}
	return listed, nil
}

// lookup opens the process with the given PID once, without a snapshot, and reads its creation
// time; a failed open or an exit code other than STILL_ACTIVE counts as gone. The exit time
// GetProcessTimes reports is undefined while a process runs, so it never decides liveness.
func lookup(pid int) (Process, bool) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return Process{}, false
	}
	// The handle only queried the process: a failure to close it changes nothing it said.
	defer windows.CloseHandle(handle)
	var exitCode uint32
	if err := windows.GetExitCodeProcess(handle, &exitCode); err != nil || exitCode != stillActive {
		return Process{}, false
	}
	created, err := handleCreationTime(handle)
	if err != nil {
		return Process{}, false
	}
	return Process{PID: pid, Started: strconv.FormatInt(created, 10)}, true
}

// creationTime returns the creation time of the process with the given PID, in nanoseconds
// since the Unix epoch.
func creationTime(pid uint32) (int64, error) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, err
	}
	// The handle only queried times: a failure to close it changes nothing they say.
	defer windows.CloseHandle(handle)
	return handleCreationTime(handle)
}

// handleCreationTime returns the creation time of the process open as handle, in nanoseconds
// since the Unix epoch.
func handleCreationTime(handle windows.Handle) (int64, error) {
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &created, &exited, &kernel, &user); err != nil {
		return 0, err
	}
	return created.Nanoseconds(), nil
}

// hasEnded opens the process with the PID: only ERROR_INVALID_PARAMETER says that no process has it,
// while a denied open says nothing. An open process has ended when it has an exit code or another
// creation time; one that cannot be queried counts as running.
func hasEnded(process Process) bool {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(process.PID))
	if err != nil {
		return errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	// The handle only queried the process: a failure to close it changes nothing it said.
	defer windows.CloseHandle(handle)
	var exitCode uint32
	if err := windows.GetExitCodeProcess(handle, &exitCode); err != nil {
		return false
	}
	if exitCode != stillActive {
		return true
	}
	created, err := handleCreationTime(handle)
	return err == nil && strconv.FormatInt(created, 10) != process.Started
}

// table names the one process table this system has.
func table() (string, bool) {
	return "", true
}
