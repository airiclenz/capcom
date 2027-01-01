// Package index keeps the disposable SQLite index of a store at `<git-dir>/capcom/index.db`. The
// index mirrors the issue tree and the Knowledge tree and is never committed; the markdown files
// stay the truth. Open returns the index already up to date: ModeRefresh brings it up to date
// incrementally, re-parsing only the files whose size, mtime, change time or identity changed,
// and ModeRebuild (or deleting the file) recreates it from scratch. A file that cannot be used is
// reported as a diagnose.Finding and left out while the rest stays queryable. The index only
// reads `.capcom/`; it never writes there.
package index

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"modernc.org/sqlite" // also registers the "sqlite" database/sql driver
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/store"
)

// Location of the index below the git directory, and the permissions it is created with.
const (
	dirName        = "capcom"
	fileName       = "index.db"
	dirPermissions = 0o755
)

// driverName is the database/sql driver modernc.org/sqlite registers.
const driverName = "sqlite"

// sidecarSuffixes name the files SQLite keeps beside index.db in WAL mode; a corrupt index is
// discarded together with them.
var sidecarSuffixes = []string{"-wal", "-shm"}

// ErrCorrupt marks a failure to open an index SQLite reports as not a database or corrupt. Open in
// ModeRebuild discards such an index and builds it again; any other mode returns the failure, and
// capcom reindex is the way past it.
var ErrCorrupt = errors.New("the index is corrupt")

// corruptError is a failure to open a corrupt index: it reads as the SQLite failure it wraps and
// matches ErrCorrupt.
type corruptError struct {
	err error
}

func (e corruptError) Error() string { return e.err.Error() }

func (e corruptError) Unwrap() []error { return []error{e.err, ErrCorrupt} }

// ErrBusy marks a failure to open or refresh an index another connection kept locked past the
// busy timeout, as capcom reindex rebuilding it does. It is never ErrCorrupt: the index is left
// as it is, and the command can simply be retried.
var ErrBusy = errors.New("the index is busy")

// busyAdvice follows ErrBusy in a busyError's message: what holds the index and what to do.
const busyAdvice = "another capcom command, such as capcom reindex, is rebuilding or writing it; " +
	"retry when it finishes"

// busyError is a failure to open or refresh a busy index: it reads as the index path, ErrBusy and
// busyAdvice in place of the bare SQLite failure, and matches both that failure and ErrBusy.
type busyError struct {
	path string
	err  error
}

func (e busyError) Error() string { return fmt.Sprintf("%s: %v: %s", e.path, ErrBusy, busyAdvice) }

func (e busyError) Unwrap() []error { return []error{e.err, ErrBusy} }

// asBusyError returns err as a busyError naming the index at path when it carries a SQLite
// failure whose primary result code is BUSY or LOCKED and is not one already, and err unchanged
// otherwise.
func asBusyError(path string, err error) error {
	if errors.Is(err, ErrBusy) || !hasPrimaryCode(err, sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED) {
		return err
	}
	return busyError{path: path, err: err}
}

// defaultBusyTimeout is how long a connection waits for a concurrent command's lock on the index
// before its statement fails busy.
const defaultBusyTimeout = 5 * time.Second

// dsnOptions wait defaultBusyTimeout for a concurrent command's write, keep readers off the
// writer's back with WAL, and begin every transaction but a ReadOnly one IMMEDIATE: a refresh that
// writes takes the write lock up front, so two never deadlock upgrading a read lock, while the
// ReadOnly check a refresh runs first begins deferred and takes none. It is a variable only so a
// test can shorten the busy timeout.
var dsnOptions = connectionOptions(defaultBusyTimeout)

// connectRetryTimeout is how long connect keeps retrying a first connection that fails busy; it
// matches the busy timeout of dsnOptions and is a variable only so a test can shorten both.
var connectRetryTimeout = defaultBusyTimeout

// connectRetryInterval is how long connect waits before it retries a first connection that
// failed busy.
const connectRetryInterval = 20 * time.Millisecond

// connectionOptions builds the DSN query string of dsnOptions with busyTimeout as SQLite's busy
// timeout. The busy timeout comes first, so it applies to the journal_mode pragma wherever SQLite
// calls the busy handler at all; where it does not, connect retries.
func connectionOptions(busyTimeout time.Duration) string {
	return fmt.Sprintf(
		"?_pragma=busy_timeout(%d)&_pragma=journal_mode(WAL)&_txlock=immediate",
		busyTimeout.Milliseconds(),
	)
}

