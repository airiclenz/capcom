---
title: "How fast the store package is at 10,000 Issues: budgets, times and the machine"
labels: [architecture]
refs: [store/bench_test.go]
---

`BenchmarkScale` in `store/bench_test.go` measures the store package, `github.com/airiclenz/capcom/store`,
on a generated store the size of a personal task store after about five years: 10,000 Issues,
9,000 of them closed in `.capcom/issues-closed/`, and 300 Notes, written as files and never
committed. Run it with
`GOMEMLIMIT=2GiB go test -count=1 -run '^$' -bench . -benchtime 5x ./store`.

Measured on 2026-12-10 at commit e1ec795, two consecutive runs of 5 iterations each, on a
Raspberry Pi 5 Model B Rev 1.1 (4 cores, 8 GB RAM), Linux 6.18 arm64, go1.26.11, the store in a
tmpfs temp dir (RAM-backed: slower storage only adds to these times).

| Operation | Call | Budget | Run 1 | Run 2 | Verdict |
|---|---|---|---|---|---|
| cold index build | `Open` with no index | 10 s | 3.20 s | 3.22 s | within |
| warm refresh | `Refresh`, nothing changed | 300 ms | 133 ms | 131 ms | within |
| ready | `Ready` | 200 ms | 176 ms | 178 ms | within |
| show | `Issue`, one in full | 200 ms | 132 ms | 133 ms | within |
| search | `Search`, one word in ~5% of Issues | 200 ms | 190 ms | 191 ms | within |
| create | `Create`, one top-level Issue | 300 ms | 245 ms | 240 ms | within |
| close | `CloseIssue`, one open leaf Issue | 300 ms | 276 ms | 276 ms | within |

At commit 3c13ce9, before the reads and writes below were reworked, the same benchmark measured
warm refresh 276 ms, ready 475 ms, show 276 ms, search 341 ms, create 2.12 s and close 1.26 s.

Every read refreshes the index first, so the warm refresh is inside every read's time and takes
most of the 200 ms read budget. An unchanged refresh walks both trees, statting each directory's
node files concurrently, and compares what it finds with the files rows the index keeps: it
re-reads no file it already knows, and when nothing changed it skips the membership check and
writes no files rows. Show and search add their own lookup to that. Ready reads every Issue's id,
parent, category, standing mark, labels, dependencies and aliases as narrow nodes, and the full
entry of only the todo Issues its filters select; the index keeps the nodes it read until its
generation changes, so a handle's later ready reads none again.

A create or a close walks both trees twice, in the refresh before the write and in the one after
it, and spends nearly all its time there. The refresh before the write reads a racily clean file
again and writes nothing while its content is the one its row records. The refresh after the write
skips the read pass, compares with the files rows the index keeps, decides the membership of the
changed files alone while no name is refused, rewrites only the membership and search rows that
changed, and patches the issue nodes the index keeps; the handle reads back only the stamps its own
write changed. When the index's latest refresh found both trees clean, a create checks its id
against the index's live holder of the name and resolves its parent through the index, loading no
issue tree; any problem in either tree sends it back to loading the tree.

Search is the closest to its budget: 190 to 201 ms across four runs at commit e1ec795. When a
change touches the refresh, the walk or the index, rerun the benchmark on the same machine and
update this table.
