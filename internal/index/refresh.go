package index

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/knowledge"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// racyGranularity is the coarsest file time resolution the racy-clean rule allows for: a file
// whose mtime or change time falls in the same second as the refresh that recorded it is re-read
// next time, since a same-size edit in that second could leave both unchanged.
const racyGranularity = time.Second

// commitTx commits a refresh transaction. It is a variable so a test can make the commit fail.
var commitTx = (*sql.Tx).Commit

// readNodeFile reads a node file the walk found. It is a variable so a test can change the file
// between the walk and its read.
var readNodeFile = nodefile.ReadRegularFile

// Refresh brings the open index up to date with the issue tree and the Knowledge tree on disk,
// the same incremental refresh Open runs, and records its report as the one Report returns. It
// reports true when any issue or Note was added, changed or removed since the previous refresh or
// rebuild: a file was parsed again or its rows dropped, every table was rebuilt, or the files the
// walk leaves out (oversize, not regular, below an orphan directory) claim other names than
// before. With no file changed since a refresh that recorded it clean, it re-parses nothing and
// reports false; a racily clean file is read once more and counts as changed only when its content
// is no longer the content its files row records (its etag). On failure it returns false with the
// error, and Report keeps the previous refresh's report; the error matches ErrBusy when this
// refresh had changes to write and another command kept the index locked past the busy timeout.
// A refresh with nothing to write takes no write lock, so it never waits on another command's
// write.
func (x *Index) Refresh() (bool, error) {
	report, err := x.refresh(false)
	if err != nil {
		return false, err
	}
	return report.isChanged(), nil
}

// RefreshAfterWrite is Refresh for a caller that has just written files of the store: it skips the
// read pass, which would only find those writes and walk both trees once more, and refreshes in
// one write transaction, as Refresh does whenever it finds changes. It reports and fails as Refresh
// does, and records its report the same way; with nothing changed after all it still takes the
// write lock and renews the generation.
func (x *Index) RefreshAfterWrite() (bool, error) {
	report, err := x.refreshPasses(false, false)
	if err != nil {
		return false, err
	}
	return report.isChanged(), nil
}

// refresh brings the index up to date with the issue tree and the Knowledge tree on disk, and
// records its report as the one Report returns. An unforced refresh first walks both trees and
// checks, in a read transaction that takes no write lock, whether there is anything to write: a
// schema version or configured statuses and types changed since the index was recorded, a file new,
// changed in size, mtime, change time or identity, racily clean or gone, changed walk claims, or
// stored membership verdicts that refuse a name or leave a file out and differ from the ones
// decided again from the rows; a racily clean file is read again and counts only when its content
// is not the one its files row records. It reads no files row while the index generation is still
// the one this Index's previous refresh left: it compares with the rows that refresh read or
// wrote. With none it returns the Report a write refresh would give, writing nothing, so it never
// waits on another command's write. Otherwise, and always when isForced, it
// writes in one IMMEDIATE transaction that walks both trees again under the lock, so it never
// forgets a file another command indexed after the read pass: it re-parses only the files that
// changed, drops the rows of files that are gone, and rebuilds everything when the schema or the
// configuration changed; isForced drops every table and indexes both trees again. It then stores
// the membership verdicts tree.DecideMembership gives on the rows it recorded. Files that cannot be
// used are reported in the Report's Warnings and left out; refresh itself fails only when the index
// or the tree cannot be read, with ErrBusy when another command held the index locked while this
// one had changes to write.
func (x *Index) refresh(isForced bool) (Report, error) {
	return x.refreshPasses(isForced, !isForced)
}

// refreshPasses runs refresh's passes: the read pass first when isReadFirst, returning its report
// when it finds nothing to write, then the write pass, which rebuilds every table when isForced.
func (x *Index) refreshPasses(isForced, isReadFirst bool) (report Report, err error) {
	ctx := context.Background()
	start := x.now().Truncate(racyGranularity)
	// Deferred first so it runs last: any failure of either transaction reads as ErrBusy when
	// another command held the index locked.
	defer func() { err = asBusyError(Path(x.store), err) }()
	if isReadFirst {
		var isUnchanged bool
		report, isUnchanged, err = x.readRefresh(ctx, start)
		if err != nil || isUnchanged {
			return report, err
		}
	}
	return x.writeRefresh(ctx, start, isForced)
}