// Index is an open index of one store. It is not safe for concurrent use: open one per command,
// or serialise every call, Refresh included, on the one Index a long-lived caller keeps.
type Index struct {
	db     *sql.DB
	store  *store.Store
	now    func() time.Time
	report Report
	// kept are the files rows as the latest refresh of this Index read or wrote them, so the next
	// refresh reads none while the index is still at the generation they belong to.
	kept keptFiles
	// keptNodes are the issue nodes as this Index last read them, or as its latest write refresh
	// patched them, so the next read of them reads no issue row while the index is still at the
	// generation they belong to.
	keptNodes keptIssueNodes
}

// keptIssueNodes are the Nodes of the usable issues of the index at one generation, in tree order.
type keptIssueNodes struct {
	// generation is the generation token the nodes belong to; "" matches no index.
	generation string
	nodes      []issue.Node
	// paths are the paths of the nodes' files, one per node, in the same order.
	paths []string
}

// keptFiles are the files rows of the index at one generation, by path.
type keptFiles struct {
	// generation is the generation token the rows belong to; "" matches no index.
	generation string
	files      map[string]recordedFile
}

// Mode is how Open brings the index up to date before returning it.
type Mode int

// The modes of Open.
const (
	// ModeRefresh re-reads only the files that changed since the index recorded them.
	ModeRefresh Mode = iota
	// ModeRebuild recreates every table and reads both trees again.
	ModeRebuild
)

// Option configures an Index at Open.
type Option func(*Index)

// withClock replaces the clock a refresh reads its start time from; tests use it to make the
// racy-clean rule deterministic.
func withClock(now func() time.Time) Option {
	return func(x *Index) {
		x.now = now
	}
}

// Report is what one refresh or rebuild did.
type Report struct {
	// rebuilt is true when every table was recreated: on a rebuild, on a new database, and when
	// the schema version or the configured statuses and types changed since the index was
	// recorded.
	rebuilt bool
	// parsed lists the files read and parsed again, in path order.
	parsed []string
	// removed lists the files whose rows were dropped because the file is gone, in path order.
	removed []string
	// walkClaimsChanged is true when the names the files the walk leaves out claim differ from
	// the ones the previous refresh stored.
	walkClaimsChanged bool
	// foundGeneration is the generation the refresh found the index at, read in the transaction
	// it judged and wrote in: "" when it rebuilt every table or the index held none.
	foundGeneration string
	// generation is the generation the refresh left: foundGeneration when it wrote nothing.
	generation string
	// stampPaths lists, in path order, every file whose Stamp the refresh may have changed: the
	// ones it parsed again or dropped, and the ones whose membership verdict it changed, which
	// alone can flip a node row's excluded flag.
	stampPaths []string
	// Indexed is the number of issues every query sees once the refresh is done.
	Indexed int
	// Warnings are every file left out and every problem found, in path then line order. A
	// problem is reported on every refresh until its file changes.
	Warnings []diagnose.Finding
}

// Entry is one indexed issue. Times are zero when the file leaves them out. Related holds the
// related links as the file writes them; the issues linking to this one come from RelatedBy.
type Entry struct {
	ID       string
	Path     string
	ParentID string
	Status   string
	Category config.Category
	Type     string
	Priority int
	Plan     string
	Created  time.Time
	Closed   time.Time
	Reason   string
	Title    string
	// IsStanding is the issue's own standing mark: a standing Parent that only groups its
	// children.
	IsStanding bool
	Labels     []string
	Deps       []string
	Related    []string
	Aliases    []string
	// Ext is the issue's ext map (ADR 0023), nil when it has none.
	Ext map[string]string
}

// isChanged reports whether the refresh behind the report saw any issue or Note added, changed
// or removed: it rebuilt every table, parsed or dropped a file, or stored other walk claims.
func (report Report) isChanged() bool {
	return report.rebuilt || len(report.parsed) > 0 || len(report.removed) > 0 || report.walkClaimsChanged
}

// Dir returns the directory the index of s lives in, `<git-dir>/capcom`: per worktree and never
// committed, it also holds capcom ui's worktree state file, ui-state.yaml, and the record of
// capcom ui --web's server, ui-web.json, with the lock file that server holds.
func Dir(s *store.Store) string {
	return filepath.Join(s.GitDir, dirName)
}

