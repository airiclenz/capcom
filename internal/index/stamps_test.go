package index

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/airiclenz/capcom/internal/nodefile"
)

// stampsOf reads the Stamps of x.
func stampsOf(t *testing.T, x *Index) Stamps {
	t.Helper()
	stamps, err := x.Stamps()
	if err != nil {
		t.Fatalf("Stamps: %v", err)
	}
	return stamps
}

// generationOf reads the generation of x.
func generationOf(t *testing.T, x *Index) string {
	t.Helper()
	generation, err := x.Generation()
	if err != nil {
		t.Fatalf("Generation: %v", err)
	}
	return generation
}

func TestStamps_IndexedTree_GivesEachIssueAndNoteItsPathAndContentETag(t *testing.T) {
	_, x := noteFixture(t)
	issueContent := issueText("Release flow issue", "open", "Ship the tag.\n")
	noteContent := "---\ntitle: Release flow\n---\nTag, then publish.\n"

	stamps := stampsOf(t, x)

	issue := stamps.Issues["release-flow"]
	if issue.Path != ".capcom/issues/release-flow.md" || issue.ETag != nodefile.ETag([]byte(issueContent)) {
		t.Errorf("issue stamp = %+v, want its path and the etag of its content", issue)
	}
	note := stamps.Notes["release-flow"]
	if note.Path != ".capcom/knowledge/release-flow.md" || note.ETag != nodefile.ETag([]byte(noteContent)) {
		t.Errorf("note stamp = %+v, want its path and the etag of its content", note)
	}
	if len(stamps.Notes) != 3 || len(stamps.Issues) != 1 {
		t.Errorf("stamps hold %d issues and %d notes, want 1 and 3", len(stamps.Issues), len(stamps.Notes))
	}
	if stamps.Generation == "" || stamps.Generation != generationOf(t, x) {
		t.Errorf("stamps generation = %q, want the index's, set", stamps.Generation)
	}
}

func TestStamps_RepeatedID_LeavesBothFilesOut(t *testing.T) {
	s := newStore(t)
	writeIssue(t, s, "top-issue.md", issueText("Top", "open", ""))
	writeIssue(t, s, "top-issue/dup-issue.md", issueText("Nested dup", "open", ""))
	writeIssue(t, s, "dup-issue.md", issueText("Top dup", "open", ""))
	x := openIndex(t, s, laterClock())

	stamps := stampsOf(t, x)

	if _, isStamped := stamps.Issues["dup-issue"]; isStamped || len(stamps.Issues) != 1 {
		t.Errorf("stamped issues = %v, want only top-issue", stamps.Issues)
	}
}

func TestGeneration_RefreshThatWrites_RenewsIt(t *testing.T) {
	s := newStore(t)
	writeIssue(t, s, "first.md", issueText("First", "open", ""))
	x := openIndex(t, s, laterClock())
	before := generationOf(t, x)

	writeIssue(t, s, "second.md", issueText("Second", "open", ""))
	refresh(t, x)

	if after := generationOf(t, x); after == before || after == "" {
		t.Errorf("generation after a refresh that wrote = %q, want a new one (was %q)", after, before)
	}
}

func TestGeneration_RefreshWithNothingToWrite_KeepsIt(t *testing.T) {
	s := newStore(t)
	writeIssue(t, s, "first.md", issueText("First", "open", ""))
	x := openIndex(t, s, laterClock())
	before := generationOf(t, x)

	refresh(t, x)

	if after := generationOf(t, x); after != before {
		t.Errorf("generation after a refresh with nothing to write = %q, want %q", after, before)
	}
}

func TestStamps_FileEdited_ChangesOnlyItsETag(t *testing.T) {
	s := newStore(t)
	writeIssue(t, s, "first.md", issueText("First", "open", ""))
	writeIssue(t, s, "second.md", issueText("Second", "open", ""))
	x := openIndex(t, s, laterClock())
	before := stampsOf(t, x)

	writeIssue(t, s, "first.md", issueText("First, edited", "open", ""))
	refresh(t, x)
	after := stampsOf(t, x)

	if after.Issues["first"].ETag == before.Issues["first"].ETag {
		t.Errorf("first's etag stayed %q after its edit", after.Issues["first"].ETag)
	}
	if after.Issues["second"] != before.Issues["second"] {
		t.Errorf("second's stamp = %+v, want it unchanged at %+v", after.Issues["second"], before.Issues["second"])
	}
}

