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

Measured on 2026-12-10 at commit f1325ed, two runs of 5 iterations each, on a Raspberry Pi 5
Model B Rev 1.1 (4 cores, 8 GB RAM), Linux 6.18 arm64, go1.26.11, the store in a tmpfs temp dir
(RAM-backed: slower storage only adds to these times).

| Operation | Call | Budget | Run 1 | Run 2 | Verdict |
|---|---|---|---|---|---|
| cold index build | `Open` with no index | 10 s | 6.38 s | 3.59 s | within |
| warm refresh | `Refresh`, nothing changed | 300 ms | 213 ms | 142 ms | within |
| ready | `Ready` | 200 ms | 184 ms | 182 ms | within |
| show | `Issue`, one in full | 200 ms | 142 ms | 139 ms | within |
| search | `Search`, one word in ~5% of Issues | 200 ms | 197 ms | 198 ms | within |
| create | `Create`, one top-level Issue | 300 ms | 240 ms | 246 ms | within |
| close | `CloseIssue`, one open leaf Issue | 300 ms | 291 ms | 288 ms | within |

Re-measured on 2026-12-10 at commit c9f3067 with the walk statting each directory's node files
concurrently (`perf(tree): stat a directory's entries concurrently in the walk`), two runs of the
full benchmark on the same machine: the warm refresh row.

Re-measured on 2026-12-10 at commit c1af9e2, after the unchanged refresh stopped re-reading what it
already knows and the walk began statting concurrently, two runs of the full benchmark on the
same machine: the show and search rows. Neither read path changed; the faster refresh inside
every read brought both within budget.

Re-measured on 2026-12-10 at commit 37c80d4 with ready judging from narrow issue nodes
(`perf(briefing): judge readiness from narrow issue nodes`), two runs of the full benchmark on the
same machine: the ready row. Ready reads every Issue's id, parent, category, standing mark, labels,
dependencies and aliases, and the full entry of only the todo Issues its filters select; the index
keeps the nodes it read until its generation changes, so a handle's later ready reads none again.

Re-measured on 2026-12-10 at commit 2fca447 with closing judging from kept issue nodes
(`perf(index): close against kept files rows and patched issue nodes`), two runs of the full
benchmark on the same machine: the close row. A close walks both trees twice, in the refresh before the write and in the
one after it, and spends most of its time there. The refresh before the write reads a racily
clean file again and writes nothing while its content is the one its row records; the refresh
after the write skips the read pass, compares with the files rows the index keeps, decides the
membership of the changed files alone while no name is refused, and patches the issue nodes the
index keeps, so the next close reads none of them again.

Re-measured on 2026-12-10 at commit 3d92770 with a new Issue's name checked through the index
(`perf(nodestore): check a new issue's name through the index`), two runs of the full benchmark on
the same machine: the create row. When the index's latest refresh found both trees clean, a create
checks its id against the index's live holder, resolves its parent through the index and loads no
issue tree; any problem in either tree sends it back to loading the tree, as before. A CPU profile
of `create` since puts nearly all of it in the index refresh before the write and the one after it.

Every read refreshes the index first, so the warm refresh (130 to 210 ms since) is in every
read's time and takes most of the 200 ms read budget. Each Issue named above sits under
`embed-as-datastore`; when one is fixed, rerun the benchmark on the same machine and update this
table.