// Path returns where the index of s lives: `<git-dir>/capcom/index.db`, in Dir.
func Path(s *store.Store) string {
	return filepath.Join(Dir(s), fileName)
}

// Open opens the index of s, creating its directory and database file when missing, and refreshes
// or rebuilds it as mode asks, so the index it returns is up to date with the trees on disk and
// Report holds what that first pass did. When the refresh or rebuild fails, Open closes the
// database and returns the failure. An index SQLite reports as not a database or corrupt fails
// with ErrCorrupt, except in ModeRebuild, which deletes it with its WAL files and builds it again.
// An index another command keeps locked past the busy timeout fails with ErrBusy; an index failing
// for any other reason, busy or unreadable, is never deleted.
func Open(s *store.Store, mode Mode, options ...Option) (*Index, error) {
	path := Path(s)
	if err := os.MkdirAll(filepath.Dir(path), dirPermissions); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Dir(path), err)
	}
	index, err := openFile(s, path, mode, options)
	if !isCorruptIndex(err) {
		return index, err
	}
	if mode != ModeRebuild {
		return nil, corruptError{err: err}
	}
	if err := removeIndexFiles(path); err != nil {
		return nil, err
	}
	index, err = openFile(s, path, mode, options)
	if isCorruptIndex(err) {
		return nil, corruptError{err: err}
	}
	return index, err
}

// openFile opens the database at path and runs Open's first refresh or rebuild on it, closing the
// database again when either fails.
func openFile(s *store.Store, path string, mode Mode, options []Option) (*Index, error) {
	db, err := sql.Open(driverName, path+dsnOptions)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// One connection keeps a refresh's transactions and the queries of a command on the same
	// SQLite handle.
	db.SetMaxOpenConns(1)
	if err := connect(db); err != nil {
		return nil, errors.Join(asBusyError(path, fmt.Errorf("%s: %w", path, err)), db.Close())
	}

	index := &Index{db: db, store: s, now: time.Now}
	for _, option := range options {
		option(index)
	}
	if _, err := index.refresh(mode == ModeRebuild); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return index, nil
}

// connect opens db's first connection, which runs the pragmas of dsnOptions. Switching a new index
// file to WAL upgrades a read lock to an exclusive one, and SQLite fails that busy at once, without
// calling the busy handler, while another command is opening the same new file; so a busy or locked
// failure is retried every connectRetryInterval until connectRetryTimeout has passed, and the last
// failure is returned.
func connect(db *sql.DB) error {
	deadline := time.Now().Add(connectRetryTimeout)
	for {
		err := db.Ping()
		isBusy := hasPrimaryCode(err, sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED)
		if err == nil || !isBusy || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(connectRetryInterval)
	}
}

// isCorruptIndex reports whether err carries a SQLite failure whose primary result code says the
// file is not a database or is corrupt; a busy, locked or unreadable index is not corrupt.
func isCorruptIndex(err error) bool {
	return hasPrimaryCode(err, sqlite3.SQLITE_NOTADB, sqlite3.SQLITE_CORRUPT)
}

// primaryCodeMask selects the primary result code from a SQLite extended result code.
const primaryCodeMask = 0xff

// hasPrimaryCode reports whether err carries a SQLite failure whose primary result code is one of
// codes.
func hasPrimaryCode(err error, codes ...int) bool {
	var failure *sqlite.Error
	if !errors.As(err, &failure) {
		return false
	}
	return slices.Contains(codes, failure.Code()&primaryCodeMask)
}

// removeIndexFiles deletes the index at path and its WAL files; a file already missing is not a
// failure.
func removeIndexFiles(path string) error {
	paths := []string{path}
	for _, suffix := range sidecarSuffixes {
		paths = append(paths, path+suffix)
	}
	for _, file := range paths {
		err := os.Remove(file)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var pathFailure *fs.PathError
		if errors.As(err, &pathFailure) {
			err = pathFailure.Err
		}
		return fmt.Errorf("%s: discard the corrupt index: %w", file, err)
	}
	return nil
}

// Report returns what the latest refresh or rebuild did: Open's own, until refresh runs again.
// Its slices are copies, so a caller may change them without touching the index.
func (x *Index) Report() Report {
	report := x.report
	report.parsed = slices.Clone(report.parsed)
	report.removed = slices.Clone(report.removed)
	report.stampPaths = slices.Clone(report.stampPaths)
	report.Warnings = slices.Clone(report.Warnings)
	return report
}