// newRefresher returns a refresher on tx for a refresh begun at start.
func (x *Index) newRefresher(ctx context.Context, tx *sql.Tx, start time.Time) *refresher {
	return &refresher{
		ctx:          ctx,
		tx:           tx,
		config:       x.store.Config,
		issues:       nodestore.IssueReader(x.store.Config),
		notes:        nodestore.NoteReader(),
		worktreeRoot: x.store.WorktreeRoot,
		issueRoots:   relativeRoots(x.store.WorktreeRoot, x.store.IssueRoots()),
		refreshed:    start.UnixNano(),
	}
}

// storeHash returns the configHash of the store x indexes.
func (x *Index) storeHash() string {
	return configHash(x.store.Config, relativeRoots(x.store.WorktreeRoot, x.store.IssueRoots()))
}

// relativeRoots returns roots relative to worktreeRoot with forward slashes, as the files rows name
// paths.
func relativeRoots(worktreeRoot string, roots []string) []string {
	relative := make([]string, 0, len(roots))
	for _, root := range roots {
		path, _ := store.RelativePath(worktreeRoot, root)
		relative = append(relative, path)
	}
	return relative
}

// readRefresh walks the store and checks, in a deferred read transaction that never takes the write
// lock, whether a write refresh would change anything: the schema and configuration are current,
// every found file is recorded clean, or racily clean with the content its row records, no recorded
// file is gone, and the walk claims and membership verdicts are the stored ones, as
// refresher.isUnchanged checks them. The files rows it compares with are the ones x keeps when the
// generation it reads is the one they belong to, and otherwise the ones it reads, which x then
// keeps. isUnchanged reports that all hold; report is then the Report a write refresh would give,
// warnings included, and is recorded as the one Report returns.
// The read transaction ends before readRefresh returns, so it never upgrades to a write lock and
// two refreshes never deadlock.
func (x *Index) readRefresh(
	ctx context.Context,
	start time.Time,
) (report Report, isUnchanged bool, err error) {
	tx, err := x.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Report{}, false, fmt.Errorf("%s: begin read refresh: %w", Path(x.store), err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			err = errors.Join(err, x.databaseError(fmt.Errorf("end read refresh: %w", rollbackErr)))
		}
	}()

	isCurrent, err := isSchemaCurrent(ctx, tx, x.storeHash())
	if err != nil {
		return Report{}, false, x.databaseError(err)
	}
	if !isCurrent {
		return Report{}, false, nil
	}
	generation, err := readGeneration(tx)
	if err != nil {
		return Report{}, false, x.databaseError(err)
	}
	r := x.newRefresher(ctx, tx, start)
	found, err := walkStore(x.store, r)
	if err != nil {
		return Report{}, false, err
	}
	recorded, err := x.recordedAt(r, generation)
	if err != nil {
		return Report{}, false, x.databaseError(err)
	}
	isUnchanged, err = r.isUnchanged(found, recorded)
	if err != nil {
		return Report{}, false, x.databaseError(err)
	}
	if !isUnchanged {
		return Report{}, false, nil
	}
	if report.Indexed, err = r.countIndexed(); err != nil {
		return Report{}, false, x.databaseError(err)
	}
	report.foundGeneration, report.generation = generation, generation
	return x.recordReport(report, r), true, nil
}

// recordedAt returns the files rows of the index at generation, the one r's transaction reads: the
// rows x keeps when they belong to that generation, reading no files row, and otherwise the rows r
// reads, which x then keeps. A generation of "" names no state of the index, so its rows are read.
func (x *Index) recordedAt(r *refresher, generation string) (map[string]recordedFile, error) {
	if generation != "" && generation == x.kept.generation {
		return x.kept.files, nil
	}
	recorded, err := r.recordedFiles()
	if err != nil {
		return nil, err
	}
	x.kept = keptFiles{generation: generation, files: recorded}
	return recorded, nil
}

