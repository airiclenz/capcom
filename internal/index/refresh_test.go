package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// writeDuplicateIDWithChildren writes a.md, a/x.md, b.md, b/x.md and b/x/c2.md, which lists the
// alias old-c: x is a repeated id, so c2 lies under the directory of one of its files. a.md and
// b.md keep a/ and b/ from being orphan directories.
func writeDuplicateIDWithChildren(t *testing.T, s *store.Store) {
	t.Helper()
	writeIssue(t, s, "a.md", issueText("A", "open", ""))
	writeIssue(t, s, "a/x.md", issueText("X one", "open", ""))
	writeIssue(t, s, "b.md", issueText("B", "open", ""))
	writeIssue(t, s, "b/x.md", issueText("X two", "open", ""))
	writeIssue(t, s, "b/x/c2.md", issueWith("C2", "open", "aliases: [old-c]\n"))
}

// assertRepeatedIDProblem fails the test unless err is the duplicate problem of the repeated id x,
// naming both of its files.
func assertRepeatedIDProblem(t *testing.T, arg string, err error) {
	t.Helper()
	var problem *tree.Error
	if !errors.As(err, &problem) || !errors.Is(err, tree.ErrDuplicate) || errors.Is(err, tree.ErrNotFound) {
		t.Fatalf("Resolve(%q) err = %v, want a *tree.Error wrapping ErrDuplicate", arg, err)
	}
	for _, path := range []string{".capcom/issues/a/x.md", ".capcom/issues/b/x.md"} {
		if !strings.Contains(err.Error(), path) {
			t.Errorf("Resolve(%q) err = %v, want it to name %s", arg, err, path)
		}
	}
}

func TestRefresh_DuplicateIDWithChildren_LeavesTheSubtreeOut(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeDuplicateIDWithChildren(t, s)
	x := openIndex(t, s)

	report := refresh(t, x)

	if isIndexed(t, x, "c2") {
		t.Errorf("c2 is indexed, want it left out with the directory of the repeated id x")
	}
	want := diagnose.Finding{
		Code:    diagnose.OrphanDirectory,
		Path:    ".capcom/issues/b/x",
		Message: "directory left out: its node file x.md has a duplicate id",
	}
	if !slices.Contains(report.Warnings, want) {
		t.Errorf("warnings = %q, want %q", warningStrings(report), want.String())
	}
	for _, arg := range []string{"c2", "old-c"} {
		_, err := x.Resolve(arg)
		assertRepeatedIDProblem(t, arg, err)
	}
}