// Close releases the database.
func (x *Index) Close() error {
	return x.db.Close()
}

// Issue returns the indexed issue whose id is exactly id. found is false when no usable issue has
// that id, including when a duplicate keeps it out. Every row comes from one read snapshot.
func (x *Index) Issue(id string) (entry Entry, found bool, err error) {
	err = x.snapshot(func(q querier) error {
		entry, found, err = x.readIssue(q, id)
		return err
	})
	return entry, found, err
}

// readIssue reads the issue Issue returns through q.
func (x *Index) readIssue(q querier, id string) (entry Entry, found bool, err error) {
	byID, err := x.loadIssues(q, []string{id})
	if err != nil {
		return Entry{}, false, err
	}
	entry, found = byID[id]
	return entry, found, nil
}

// issueLists are the list fields of an issue, each with the table and column it is stored in,
// one row per value in the order the file gives them.
var issueLists = []struct {
	table, column string
	target        func(entry *Entry) *[]string
}{
	{"labels", "label", func(entry *Entry) *[]string { return &entry.Labels }},
	{"deps", "to_id", func(entry *Entry) *[]string { return &entry.Deps }},
	{"related", "to_id", func(entry *Entry) *[]string { return &entry.Related }},
	{"aliases", "alias", func(entry *Entry) *[]string { return &entry.Aliases }},
}

// issueRowsQuery selects the issue row columns scanIssues reads; a WHERE clause follows it.
const issueRowsQuery = `SELECT id, path, parent, status, category, type, priority,
	plan, created, closed, reason, title, standing, ext FROM issues`

// loadIssues reads the usable issue of each of ids through q, keyed by id, in one row query plus
// one query per list field, however many ids there are. The ids go in as one JSON array, so no
// bound-variable limit caps them. An id no usable issue has is absent from the map.
func (x *Index) loadIssues(q querier, ids []string) (map[string]Entry, error) {
	ctx := context.Background()
	idsJSON, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("%s: read issues: %w", Path(x.store), err)
	}
	rows, err := q.QueryContext(ctx, issueRowsQuery+`
		WHERE excluded = 0 AND id IN (SELECT value FROM json_each(?))`, string(idsJSON))
	if err != nil {
		return nil, fmt.Errorf("%s: read issues: %w", Path(x.store), err)
	}
	byPath, paths, err := x.scanIssues(rows)
	if err != nil {
		return nil, err
	}

	pathsJSON, err := json.Marshal(paths)
	if err != nil {
		return nil, fmt.Errorf("%s: read issues: %w", Path(x.store), err)
	}
	err = x.readIssueLists(ctx, q, byPath, `WHERE list.path IN (SELECT value FROM json_each(?))`, string(pathsJSON))
	if err != nil {
		return nil, err
	}

	byID := make(map[string]Entry, len(byPath))
	for _, entry := range byPath {
		byID[entry.ID] = *entry
	}
	return byID, nil
}

// loadAllIssues reads every usable issue through q, in tree order, in one row query plus one
// query per list field. The list rows are joined on the usable issue rows, so no id list goes in
// and the read costs the same however many issues the store holds. It runs beforeEntryRead with
// the first id between the read of the rows and the read of their lists.
func (x *Index) loadAllIssues(q querier) ([]Entry, error) {
	ctx := context.Background()
	order, orderArgs := x.issueOrder()
	rows, err := q.QueryContext(ctx, issueRowsQuery+` WHERE excluded = 0 ORDER BY `+order, orderArgs...)
	if err != nil {
		return nil, fmt.Errorf("%s: read issues: %w", Path(x.store), err)
	}
	byPath, paths, err := x.scanIssues(rows)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(paths))
	if len(paths) == 0 {
		return entries, nil
	}

	beforeEntryRead(byPath[paths[0]].ID)
	err = x.readIssueLists(ctx, q, byPath, `JOIN issues ON issues.path = list.path WHERE issues.excluded = 0`)
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		entries = append(entries, *byPath[path])
	}
	return entries, nil
}

// issueNodeLists are the list fields of an issue a Node holds, each with the table and column it
// is stored in, as issueLists gives them.
var issueNodeLists = []struct {
	table, column, where string
	target               func(node *issue.Node) *[]string
}{
	{"labels", "label", " WHERE kind = '" + kindIssue + "'", func(node *issue.Node) *[]string { return &node.Labels }},
	{"deps", "to_id", "", func(node *issue.Node) *[]string { return &node.Deps }},
	{"aliases", "alias", " WHERE kind = '" + kindIssue + "'", func(node *issue.Node) *[]string { return &node.Aliases }},
}