// writeRefresh brings the index up to date with the store in one IMMEDIATE transaction, taking the
// write lock: it rebuilds every table when isForced or when the schema or configuration changed,
// then walks the store under the lock and re-indexes only what changed since the files rows
// recorded it, comparing with the files rows x keeps when the generation it finds under the lock is
// the one they belong to and reading them otherwise, and renews the generation Stamps reports. The
// report it gives names the generation it found under the lock (none on a rebuild), the one it
// left and the files whose Stamp it may have changed; it is recorded as the one Report returns, and
// the files rows it committed are kept, with the new generation, for the next refresh to compare
// with. The issue nodes x keeps are patched to the rows it committed when they belong to the
// generation it found (patchedNodes).
func (x *Index) writeRefresh(
	ctx context.Context,
	start time.Time,
	isForced bool,
) (report Report, err error) {
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return Report{}, fmt.Errorf("%s: begin refresh: %w", Path(x.store), err)
	}
	defer func() {
		if err == nil {
			return
		}
		// A failed commit has already ended the transaction, so its rollback reports ErrTxDone:
		// that says nothing about the failure and is left out.
		if rollbackErr := tx.Rollback(); !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()

	report.rebuilt, err = ensureSchema(ctx, tx, x.storeHash(), isForced)
	if err != nil {
		return Report{}, x.databaseError(err)
	}
	if !report.rebuilt {
		if report.foundGeneration, err = readGeneration(tx); err != nil {
			return Report{}, x.databaseError(err)
		}
	}
	r := x.newRefresher(ctx, tx, start)
	found, err := walkStore(x.store, r)
	if err != nil {
		return Report{}, err
	}
	recorded, err := x.recordedUnder(r, report)
	if err != nil {
		return Report{}, x.databaseError(err)
	}
	if err := r.sync(found, recorded, &report); err != nil {
		return Report{}, x.databaseError(err)
	}
	if report.walkClaimsChanged, err = r.replaceWalkClaims(); err != nil {
		return Report{}, x.databaseError(err)
	}
	if err := r.persistMembership(report.parsed, report.removed, report.rebuilt); err != nil {
		return Report{}, x.databaseError(err)
	}
	if err := r.renewGeneration(); err != nil {
		return Report{}, x.databaseError(err)
	}
	generation, err := readGeneration(tx)
	if err != nil {
		return Report{}, x.databaseError(err)
	}
	report.generation = generation
	report.stampPaths = stampPaths(report.parsed, report.removed, r.verdictChanged)
	if report.Indexed, err = r.countIndexed(); err != nil {
		return Report{}, x.databaseError(err)
	}
	nodes, isPatched, err := x.patchedNodes(tx, report.foundGeneration, generation, report.stampPaths)
	if err != nil {
		return Report{}, err
	}
	if err := commitTx(tx); err != nil {
		return Report{}, fmt.Errorf("%s: commit refresh: %w", Path(x.store), err)
	}
	x.kept = keptFiles{generation: generation, files: r.files}
	if isPatched {
		x.keptNodes = nodes
	}
	return x.recordReport(report, r), nil
}

// recordedUnder returns the files rows a write refresh compares with: the rows x keeps when report,
// the write refresh's so far, found the index at the generation they belong to, reading no files
// row, and otherwise the rows r reads. A rebuild has none.
func (x *Index) recordedUnder(r *refresher, report Report) (map[string]recordedFile, error) {
	if report.rebuilt {
		return map[string]recordedFile{}, nil
	}
	if report.foundGeneration != "" && report.foundGeneration == x.kept.generation {
		return x.kept.files, nil
	}
	return r.recordedFiles()
}

// stampPaths merges the paths of files a write refresh parsed again, dropped, or gave another
// membership verdict into the path-ordered set Report keeps as stampPaths.
func stampPaths(parsed, removed, verdictChanged []string) []string {
	paths := slices.Concat(parsed, removed, verdictChanged)
	slices.Sort(paths)
	return slices.Compact(paths)
}

// recordReport gives report r's warnings, in path, line and message order, and records it as the
// one Report returns.
func (x *Index) recordReport(report Report, r *refresher) Report {
	report.Warnings = r.warnings
	slices.SortFunc(report.Warnings, func(a, b diagnose.Finding) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Message, b.Message))
	})
	x.report = report
	return report
}

