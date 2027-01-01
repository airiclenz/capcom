---
title: "Before deciding that a process has ended: require proof from proc.HasEnded, never a lookup that finds nothing"
labels: [conventions]
refs: [internal/proc/proc.go#func HasEnded, internal/boardlink/server.go#func (s Server) HasEnded]
---

To act on "that process has ended", such as deleting its record, call `proc.HasEnded` on the
recorded PID and start stamp, and never take a `proc.Lookup` that finds nothing for proof. A lookup
also finds nothing when a sandbox hides the process or denies the check, and capcom often runs in an
agent's sandbox. `HasEnded` is true only on proof: the system says that no process has the PID, or
the PID now belongs to a zombie or a process with another start stamp.

A PID means nothing in another process table. When another process recorded it, record `proc.Table`
(and the machine) with it and compare first; when they differ or cannot be read, treat the process
as one that may still run. `Server.HasEnded` in `internal/boardlink` does this.

The join record of a board was deleted while the board still ran until both rules held (ADR 0026
amendment of 2026-12-22). A server record
(`websrv.Live`) uses no PID: its server holds a lock file, which the system frees when the process
ends and which works across process tables (ADR 0026 amendment of 2027-01-01). Prefer such a lock
where the process can hold one. Only a record of an older capcom, without a lock file, still goes by
a lookup.