// loadIssueNodes returns the Node of every usable issue as q reads them, in tree order: the nodes
// x keeps when they belong to the generation q reads, reading no issue row, and otherwise the nodes
// readIssueNodes reads, which x then keeps. Every write to the index renews the generation in the
// transaction that writes, so equal tokens mean equal rows; a generation of "" names no state of
// the index, so its nodes are read. The caller gets its own copy, lists included.
func (x *Index) loadIssueNodes(q querier) ([]issue.Node, error) {
	generation, err := readGeneration(q)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Path(x.store), err)
	}
	if generation != "" && generation == x.keptNodes.generation {
		return cloneNodes(x.keptNodes.nodes), nil
	}
	nodes, paths, err := x.readIssueNodes(q)
	if err != nil {
		return nil, err
	}
	x.keptNodes = keptIssueNodes{generation: generation, nodes: nodes, paths: paths}
	return cloneNodes(nodes), nil
}

// patchedNodes returns the issue nodes x keeps, brought to the rows q reads at the generation left:
// the nodes of changed, the files a write refresh parsed again, dropped or gave another membership
// verdict, read again through q, and every other node kept as it is. isPatched is false, and the
// nodes are to be read whole next time, when x keeps none of found, the generation that refresh
// found the index at: other writes may have changed other rows since.
func (x *Index) patchedNodes(
	q querier,
	found string,
	left string,
	changed []string,
) (patched keptIssueNodes, isPatched bool, err error) {
	if found == "" || found != x.keptNodes.generation {
		return keptIssueNodes{}, false, nil
	}
	fresh, freshPaths, err := x.readIssueNodesAt(q, changed)
	if err != nil {
		return keptIssueNodes{}, false, err
	}
	isChanged := make(map[string]bool, len(changed))
	for _, path := range changed {
		isChanged[path] = true
	}
	orderKey := x.issueOrderKey()
	compare := func(first, second string) int {
		return cmp.Or(strings.Compare(orderKey(first), orderKey(second)), strings.Compare(first, second))
	}
	kept := x.keptNodes
	patched = keptIssueNodes{
		generation: left,
		nodes:      make([]issue.Node, 0, len(kept.nodes)+len(fresh)),
		paths:      make([]string, 0, len(kept.paths)+len(fresh)),
	}
	add := func(node issue.Node, path string) {
		patched.nodes = append(patched.nodes, node)
		patched.paths = append(patched.paths, path)
	}
	// Both lists are in tree order, so each fresh node goes before the first kept node that does
	// not come before it; a kept node at its own path is a changed one and is dropped.
	insertAt := make([]int, len(fresh))
	for i, path := range freshPaths {
		insertAt[i], _ = slices.BinarySearchFunc(kept.paths, path, compare)
	}
	next := 0
	for i, path := range kept.paths {
		for ; next < len(fresh) && insertAt[next] <= i; next++ {
			add(fresh[next], freshPaths[next])
		}
		if !isChanged[path] {
			add(kept.nodes[i], path)
		}
	}
	for ; next < len(fresh); next++ {
		add(fresh[next], freshPaths[next])
	}
	return patched, true, nil
}

// cloneNodes returns a copy of nodes that shares no slice with them.
func cloneNodes(nodes []issue.Node) []issue.Node {
	cloned := make([]issue.Node, 0, len(nodes))
	for _, node := range nodes {
		node.Labels = slices.Clone(node.Labels)
		node.Deps = slices.Clone(node.Deps)
		node.Aliases = slices.Clone(node.Aliases)
		cloned = append(cloned, node)
	}
	return cloned
}

// readIssueNodes reads the Node of every usable issue through q, in tree order, with the path of
// each, as selectIssueNodes reads them.
func (x *Index) readIssueNodes(q querier) (nodes []issue.Node, paths []string, err error) {
	return x.selectIssueNodes(q, "")
}

// readIssueNodesAt reads the Node of each usable issue at one of paths through q, in tree order,
// with the path of each, as selectIssueNodes reads them; none for no paths.
func (x *Index) readIssueNodesAt(q querier, paths []string) (nodes []issue.Node, nodePaths []string, err error) {
	if len(paths) == 0 {
		return nil, nil, nil
	}
	encoded, err := json.Marshal(paths)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: read issues: %w", Path(x.store), err)
	}
	return x.selectIssueNodes(q, "path IN (SELECT value FROM json_each(?))", string(encoded))
}