// walkStore lists the node files of the issue tree, across every root it is stored in, and then of
// the Knowledge tree, each in path order and marked with its kind, and keeps on r the claims of the files each walk leaves out,
// marked with the same kind. It warns through r about each Issue file the walk found under a second
// name (warnLinkedPairs); a Note's second name, left by a stopped capcom know mv, is not warned
// about.
func walkStore(s *store.Store, r *refresher) ([]foundFile, error) {
	trees := []struct {
		roots   []string
		kind    string
		content tree.ContentFunc
	}{
		{s.IssueRoots(), kindIssue, contentThrough(s.WorktreeRoot, r.issues)},
		{[]string{s.KnowledgeDir()}, kindNote, contentThrough(s.WorktreeRoot, r.notes)},
	}
	var found []foundFile
	for _, current := range trees {
		files, claims, linked, err := walkIssues(s.WorktreeRoot, current.roots, current.content, r)
		if err != nil {
			return nil, err
		}
		if current.kind == kindIssue {
			warnLinkedPairs(s.WorktreeRoot, linked, r)
		}
		for i := range files {
			files[i].kind = current.kind
		}
		for i := range claims {
			claims[i].kind = current.kind
		}
		found = append(found, files...)
		r.walkClaims = append(r.walkClaims, claims...)
	}
	return found, nil
}

// databaseError prefixes err with the index file's path, so a failure of the database names the
// file it concerns. A file-system error from reading an issue file already names that file and is
// returned as is.
func (x *Index) databaseError(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return err
	}
	return fmt.Errorf("%s: %w", Path(x.store), err)
}

// refresher carries one refresh transaction, read or write, and the warnings it collects.
type refresher struct {
	ctx    context.Context
	tx     *sql.Tx
	config config.Config
	// issues and notes are the Kind readers of the issue tree and the Knowledge tree, the one
	// decode of every node file the refresh reads.
	issues nodestore.Reader[issue.Issue]
	notes  nodestore.Reader[knowledge.Note]
	// worktreeRoot is the working tree root the files rows' paths are relative to.
	worktreeRoot string
	// issueRoots are the roots the issue tree is stored across, relative to worktreeRoot with
	// forward slashes: the issues directory, and the closed issues' directory when the store's
	// format keeps them apart.
	issueRoots []string
	// refreshed is the refresh start, truncated to racyGranularity, in Unix nanoseconds.
	refreshed int64
	// files are the files rows a write refresh leaves, by path, as record adds them: the clean ones
	// sync keeps and the ones indexFile writes.
	files    map[string]recordedFile
	warnings []diagnose.Finding
	// walkClaims are the names the files the walk left out claim, which replaceWalkClaims stores.
	walkClaims []claim
	// verdictChanged lists the files whose membership verdict storeMembership changed, in no
	// order.
	verdictChanged []string
}

// warn records a warning of kind about one file.
func (r *refresher) warn(kind diagnose.Kind, path string, line int, message string) {
	r.warnings = append(
		r.warnings,
		diagnose.Finding{Code: kind, Path: path, Line: line, Message: message},
	)
}

// foundFile is a node file the walk found, with the stat the refresh compares.
type foundFile struct {
	// path is relative to the working tree root, with forward slashes.
	path     string
	absolute string
	// kind is kindIssue or kindNote, by the tree the file was found in.
	kind     string
	id       string
	parentID string
	size     int64
	mtime    int64
	// ctime and identity are the change time, in Unix nanoseconds, and the identity changeStamp
	// gives the file: 0 and "" where the system offers none.
	ctime    int64
	identity string
}

// recordedFile is a files row from an earlier refresh.
type recordedFile struct {
	size      int64
	mtime     int64
	ctime     int64
	identity  string
	refreshed int64
	problems  sql.NullString
	// etag is the etag of the content the row was parsed from, "" for a file read unread.
	etag string
}

// isDirty reports whether the file must be read again: its stat changed (isStatChanged) or the row
// is racily clean (isRacy).
func (recorded recordedFile) isDirty(file foundFile) bool {
	return recorded.isStatChanged(file) || recorded.isRacy()
}

// isStatChanged reports whether the file's size, mtime, change time or identity is not the one the
// row records. The change time and identity catch an edit that keeps the size and restores the
// mtime, with no file body read.
func (recorded recordedFile) isStatChanged(file foundFile) bool {
	return recorded.size != file.size || recorded.mtime != file.mtime ||
		recorded.ctime != file.ctime || recorded.identity != file.identity
}

