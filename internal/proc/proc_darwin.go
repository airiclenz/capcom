package proc

import (
	"errors"
	"strconv"

	"golang.org/x/sys/unix"
)

// zombieStatus is SZOMB from <sys/proc.h>, the p_stat of a process that exited but was not yet
// waited for; golang.org/x/sys/unix does not export it.
const zombieStatus = 5

// openReader returns the reader of the kern.proc.pid sysctl.
func openReader() (reader, error) {
	return readKinfo, nil
}

// readKinfo reads the process with the given PID through the kern.proc.pid sysctl. Its start
// order is the start time in microseconds since the epoch.
func readKinfo(pid int) (entry, error) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return entry{}, err
	}
	return kinfoEntry(pid, info), nil
}

// lookup reads the process with the given PID through the kern.proc.pid sysctl; a zombie counts
// as gone.
func lookup(pid int) (Process, bool) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || info.Proc.P_stat == zombieStatus {
		return Process{}, false
	}
	return kinfoEntry(pid, info).process, true
}

// kinfoEntry returns the entry of the process with the given PID from its kinfo_proc.
func kinfoEntry(pid int, info *unix.KinfoProc) entry {
	started := info.Proc.P_starttime
	order := int64(started.Sec)*1_000_000 + int64(started.Usec)
	return entry{
		process: Process{
			PID:     pid,
			Started: strconv.FormatInt(order, 10),
			Name:    unix.ByteSliceToString(info.Proc.P_comm[:]),
		},
		parentPID: int(info.Eproc.Ppid),
		order:     order,
	}
}

// hasEnded asks the kernel for the PID with signal 0, which sends nothing: only ESRCH says that no
// process has it. A process that exists is compared by its kinfo_proc, and one that cannot be read
// counts as running.
func hasEnded(process Process) bool {
	if errors.Is(unix.Kill(process.PID, 0), unix.ESRCH) {
		return true
	}
	info, err := unix.SysctlKinfoProc("kern.proc.pid", process.PID)
	if err != nil {
		return false
	}
	return info.Proc.P_stat == zombieStatus || kinfoEntry(process.PID, info).process.Started != process.Started
}

// table names the one process table this system has.
func table() (string, bool) {
	return "", true
}