// selectIssueNodes reads the Node of each usable issue at a path selection keeps through q, a
// condition on the path column with args bound to it, or of every usable issue when selection is
// "", in tree order with the path of each, in one row query plus one query per list field a Node
// holds. The rows are put in tree order by issueOrderKey rather than by the query, and each list's
// rows at the selected paths are read whole, their kind's alone where the table holds Notes' too,
// and matched to the usable issues by path: SQLite would sort and join them more slowly than this
// does.
func (x *Index) selectIssueNodes(q querier, selection string, args ...any) (nodes []issue.Node, paths []string, err error) {
	ctx := context.Background()
	rows, err := q.QueryContext(ctx, `SELECT id, path, parent, category, standing FROM issues
		WHERE excluded = 0`+andWhere(" AND ", selection), args...)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: read issues: %w", Path(x.store), err)
	}
	nodes, indexByPath, err := x.scanIssueNodes(rows)
	if err != nil || len(nodes) == 0 {
		return nodes, nil, err
	}
	paths = make([]string, len(nodes))
	for path, position := range indexByPath {
		paths[position] = path
	}

	for _, list := range issueNodeLists {
		joiner := " WHERE "
		if list.where != "" {
			joiner = " AND "
		}
		where := list.where + andWhere(joiner, selection)
		values, err := x.pathValues(ctx, q, `SELECT path, `+list.column+` FROM `+list.table+where+` ORDER BY rowid`, args...)
		if err != nil {
			return nil, nil, err
		}
		for path, listed := range values {
			if position, isFound := indexByPath[path]; isFound {
				*list.target(&nodes[position]) = listed
			}
		}
	}
	return nodes, paths, nil
}

// andWhere returns condition led by joiner, or "" for no condition.
func andWhere(joiner, condition string) string {
	if condition == "" {
		return ""
	}
	return joiner + condition
}

// scanIssueNodes reads the node rows readIssueNodes selects and returns them in tree order, as
// issueOrder sorts them, with the position of each path among them, and closes rows.
func (x *Index) scanIssueNodes(rows *sql.Rows) ([]issue.Node, map[string]int, error) {
	defer rows.Close()
	type pathNode struct {
		node      issue.Node
		path, key string
	}
	orderKey := x.issueOrderKey()
	var scanned []pathNode
	for rows.Next() {
		var row pathNode
		if err := rows.Scan(&row.node.ID, &row.path, &row.node.ParentID, &row.node.Category, &row.node.IsStanding); err != nil {
			return nil, nil, fmt.Errorf("%s: read issues: %w", Path(x.store), err)
		}
		row.key = orderKey(row.path)
		scanned = append(scanned, row)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("%s: read issues: %w", Path(x.store), err)
	}

	slices.SortFunc(scanned, func(first, second pathNode) int {
		return cmp.Or(strings.Compare(first.key, second.key), strings.Compare(first.path, second.path))
	})
	nodes := make([]issue.Node, 0, len(scanned))
	indexByPath := make(map[string]int, len(scanned))
	for _, row := range scanned {
		indexByPath[row.path] = len(nodes)
		nodes = append(nodes, row.node)
	}
	return nodes, indexByPath, nil
}

// readIssueLists fills in every list field of the issues in byPath, keyed by path, through q: one
// query per field, each selecting from the field's table, aliased list, the rows that selection
// (a WHERE clause, or a join and its WHERE clause) keeps, with args bound to it.
func (x *Index) readIssueLists(ctx context.Context, q querier, byPath map[string]*Entry, selection string, args ...any) error {
	for _, list := range issueLists {
		values, err := x.pathValues(ctx, q, `SELECT list.path, list.`+list.column+` FROM `+list.table+` AS list
			`+selection+` ORDER BY list.rowid`, args...)
		if err != nil {
			return err
		}
		for path, entry := range byPath {
			*list.target(entry) = values[path]
		}
	}
	return nil
}