// isRacy reports whether the row is racily clean: the file's mtime or change time is not older than
// the refresh that recorded it, so a same-size edit in that tick could leave the stat unchanged.
func (recorded recordedFile) isRacy() bool {
	return recorded.mtime >= recorded.refreshed || recorded.ctime >= recorded.refreshed
}

// isContentRecorded reports whether the file, whose stat the row records, holds the content the row
// was parsed from: its etag is the row's. A row of a file read unread holds no etag, and a file
// that cannot be read now is not the one recorded; neither fails, the write refresh reads it again.
func (recorded recordedFile) isContentRecorded(file foundFile) bool {
	if recorded.etag == "" {
		return false
	}
	data, err := readNodeFile(file.absolute)
	return err == nil && nodefile.ETag(data) == recorded.etag
}

// sync re-indexes the new and changed files, keeps the clean ones and forgets the vanished ones.
// recorded are the files rows of the index r.tx writes, by path; sync leaves them as they are, so
// they may be the rows x keeps.
func (r *refresher) sync(found []foundFile, recorded map[string]recordedFile, report *Report) error {
	r.files = make(map[string]recordedFile, len(found))
	known := 0
	isGoneFound := map[string]bool{}
	for _, file := range found {
		previous, isKnown := recorded[file.path]
		if isKnown {
			known++
		}
		if isKnown && !previous.isDirty(file) {
			r.record(file.path, previous)
			if err := r.rewarn(file.path, previous.problems); err != nil {
				return err
			}
			continue
		}
		isGone, err := r.indexFile(file, isKnown)
		if err != nil {
			return err
		}
		if isGone {
			if isKnown {
				isGoneFound[file.path] = true
				report.removed = append(report.removed, file.path)
			}
			continue
		}
		report.parsed = append(report.parsed, file.path)
	}
	// Every found file is recorded at most once, so a recorded row beyond the found ones is a file
	// that is gone: one the walk no longer found.
	if known < len(recorded) {
		for path := range recorded {
			if _, isFound := r.files[path]; isFound || isGoneFound[path] {
				continue
			}
			if err := r.forget(path, true); err != nil {
				return err
			}
			report.removed = append(report.removed, path)
		}
	}
	slices.Sort(report.removed)
	return nil
}

// record adds row, the files row this refresh leaves for the file at path, to r.files, making the
// map on first use.
func (r *refresher) record(path string, row recordedFile) {
	if r.files == nil {
		r.files = map[string]recordedFile{}
	}
	r.files[path] = row
}

// isUnchanged reports whether a write refresh of found would change no row, recorded being the
// files rows of the state r.tx reads: every found file is recorded clean, or racily clean and still
// holding the content its row records (isContentRecorded, one read of the file), no recorded file
// is gone, this walk's claims are the stored ones and, when the stored membership verdicts refuse
// a name or leave a file out, the verdicts decided again from the rows are the stored ones.
// Verdicts that refuse nothing are not decided again: a write refresh stores them in the
// transaction that writes the rows they are decided from, and they give no warning. It reads
// through r.tx, writes nothing and leaves recorded as it is. While all hold it gives r the
// warnings a write refresh would: the stored problems of every file and the membership warnings;
// once one fails it stops, and r's warnings are partial.
func (r *refresher) isUnchanged(found []foundFile, recorded map[string]recordedFile) (bool, error) {
	for _, file := range found {
		previous, isKnown := recorded[file.path]
		if !isKnown || previous.isStatChanged(file) {
			return false, nil
		}
		if previous.isRacy() && !previous.isContentRecorded(file) {
			return false, nil
		}
		if err := r.rewarn(file.path, previous.problems); err != nil {
			return false, err
		}
	}
	// Every found file is recorded and the walk finds each path once, so a further row is a file
	// that is gone.
	if len(recorded) > len(found) {
		return false, nil
	}
	stored, err := r.storedWalkClaims()
	if err != nil {
		return false, err
	}
	if !slices.Equal(stored, r.walkClaimKeys()) {
		return false, nil
	}
	isRefusing, err := r.hasRefusingVerdicts()
	if err != nil {
		return false, err
	}
	if !isRefusing {
		return true, nil
	}
	return r.isMembershipStored()
}

