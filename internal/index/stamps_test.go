package index

import (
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