// scanIssues reads the issue rows loadIssues or loadAllIssues selects, keyed by path, with their
// paths in the order the rows come, and closes rows.
func (x *Index) scanIssues(rows *sql.Rows) (map[string]*Entry, []string, error) {
	defer rows.Close()
	byPath := make(map[string]*Entry)
	paths := []string{}
	for rows.Next() {
		entry := &Entry{}
		var created, closed, ext string
		if err := rows.Scan(
			&entry.ID, &entry.Path, &entry.ParentID, &entry.Status, &entry.Category, &entry.Type,
			&entry.Priority, &entry.Plan, &created, &closed, &entry.Reason, &entry.Title,
			&entry.IsStanding, &ext,
		); err != nil {
			return nil, nil, fmt.Errorf("%s: read issues: %w", Path(x.store), err)
		}
		var err error
		if entry.Created, err = parseTime(created); err != nil {
			return nil, nil, err
		}
		if entry.Closed, err = parseTime(closed); err != nil {
			return nil, nil, err
		}
		if entry.Ext, err = parseExt(ext); err != nil {
			return nil, nil, fmt.Errorf("%s: read issue %q: %w", Path(x.store), entry.ID, err)
		}
		byPath[entry.Path] = entry
		paths = append(paths, entry.Path)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("%s: read issues: %w", Path(x.store), err)
	}
	return byPath, paths, nil
}

// pathValues runs a query selecting a path and one text column through q, and returns the values
// of each path in the order the query gives them.
func (x *Index) pathValues(ctx context.Context, q querier, query string, args ...any) (map[string][]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: query: %w", Path(x.store), err)
	}
	defer rows.Close()
	values := make(map[string][]string)
	for rows.Next() {
		var path, value string
		if err := rows.Scan(&path, &value); err != nil {
			return nil, fmt.Errorf("%s: query: %w", Path(x.store), err)
		}
		values[path] = append(values[path], value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: query: %w", Path(x.store), err)
	}
	return values, nil
}

// RelatedBy returns the ids of the usable issues whose related links name the usable issue id, by
// its id or by one of its aliases, each once in id order. An alias another issue file also claims,
// as an alias or its id, is refused and names no issue. The issue itself is left out, and an id no
// usable issue has yields none.
func (x *Index) RelatedBy(id string) ([]string, error) {
	return x.strings(
		context.Background(),
		x.db,
		`SELECT DISTINCT holder.id FROM related
			JOIN issues AS holder ON holder.path = related.path
			WHERE holder.excluded = 0 AND holder.id <> ?1 AND (
				related.to_id IN (SELECT id FROM issues WHERE id = ?1 AND excluded = 0)
				OR related.to_id IN (SELECT aliases.alias FROM aliases
					JOIN issues AS target ON target.path = aliases.path
					WHERE aliases.kind = ?2 AND target.id = ?1 AND target.excluded = 0
						AND NOT EXISTS (SELECT 1 FROM aliases AS other WHERE other.kind = ?2
							AND other.alias = aliases.alias AND other.path <> aliases.path)
						AND NOT EXISTS (SELECT 1 FROM issues AS owner WHERE owner.id = aliases.alias))
			)
			ORDER BY holder.id`,
		id, kindIssue,
	)
}

// Search returns the ids of the usable issues whose id, title or body contains every word of text,
// best match first; an issue matched only through its id ranks after every title or body match.
// Words are matched as whole tokens, case-insensitively, and the hyphens of an id split its words;
// FTS5 operators in text are taken literally.
func (x *Index) Search(text string) ([]string, error) {
	return x.searchIDs(x.db, text, matchExpression)
}

// searchIDs reads through q the ids of the usable issues that match the FTS5 query expression
// builds from the words of text, ordered by FTS5 rank then id. Blank text matches nothing.
func (x *Index) searchIDs(q querier, text string, expression func(words []string) string) ([]string, error) {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil, nil
	}
	return x.strings(
		context.Background(),
		q,
		`SELECT issues.id FROM fts JOIN issues ON issues.path = fts.path
			WHERE fts MATCH ? AND fts.kind = ? AND issues.excluded = 0 ORDER BY fts.rank, issues.id`,
		expression(words), kindIssue,
	)
}

// matchExpression turns words into an FTS5 query that needs every word, each quoted so FTS5
// operators in it are taken literally.
func matchExpression(words []string) string {
	return strings.Join(quotedTerms(words), " ")
}

// anyMatchExpression turns words into an FTS5 query that needs at least one of the words, each
// quoted as matchExpression quotes it.
func anyMatchExpression(words []string) string {
	return strings.Join(quotedTerms(words), " OR ")
}

// quotedTerms quotes each word as an FTS5 string, doubling its quotes, so FTS5 reads every word
// as a literal term and never as an operator.
func quotedTerms(words []string) []string {
	terms := make([]string, 0, len(words))
	for _, word := range words {
		terms = append(terms, `"`+strings.ReplaceAll(word, `"`, `""`)+`"`)
	}
	return terms
}