// countIndexed counts the issues every query sees: the issues rows not excluded.
func (r *refresher) countIndexed() (int, error) {
	var indexed int
	err := r.tx.QueryRowContext(r.ctx, `SELECT count(*) FROM issues WHERE excluded = 0`).Scan(&indexed)
	if err != nil {
		return 0, fmt.Errorf("count indexed issues: %w", err)
	}
	return indexed, nil
}

// recordedFiles reads every files row, by path.
func (r *refresher) recordedFiles() (map[string]recordedFile, error) {
	rows, err := r.tx.QueryContext(r.ctx,
		`SELECT path, size, mtime, ctime, identity, refreshed, problems, etag FROM files`)
	if err != nil {
		return nil, fmt.Errorf("read indexed files: %w", err)
	}
	defer rows.Close()
	recorded := map[string]recordedFile{}
	for rows.Next() {
		var path string
		var file recordedFile
		if err := rows.Scan(
			&path, &file.size, &file.mtime, &file.ctime, &file.identity, &file.refreshed, &file.problems,
			&file.etag,
		); err != nil {
			return nil, fmt.Errorf("read indexed files: %w", err)
		}
		recorded[path] = file
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read indexed files: %w", err)
	}
	return recorded, nil
}

// rewarn reports again the problems stored for a clean file.
func (r *refresher) rewarn(path string, problems sql.NullString) error {
	if !problems.Valid {
		return nil
	}
	var stored []diagnose.Finding
	if err := json.Unmarshal([]byte(problems.String), &stored); err != nil {
		return fmt.Errorf("index holds bad problems for %s: %w", path, err)
	}
	r.warnings = append(r.warnings, stored...)
	return nil
}

