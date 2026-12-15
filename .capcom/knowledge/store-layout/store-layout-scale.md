---
title: "How fast the store package is at 10,000 Issues: budgets, times and the machine"
labels: [architecture]
refs: [store/bench_test.go]
---

`BenchmarkScale` in `store/bench_test.go` measures the store package, `github.com/airiclenz/capcom/store`,
on a generated store the size of a personal task store after about five years: 10,000 Issues,
9,000 of them closed in `.capcom/issues-closed/`, and 300 Notes, written as files and never
committed. Run it with
`GOMEMLIMIT=2GiB go test -count=1 -run '^$' -bench Scale -benchtime 5x ./store`.

Measured on 2026-12-15 on commit a60fe08 with the `list-ext-fields` change, two runs of 5 iterations each, on a
Raspberry Pi 5 Model B Rev 1.1 (4 cores, 8 GB RAM), Linux 6.18 arm64, go1.26.11, the store in a
tmpfs temp dir (RAM-backed: slower storage only adds to these times).

| Operation | Call | Budget | Run 1 | Run 2 | Verdict |
|---|---|---|---|---|---|
| cold index build | `Open` with no index | 10 s | 3.27 s | 3.27 s | within |
| warm refresh | `Refresh`, nothing changed | 300 ms | 140 ms | 139 ms | within |
| ready | `Ready` | 200 ms | 185 ms | 188 ms | within |
| show | `Issue`, one in full | 200 ms | 142 ms | 141 ms | within |
| search | `Search`, one word in ~5% of Issues | 200 ms | 204 ms | 205 ms | at the budget |
| create | `Create`, one top-level Issue | 300 ms | 256 ms | 255 ms | within |
| close | `CloseIssue`, one open leaf Issue | 300 ms | 291 ms | 298 ms | within |

Commit a60fe08 without that change, run in turns with it, measured the same within noise (search
203 ms in both runs). The generated Issues carry no ext map. `BenchmarkTreeExt` measures what
reading one costs: `Tree` over 1,000 open Issues with three ext keys each took 29.0 to 30.3 ms over
four runs, against 23.6 to 23.9 ms before the index held the map, and 24.2 to 24.6 ms with no ext
map on any Issue.

At commit e1ec795, before the walk probed an earlier root for a directory only a later root
held, the same benchmark measured cold index build 3.20 s, warm refresh 133 ms, ready 176 ms,
show 132 ms, search 190 ms, create 245 ms and close 276 ms.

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

Every walk now lists, once, the missing open-root copy of each directory only `issues-closed/`
holds, so that a reopen creating that directory is seen: one failing directory listing, about 2 µs
on this machine, per such directory; the warm refresh went from 131 to 133 ms to 139 to 140 ms.

Search is the closest to its budget: 190 to 201 ms across four runs at commit e1ec795, and 198
to 203 ms across five runs with the walk's probe; the benchmark at commit 7ece481, without the
probe, measured search at 208 and 272 ms in the same session, on a busier machine. When a change
touches the refresh, the walk or the index, rerun the benchmark on the same machine and update
this table.