func TestRefresh_RepeatedIDDirectoryWithoutNodeFiles_WarnsItLeftOut(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeIssue(t, s, "a.md", issueText("A", "open", ""))
	writeIssue(t, s, "a/x.md", issueText("X one", "open", ""))
	writeIssue(t, s, "b.md", issueText("B", "open", ""))
	writeIssue(t, s, "b/x.md", issueText("X two", "open", ""))
	if err := os.MkdirAll(filepath.Join(s.IssuesDir(), "b", "x"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	x := openIndex(t, s)

	report := refresh(t, x)

	want := diagnose.Finding{
		Code:    diagnose.OrphanDirectory,
		Path:    ".capcom/issues/b/x",
		Message: "directory left out: its node file x.md has a duplicate id",
	}
	if !slices.Contains(report.Warnings, want) {
		t.Errorf("warnings = %q, want %q", warningStrings(report), want.String())
	}
	for _, warning := range report.Warnings {
		if warning.Path == ".capcom/issues/a/x" {
			t.Errorf("warnings = %q, want none for the absent directory a/x", warningStrings(report))
		}
	}
}

func TestResolve_PrefixOfANodeBelowARepeatedID_CountsItAsACandidate(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeDuplicateIDWithChildren(t, s)
	writeIssue(t, s, "c3.md", issueText("C3", "open", ""))
	x := openIndex(t, s)
	refresh(t, x)

	_, sharedErr := x.Resolve("c")
	_, ownErr := x.Resolve("c2")

	var ambiguous *tree.AmbiguousError
	if !errors.As(sharedErr, &ambiguous) || !slices.Equal(ambiguous.Candidates, []string{"c2", "c3"}) {
		t.Errorf("Resolve(c) err = %v, want ambiguous between c2 and c3", sharedErr)
	}
	assertRepeatedIDProblem(t, "c2", ownErr)
}

func TestResolve_PrefixOfOnlyANodeBelowARepeatedID_FailsWithItsDuplicateProblem(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeDuplicateIDWithChildren(t, s)
	x := openIndex(t, s)
	refresh(t, x)

	_, err := x.Resolve("c")

	assertRepeatedIDProblem(t, "c", err)
}

func TestRefresh_RepeatedIDFixed_IndexesTheSubtreeAgain(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeDuplicateIDWithChildren(t, s)
	x := openIndex(t, s)
	refresh(t, x)
	if err := os.Remove(filepath.Join(s.IssuesDir(), "a", "x.md")); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	refresh(t, x)

	if entry, err := x.Resolve("old-c"); err != nil || entry.ID != "c2" {
		t.Errorf("Resolve(old-c) = %q, %v; want c2", entry.ID, err)
	}
}

func TestRefresh_RepeatedIDBelowARepeatedID_StaysADuplicate(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeDuplicateIDWithChildren(t, s)
	writeIssue(t, s, "b/x/yak.md", issueText("Yak one", "open", ""))
	writeIssue(t, s, "c.md", issueText("C", "open", ""))
	writeIssue(t, s, "c/yak.md", issueText("Yak two", "open", ""))
	x := openIndex(t, s)
	refresh(t, x)

	refresh(t, x)
	_, err := x.Resolve("yak")

	if !errors.Is(err, tree.ErrDuplicate) {
		t.Fatalf("Resolve(yak) err = %v, want ErrDuplicate", err)
	}
	for _, path := range []string{".capcom/issues/b/x/yak.md", ".capcom/issues/c/yak.md"} {
		if !strings.Contains(err.Error(), path) {
			t.Errorf("Resolve(yak) err = %v, want it to name %s", err, path)
		}
	}
}

func TestRefresh_InvalidFileListsAnAliasFirst_WarnsNamingTheFirstCleanClaimant(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeIssue(t, s, "aaa.md", issueWith("A", "bogus", "aliases: [s]\n"))
	writeIssue(t, s, "mmm.md", issueWith("M", "open", "aliases: [s]\n"))
	writeIssue(t, s, "zzz.md", issueWith("Z", "open", "aliases: [s]\n"))
	x := openIndex(t, s)

	report := refresh(t, x)

	var duplicates []string
	for _, warning := range report.Warnings {
		if warning.Code == diagnose.Duplicate {
			duplicates = append(duplicates, warning.String())
		}
	}
	want := []string{`.capcom/issues/zzz.md: duplicate alias "s": also an alias of .capcom/issues/mmm.md`}
	if !slices.Equal(duplicates, want) {
		t.Errorf("duplicate warnings = %q, want only %q", duplicates, want)
	}
}

func TestRefresh_NodesBelowARepeatedID_LeftOutWithTheDirectoryWarningAlone(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeDuplicateIDWithChildren(t, s)
	writeIssue(t, s, "b/x/bad.md", issueWith("Bad", "bogus", ""))
	writeIssue(t, s, "kept.md", issueWith("Kept", "open", "aliases: [old-c]\n"))
	writeNote(t, s, "a.md", "---\ntitle: A\n---\nBody.\n")
	writeNote(t, s, "a/x.md", "---\ntitle: X one\n---\nBody.\n")
	writeNote(t, s, "b.md", "---\ntitle: B\n---\nBody.\n")
	writeNote(t, s, "b/x.md", "---\ntitle: X two\n---\nBody.\n")
	writeNote(t, s, "b/x/bad.md", "---\ntitle: \"\"\n---\nBody.\n")
	x := openIndex(t, s)

	report := refresh(t, x)

	for _, id := range []string{"c2", "bad"} {
		if isIndexed(t, x, id) {
			t.Errorf("issue %s is indexed, want it left out with the directory of the repeated id x", id)
		}
	}
	if _, found, err := x.Note("bad"); err != nil || found {
		t.Errorf("Note(bad) = %t, %v; want it left out with the directory of the repeated id x", found, err)
	}
	for _, dir := range []string{".capcom/issues/b/x", ".capcom/knowledge/b/x"} {
		want := diagnose.Finding{
			Code:    diagnose.OrphanDirectory,
			Path:    dir,
			Message: "directory left out: its node file x.md has a duplicate id",
		}
		if !slices.Contains(report.Warnings, want) {
			t.Errorf("warnings = %q, want %q", warningStrings(report), want.String())
		}
	}
	for _, warning := range report.Warnings {
		if strings.HasPrefix(warning.Path, ".capcom/issues/b/x/") || strings.HasPrefix(warning.Path, ".capcom/knowledge/b/x/") {
			t.Errorf("warnings = %q, want none of a file below the repeated id x", warningStrings(report))
		}
	}
}

// rewriteKeepingMtime writes content over the file at path and sets its mtime back to mtime. It
// writes again, at most for two seconds, until the change time and identity changeStamp reads
// move off the ones before the first write, so a file system whose change time ticks coarsely
// still shows the edit.
func rewriteKeepingMtime(t *testing.T, path, content string, mtime time.Time) {
	t.Helper()
	before := stampOf(t, path)
	deadline := time.Now().Add(2 * time.Second)
	for {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatalf("Chtimes: %v", err)
		}
		if stampOf(t, path) != before {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the change time of %s did not move in two seconds of rewrites", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// stampOf returns the change time and identity changeStamp reads for the file at path, joined.
func stampOf(t *testing.T, path string) string {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("Lstat: %v", err)
	}
	ctime, identity := changeStamp(path, info)
	return fmt.Sprintf("%d %s", ctime, identity)
}

func TestRefresh_SameSizeEditWithMtimeRestored_IsSeen(t *testing.T) {
	t.Parallel()
	if !slices.Contains([]string{"linux", "darwin", "windows"}, runtime.GOOS) {
		t.Skipf("changeStamp reads no change time on %s", runtime.GOOS)
	}
	s := newStore(t)
	then := time.Now().Add(-time.Hour).Truncate(time.Second)
	path := writeIssue(t, s, "kept-mtime.md", issueText("Alpha title", "open", ""))
	if err := os.Chtimes(path, then, then); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	x := openIndex(t, s, laterClock())
	rewriteKeepingMtime(t, path, issueText("Bravo title", "open", ""), then)

	report := refresh(t, x)

	if want := []string{".capcom/issues/kept-mtime.md"}; !slices.Equal(report.parsed, want) {
		t.Errorf("parsed = %v, want %v: the same-size edit with its mtime restored", report.parsed, want)
	}
	if title := mustIssue(t, x, "kept-mtime").Title; title != "Bravo title" {
		t.Errorf("title = %q, want the edit seen", title)
	}
	if found, err := x.Search("bravo"); err != nil || !slices.Equal(found, []string{"kept-mtime"}) {
		t.Errorf("Search(bravo) = %v, %v; want [kept-mtime]", found, err)
	}
}

// ftsRows counts the fts rows the index holds for the file at path, a worktree-relative path.
func ftsRows(t *testing.T, x *Index, path string) int {
	t.Helper()
	var count int
	if err := x.db.QueryRow(`SELECT count(*) FROM fts WHERE path = ?`, path).Scan(&count); err != nil {
		t.Fatalf("count fts rows of %s: %v", path, err)
	}
	return count
}

func TestRefresh_ChangedBody_LeavesOneFtsRowWithTheNewBody(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeIssue(t, s, "changed.md", issueText("Changed", "open", "alphaword before\n"))
	x := openIndex(t, s)
	writeIssue(t, s, "changed.md", issueText("Changed", "open", "bravoword after the edit\n"))

	refresh(t, x)

	if count := ftsRows(t, x, ".capcom/issues/changed.md"); count != 1 {
		t.Errorf("fts rows of changed.md = %d, want 1", count)
	}
	if found, err := x.Search("bravoword"); err != nil || !slices.Equal(found, []string{"changed"}) {
		t.Errorf("Search(bravoword) = %v, %v; want [changed]", found, err)
	}
	if found, err := x.Search("alphaword"); err != nil || len(found) != 0 {
		t.Errorf("Search(alphaword) = %v, %v; want the old body gone", found, err)
	}
}

func TestRefresh_FileAddedAfterARefresh_GetsOneFtsRow(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeIssue(t, s, "first.md", issueText("First", "open", ""))
	x := openIndex(t, s)
	writeIssue(t, s, "added.md", issueText("Added", "open", "charlieword\n"))

	refresh(t, x)

	if count := ftsRows(t, x, ".capcom/issues/added.md"); count != 1 {
		t.Errorf("fts rows of added.md = %d, want 1", count)
	}
	if found, err := x.Search("charlieword"); err != nil || !slices.Equal(found, []string{"added"}) {
		t.Errorf("Search(charlieword) = %v, %v; want [added]", found, err)
	}
}

// holdWriteLock begins an IMMEDIATE transaction on the index of s through a second connection, the
// way a command writing the index holds its write lock, and keeps it until the test ends.
func holdWriteLock(t *testing.T, s *store.Store) {
	t.Helper()
	holder, err := sql.Open(driverName, Path(s)+"?_txlock=immediate")
	if err != nil {
		t.Fatalf("sql.Open holder: %v", err)
	}
	held, err := holder.Begin()
	if err != nil {
		t.Fatalf("BEGIN IMMEDIATE: %v", err)
	}
	t.Cleanup(func() {
		if err := held.Rollback(); err != nil {
			t.Errorf("Rollback: %v", err)
		}
		if err := holder.Close(); err != nil {
			t.Errorf("Close holder: %v", err)
		}
	})
}

// TestRefresh_NothingToWriteUnderAHeldWriteLock_SucceedsWithTheSameWarnings shortens the busy
// timeout through the package's seams, so it never runs in parallel.
func TestRefresh_NothingToWriteUnderAHeldWriteLock_SucceedsWithTheSameWarnings(t *testing.T) {
	shortenBusyTimeout(t)
	s := newStore(t)
	writeIssue(t, s, "bad.md", issueWith("Bad", "bogus", ""))
	writeIssue(t, s, "a.md", issueText("A", "open", ""))
	writeIssue(t, s, "a/x.md", issueText("X one", "open", ""))
	writeIssue(t, s, "b.md", issueText("B", "open", ""))
	writeIssue(t, s, "b/x.md", issueText("X two", "open", ""))
	writeIssue(t, s, "mmm.md", issueWith("M", "open", "aliases: [s]\n"))
	writeIssue(t, s, "zzz.md", issueWith("Z", "open", "aliases: [s]\n"))
	x := openIndex(t, s, laterClock())
	before := x.Report()
	holdWriteLock(t, s)

	report, err := x.refresh(false)

	if err != nil {
		t.Fatalf("refresh under a held write lock: %v, want it to write nothing and succeed", err)
	}
	for _, path := range []string{".capcom/issues/bad.md", ".capcom/issues/b/x.md", ".capcom/issues/zzz.md"} {
		if !slices.ContainsFunc(before.Warnings, func(warning diagnose.Finding) bool { return warning.Path == path }) {
			t.Errorf("warnings before = %q, want one about %s", warningStrings(before), path)
		}
	}
	if !slices.Equal(warningStrings(report), warningStrings(before)) {
		t.Errorf("warnings = %q, want the ones the refresh before gave: %q", warningStrings(report), warningStrings(before))
	}
	if report.isChanged() || report.Indexed != before.Indexed {
		t.Errorf("report = %+v, want nothing changed and %d indexed", report, before.Indexed)
	}
}

func TestRefresh_TwoIndexesWithChangesToWrite_BothSucceed(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeIssue(t, s, "first.md", issueText("First", "open", ""))
	indexes := []*Index{openIndex(t, s), openIndex(t, s)}
	writeIssue(t, s, "pending.md", issueText("Pending", "open", ""))
	refreshErrs := make([]error, len(indexes))
	start := make(chan struct{})
	var group sync.WaitGroup

	for n, x := range indexes {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			_, refreshErrs[n] = x.Refresh()
		}()
	}
	close(start)
	group.Wait()

	for n, err := range refreshErrs {
		if err != nil {
			t.Errorf("index %d: Refresh racing another with changes to write: %v", n, err)
		}
	}
	for n, x := range indexes {
		if !isIndexed(t, x, "pending") {
			t.Errorf("index %d does not see pending after its refresh", n)
		}
	}
}

func TestRefresh_StoredFileVerdictDiffers_RewritesIt(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeIssue(t, s, "kept.md", issueText("Kept", "open", ""))
	x := openIndex(t, s, laterClock())
	_, err := x.db.Exec(
		`UPDATE file_verdicts SET verdict = ? WHERE path = ?`, verdictRepeatedID, ".capcom/issues/kept.md",
	)
	if err != nil {
		t.Fatalf("tamper with the stored verdict: %v", err)
	}

	refresh(t, x)

	var verdict string
	err = x.db.QueryRow(`SELECT verdict FROM file_verdicts WHERE path = ?`, ".capcom/issues/kept.md").Scan(&verdict)
	if err != nil || verdict != verdictKept {
		t.Errorf("stored verdict of kept.md = %q, %v; want %q rewritten", verdict, err, verdictKept)
	}
}

func TestRefresh_AnotherIndexWroteADuplicate_ReportsItWithoutWriting(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeIssue(t, s, "top-issue.md", issueText("Top", "open", ""))
	writeIssue(t, s, "top-issue/dup-issue.md", issueText("Nested dup", "open", ""))
	x := openIndex(t, s, laterClock())
	writeIssue(t, s, "dup-issue.md", issueText("Top dup", "open", ""))
	writeIssue(t, s, "new-issue.md", issueText("New", "open", ""))
	openIndex(t, s, laterClock())
	before := generationOf(t, x)

	isChanged := exportedRefresh(t, x)

	if got := warningStrings(x.Report()); isChanged || !slices.Equal(got, repeatedIDWarnings) {
		t.Errorf("Refresh = %v, warnings %q; want false and %q", isChanged, got, repeatedIDWarnings)
	}
	if !isIndexed(t, x, "new-issue") {
		t.Error("new-issue not found after the other index wrote it")
	}
	if after := generationOf(t, x); after != before {
		t.Errorf("generation = %q after the refresh, want %q: it took the write lock", after, before)
	}
}

func TestRefresh_GenerationUnchanged_ComparesWithTheKeptFilesRows(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeIssue(t, s, "broken-issue.md", "---\ntitle: Broken\nstatus: open\nno closing fence\n")
	x := openIndex(t, s, laterClock())
	want := warningStrings(x.Report())
	_, err := x.db.Exec(`UPDATE files SET problems = '{' WHERE path = ?`, ".capcom/issues/broken-issue.md")
	if err != nil {
		t.Fatalf("corrupt the stored problems: %v", err)
	}

	report := refresh(t, x)

	if got := warningStrings(report); len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("warnings = %q, want %q: the files rows of the unchanged generation read again", got, want)
	}
}

func TestRefresh_IssueRootsChanged_Rebuilds(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	s.Config.Format = config.FormatClosedDir - 1
	writeIssue(t, s, "open-issue.md", issueText("Open", "open", ""))
	x := openIndex(t, s, laterClock())
	s.Config.Format = config.FormatClosedDir

	report := refresh(t, x)

	if !report.rebuilt {
		t.Errorf("report = %+v, want a rebuild after the issue roots changed", report)
	}
}

// tableQueries select the rows of every index table but meta, in a stable order and without the
// columns a rebuild of the same tree writes anew: files.refreshed, and the rowids.
var tableQueries = map[string]string{
	"files":         `SELECT path, kind, size, mtime, ctime, identity, problems, etag FROM files ORDER BY path`,
	"issues":        `SELECT * FROM issues ORDER BY path`,
	"notes":         `SELECT * FROM notes ORDER BY path`,
	"labels":        `SELECT * FROM labels ORDER BY path, rowid`,
	"deps":          `SELECT * FROM deps ORDER BY path, rowid`,
	"related":       `SELECT * FROM related ORDER BY path, rowid`,
	"aliases":       `SELECT * FROM aliases ORDER BY path, rowid`,
	"refs":          `SELECT * FROM refs ORDER BY path, rowid`,
	"supersedes":    `SELECT * FROM supersedes ORDER BY path, rowid`,
	"claims":        `SELECT * FROM claims ORDER BY path, rowid`,
	"file_verdicts": `SELECT * FROM file_verdicts ORDER BY path`,
	"name_verdicts": `SELECT * FROM name_verdicts ORDER BY kind, name`,
	"fts":           `SELECT path, kind, id, title, body FROM fts ORDER BY path`,
}

// indexTables returns the rows of every table of x but meta, by table, each row spelled as one
// string, as tableQueries selects them. It fails the test for a table tableQueries lacks.
func indexTables(t *testing.T, x *Index) map[string][]string {
	t.Helper()
	tables := map[string][]string{}
	var names []string
	rows, err := x.db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'
		AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'fts_%' AND name <> 'meta'`)
	if err != nil {
		t.Fatalf("list index tables: %v", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("list index tables: %v", err)
		}
		names = append(names, name)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatalf("list index tables: %v", err)
	}
	for _, name := range names {
		query, isKnown := tableQueries[name]
		if !isKnown {
			t.Fatalf("table %s has no query in tableQueries", name)
		}
		tables[name] = tableRows(t, x, query)
	}
	return tables
}

// tableRows returns the rows query selects from x, each spelled as one string.
func tableRows(t *testing.T, x *Index, query string) []string {
	t.Helper()
	rows, err := x.db.Query(query)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	columns, err := rows.Columns()
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	var spelled []string
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		spelled = append(spelled, fmt.Sprintf("%q", values))
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return spelled
}

// assertFtsRowidsMatchFiles fails the test unless every fts row of x has the rowid of its file's
// files row.
func assertFtsRowidsMatchFiles(t *testing.T, x *Index) {
	t.Helper()
	var mismatched int
	err := x.db.QueryRow(`SELECT count(*) FROM fts
		WHERE fts.path IS NOT (SELECT path FROM files WHERE files.rowid = fts.rowid)`).Scan(&mismatched)
	if err != nil || mismatched != 0 {
		t.Errorf("fts rows without the rowid of their files row = %d, %v; want 0", mismatched, err)
	}
}

func TestRefresh_EditsRenamesAndRemovals_LeaveTheTablesOfAForcedRebuild(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeDuplicateIDWithChildren(t, s)
	writeIssue(t, s, "keep.md", issueWith("Keep", "open", "labels: [stays]\n"))
	writeIssue(t, s, "edit-me.md", issueText("Edit me", "open", "alphaword\n"))
	writeIssue(t, s, "rename-me.md", issueWith("Rename me", "open", "deps: [keep]\n"))
	writeIssue(t, s, "remove-me.md", issueText("Remove me", "open", ""))
	writeNote(t, s, "guide.md", "---\ntitle: Guide\n---\nRead me.\n")
	writeNote(t, s, "guide/tip.md", "---\ntitle: Tip\naliases: [hint]\n---\nA tip.\n")
	x := openIndex(t, s, laterClock())
	// The reference index lives in another git dir and is rebuilt from the same tree after each
	// step.
	gitDir := filepath.Join(t.TempDir(), ".git")
	reference := openIndex(t, &store.Store{
		Root:         s.Root,
		WorktreeRoot: s.WorktreeRoot,
		GitDir:       gitDir,
		GitCommonDir: gitDir,
		Config:       s.Config,
	})
	remove := func(t *testing.T, path string) {
		t.Helper()
		if err := os.Remove(filepath.Join(s.WorktreeRoot, filepath.FromSlash(path))); err != nil {
			t.Fatalf("Remove: %v", err)
		}
	}
	steps := []struct {
		name string
		edit func(t *testing.T)
		// parsed is a file the step's refresh must read again.
		parsed string
	}{{
		name: "edits a left-out duplicate and a file below a repeated id, renames and removes",
		edit: func(t *testing.T) {
			writeIssue(t, s, "a/x.md", issueText("X one", "open", "edited while repeated\n"))
			writeIssue(t, s, "b/x/c2.md", issueWith("C2 edited", "open", "aliases: [old-c]\n"))
			writeIssue(t, s, "edit-me.md", issueText("Edit me", "open", "bravoword after the edit\n"))
			remove(t, ".capcom/issues/rename-me.md")
			writeIssue(t, s, "renamed.md", issueWith("Rename me", "open", "deps: [keep]\n"))
			remove(t, ".capcom/issues/remove-me.md")
			writeNote(t, s, "guide/tip.md", "---\ntitle: Tip\naliases: [hint]\n---\nA longer tip.\n")
		},
		parsed: ".capcom/issues/a/x.md",
	}, {
		name: "fixes the repeated id and adds an alias clash",
		edit: func(t *testing.T) {
			remove(t, ".capcom/issues/a/x.md")
			writeIssue(t, s, "d.md", issueWith("D", "open", "aliases: [old-c]\n"))
		},
		parsed: ".capcom/issues/d.md",
	}, {
		name: "repeats the id again and drops the clash and a Note",
		edit: func(t *testing.T) {
			writeIssue(t, s, "a/x.md", issueText("X one again", "open", ""))
			remove(t, ".capcom/issues/d.md")
			remove(t, ".capcom/knowledge/guide/tip.md")
		},
		parsed: ".capcom/issues/a/x.md",
	}}
	for _, step := range steps {
		step.edit(t)

		report := refresh(t, x)
		if _, err := reference.refresh(true); err != nil {
			t.Fatalf("%s: forced rebuild: %v", step.name, err)
		}

		if !slices.Contains(report.parsed, step.parsed) || slices.Contains(report.parsed, ".capcom/issues/keep.md") {
			t.Errorf("%s: parsed %q, want %s and not keep.md", step.name, report.parsed, step.parsed)
		}
		got, want := indexTables(t, x), indexTables(t, reference)
		for table, wantRows := range want {
			if !slices.Equal(got[table], wantRows) {
				t.Errorf("%s: table %s =\n%s\nwant the forced rebuild's\n%s",
					step.name, table, strings.Join(got[table], "\n"), strings.Join(wantRows, "\n"))
			}
		}
		assertFtsRowidsMatchFiles(t, x)
	}
}

// referenceIndex opens an index of the tree s stores in another git dir, for a test to rebuild
// from the same tree and compare with.
func referenceIndex(t *testing.T, s *store.Store) *Index {
	t.Helper()
	gitDir := filepath.Join(t.TempDir(), ".git")
	return openIndex(t, &store.Store{
		Root:         s.Root,
		WorktreeRoot: s.WorktreeRoot,
		GitDir:       gitDir,
		GitCommonDir: gitDir,
		Config:       s.Config,
	})
}

// assertAgreesWithRebuild rebuilds reference from the tree x indexes and fails the test unless x
// holds the same rows, gives the same warnings and reads the same issue nodes.
func assertAgreesWithRebuild(t *testing.T, step string, x, reference *Index) {
	t.Helper()
	rebuilt, err := reference.refresh(true)
	if err != nil {
		t.Fatalf("%s: forced rebuild: %v", step, err)
	}
	got, want := indexTables(t, x), indexTables(t, reference)
	for table, wantRows := range want {
		if !slices.Equal(got[table], wantRows) {
			t.Errorf("%s: table %s =\n%s\nwant the forced rebuild's\n%s",
				step, table, strings.Join(got[table], "\n"), strings.Join(wantRows, "\n"))
		}
	}
	if gotWarnings, wantWarnings := warningStrings(x.Report()), warningStrings(rebuilt); !slices.Equal(gotWarnings, wantWarnings) {
		t.Errorf("%s: warnings = %q, want the forced rebuild's %q", step, gotWarnings, wantWarnings)
	}
	gotNodes, err := x.IssueNodes()
	if err != nil {
		t.Fatalf("%s: IssueNodes: %v", step, err)
	}
	wantNodes, err := reference.IssueNodes()
	if err != nil {
		t.Fatalf("%s: reference IssueNodes: %v", step, err)
	}
	if !reflect.DeepEqual(gotNodes, wantNodes) {
		t.Errorf("%s: issue nodes =\n%+v\nwant the forced rebuild's\n%+v", step, gotNodes, wantNodes)
	}
	assertFtsRowidsMatchFiles(t, x)
}

func TestRefreshAfterWrite_EachWrite_LeavesTheTablesAndNodesOfAForcedRebuild(t *testing.T) {
	t.Parallel()
	s := newClosedRootStore(t)
	writeIssue(t, s, "keep.md", issueWith("Keep", "open", "aliases: [kept-alias]\nlabels: [stays]\n"))
	writeIssue(t, s, "edit-me.md", issueText("Edit me", "open", "alphaword\n"))
	writeIssue(t, s, "rename-me.md", issueWith("Rename me", "open", "deps: [kept-alias]\n"))
	writeIssue(t, s, "zz-last.md", issueText("Last", "open", ""))
	writeNote(t, s, "guide.md", "---\ntitle: Guide\n---\nRead me.\n")
	x := openIndex(t, s, laterClock())
	reference := referenceIndex(t, s)
	// The nodes x keeps from here on are patched by each write refresh, never read whole again.
	if _, err := x.IssueNodes(); err != nil {
		t.Fatalf("IssueNodes: %v", err)
	}
	remove := func(t *testing.T, path string) {
		t.Helper()
		if err := os.Remove(filepath.Join(s.WorktreeRoot, filepath.FromSlash(path))); err != nil {
			t.Fatalf("Remove: %v", err)
		}
	}
	steps := []struct {
		name string
		edit func(t *testing.T)
	}{{
		name: "changes nothing",
		edit: func(*testing.T) {},
	}, {
		name: "adds an issue with an alias and a Note with an issue's id",
		edit: func(t *testing.T) {
			writeIssue(t, s, "new-one.md", issueWith("New one", "open", "aliases: [fresh-name]\n"))
			writeNote(t, s, "keep.md", "---\ntitle: Keep\n---\nA Note.\n")
		},
	}, {
		name: "renames an issue, edits one and adds a child in the middle of the tree",
		edit: func(t *testing.T) {
			remove(t, ".capcom/issues/rename-me.md")
			writeIssue(t, s, "renamed.md", issueWith("Rename me", "open", "deps: [kept-alias]\n"))
			writeIssue(t, s, "edit-me.md", issueText("Edit me", "open", "bravoword after the edit\n"))
			writeIssue(t, s, "keep/child.md", issueText("Child", "open", ""))
		},
	}, {
		name: "closes an issue into the closed root",
		edit: func(t *testing.T) {
			remove(t, ".capcom/issues/keep/child.md")
			writeClosedIssue(t, s, "keep/child.md", closedIssueText("Child"))
		},
	}, {
		name: "adds an alias another issue has as its id",
		edit: func(t *testing.T) {
			writeIssue(t, s, "clash.md", issueWith("Clash", "open", "aliases: [keep]\n"))
		},
	}, {
		name: "removes the clash",
		edit: func(t *testing.T) {
			remove(t, ".capcom/issues/clash.md")
		},
	}, {
		name: "adds an issue whose id another issue has as an alias",
		edit: func(t *testing.T) {
			writeIssue(t, s, "kept-alias.md", issueText("Kept alias", "open", ""))
		},
	}, {
		name: "removes it and adds two issues listing one alias",
		edit: func(t *testing.T) {
			remove(t, ".capcom/issues/kept-alias.md")
			writeIssue(t, s, "twin-a.md", issueWith("Twin A", "open", "aliases: [twin]\n"))
			writeIssue(t, s, "twin-b.md", issueWith("Twin B", "open", "aliases: [twin]\n"))
		},
	}, {
		name: "removes one twin and a Note",
		edit: func(t *testing.T) {
			remove(t, ".capcom/issues/twin-b.md")
			remove(t, ".capcom/knowledge/keep.md")
		},
	}}
	for _, step := range steps {
		step.edit(t)

		if _, err := x.RefreshAfterWrite(); err != nil {
			t.Fatalf("%s: RefreshAfterWrite: %v", step.name, err)
		}

		if x.keptNodes.generation != generationOf(t, x) {
			t.Errorf("%s: kept nodes at generation %q, want the patched ones of %q",
				step.name, x.keptNodes.generation, generationOf(t, x))
		}
		assertAgreesWithRebuild(t, step.name, x, reference)
	}
}

func TestRefreshAfterWrite_AnotherIndexWroteSince_LeavesTheTablesOfAForcedRebuild(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeIssue(t, s, "keep.md", issueText("Keep", "open", ""))
	x := openIndex(t, s, laterClock())
	if _, err := x.IssueNodes(); err != nil {
		t.Fatalf("IssueNodes: %v", err)
	}
	other := openIndex(t, s, laterClock())
	reference := referenceIndex(t, s)
	writeIssue(t, s, "by-other.md", issueText("By the other", "open", ""))
	if _, err := other.Refresh(); err != nil {
		t.Fatalf("other Refresh: %v", err)
	}
	writeIssue(t, s, "by-this.md", issueText("By this one", "open", ""))

	report, err := x.refreshPasses(false, false)

	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if !slices.Equal(report.parsed, []string{".capcom/issues/by-this.md"}) {
		t.Errorf("parsed = %q, want only by-this.md, the one the other index had not indexed", report.parsed)
	}
	assertAgreesWithRebuild(t, "after the other index wrote", x, reference)
}

// racyIndex writes racy-issue.md with title, stamped tick, and opens an index whose clock reads
// a moment later, in the same second, so the file stays racily clean.
func racyIndex(t *testing.T, title string) (*store.Store, *Index) {
	t.Helper()
	s := newStore(t)
	tick := time.Date(2026, 10, 11, 12, 0, 0, 500_000_000, time.UTC)
	path := writeIssue(t, s, "racy-issue.md", issueText(title, "open", ""))
	if err := os.Chtimes(path, tick, tick); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	return s, openIndex(t, s, withClock(func() time.Time { return tick.Add(200 * time.Millisecond) }))
}

func TestRefresh_RacilyCleanFileWithItsRecordedContent_WritesNothing(t *testing.T) {
	t.Parallel()
	_, x := racyIndex(t, "Title A")
	before := generationOf(t, x)

	isChanged := exportedRefresh(t, x)

	if after := generationOf(t, x); isChanged || after != before {
		t.Errorf("Refresh = %v, generation %q then %q; want false and no write", isChanged, before, after)
	}
}

// TestRefresh_RacilyCleanFileEditedKeepingItsStat_IsReadAgain swaps the package's readNodeFile
// seam, so it does not run in parallel.
func TestRefresh_RacilyCleanFileEditedKeepingItsStat_IsReadAgain(t *testing.T) {
	_, x := racyIndex(t, "Title A")
	original := readNodeFile
	t.Cleanup(func() { readNodeFile = original })
	// The file reads as edited while its stat stays the one recorded, as a same-size edit within
	// the recorded tick leaves it.
	readNodeFile = func(name string) ([]byte, error) {
		if filepath.Base(name) == "racy-issue.md" {
			return []byte(issueText("Title B", "open", "")), nil
		}
		return original(name)
	}

	isChanged := exportedRefresh(t, x)

	if title := mustIssue(t, x, "racy-issue").Title; !isChanged || title != "Title B" {
		t.Errorf("Refresh = %v, title %q; want true and the edit seen", isChanged, title)
	}
}

func TestPersistChangedMembership_ChangedNames_DecidesAloneOnlyWhenEachIsClaimedOnce(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		file        string
		content     string
		isPersisted bool
	}{
		{"new id and alias", "fresh.md", issueWith("Fresh", "open", "aliases: [fresh-name]\n"), true},
		{"alias another issue has as its id", "clash.md", issueWith("Clash", "open", "aliases: [keep]\n"), false},
		{"id another issue has as an alias", "kept-alias.md", issueText("Kept alias", "open", ""), false},
		{"alias another issue has as an alias", "twin.md", issueWith("Twin", "open", "aliases: [kept-alias]\n"), false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			writeIssue(t, s, "keep.md", issueWith("Keep", "open", "aliases: [kept-alias]\n"))
			x := openIndex(t, s, laterClock())
			writeIssue(t, s, test.file, test.content)

			isPersisted := persistChangedMembershipOnce(t, x)

			if isPersisted != test.isPersisted {
				t.Errorf("persistChangedMembership = %v, want %v", isPersisted, test.isPersisted)
			}
		})
	}
}

// persistChangedMembershipOnce runs a write refresh of x up to its membership verdicts, then
// persistChangedMembership on the files it changed, and rolls the transaction back.
func persistChangedMembershipOnce(t *testing.T, x *Index) bool {
	t.Helper()
	ctx := context.Background()
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() {
		if err := tx.Rollback(); err != nil {
			t.Errorf("rollback: %v", err)
		}
	}()
	r := x.newRefresher(ctx, tx, x.now().Truncate(racyGranularity))
	found, err := walkStore(x.store, r)
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	recorded, err := r.recordedFiles()
	if err != nil {
		t.Fatalf("recorded files: %v", err)
	}
	var report Report
	if err := r.sync(found, recorded, &report); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if _, err := r.replaceWalkClaims(); err != nil {
		t.Fatalf("walk claims: %v", err)
	}
	isPersisted, err := r.persistChangedMembership(report.parsed, report.removed)
	if err != nil {
		t.Fatalf("persistChangedMembership: %v", err)
	}
	return isPersisted
}