// indexFile reads one file, decodes it through the Kind reader of its kind and replaces its rows.
// A file with problems keeps only its files row, which carries the problems so the next refresh
// reports them again, and its claims rows, one per name claimedNames gives it, each with the
// file's parse state as readingParse gives it. The file is read
// through nodefile.ReadRegularFile: one that is no longer a regular file, or has grown past 1 MiB,
// since the walk kept it is left out unread with a diagnose.NotRegular, never failing the
// refresh. A file removed since the walk kept it is left without rows, and isGone reports it.
// isKnown reports whether the index holds a files row for the file, as forget takes it. The files
// row it writes is also recorded in r.files.
func (r *refresher) indexFile(file foundFile, isKnown bool) (isGone bool, err error) {
	if err := r.forget(file.path, isKnown); err != nil {
		return false, err
	}
	data, err := readNodeFile(file.absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	var etag string
	if err == nil {
		etag = nodefile.ETag(data)
	}

	var problems []diagnose.Finding
	var aliases []string
	var insert func(rowid int64) error
	parse := tree.UnreadFile
	refusal := diagnose.ReadRefusal(err)
	switch {
	case refusal != nil:
		problems = []diagnose.Finding{
			{Code: diagnose.NotRegular, Path: file.path, Message: refusal.Error()},
		}
	case err != nil:
		return false, fmt.Errorf("%s: %w", file.path, err)
	case file.kind == kindNote:
		reading := r.notes.Decode(file.path, data)
		problems, aliases, parse = reading.Findings(), reading.Aliases, readingParse(reading)
		insert = func(rowid int64) error { return r.insertNote(file, rowid, reading.Node) }
	default:
		reading := r.issues.Decode(file.path, data)
		problems, aliases, parse = reading.Findings(), reading.Aliases, readingParse(reading)
		insert = func(rowid int64) error { return r.insertIssue(file, rowid, reading.Node) }
	}
	var stored sql.NullString
	if len(problems) > 0 {
		encoded, err := json.Marshal(problems)
		if err != nil {
			return false, fmt.Errorf("%s: encode problems: %w", file.path, err)
		}
		stored = sql.NullString{String: string(encoded), Valid: true}
		r.warnings = append(r.warnings, problems...)
	}
	result, err := r.tx.ExecContext(
		r.ctx,
		`INSERT INTO files (path, kind, size, mtime, ctime, identity, refreshed, problems, etag)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		file.path, file.kind, file.size, file.mtime, file.ctime, file.identity, r.refreshed, stored, etag,
	)
	if err != nil {
		return false, fmt.Errorf("index %s: %w", file.path, err)
	}
	rowid, err := result.LastInsertId()
	if err != nil {
		return false, fmt.Errorf("index %s: %w", file.path, err)
	}
	r.record(file.path, recordedFile{
		size:      file.size,
		mtime:     file.mtime,
		ctime:     file.ctime,
		identity:  file.identity,
		refreshed: r.refreshed,
		problems:  stored,
		etag:      etag,
	})
	if len(problems) > 0 {
		return false, r.insertClaims(file, claimedNames(file, aliases), parse)
	}
	return false, insert(rowid)
}

// readingParse returns the parse state of reading as tree reads the same file: refused unread,
// read but not parsed, or parsed.
func readingParse[T any](reading nodestore.Reading[T]) tree.ParseState {
	switch {
	case !reading.IsRead():
		return tree.UnreadFile
	case !reading.IsParsed():
		return tree.UnparsedFile
	}
	return tree.ParsedFile
}

// claimedNames returns the names a node file with problems claims: its id, plus aliases, the
// Aliases the Kind reader of its kind found in it: the ones its parse gives or, when its
// frontmatter does not parse, the ones it recovers. A file refused unread has none and claims its
// id only.
func claimedNames(file foundFile, aliases []string) []string {
	return append([]string{file.id}, aliases...)
}

// insertClaimQuery writes one claims row: a file's path, its kind, one name it claims and its
// parse state, as parseStateNames names it.
const insertClaimQuery = `INSERT INTO claims (path, kind, name, parse) VALUES (?, ?, ?, ?)`

// insertClaims writes one claims row per name a node file with problems claims, each with parse,
// the file's parse state.
func (r *refresher) insertClaims(file foundFile, names []string, parse tree.ParseState) error {
	statements := make([]statement, 0, len(names))
	for _, name := range names {
		args := []any{file.path, file.kind, name, parseStateNames[parse]}
		statements = append(statements, statement{insertClaimQuery, args})
	}
	return r.exec(file, statements)
}

// replaceWalkClaims drops every claims row whose path has no files row, the claims an earlier
// walk recorded for the files it left out, and stores this walk's instead, so such a claim holds
// exactly as long as the walk keeps leaving its file out. It runs after sync, once the files rows
// are current. isChanged reports whether this walk's claims differ from the ones it replaced.
func (r *refresher) replaceWalkClaims() (isChanged bool, err error) {
	stored, err := r.storedWalkClaims()
	if err != nil {
		return false, err
	}
	_, err = r.tx.ExecContext(r.ctx, `DELETE FROM claims WHERE path NOT IN (SELECT path FROM files)`)
	if err != nil {
		return false, fmt.Errorf("drop the claims of left-out files from index: %w", err)
	}
	for _, walkClaim := range r.walkClaims {
		_, err := r.tx.ExecContext(
			r.ctx, insertClaimQuery,
			walkClaim.path, walkClaim.kind, walkClaim.name, parseStateNames[walkClaim.parse],
		)
		if err != nil {
			return false, fmt.Errorf("index %s: %w", walkClaim.path, err)
		}
	}
	return !slices.Equal(stored, r.walkClaimKeys()), nil
}

// walkClaimKeys spells this walk's claims as claimKey spells a claims row, sorted, as
// storedWalkClaims reads the stored ones.
func (r *refresher) walkClaimKeys() []string {
	keys := make([]string, 0, len(r.walkClaims))
	for _, walkClaim := range r.walkClaims {
		parse := parseStateNames[walkClaim.parse]
		keys = append(keys, claimKey(walkClaim.path, walkClaim.kind, walkClaim.name, parse))
	}
	slices.Sort(keys)
	return keys
}

// storedWalkClaims reads the claims an earlier walk recorded for the files it left out, the
// claims rows whose path has no files row, each as claimKey spells it, sorted.
func (r *refresher) storedWalkClaims() ([]string, error) {
	rows, err := r.tx.QueryContext(
		r.ctx, `SELECT path, kind, name, parse FROM claims WHERE path NOT IN (SELECT path FROM files)`,
	)
	if err != nil {
		return nil, fmt.Errorf("read the claims of left-out files: %w", err)
	}
	defer rows.Close()
	var stored []string
	for rows.Next() {
		var path, kind, name, parse string
		if err := rows.Scan(&path, &kind, &name, &parse); err != nil {
			return nil, fmt.Errorf("read the claims of left-out files: %w", err)
		}
		stored = append(stored, claimKey(path, kind, name, parse))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the claims of left-out files: %w", err)
	}
	slices.Sort(stored)
	return stored, nil
}

// claimKey spells one claims row as a single comparable string. Its fields are joined by a NUL,
// which no path, kind, name or parse state name holds.
func claimKey(path, kind, name, parse string) string {
	return strings.Join([]string{path, kind, name, parse}, "\x00")
}

// statement is one SQL statement with its arguments.
type statement struct {
	query string
	args  []any
}

// insertIssue writes the rows of one valid issue, whose files row has rowid: its fts row takes the
// same rowid, so forget drops it without a scan.
func (r *refresher) insertIssue(file foundFile, rowid int64, parsed issue.Issue) error {
	category, _ := r.config.CategoryOf(parsed.Status) // Validate has checked the status is declared
	ext, err := formatExt(parsed.Ext)
	if err != nil {
		return fmt.Errorf("index %s: %w", file.path, err)
	}
	statements := []statement{{
		`INSERT INTO issues (path, id, parent, status, category, type, priority, plan, created,
			closed, reason, title, standing, ext) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{
			file.path, file.id, file.parentID, parsed.Status, string(category), parsed.Type,
			parsed.Priority, parsed.Plan, formatTime(parsed.Created), formatTime(parsed.Closed),
			parsed.Reason, parsed.Title, parsed.IsStanding, ext,
		},
	}, {
		`INSERT INTO fts (rowid, path, kind, id, title, body) VALUES (?, ?, ?, ?, ?, ?)`,
		[]any{rowid, file.path, kindIssue, file.id, parsed.Title, parsed.Body},
	}}
	statements = append(statements, sharedListStatements(file, parsed.Labels, parsed.Aliases)...)
	for _, dep := range parsed.Deps {
		statements = append(statements, statement{
			`INSERT INTO deps (path, from_id, to_id) VALUES (?, ?, ?)`, []any{file.path, file.id, dep},
		})
	}
	for _, related := range parsed.Related {
		statements = append(statements, statement{
			`INSERT INTO related (path, from_id, to_id) VALUES (?, ?, ?)`, []any{file.path, file.id, related},
		})
	}
	return r.exec(file, statements)
}