// Body returns the indexed body of the Issue or Note file at path, the worktree-relative path an
// Entry or a NoteEntry carries, as the full-text search reads it. A path the index holds no file
// at, as when a refresh dropped the file since it was found, has the empty body.
func (x *Index) Body(path string) (string, error) {
	var body string
	err := x.db.QueryRowContext(context.Background(), `SELECT body FROM fts WHERE path = ?`, path).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%s: read body of %s: %w", Path(x.store), path, err)
	}
	return body, nil
}

// Bodies returns the indexed body of each Issue or Note file at paths, keyed by path, read in one
// statement whatever the number of paths. A path the index holds no file at has no key, so the
// map reads the empty body for it, as Body does.
func (x *Index) Bodies(paths []string) (map[string]string, error) {
	return x.bodies(x.db, paths)
}

// bodies reads the bodies Bodies returns through q, in one statement.
func (x *Index) bodies(q querier, paths []string) (map[string]string, error) {
	pathsJSON, err := json.Marshal(paths)
	if err != nil {
		return nil, fmt.Errorf("%s: read bodies: %w", Path(x.store), err)
	}
	values, err := x.pathValues(context.Background(), q,
		`SELECT path, body FROM fts WHERE path IN (SELECT value FROM json_each(?))`, string(pathsJSON))
	if err != nil {
		return nil, err
	}

	bodies := make(map[string]string, len(values))
	for path, pathBodies := range values {
		bodies[path] = pathBodies[0]
	}
	return bodies, nil
}

// querier is the part of *sql.DB and *sql.Conn the readers use, so one reader serves both a lone
// statement on the pool and a statement inside a snapshot.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// snapshot runs read inside one deferred SQLite read transaction, so every statement read issues
// through its querier sees the index as the first one did, whatever another connection commits
// meanwhile. It begins the transaction with a raw BEGIN DEFERRED rather than BeginTx, since
// dsnOptions make a BeginTx that is not ReadOnly take the write lock. The pool holds one
// connection, which read's querier holds until snapshot returns: read must issue every statement
// through it, never through x.db.
func (x *Index) snapshot(read func(q querier) error) (err error) {
	ctx := context.Background()
	conn, err := x.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", Path(x.store), err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("%s: %w", Path(x.store), closeErr))
		}
	}()

	if _, err := conn.ExecContext(ctx, "BEGIN DEFERRED"); err != nil {
		return fmt.Errorf("%s: begin read: %w", Path(x.store), err)
	}
	err = read(conn)
	if err == nil {
		_, err = conn.ExecContext(ctx, "COMMIT")
		if err == nil {
			return nil
		}
		err = fmt.Errorf("%s: end read: %w", Path(x.store), err)
	}
	// The transaction must not outlive the call on the connection the pool hands out next.
	if _, rollbackErr := conn.ExecContext(ctx, "ROLLBACK"); rollbackErr != nil {
		err = errors.Join(err, fmt.Errorf("%s: end read: %w", Path(x.store), rollbackErr))
	}
	return err
}

// strings runs a query selecting one text column through q and returns its values in order.
func (x *Index) strings(ctx context.Context, q querier, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: query: %w", Path(x.store), err)
	}
	defer rows.Close()
	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, fmt.Errorf("%s: query: %w", Path(x.store), err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: query: %w", Path(x.store), err)
	}
	return values, nil
}

// formatTime stores a time as RFC3339 UTC text, and a zero time as "".
func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

// parseTime reads a time formatTime stored.
func parseTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("index holds a bad time %q: %w", value, err)
	}
	return parsed, nil
}

// formatExt spells an ext map as the ext column stores it: a JSON object, or "" when it holds no
// key.
func formatExt(ext map[string]string) (string, error) {
	if len(ext) == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(ext)
	if err != nil {
		return "", fmt.Errorf("store the ext map: %w", err)
	}
	return string(encoded), nil
}

// parseExt reads an ext map formatExt stored: nil for "".
func parseExt(value string) (map[string]string, error) {
	if value == "" {
		return nil, nil
	}
	var ext map[string]string
	if err := json.Unmarshal([]byte(value), &ext); err != nil {
		return nil, fmt.Errorf("index holds a bad ext map %q: %w", value, err)
	}
	return ext, nil
}