func TestStampsOf_SomePaths_GivesOnlyTheStampsThere(t *testing.T) {
	_, x := noteFixture(t)
	all := stampsOf(t, x)

	got, err := x.StampsOf([]string{
		".capcom/issues/release-flow.md",
		".capcom/knowledge/release-flow.md",
		".capcom/issues/missing.md",
	})

	if err != nil {
		t.Fatalf("StampsOf: %v", err)
	}
	want := Stamps{
		Generation: all.Generation,
		Issues:     map[string]Stamp{"release-flow": all.Issues["release-flow"]},
		Notes:      map[string]Stamp{"release-flow": all.Notes["release-flow"]},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("StampsOf = %+v, want %+v", got, want)
	}
}

// patchedStamps returns before with the stamps of changed in place of the ones at paths.
func patchedStamps(before, changed Stamps, paths []string) Stamps {
	isChanged := map[string]bool{}
	for _, path := range paths {
		isChanged[path] = true
	}
	patch := func(seen, current map[string]Stamp) map[string]Stamp {
		patched := map[string]Stamp{}
		for id, stamp := range seen {
			if !isChanged[stamp.Path] {
				patched[id] = stamp
			}
		}
		maps.Copy(patched, current)
		return patched
	}
	return Stamps{
		Generation: changed.Generation,
		Issues:     patch(before.Issues, changed.Issues),
		Notes:      patch(before.Notes, changed.Notes),
	}
}

func TestReportStampsChangedSince_WriteRefresh_NamesTheFilesWhoseStampsItChanged(t *testing.T) {
	s := newStore(t)
	writeIssue(t, s, "first.md", issueText("First", "open", ""))
	writeIssue(t, s, "second.md", issueText("Second", "open", ""))
	writeIssue(t, s, "gone.md", issueText("Gone", "open", ""))
	writeIssue(t, s, "keep.md", issueText("Keep", "open", ""))
	writeNote(t, s, "kept-note.md", "---\ntitle: Kept note\n---\n")
	x := openIndex(t, s, laterClock())
	before := stampsOf(t, x)

	writeIssue(t, s, "first.md", issueText("First, edited", "open", ""))
	if err := os.Remove(filepath.Join(s.IssuesDir(), "gone.md")); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	writeIssue(t, s, "keep/second.md", issueText("Second again", "open", ""))
	refresh(t, x)
	paths, left, isKnown := x.Report().StampsChangedSince(before.Generation)

	want := []string{
		".capcom/issues/first.md", ".capcom/issues/gone.md", ".capcom/issues/keep/second.md",
		".capcom/issues/second.md",
	}
	if !isKnown || !slices.Equal(paths, want) {
		t.Fatalf("StampsChangedSince = %v, known %v; want %v, known", paths, isKnown, want)
	}
	after := stampsOf(t, x)
	if left != after.Generation {
		t.Errorf("left generation = %q, want the index's %q", left, after.Generation)
	}
	changed, err := x.StampsOf(paths)
	if err != nil {
		t.Fatalf("StampsOf: %v", err)
	}
	if patched := patchedStamps(before, changed, paths); !reflect.DeepEqual(patched, after) {
		t.Errorf("stamps before, changed ones patched in = %+v, want the stamps after %+v", patched, after)
	}
}

func TestReportStampsChangedSince_RefreshWithNothingToWrite_NamesNoFile(t *testing.T) {
	s := newStore(t)
	writeIssue(t, s, "first.md", issueText("First", "open", ""))
	x := openIndex(t, s, laterClock())
	before := generationOf(t, x)

	refresh(t, x)
	paths, left, isKnown := x.Report().StampsChangedSince(before)

	if !isKnown || len(paths) != 0 || left != before {
		t.Errorf("StampsChangedSince = %v, %q, known %v; want no path, %q, known",
			paths, left, isKnown, before)
	}
}

func TestReportStampsChangedSince_IndexNotAtSince_IsNotKnown(t *testing.T) {
	s := newStore(t)
	writeIssue(t, s, "first.md", issueText("First", "open", ""))
	x := openIndex(t, s, laterClock())
	before := generationOf(t, x)
	writeIssue(t, s, "second.md", issueText("Second", "open", ""))
	refresh(t, x)
	wrote := x.Report()
	found := generationOf(t, x)
	if _, err := x.refresh(true); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	rebuilt := x.Report()

	cases := map[string]struct {
		report Report
		since  string
	}{
		"no generation read":                   {wrote, ""},
		"found at another generation":          {wrote, "another"},
		"rebuilt from the generation it found": {rebuilt, found},
		"rebuilt from an earlier generation":   {rebuilt, before},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			if paths, _, isKnown := test.report.StampsChangedSince(test.since); isKnown {
				t.Errorf("StampsChangedSince(%q) = %v, known; want not known", test.since, paths)
			}
		})
	}
}