// sharedListStatements are the rows of the labels and aliases a node file of either kind records.
func sharedListStatements(file foundFile, labels []string, aliases []string) []statement {
	statements := make([]statement, 0, len(labels)+len(aliases))
	for _, label := range labels {
		statements = append(statements, statement{
			`INSERT INTO labels (path, kind, label) VALUES (?, ?, ?)`, []any{file.path, file.kind, label},
		})
	}
	for _, alias := range aliases {
		statements = append(statements, statement{
			`INSERT INTO aliases (path, kind, alias) VALUES (?, ?, ?)`, []any{file.path, file.kind, alias},
		})
	}
	return statements
}

// exec runs the statements that index one file, in order.
func (r *refresher) exec(file foundFile, statements []statement) error {
	for _, current := range statements {
		if _, err := r.tx.ExecContext(r.ctx, current.query, current.args...); err != nil {
			return fmt.Errorf("index %s: %w", file.path, err)
		}
	}
	return nil
}

// forget drops every row of one file. isKnown reports whether the index holds a files row for it.
// An fts row exists only beside a files row and shares its rowid (insertIssue, insertNote), and
// fts cannot find a path through an index, so the file's fts row is dropped by the rowid of its
// files row, before that row goes: no delete scans fts, and a file without a files row has none.
// The rowTables are cleared either way, by their path index: claims can still hold the claims an
// earlier walk recorded for a file it left out (replaceWalkClaims spares a path once it has a
// files row).
func (r *refresher) forget(path string, isKnown bool) error {
	if isKnown {
		_, err := r.tx.ExecContext(r.ctx,
			`DELETE FROM fts WHERE rowid = (SELECT rowid FROM files WHERE path = ?)`, path)
		if err != nil {
			return fmt.Errorf("drop %s from index: %w", path, err)
		}
	}
	for _, table := range rowTables {
		if _, err := r.tx.ExecContext(r.ctx, `DELETE FROM `+table+` WHERE path = ?`, path); err != nil {
			return fmt.Errorf("drop %s from index: %w", path, err)
		}
	}
	return nil
}
