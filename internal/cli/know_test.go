package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/nodefile"
)

// writeNoteFiles writes Note files, named by slash paths below .capcom/knowledge/, creating their
// directories.
func writeNoteFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, ".capcom", "knowledge", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
}

// noteFileETag returns the etag of the Note file at a slash path below .capcom/knowledge/.
func noteFileETag(t *testing.T, root string, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".capcom", "knowledge", filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	return nodefile.ETag(data)
}

// textETag returns the value of the etag: line of a text output, empty when it has none.
func textETag(output string) string {
	for _, line := range strings.Split(output, "\n") {
		if value, isEtag := strings.CutPrefix(line, "etag: "); isEtag {
			return value
		}
	}
	return ""
}

// newKnowStore creates a store holding a three-level Knowledge tree and one issue sharing a
// Note's id.
func newKnowStore(t *testing.T) string {
	t.Helper()
	root := newIssueStore(t, map[string]string{
		"release-flow.md": readIssue("Release flow issue", "open", "", "\nShip the tag.\n"+acceptanceSection),
	})
	writeNoteFiles(t, root, map[string]string{
		"testing-rules.md":                       "---\ntitle: Testing rules\nlabels: [invariant]\n---\n\nTests use real temp dirs.\n",
		"testing-rules/cli-tests.md":             "---\ntitle: CLI tests\n---\n\nThrough runCLI.\n",
		"testing-rules/cli-tests/no-parallel.md": "---\ntitle: No parallel\nrefs: [go.mod]\n---\n\nThe harness changes directory.\n",
		"testing-rules/git-fixtures.md":          "---\ntitle: Git fixtures\n---\n",
		"release-flow.md":                        "---\ntitle: Release flow\nlabels: [process]\n---\n\nTag, then publish.\n",
	})
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return root
}

func TestKnowTree_DepthAndStart_LimitTheOutline(t *testing.T) {
	root := newKnowStore(t)
	cases := []struct {
		args []string
		want string
	}{
		{nil, "release-flow  Release flow\ntesting-rules  Testing rules\n  cli-tests  CLI tests\n" +
			"    no-parallel  No parallel\n  git-fixtures  Git fixtures\n"},
		{[]string{"--depth", "1"}, "release-flow  Release flow\ntesting-rules  Testing rules\n  ... 2 more (--depth 2)\n"},
		{[]string{"testing", "--depth", "1"}, "testing-rules  Testing rules\n  cli-tests  CLI tests\n" +
			"    ... 1 more (--depth 2)\n  git-fixtures  Git fixtures\n"},
		{[]string{"--depth", "2"}, "release-flow  Release flow\ntesting-rules  Testing rules\n  cli-tests  CLI tests\n" +
			"    ... 1 more (--depth 3)\n  git-fixtures  Git fixtures\n"},
		{[]string{"--depth", "3"}, "release-flow  Release flow\ntesting-rules  Testing rules\n  cli-tests  CLI tests\n" +
			"    no-parallel  No parallel\n  git-fixtures  Git fixtures\n"},
		{[]string{"cli-tests"}, "cli-tests  CLI tests\n  no-parallel  No parallel\n"},
	}

	for _, current := range cases {
		stdout, stderr, exitCode := runCLI(t, root, append([]string{"know", "tree"}, current.args...)...)

		if exitCode != ExitOK || stdout != current.want {
			t.Errorf("know tree %v = %d\n%s%s\nwant\n%s", current.args, exitCode, stdout, stderr, current.want)
		}
	}
}

func TestKnowTree_DepthCutJSON_CarriesMoreOnTheCutNote(t *testing.T) {
	root := newKnowStore(t)

	data, _ := decodeEnvelope(t, mustRun(t, root, "know", "tree", "--depth", "1", "--json"))["data"].([]any)

	more := map[string]any{}
	for _, item := range data {
		line, _ := item.(map[string]any)
		more[line["id"].(string)] = line["more"]
	}
	if more["testing-rules"] != float64(2) || more["release-flow"] != nil {
		t.Errorf("know tree --depth 1 --json more = %v; want testing-rules 2, release-flow absent", more)
	}
}

func TestKnowTree_NegativeDepthOrUnknownNote_Fails(t *testing.T) {
	root := newKnowStore(t)

	_, _, depthExit := runCLI(t, root, "know", "tree", "--depth", "-1")
	_, _, unknownExit := runCLI(t, root, "know", "tree", "absent-note")

	if depthExit != ExitUsage || unknownExit != ExitNotFound {
		t.Errorf("exits = %d, %d; want usage then not_found", depthExit, unknownExit)
	}
}

func TestKnowTree_NothingToShow_TextSaysSoOnStderr(t *testing.T) {
	cases := []struct {
		name  string
		notes map[string]string
		want  string
	}{
		{"no Notes", nil, noNotesMessage},
		{"only retired", map[string]string{"old-harness.md": "---\ntitle: Old harness\nretired: true\n---\n"}, notesLeftOutMessage},
		{"only background", map[string]string{"lore.md": "---\ntitle: Lore\nlabels: [background]\n---\n"}, notesLeftOutMessage},
	}

	for _, current := range cases {
		t.Run(current.name, func(t *testing.T) {
			root := newIssueStore(t, nil)
			writeNoteFiles(t, root, current.notes)

			stdout, stderr, exitCode := runCLI(t, root, "know", "tree")

			want := current.want + "\n"
			if exitCode != ExitOK || stdout != "" || stderr != want {
				t.Errorf("exit = %d stdout = %q stderr = %q, want stderr %q", exitCode, stdout, stderr, want)
			}
		})
	}
}

func TestKnowTree_NothingToShowJSON_EnvelopeUnchanged(t *testing.T) {
	root := newIssueStore(t, nil)

	stdout, stderr, exitCode := runCLI(t, root, "know", "tree", "--json")

	want := `{"schema":1,"kind":"know-tree","data":[],"elsewhere":[],"warnings":[]}` + "\n"
	if exitCode != ExitOK || stderr != "" || stdout != want {
		t.Errorf("exit = %d stderr = %q stdout = %q, want stdout %q", exitCode, stderr, stdout, want)
	}
}

func TestKnowShow_WithChildren_ShowsTheNoteThenItsDirectChildren(t *testing.T) {
	root := newKnowStore(t)

	stdout, _, exitCode := runCLI(t, root, "know", "show", "testing-rules", "--with-children", "--json")

	if exitCode != ExitOK {
		t.Fatalf("know show exit = %d\n%s", exitCode, stdout)
	}
	if got := strings.Join(envelopeIDs(t, stdout), ","); got != "testing-rules,cli-tests,git-fixtures" {
		t.Errorf("shown ids = %s", got)
	}
}

func TestKnowShow_SeveralNotes_PrintsEachInTurn(t *testing.T) {
	root := newKnowStore(t)

	stdout, _, exitCode := runCLI(t, root, "know", "show", "release-flow", "no-parallel")
	jsonOut, _, jsonExit := runCLI(t, root, "know", "show", "release-flow", "no-parallel", "--json")

	if exitCode != ExitOK || !strings.HasPrefix(stdout, "id: release-flow\n") ||
		!strings.Contains(stdout, "Tag, then publish.\n\nid: no-parallel\n") {
		t.Errorf("know show exit = %d\n%s", exitCode, stdout)
	}
	if got := strings.Join(envelopeIDs(t, jsonOut), ","); jsonExit != ExitOK || got != "release-flow,no-parallel" {
		t.Errorf("know show --json exit = %d, ids = %s", jsonExit, got)
	}
}

func TestKnowShow_OneOfSeveralMissing_PrintsFoundAndExitsNotFound(t *testing.T) {
	root := newKnowStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "know", "show", "release-flow", "absent", "no-parallel")

	if exitCode != ExitNotFound || !strings.HasPrefix(stdout, "id: release-flow\n") ||
		!strings.Contains(stdout, "\nid: no-parallel\n") ||
		stderr != "capcom: id \"absent\" not found\nhint: capcom know search <text>\n" {
		t.Errorf("exit = %d stderr = %q\nstdout = %q", exitCode, stderr, stdout)
	}
}

func TestKnowShow_OneOfSeveralMissingJSON_CarriesDataAndError(t *testing.T) {
	root := newKnowStore(t)

	stdout, _, exitCode := runCLI(t, root, "know", "show", "--json", "release-flow", "absent")

	envelope := decodeEnvelope(t, stdout)
	errorBody, _ := envelope["error"].(map[string]any)
	data, _ := envelope["data"].([]any)
	if exitCode != ExitNotFound || envelope["kind"] != "note" || errorBody["code"] != string(CodeNotFound) ||
		len(data) != 1 || data[0].(map[string]any)["body"] != "\nTag, then publish.\n" {
		t.Errorf("exit = %d envelope = %v, want release-flow with its body and a not_found error", exitCode, envelope)
	}
}

func TestKnowShow_SeveralMissing_JoinsEachMessageWithItsSuggestions(t *testing.T) {
	root := newKnowStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "know", "show", "cli-testz", "release-flow", "git-setup")

	want := "capcom: id \"cli-testz\" not found, did you mean cli-tests?; " +
		"id \"git-setup\" not found, did you mean git-fixtures?\nhint: capcom know search <text>\n"
	if exitCode != ExitNotFound || !strings.HasPrefix(stdout, "id: release-flow\n") || stderr != want {
		t.Errorf("exit = %d stderr = %q, want %q\nstdout = %q", exitCode, stderr, want, stdout)
	}
}

func TestKnowShow_WithChildrenOnSeveralNotes_ShowsEachThenItsDirectChildren(t *testing.T) {
	root := newKnowStore(t)

	stdout, _, exitCode := runCLI(t, root, "know", "show", "cli-tests", "testing-rules", "--with-children", "--json")

	got := strings.Join(envelopeIDs(t, stdout), ",")
	if exitCode != ExitOK || got != "cli-tests,no-parallel,testing-rules,cli-tests,git-fixtures" {
		t.Errorf("know show exit = %d, shown ids = %s", exitCode, got)
	}
}

// sectionedNote is the body of the Note release-steps: an intro, then H2 sections, one with an H3
// below it and one holding a fenced heading.
const sectionedNote = "\nIntro.\n\n## Steps\n\nTag it.\n\n### Detail\n\nMore.\n\n" +
	"## Example\n\n```\n## not a heading\n```\n\n## Risks\n\nNone.\n"

// newSectionedNoteStore creates newKnowStore's store with the Note release-steps, whose body has
// sections, and its child release-checks, which has a Steps section of its own.
func newSectionedNoteStore(t *testing.T) string {
	t.Helper()
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{
		"release-steps.md":                "---\ntitle: Release steps\n---\n" + sectionedNote,
		"release-steps/release-checks.md": "---\ntitle: Release checks\n---\n\n## Steps\n\nRun the gate.\n",
	})
	return root
}

// releaseStepsFields is the field lines know show prints for the Note release-steps.
func releaseStepsFields(t *testing.T, root string) string {
	t.Helper()
	return "id: release-steps\npath: .capcom/knowledge/release-steps.md\n" +
		"etag: " + noteFileETag(t, root, "release-steps.md") + "\ntitle: Release steps\n"
}

func TestKnowShow_Brief_PrintsTheFieldsOnly(t *testing.T) {
	root := newSectionedNoteStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "know", "show", "release-steps", "--brief")
	jsonOutput := mustRun(t, root, "know", "show", "release-steps", "--brief", "--json")

	if want := releaseStepsFields(t, root); exitCode != ExitOK || stderr != "" || stdout != want {
		t.Errorf("know show --brief exit = %d stderr = %q\nstdout = %q\nwant     %q", exitCode, stderr, stdout, want)
	}
	shown := decodeEnvelope(t, jsonOutput)["data"].([]any)[0].(map[string]any)
	if _, hasBody := shown["body"]; hasBody || shown["id"] != "release-steps" {
		t.Errorf("know show --brief --json data = %v, want the Note without a body", shown)
	}
}

func TestKnowShow_Section_PrintsTheFieldsAndTheChosenSections(t *testing.T) {
	cases := []struct {
		name     string
		sections []string
		wantBody string
	}{
		{
			name:     "one section with its subsection",
			sections: []string{"steps"},
			wantBody: "## Steps\n\nTag it.\n\n### Detail\n\nMore.\n\n",
		},
		{
			name:     "several sections in body order, a fenced heading not ending one",
			sections: []string{"## Risks", "EXAMPLE"},
			wantBody: "## Example\n\n```\n## not a heading\n```\n\n## Risks\n\nNone.\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := newSectionedNoteStore(t)
			args := []string{"know", "show", "release-steps"}
			for _, section := range tc.sections {
				args = append(args, "--section", section)
			}

			stdout, stderr, exitCode := runCLI(t, root, args...)
			jsonOutput := mustRun(t, root, append(args, "--json")...)

			if want := releaseStepsFields(t, root) + "\n" + tc.wantBody; exitCode != ExitOK || stderr != "" ||
				stdout != want {
				t.Errorf("exit = %d stderr = %q\nstdout = %q\nwant     %q", exitCode, stderr, stdout, want)
			}
			shown := decodeEnvelope(t, jsonOutput)["data"].([]any)[0].(map[string]any)
			if shown["body"] != tc.wantBody {
				t.Errorf("--json body = %q, want %q", shown["body"], tc.wantBody)
			}
		})
	}
}

func TestKnowShow_SectionWithChildren_CutsEachNoteAlike(t *testing.T) {
	root := newSectionedNoteStore(t)

	stdout := mustRun(t, root, "know", "show", "release-steps", "--with-children", "--section", "steps", "--json")

	data := decodeEnvelope(t, stdout)["data"].([]any)
	bodies := make([]any, 0, len(data))
	for _, item := range data {
		bodies = append(bodies, item.(map[string]any)["body"])
	}
	want := []any{"## Steps\n\nTag it.\n\n### Detail\n\nMore.\n\n", "## Steps\n\nRun the gate.\n"}
	if !slices.Equal(bodies, want) {
		t.Errorf("--with-children --section bodies = %q, want %q", bodies, want)
	}
}

func TestKnowShow_SectionMissing_FailsThatNoteNamingItsHeadings(t *testing.T) {
	root := newSectionedNoteStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "know", "show", "release-flow", "release-steps", "--section", "risks")
	jsonOutput, _, _ := runCLI(t, root, "know", "show", "release-flow", "release-steps", "--section", "risks", "--json")

	wantMessage := `.capcom/knowledge/release-flow.md: no section "risks"; the body has no headings`
	if want := releaseStepsFields(t, root) + "\n## Risks\n\nNone.\n"; exitCode != ExitError || stdout != want ||
		!strings.HasPrefix(stderr, "capcom: "+wantMessage+"\n") {
		t.Errorf("exit = %d stderr = %q\nstdout = %q\nwant     %q", exitCode, stderr, stdout, want)
	}
	errorBody, _ := decodeEnvelope(t, jsonOutput)["error"].(map[string]any)
	if got := envelopeIDs(t, jsonOutput); !slices.Equal(got, []string{"release-steps"}) ||
		errorBody["code"] != string(CodeInvalid) || errorBody["message"] != wantMessage {
		t.Errorf("--json ids = %v error = %v, want release-steps and the invalid failure", got, errorBody)
	}
}

func TestKnowShow_SectionMissing_NamesTheNotesHeadings(t *testing.T) {
	root := newSectionedNoteStore(t)

	_, stderr, exitCode := runCLI(t, root, "know", "show", "release-steps", "--section", "plan")

	want := `capcom: .capcom/knowledge/release-steps.md: no section "plan"; ` +
		"its headings are Steps, Detail, Example, Risks\n"
	if exitCode != ExitError || !strings.HasPrefix(stderr, want) {
		t.Errorf("exit = %d stderr = %q, want the prefix %q", exitCode, stderr, want)
	}
}

func TestKnowShow_BriefWithSection_ExitsUsage(t *testing.T) {
	root := newSectionedNoteStore(t)

	_, _, exitCode := runCLI(t, root, "know", "show", "release-steps", "--brief", "--section", "steps")

	if exitCode != ExitUsage {
		t.Errorf("know show --brief --section exit = %d, want %d", exitCode, ExitUsage)
	}
}

func TestKnowShow_Text_PrintsFrontmatterThenBody(t *testing.T) {
	root := newKnowStore(t)

	stdout, _, exitCode := runCLI(t, root, "know", "show", "no-parallel")

	want := "id: no-parallel\npath: .capcom/knowledge/testing-rules/cli-tests/no-parallel.md\n" +
		"etag: " + noteFileETag(t, root, "testing-rules/cli-tests/no-parallel.md") + "\nparent: cli-tests\n" +
		"title: No parallel\nrefs: [go.mod]\n\nThe harness changes directory.\n"
	if exitCode != ExitOK || stdout != want {
		t.Errorf("know show = %d\n%s\nwant\n%s", exitCode, stdout, want)
	}
}

func TestKnowShow_CitationSpelling_Resolves(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{"adr-0076.md": "---\ntitle: ADR 0076\n---\n"})

	stdout, stderr, exitCode := runCLI(t, root, "know", "show", "ADR 0076")

	if exitCode != ExitOK || !strings.HasPrefix(stdout, "id: adr-0076\n") {
		t.Errorf("know show \"ADR 0076\" = %d\n%s%s", exitCode, stdout, stderr)
	}
}

func TestKnowShow_ByTitle_ResolvesTheNote(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{"rel-flow.md": "---\ntitle: \"Release steps: tag then publish\"\n---\n"})
	for _, arg := range []string{"Release steps", "rel flow!"} {
		t.Run(arg, func(t *testing.T) {
			stdout, stderr, exitCode := runCLI(t, root, "know", "show", arg)

			if exitCode != ExitOK || !strings.HasPrefix(stdout, "id: rel-flow\n") {
				t.Errorf("know show %q = %d\n%s%s", arg, exitCode, stdout, stderr)
			}
		})
	}
}

func TestKnowShow_TitleOfSeveralNotesJSON_NotFoundNamingBoth(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{
		"steps-one.md": "---\ntitle: Release steps\n---\n",
		"steps-two.md": "---\ntitle: release steps\n---\n",
	})

	stdout, _, exitCode := runCLI(t, root, "know", "show", "--json", "Release steps")

	errorBody, _ := decodeEnvelope(t, stdout)["error"].(map[string]any)
	message, _ := errorBody["message"].(string)
	if exitCode != ExitNotFound || errorBody["code"] != string(CodeNotFound) ||
		!strings.Contains(message, "steps-one") || !strings.Contains(message, "steps-two") {
		t.Errorf("exit = %d error = %v, want not_found naming steps-one and steps-two", exitCode, errorBody)
	}
}

func TestKnowShow_AmbiguousPrefix_FailsAsBefore(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{
		"adr-0001.md": "---\ntitle: adr\n---\n",
		"adr-0002.md": "---\ntitle: ADR 0002\n---\n",
	})

	_, stderr, exitCode := runCLI(t, root, "know", "show", "adr")

	want := "capcom: ambiguous id prefix \"adr\": matches adr-0001, adr-0002\nhint: capcom know show --help\n"
	if exitCode != ExitError || stderr != want {
		t.Errorf("exit = %d stderr = %q, want %d and %q", exitCode, stderr, ExitError, want)
	}
}

func TestKnowShow_UnknownID_SuggestsTheClosestNoteIDs(t *testing.T) {
	root := newKnowStore(t)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"a Note id", []string{"know", "show", "cli-testz"}, "capcom: id \"cli-testz\" not found; did you mean cli-tests?\nhint: capcom know search <text>\n"},
		{"a shared word", []string{"know", "show", "git-setup"}, "capcom: id \"git-setup\" not found; did you mean git-fixtures?\nhint: capcom know search <text>\n"},
		{"never an issue id", []string{"show", "cli-testz"}, "capcom: id \"cli-testz\" not found\nhint: capcom search <text>\n"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, stderr, exitCode := runCLI(t, root, testCase.args...)

			if exitCode != ExitNotFound || stderr != testCase.want {
				t.Errorf("%v exit = %d stderr = %q, want %q", testCase.args, exitCode, stderr, testCase.want)
			}
		})
	}
}

func TestKnowShow_UnknownID_HintsKnowSearch(t *testing.T) {
	root := newKnowStore(t)

	assertFailureHint(t, root, "capcom know search <text>", "know", "show", "cli-testz")
}

func TestKnowUpdate_EmptyTitle_HintsItsHelpNotCapcomCheck(t *testing.T) {
	root := newKnowStore(t)

	assertFailureHint(t, root, "capcom know update --help", "know", "update", "release-flow", "--title", "")
}

func TestKnowShow_UnknownIDJSON_CarriesSuggestions(t *testing.T) {
	root := newKnowStore(t)

	stdout, _, exitCode := runCLI(t, root, "know", "show", "--json", "release-flwo")

	errorBody, _ := decodeEnvelope(t, stdout)["error"].(map[string]any)
	suggestions, _ := errorBody["suggestions"].([]any)
	if exitCode != ExitNotFound || len(suggestions) != 1 || suggestions[0] != "release-flow" {
		t.Errorf("exit = %d error = %v, want suggestions [release-flow]", exitCode, errorBody)
	}
}

func TestKnowUpdate_UnknownSuccessor_SuggestsTheClosestNoteID(t *testing.T) {
	root := newKnowStore(t)

	_, stderr, exitCode := runCLI(t, root, "know", "update", "release-flow", "--add-superseded-by", "cli-testz")

	if exitCode != ExitNotFound || !strings.HasSuffix(stderr, "; did you mean cli-tests?\nhint: capcom know search <text>\n") {
		t.Errorf("know update exit = %d stderr = %q, want cli-tests suggested", exitCode, stderr)
	}
}

func TestKnowShow_CitationSpellingNotFound_QuotesTheArgumentAsTyped(t *testing.T) {
	root := newKnowStore(t)

	_, stderr, exitCode := runCLI(t, root, "know", "show", "ADR 9999")

	if exitCode != ExitNotFound || stderr != "capcom: id \"ADR 9999\" not found\nhint: capcom know search <text>\n" {
		t.Errorf("know show \"ADR 9999\" = %d, stderr %q", exitCode, stderr)
	}
}

func TestKnowShow_PrintsEtag_MatchingTheFile(t *testing.T) {
	root := newKnowStore(t)
	want := noteFileETag(t, root, "testing-rules.md")

	textOutput := mustRun(t, root, "know", "show", "testing-rules")
	jsonData, _ := decodeEnvelope(t, mustRun(t, root, "know", "show", "testing-rules", "--json"))["data"].([]any)

	jsonEtag, _ := jsonData[0].(map[string]any)["etag"].(string)
	if textEtag := textETag(textOutput); textEtag != want || jsonEtag != want {
		t.Errorf("etags = text %q json %q; want %q", textEtag, jsonEtag, want)
	}
}

func TestKnowShow_FileRewrittenAtSameSizeAndMtime_PrintsTheBytesItsEtagNames(t *testing.T) {
	root := newKnowStore(t)
	path := filepath.Join(root, ".capcom", "knowledge", "stale-view.md")
	past := time.Now().Add(-time.Hour)
	rewriteKeepingTimes(t, path, "---\ntitle: Old title\n---\n\nOld body.\n", past)
	mustRun(t, root, "know", "show", "stale-view")
	newContent := "---\ntitle: New title\n---\n\nNew body.\n"
	rewriteKeepingTimes(t, path, newContent, past)
	want := nodefile.ETag([]byte(newContent))

	textOutput := mustRun(t, root, "know", "show", "stale-view")
	jsonData, _ := decodeEnvelope(t, mustRun(t, root, "know", "show", "stale-view", "--json"))["data"].([]any)

	if !strings.Contains(textOutput, "title: New title\n") || !strings.HasSuffix(textOutput, "\nNew body.\n") ||
		textETag(textOutput) != want {
		t.Errorf("know show text = %q; want title New title, body New body. and etag %q", textOutput, want)
	}
	shown, _ := jsonData[0].(map[string]any)
	if shown["title"] != "New title" || shown["body"] != "\nNew body.\n" || shown["etag"] != want {
		t.Errorf("know show --json data = %v; want title New title, body New body. and etag %q", shown, want)
	}
}

func TestKnowSearch_JSON_CarriesNoEtag(t *testing.T) {
	root := newKnowStore(t)

	jsonData, _ := decodeEnvelope(t, mustRun(t, root, "know", "search", "harness", "--json"))["data"].([]any)

	if _, hasEtag := jsonData[0].(map[string]any)["etag"]; hasEtag {
		t.Errorf("know search --json data = %v; want no etag", jsonData[0])
	}
}

// newRetiredKnowStore extends newKnowStore with a retired top-level Note superseded by
// testing-rules, its current child, and a retired leaf under testing-rules.
func newRetiredKnowStore(t *testing.T) string {
	t.Helper()
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{
		"old-harness.md": "---\ntitle: Old harness\nretired: true\nsuperseded-by: [testing-rules]\n---\n\n" +
			"The harness of old.\n",
		"old-harness/old-fixtures.md":    "---\ntitle: Old fixtures\n---\n\nFixtures of the harness.\n",
		"testing-rules/legacy-runner.md": "---\ntitle: Legacy runner\nretired: true\n---\n",
	})
	return root
}

func TestKnowTree_RetiredSubtrees_LeftOutUnlessRetired(t *testing.T) {
	root := newRetiredKnowStore(t)
	cases := []struct {
		args []string
		want string
	}{
		{nil, "release-flow  Release flow\ntesting-rules  Testing rules\n  cli-tests  CLI tests\n" +
			"    no-parallel  No parallel\n  git-fixtures  Git fixtures\n"},
		{[]string{"--retired"}, "old-harness  Old harness\n  old-fixtures  Old fixtures\n" +
			"release-flow  Release flow\ntesting-rules  Testing rules\n  cli-tests  CLI tests\n" +
			"    no-parallel  No parallel\n  git-fixtures  Git fixtures\n  legacy-runner  Legacy runner\n"},
		{[]string{"old-harness"}, "old-harness  Old harness\n"},
		{[]string{"old-harness", "--retired"}, "old-harness  Old harness\n  old-fixtures  Old fixtures\n"},
		{[]string{"--depth", "1"}, "release-flow  Release flow\ntesting-rules  Testing rules\n  ... 2 more (--depth 2)\n"},
		{[]string{"--depth", "1", "--retired"}, "old-harness  Old harness\n  ... 1 more (--depth 2)\n" +
			"release-flow  Release flow\ntesting-rules  Testing rules\n  ... 3 more (--depth 2)\n"},
	}

	for _, current := range cases {
		stdout, stderr, exitCode := runCLI(t, root, append([]string{"know", "tree"}, current.args...)...)

		if exitCode != ExitOK || stdout != current.want {
			t.Errorf("know tree %v = %d\n%s%s\nwant\n%s", current.args, exitCode, stdout, stderr, current.want)
		}
	}
}

// newBackgroundKnowStore extends newRetiredKnowStore with a background child of testing-rules
// and a current Note below it.
func newBackgroundKnowStore(t *testing.T) string {
	t.Helper()
	root := newRetiredKnowStore(t)
	writeNoteFiles(t, root, map[string]string{
		"testing-rules/flaky-history.md":            "---\ntitle: Flaky history\nlabels: [background]\n---\n",
		"testing-rules/flaky-history/quarantine.md": "---\ntitle: Quarantine\n---\n",
	})
	return root
}

func TestKnowTree_BackgroundSubtrees_LeftOutUnlessBackground(t *testing.T) {
	root := newBackgroundKnowStore(t)
	currentLines := "release-flow  Release flow\ntesting-rules  Testing rules\n  cli-tests  CLI tests\n" +
		"    no-parallel  No parallel\n"
	backgroundLines := "  flaky-history  Flaky history\n    quarantine  Quarantine\n"
	cases := []struct {
		args []string
		want string
	}{
		{nil, currentLines + "  git-fixtures  Git fixtures\n"},
		{[]string{"--background"}, currentLines + backgroundLines + "  git-fixtures  Git fixtures\n"},
		{[]string{"--retired"}, "old-harness  Old harness\n  old-fixtures  Old fixtures\n" + currentLines +
			"  git-fixtures  Git fixtures\n  legacy-runner  Legacy runner\n"},
		{[]string{"--retired", "--background"}, "old-harness  Old harness\n  old-fixtures  Old fixtures\n" +
			currentLines + backgroundLines + "  git-fixtures  Git fixtures\n  legacy-runner  Legacy runner\n"},
		{[]string{"flaky-history"}, "flaky-history  Flaky history\n  quarantine  Quarantine\n"},
		{[]string{"--depth", "1"}, "release-flow  Release flow\ntesting-rules  Testing rules\n  ... 2 more (--depth 2)\n"},
		{[]string{"--depth", "1", "--background"}, "release-flow  Release flow\ntesting-rules  Testing rules\n" +
			"  ... 3 more (--depth 2)\n"},
	}

	for _, current := range cases {
		stdout, stderr, exitCode := runCLI(t, root, append([]string{"know", "tree"}, current.args...)...)

		if exitCode != ExitOK || stdout != current.want {
			t.Errorf("know tree %v = %d\n%s%s\nwant\n%s", current.args, exitCode, stdout, stderr, current.want)
		}
	}
}

func TestKnowTree_JSON_LeavesOutBackgroundUnlessBackground(t *testing.T) {
	root := newBackgroundKnowStore(t)

	current := envelopeIDs(t, mustRun(t, root, "know", "tree", "--json"))
	withBackground := envelopeIDs(t, mustRun(t, root, "know", "tree", "--background", "--json"))

	if got := strings.Join(current, ","); got != "release-flow,testing-rules,cli-tests,no-parallel,git-fixtures" {
		t.Errorf("know tree --json ids = %s; want no flaky-history or quarantine", got)
	}
	want := "release-flow,testing-rules,cli-tests,no-parallel,flaky-history,quarantine,git-fixtures"
	if got := strings.Join(withBackground, ","); got != want {
		t.Errorf("know tree --background --json ids = %s; want %s", got, want)
	}
}

func TestKnowTree_ChildOfUnparseableParent_PrintsAsRoot(t *testing.T) {
	currentLines := "testing-rules  Testing rules\n  cli-tests  CLI tests\n    no-parallel  No parallel\n" +
		"  git-fixtures  Git fixtures\n"
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{
			"below a current Note",
			map[string]string{"testing-rules/cli-tests.md": "no frontmatter here\n"},
			"no-parallel  No parallel\nrelease-flow  Release flow\ntesting-rules  Testing rules\n" +
				"  git-fixtures  Git fixtures\n",
		},
		{
			"inside a background subtree",
			map[string]string{
				"testing-rules/flaky-history/quarantine.md":              "no frontmatter here\n",
				"testing-rules/flaky-history/quarantine/retry-budget.md": "---\ntitle: Retry budget\n---\n",
			},
			"release-flow  Release flow\nretry-budget  Retry budget\n" + currentLines,
		},
		{
			"inside a retired subtree",
			map[string]string{
				"old-harness/old-fixtures.md":              "no frontmatter here\n",
				"old-harness/old-fixtures/fixture-dump.md": "---\ntitle: Fixture dump\n---\n",
			},
			"fixture-dump  Fixture dump\nrelease-flow  Release flow\n" + currentLines,
		},
	}

	for _, current := range cases {
		root := newBackgroundKnowStore(t)
		writeNoteFiles(t, root, current.files)

		stdout, stderr, exitCode := runCLI(t, root, "know", "tree")

		// The unusable file's warning precedes the outline.
		if exitCode != ExitOK || !strings.HasPrefix(stdout, "warning: ") || !strings.HasSuffix(stdout, "\n"+current.want) {
			t.Errorf("%s: know tree = %d\n%s%s\nwant\nwarning: ...\n%s", current.name, exitCode, stdout, stderr, current.want)
		}
	}
}

func TestKnowTree_ChildOfLeftOutParent_LeftOutWithWarning(t *testing.T) {
	cases := []struct {
		name    string
		files   map[string]string
		want    string
		warning string
	}{
		{
			"below a repeated id",
			map[string]string{"release-flow/cli-tests.md": "---\ntitle: CLI tests again\n---\n"},
			"release-flow  Release flow\ntesting-rules  Testing rules\n  git-fixtures  Git fixtures\n",
			".capcom/knowledge/testing-rules/cli-tests: directory left out: its node file cli-tests.md has a duplicate id\n",
		},
		{
			"below an invalid id",
			map[string]string{
				"testing-rules/Bad_Name.md":            "---\ntitle: Bad name\n---\n",
				"testing-rules/Bad_Name/child-note.md": "---\ntitle: Child note\n---\n",
			},
			"release-flow  Release flow\ntesting-rules  Testing rules\n  cli-tests  CLI tests\n" +
				"    no-parallel  No parallel\n  git-fixtures  Git fixtures\n",
			".capcom/knowledge/testing-rules/Bad_Name: directory left out: its node file Bad_Name.md has an invalid id\n",
		},
	}

	for _, current := range cases {
		root := newBackgroundKnowStore(t)
		writeNoteFiles(t, root, current.files)

		stdout, stderr, exitCode := runCLI(t, root, "know", "tree")

		// The warnings precede the outline, path-sorted, so the directory's may not be the first.
		if exitCode != ExitOK || !strings.HasPrefix(stdout, "warning: ") || !strings.HasSuffix(stdout, "\n"+current.want) ||
			!strings.Contains(stdout, current.warning) {
			t.Errorf("%s: know tree = %d\n%s%s\nwant\nwarning: ...\n%sand %q",
				current.name, exitCode, stdout, stderr, current.want, current.warning)
		}
	}
}

func TestKnowShow_WithChildren_ShowsBackgroundChildren(t *testing.T) {
	root := newBackgroundKnowStore(t)

	stdout := mustRun(t, root, "know", "show", "testing-rules", "--with-children", "--json")

	if got := strings.Join(envelopeIDs(t, stdout), ","); got != "testing-rules,cli-tests,flaky-history,git-fixtures" {
		t.Errorf("know show --with-children ids = %s; want testing-rules,cli-tests,flaky-history,git-fixtures", got)
	}
}

func TestKnowSearch_RetiredSubtrees_LeftOutUnlessRetired(t *testing.T) {
	root := newRetiredKnowStore(t)

	current := envelopeIDs(t, mustRun(t, root, "know", "search", "harness", "--json"))
	withRetired := envelopeIDs(t, mustRun(t, root, "know", "search", "harness", "--retired", "--json"))

	slices.Sort(withRetired)
	if got := strings.Join(current, ","); got != "no-parallel" {
		t.Errorf("know search harness ids = %s; want no-parallel", got)
	}
	if got := strings.Join(withRetired, ","); got != "no-parallel,old-fixtures,old-harness" {
		t.Errorf("know search harness --retired ids = %s; want no-parallel,old-fixtures,old-harness", got)
	}
}

func TestKnowShow_WithChildren_RetiredChildrenLeftOutUnlessRetired(t *testing.T) {
	root := newRetiredKnowStore(t)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"testing-rules"}, "testing-rules,cli-tests,git-fixtures"},
		{[]string{"testing-rules", "--retired"}, "testing-rules,cli-tests,git-fixtures,legacy-runner"},
		{[]string{"old-harness"}, "old-harness"},
		{[]string{"old-harness", "--retired"}, "old-harness,old-fixtures"},
	}

	for _, current := range cases {
		args := append([]string{"know", "show", "--with-children", "--json"}, current.args...)
		stdout, stderr, exitCode := runCLI(t, root, args...)

		if exitCode != ExitOK {
			t.Fatalf("know show %v exit = %d\n%s%s", current.args, exitCode, stdout, stderr)
		}
		if got := strings.Join(envelopeIDs(t, stdout), ","); got != current.want {
			t.Errorf("know show %v ids = %s; want %s", current.args, got, current.want)
		}
	}
}

func TestKnowShow_RetiredNote_PrintsRetiredAndSupersededBy(t *testing.T) {
	root := newRetiredKnowStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "know", "show", "old-harness")

	want := "id: old-harness\npath: .capcom/knowledge/old-harness.md\n" +
		"etag: " + noteFileETag(t, root, "old-harness.md") + "\ntitle: Old harness\n" +
		"retired: true\nsuperseded-by: [testing-rules]\n\nThe harness of old.\n"
	if exitCode != ExitOK || stdout != want {
		t.Errorf("know show = %d\n%s%s\nwant\n%s", exitCode, stdout, stderr, want)
	}
}

func TestKnowShow_JSON_CarriesRetiredAndSupersededBy(t *testing.T) {
	root := newRetiredKnowStore(t)

	retiredData, _ := decodeEnvelope(t, mustRun(t, root, "know", "show", "old-harness", "--json"))["data"].([]any)
	currentData, _ := decodeEnvelope(t, mustRun(t, root, "know", "show", "testing-rules", "--json"))["data"].([]any)

	retired := retiredData[0].(map[string]any)
	current := currentData[0].(map[string]any)
	if retired["retired"] != true || fmt.Sprint(retired["superseded_by"]) != "[testing-rules]" {
		t.Errorf("retired note data = %v; want retired true, superseded_by [testing-rules]", retired)
	}
	supersededBy, isList := current["superseded_by"].([]any)
	if _, hasRetired := current["retired"]; hasRetired || !isList || len(supersededBy) != 0 {
		t.Errorf("current note data = %v; want no retired, superseded_by []", current)
	}
}

func TestKnowAdd_PrintsEtag(t *testing.T) {
	root := newKnowStore(t)

	textOutput := mustRun(t, root, "know", "add", "--id", "seed-repos", "--title", "Seed repos", "--parent", "git-fixtures")
	jsonOutput := mustRun(t, root, "know", "add", "--id", "api-design", "--title", "API design", "--json")

	textWant := noteFileETag(t, root, "testing-rules/git-fixtures/seed-repos.md")
	jsonData, _ := decodeEnvelope(t, jsonOutput)["data"].(map[string]any)
	jsonEtag, _ := jsonData["etag"].(string)
	if textEtag := textETag(textOutput); textEtag != textWant {
		t.Errorf("know add text etag = %q; want %q\n%s", textEtag, textWant, textOutput)
	}
	if jsonWant := noteFileETag(t, root, "api-design.md"); jsonEtag != jsonWant {
		t.Errorf("know add --json etag = %q; want %q\n%s", jsonEtag, jsonWant, jsonOutput)
	}
}

func TestKnowAdd_Nested_WritesTheNoteBelowItsParent(t *testing.T) {
	root := newKnowStore(t)
	bodyFile := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(bodyFile, []byte("Seed the fixture with git init."), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	stdout, stderr, exitCode := runCLI(t, root, "know", "add", "--id", "seed-repos", "--title", "Seed repos",
		"--parent", "git-fixtures", "--label", "cli,cli", "--ref", "go.mod", "--ref", "go.mod#module", "--body-file", bodyFile)

	if exitCode != ExitOK {
		t.Fatalf("know add exit = %d\n%s%s", exitCode, stdout, stderr)
	}
	name := "testing-rules/git-fixtures/seed-repos.md"
	data, err := os.ReadFile(filepath.Join(root, ".capcom", "knowledge", filepath.FromSlash(name)))
	want := "---\ntitle: Seed repos\nlabels: [cli]\nrefs: [go.mod, go.mod#module]\n---\n\nSeed the fixture with git init.\n"
	if err != nil || string(data) != want {
		t.Errorf("note file = %q, %v; want %q", data, err, want)
	}
	if !strings.Contains(stdout, "path: .capcom/knowledge/"+name) {
		t.Errorf("stdout = %s", stdout)
	}
	if tree := mustRun(t, root, "know", "tree", "git-fixtures"); tree != "git-fixtures  Git fixtures\n  seed-repos  Seed repos\n" {
		t.Errorf("know tree after add = %s", tree)
	}
}

func TestKnowAdd_OneWordID_Writes(t *testing.T) {
	root := newKnowStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "know", "add", "--id", "turn", "--title", "Turn")

	if exitCode != ExitOK {
		t.Fatalf("know add exit = %d\n%s%s", exitCode, stdout, stderr)
	}
	data, err := os.ReadFile(filepath.Join(root, ".capcom", "knowledge", "turn.md"))
	if want := "---\ntitle: Turn\n---\n"; err != nil || string(data) != want {
		t.Errorf("turn.md = %q, %v; want %q", data, err, want)
	}
}

func TestKnowAdd_RefusedInputs_FailWithoutWriting(t *testing.T) {
	root := newKnowStore(t)
	cases := []struct {
		args     []string
		exitCode int
	}{
		{[]string{"--id", "cli-tests", "--title", "Again"}, ExitError},
		{[]string{"--id", "release-flow", "--title", "Clashes with the note, not the issue"}, ExitError},
		{[]string{"--id", "escaping-ref", "--title", "Out", "--ref", "../outside.go"}, ExitError},
		{[]string{"--id", "fix-the-login-timeout-race", "--title", "Five-word id"}, ExitError},
		{[]string{"--id", "orphan-note", "--title", "Orphan", "--parent", "absent-note"}, ExitNotFound},
	}

	for _, current := range cases {
		stdout, _, exitCode := runCLI(t, root, append([]string{"know", "add", "--json"}, current.args...)...)

		if exitCode != current.exitCode {
			t.Errorf("know add %v exit = %d, want %d\n%s", current.args, exitCode, current.exitCode, stdout)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".capcom", "knowledge", "escaping-ref.md")); !os.IsNotExist(err) {
		t.Errorf("escaping-ref.md was written: %v", err)
	}
}

func TestKnowAdd_Body_WritesTheTextVerbatim(t *testing.T) {
	root := newKnowStore(t)
	body := "Costs $5 with `make gate`.\nSecond line"

	_, stderr, exitCode := runCLI(t, root, "know", "add", "--id", "gate-cost", "--title", "Gate cost", "--body", body)

	want := "---\ntitle: Gate cost\n---\n\n" + body + "\n"
	if got := readNoteFile(t, root, "gate-cost.md"); exitCode != ExitOK || got != want {
		t.Errorf("know add --body = %d %q, note file = %q; want %q", exitCode, stderr, got, want)
	}
}

func TestKnowAdd_BodyWithBodyFile_IsAUsageErrorWithoutWriting(t *testing.T) {
	root := newKnowStore(t)

	_, stderr, exitCode := runCLI(t, root, "know", "add", "--id", "two-bodies", "--title", "Two bodies",
		"--body", "inline", "--body-file", writeInputFile(t, "from a file"))

	if exitCode != ExitUsage || !strings.Contains(stderr, "[body body-file]") {
		t.Errorf("know add --body --body-file = %d, stderr %q; want usage naming both flags", exitCode, stderr)
	}
	if noteFileExists(t, root, "two-bodies.md") {
		t.Error("two-bodies.md was written although --body and --body-file clash")
	}
}

func TestKnowAdd_BlankTitle_FailsInvalidWithoutWriting(t *testing.T) {
	root := newKnowStore(t)

	stdout, _, exitCode := runCLI(t, root, "know", "add", "--json", "--id", "blank-title", "--title", " ")

	failure, _ := decodeEnvelope(t, stdout)["error"].(map[string]any)
	if exitCode != ExitError || failure["code"] != string(CodeInvalid) ||
		failure["path"] != ".capcom/knowledge/blank-title.md" || failure["message"] != "title is required" {
		t.Errorf("exit = %d error = %v, want invalid at blank-title.md with %q", exitCode, failure, "title is required")
	}
	if noteFileExists(t, root, "blank-title.md") {
		t.Error("blank-title.md was written although its title is blank")
	}
}

// writeIgnoredLog writes a .gitignore ignoring *.log and the ignored file build.log at root.
func writeIgnoredLog(t *testing.T, root string) {
	t.Helper()
	for name, content := range map[string]string{".gitignore": "*.log\n", "build.log": "ignored\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
}

func TestKnowAdd_GitDirRef_FailsNamingTheRefWithoutWriting(t *testing.T) {
	root := newKnowStore(t)
	args := []string{"know", "add", "--id", "lock-notes", "--title", "Lock notes", "--ref", "go.mod", "--ref", ".git/HEAD"}
	wantMessage := `ref ".git/HEAD" is inside the git directory, which a clone does not share`

	_, stderr, exitCode := runCLI(t, root, args...)
	jsonOut, _, jsonExit := runCLI(t, root, append(args, "--json")...)

	if exitCode != ExitError || stderr != "capcom: "+wantMessage+"\nhint: capcom know add --help\n" {
		t.Errorf("know add = %d, stderr %q; want 1 with %q", exitCode, stderr, wantMessage)
	}
	failure, _ := decodeEnvelope(t, jsonOut)["error"].(map[string]any)
	if jsonExit != ExitError || failure["code"] != string(CodeInvalid) || failure["message"] != wantMessage {
		t.Errorf("know add --json = %d, error %v; want invalid with %q", jsonExit, failure, wantMessage)
	}
	if noteFileExists(t, root, "lock-notes.md") {
		t.Error("lock-notes.md was written although a ref is inside the git directory")
	}
}

func TestKnowAdd_MissingAndIgnoredRefs_WarnAndWrite(t *testing.T) {
	root := newKnowStore(t)
	writeIgnoredLog(t, root)

	stdout, stderr, exitCode := runCLI(t, root, "know", "add", "--id", "build-notes", "--title", "Build notes",
		"--ref", "go.mod", "--ref", "gone.go", "--ref", "build.log")
	jsonOut, _, jsonExit := runCLI(t, root, "know", "add", "--id", "more-build-notes", "--title", "More",
		"--ref", "gone.go", "--ref", "build.log", "--json")

	wantWarnings := "warning: .capcom/knowledge/build-notes.md: ref \"gone.go\": no such file or directory\n" +
		"warning: .capcom/knowledge/build-notes.md: ref \"build.log\": is ignored by git, so a clone does not have it\n"
	if exitCode != ExitOK || !strings.HasPrefix(stdout, wantWarnings) {
		t.Errorf("know add = %d\n%s%s\nwant the warnings\n%s", exitCode, stdout, stderr, wantWarnings)
	}
	if got, want := readNoteFile(t, root, "build-notes.md"), "---\ntitle: Build notes\nrefs: [go.mod, gone.go, build.log]\n---\n"; got != want {
		t.Errorf("build-notes.md = %q; want %q", got, want)
	}
	warnings, _ := decodeEnvelope(t, jsonOut)["warnings"].([]any)
	wantJSON := []any{
		`.capcom/knowledge/more-build-notes.md: ref "gone.go": no such file or directory`,
		`.capcom/knowledge/more-build-notes.md: ref "build.log": is ignored by git, so a clone does not have it`,
	}
	if jsonExit != ExitOK || !slices.Equal(warnings, wantJSON) {
		t.Errorf("know add --json = %d, warnings %v; want %v", jsonExit, warnings, wantJSON)
	}
	if !noteFileExists(t, root, "more-build-notes.md") {
		t.Error("more-build-notes.md was not written")
	}
}

func TestKnowVerify_BrokenRefs_ListsEachWithItsLineAndFails(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{
		"stale-refs.md": "---\ntitle: Stale\nrefs:\n  - go.mod\n  - gone.go\n  - go.mod#absentSymbol\n  - ../escape.go\n---\n",
	})

	stdout, stderr, exitCode := runCLI(t, root, "know", "verify")

	want := ".capcom/knowledge/stale-refs.md:5: ref \"gone.go\": no such file or directory\n" +
		".capcom/knowledge/stale-refs.md:6: ref \"go.mod#absentSymbol\": symbol \"absentSymbol\" is not in the file\n" +
		".capcom/knowledge/stale-refs.md:7: ref \"../escape.go\": escapes the working tree\n"
	if exitCode != ExitError || stdout != want || !strings.Contains(stderr, "3 Note refs do not resolve") {
		t.Errorf("know verify = %d\n%s%s\nwant\n%s", exitCode, stdout, stderr, want)
	}
}

func TestKnowVerify_RefBelowAFile_IsListedAsBroken(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{
		"below-a-file.md": "---\ntitle: Below a file\nrefs:\n  - go.mod/sub\n  - gone.go\n---\n",
	})

	stdout, stderr, exitCode := runCLI(t, root, "know", "verify")

	want := ".capcom/knowledge/below-a-file.md:4: ref \"go.mod/sub\": no such file or directory\n" +
		".capcom/knowledge/below-a-file.md:5: ref \"gone.go\": no such file or directory\n"
	if exitCode != ExitError || stdout != want || !strings.Contains(stderr, "2 Note refs do not resolve") {
		t.Errorf("know verify = %d\n%s%s\nwant\n%s", exitCode, stdout, stderr, want)
	}
}

func TestKnowVerify_OversizedRef_IsListedAsBroken(t *testing.T) {
	root := newKnowStore(t)
	content := "needle\n" + strings.Repeat("x", 1<<20+1-len("needle\n"))
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	writeNoteFiles(t, root, map[string]string{
		"big-ref.md": "---\ntitle: Big ref\nrefs:\n  - big.txt#needle\n---\n",
	})

	stdout, stderr, exitCode := runCLI(t, root, "know", "verify")

	want := ".capcom/knowledge/big-ref.md:4: ref \"big.txt#needle\": is larger than 1 MiB; symbol \"needle\" is not searched\n"
	if exitCode != ExitError || stdout != want || !strings.Contains(stderr, "1 Note refs do not resolve") {
		t.Errorf("know verify = %d\n%s%s\nwant\n%s", exitCode, stdout, stderr, want)
	}
}

func TestKnowVerify_BrokenRefsInRetiredSubtree_AreNotListed(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{
		"old-harness.md":          "---\ntitle: Old harness\nretired: true\nrefs: [gone.go]\n---\n",
		"old-harness/old-step.md": "---\ntitle: Old step\nrefs: [gone.go]\n---\n",
		"live-notes.md":           "---\ntitle: Live notes\nrefs: [gone.go]\n---\n",
	})

	stdout, stderr, exitCode := runCLI(t, root, "know", "verify")

	want := ".capcom/knowledge/live-notes.md:3: ref \"gone.go\": no such file or directory\n"
	if exitCode != ExitError || stdout != want || !strings.Contains(stderr, "1 Note refs do not resolve") {
		t.Errorf("know verify = %d\n%s%s\nwant\n%s", exitCode, stdout, stderr, want)
	}
}

func TestKnowVerify_UnsharedRefs_ListsGitDirAndIgnoredRefsWithTheirCode(t *testing.T) {
	root := newKnowStore(t)
	for name, content := range map[string]string{".gitignore": "*.log\n", "build.log": "ignored\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	writeNoteFiles(t, root, map[string]string{
		"lock-notes.md": "---\ntitle: Lock notes\nrefs:\n  - .git/HEAD\n  - build.log\n  - go.mod\n---\n",
	})

	stdout, stderr, exitCode := runCLI(t, root, "know", "verify")
	jsonOut, _, _ := runCLI(t, root, "know", "verify", "--json")

	want := ".capcom/knowledge/lock-notes.md:4: ref \".git/HEAD\": is inside the git directory, which a clone does not share\n" +
		".capcom/knowledge/lock-notes.md:5: ref \"build.log\": is ignored by git, so a clone does not have it\n"
	if exitCode != ExitError || stdout != want || !strings.Contains(stderr, "2 Note refs name a path a clone lacks") {
		t.Errorf("know verify = %d\n%s%s\nwant\n%s", exitCode, stdout, stderr, want)
	}
	data, _ := decodeEnvelope(t, jsonOut)["data"].([]any)
	var codes []string
	for _, entry := range data {
		finding, _ := entry.(map[string]any)
		codes = append(codes, fmt.Sprint(finding["code"]))
	}
	if !slices.Equal(codes, []string{"unshared-ref", "unshared-ref"}) {
		t.Errorf("--json codes = %v, want two unshared-ref", codes)
	}
}

func TestKnowVerify_EveryRefResolves_PrintsNothing(t *testing.T) {
	root := newKnowStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "know", "verify", "--json")

	data, _ := decodeEnvelope(t, stdout)["data"].([]any)
	if exitCode != ExitOK || len(data) != 0 {
		t.Errorf("know verify = %d, data %v\n%s", exitCode, data, stderr)
	}
}

func TestKnowSearch_WordsAndLabel_FindNotesOnly(t *testing.T) {
	root := newKnowStore(t)

	byWord := mustRun(t, root, "know", "search", "harness")
	byLabel, labelErr, labelExit := runCLI(t, root, "know", "search", "tag", "--label", "invariant")
	issueOnly, _, issueExit := runCLI(t, root, "know", "search", "ship")

	if byWord != "no-parallel  No parallel\n" {
		t.Errorf("know search harness = %q", byWord)
	}
	if labelExit != ExitNotFound || issueExit != ExitNotFound {
		t.Errorf("exits = %d, %d; want not_found for a label miss and an issue-only word\n%s%s",
			labelExit, issueExit, byLabel, issueOnly)
	}
	if !strings.Contains(labelErr, `no Note matches "tag"`) {
		t.Errorf("know search tag --label invariant stderr = %q; want it to say no Note matches", labelErr)
	}
}

func TestKnowSearch_WordOnlyInTheID_FindsTheNote(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{
		"lock-quokka-token.md": "---\ntitle: Keep the lock\n---\n\nNothing else.\n",
	})

	stdout, stderr, exitCode := runCLI(t, root, "know", "search", "quokka")
	jsonOut, _, jsonExit := runCLI(t, root, "know", "search", "--json", "quokka")

	if want := "lock-quokka-token  Keep the lock\n"; exitCode != ExitOK || stderr != "" || stdout != want {
		t.Errorf("exit = %d stderr = %q\nstdout = %q\nwant     %q", exitCode, stderr, stdout, want)
	}
	envelope := decodeEnvelope(t, jsonOut)
	if got := envelopeIDs(t, jsonOut); jsonExit != ExitOK || envelope["match"] != "all" ||
		!slices.Equal(got, []string{"lock-quokka-token"}) {
		t.Errorf("know search --json exit = %d envelope = %v, want match all and lock-quokka-token", jsonExit, envelope)
	}
}

func TestKnowSearch_OneWordInNoNote_ListsAnyWordHitsUnderTheHeading(t *testing.T) {
	root := newKnowStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "know", "search", "harness", "absent")
	jsonOut := mustRun(t, root, "know", "search", "harness", "absent", "--json")

	want := "No item holds every word; these hold some of them:\nno-parallel  No parallel\n"
	if exitCode != ExitOK || stderr != "" || stdout != want {
		t.Errorf("exit = %d stderr = %q\nstdout = %q\nwant     %q", exitCode, stderr, stdout, want)
	}
	if match := decodeEnvelope(t, jsonOut)["match"]; match != "any" {
		t.Errorf("know search --json match = %v, want any\n%s", match, jsonOut)
	}
}

func TestKnowSearch_EveryWordHeld_CarriesMatchAll(t *testing.T) {
	root := newKnowStore(t)

	stdout := mustRun(t, root, "know", "search", "harness", "directory", "--json")

	envelope := decodeEnvelope(t, stdout)
	if got := envelopeIDs(t, stdout); envelope["match"] != "all" || !slices.Equal(got, []string{"no-parallel"}) {
		t.Errorf("know search --json envelope = %v, want match all and no-parallel", envelope)
	}
}

func TestKnowSearch_AnyWordFallback_KeepsTheLabelFilter(t *testing.T) {
	root := newKnowStore(t)

	stdout := mustRun(t, root, "know", "search", "tag", "harness", "--label", "process")

	if want := "No item holds every word; these hold some of them:\nrelease-flow  Release flow\n"; stdout != want {
		t.Errorf("know search tag harness --label process = %q, want %q", stdout, want)
	}
}

func TestKnowSearch_Excerpt_PrintsTheMatchingBodyLinesUnderEachHit(t *testing.T) {
	root := newKnowStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "know", "search", "harness", "--excerpt")
	jsonOut := mustRun(t, root, "know", "search", "harness", "--excerpt", "--json")
	plainJSON := mustRun(t, root, "know", "search", "harness", "--json")

	if want := "no-parallel  No parallel\n    \n    The harness changes directory.\n"; exitCode != ExitOK ||
		stderr != "" || stdout != want {
		t.Errorf("exit = %d stderr = %q\nstdout = %q\nwant     %q", exitCode, stderr, stdout, want)
	}
	wantJSON := map[string][]string{"no-parallel": {"", "The harness changes directory."}}
	if got := hitExcerpts(t, jsonOut); !maps.EqualFunc(got, wantJSON, slices.Equal) {
		t.Errorf("know search --excerpt --json excerpts = %q, want %q", got, wantJSON)
	}
	if got := hitExcerpts(t, plainJSON); len(got) != 0 {
		t.Errorf("know search --json excerpts = %q, want none without --excerpt", got)
	}
}

func TestKnowSearch_ExcerptOfAWordWithDiacritics_PrintsTheLineHoldingIt(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{
		"menu-rules.md": "---\ntitle: Menu rules\n---\n\nThe café menu loads first.\n",
	})

	stdout, stderr, exitCode := runCLI(t, root, "know", "search", "cafe", "--excerpt")

	if want := "menu-rules  Menu rules\n    \n    The café menu loads first.\n"; exitCode != ExitOK ||
		stderr != "" || stdout != want {
		t.Errorf("exit = %d stderr = %q\nstdout = %q\nwant     %q", exitCode, stderr, stdout, want)
	}
}

func TestKnowSearch_ExcerptOnTheAnyWordFallback_ShowsTheLinesOfTheWordsHeld(t *testing.T) {
	root := newKnowStore(t)

	stdout := mustRun(t, root, "know", "search", "tag", "harness", "--label", "process", "--excerpt")

	want := "No item holds every word; these hold some of them:\nrelease-flow  Release flow\n    \n    Tag, then publish.\n"
	if stdout != want {
		t.Errorf("know search tag harness --label process --excerpt = %q, want %q", stdout, want)
	}
}

func TestKnow_IssueAndNoteShareAnID_EachCommandFindsItsOwn(t *testing.T) {
	root := newKnowStore(t)

	issueText := mustRun(t, root, "show", "release-flow")
	noteText := mustRun(t, root, "know", "show", "release-flow")

	if !strings.Contains(issueText, "title: Release flow issue") || !strings.Contains(noteText, "title: Release flow\n") {
		t.Errorf("issue show =\n%s\nknow show =\n%s", issueText, noteText)
	}
}

func TestKnow_IssueSearchForAWordOnlyInANote_IsNotFound(t *testing.T) {
	root := newKnowStore(t)

	stdout, _, exitCode := runCLI(t, root, "search", "harness", "--json")

	if exitCode != ExitNotFound || !strings.Contains(stdout, `"code":"not_found"`) {
		t.Errorf("search harness = %d\n%s", exitCode, stdout)
	}
}

func TestKnowAdd_TopLevel_RefreshesAnExistingAgentsBlock(t *testing.T) {
	root := newKnowStore(t)
	mustRun(t, root, "agents")

	nested := mustRun(t, root, "know", "add", "--id", "seed-repos", "--title", "Seed repos", "--parent", "git-fixtures")
	topLevel := mustRun(t, root, "know", "add", "--id", "api-design", "--title", "API design")

	if strings.Contains(nested, "refreshed") || !strings.HasSuffix(topLevel, "refreshed: AGENTS.md\n") {
		t.Errorf("know add output = %q then %q; want only the top-level add to refresh", nested, topLevel)
	}
	if !strings.Contains(readAgentsGuide(t, root), "- `api-design`: API design\n") {
		t.Errorf("AGENTS.md =\n%s\nwant the new top-level Note listed", readAgentsGuide(t, root))
	}
	if stdout, _, exitCode := runCLI(t, root, "check"); exitCode != ExitOK {
		t.Errorf("check after know add = %d\n%s", exitCode, stdout)
	}
}

func TestKnowAdd_TopLevelWithoutAgentsBlock_LeavesAgentsAlone(t *testing.T) {
	root := newKnowStore(t)
	writeAgentsGuide(t, root, "# Guide\n")

	stdout := mustRun(t, root, "know", "add", "--id", "api-design", "--title", "API design")

	if strings.Contains(stdout, "refreshed") || readAgentsGuide(t, root) != "# Guide\n" {
		t.Errorf("know add = %q, AGENTS.md = %q; want AGENTS.md untouched", stdout, readAgentsGuide(t, root))
	}
}

func TestKnowAdd_UnrelatedBadFileName_WritesAndWarnsOnce(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{"Bad_Name.md": "---\ntitle: Bad name\n---\n"})

	stdout, stderr, exitCode := runCLI(t, root, "know", "add", "--id", "good-note", "--title", "Good note")

	if exitCode != ExitOK {
		t.Fatalf("exit = %d stderr = %q", exitCode, stderr)
	}
	if !noteFileExists(t, root, "good-note.md") {
		t.Error("good-note.md was not written")
	}
	if count := strings.Count(stdout+stderr, ".capcom/knowledge/Bad_Name.md"); count != 1 {
		t.Errorf("Bad_Name.md named %d times, want once\nstdout = %q\nstderr = %q", count, stdout, stderr)
	}
}

func TestKnowAdd_UnderParentInOrphanDirectory_Fails(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{"lost-dir/parent-note.md": "---\ntitle: Parent note\n---\n"})

	_, stderr, exitCode := runCLI(t, root, "know", "add", "--id", "child-note", "--title", "Child", "--parent", "parent-note")

	if exitCode == ExitOK {
		t.Errorf("exit = %d stderr = %q, want a failure", exitCode, stderr)
	}
	if noteFileExists(t, root, "lost-dir/parent-note/child-note.md") {
		t.Error("child-note.md was written below the orphaned parent")
	}
}

func TestKnowAdd_BesideOrphanChildrenDirectory_Fails(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{"foo-bar/stray-child.md": "---\ntitle: Stray child\n---\n"})

	_, stderr, exitCode := runCLI(t, root, "know", "add", "--id", "foo-bar", "--title", "Foo bar")

	want := ".capcom/knowledge/foo-bar: directory without its node file"
	if exitCode != ExitError || !strings.Contains(stderr, want) {
		t.Errorf("exit = %d stderr = %q, want it to contain %q", exitCode, stderr, want)
	}
	if noteFileExists(t, root, "foo-bar.md") {
		t.Error("foo-bar.md was written beside its orphan directory")
	}
}

func TestKnowAdd_IDInsideOrphanDirectory_FailsNamingTheFile(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{"lost-dir/deeper-dir/dup-id.md": "---\ntitle: Lost note\n---\n"})

	_, stderr, exitCode := runCLI(t, root, "know", "add", "--id", "dup-id", "--title", "Duplicate")

	want := `.capcom/knowledge/lost-dir/deeper-dir/dup-id.md: id "dup-id" is already taken by this file`
	if exitCode != ExitError || !strings.Contains(stderr, want) {
		t.Errorf("exit = %d stderr = %q, want it to contain %q", exitCode, stderr, want)
	}
	if noteFileExists(t, root, "dup-id.md") {
		t.Error("dup-id.md was written beside the orphaned file of the same id")
	}
}

func TestKnowAdd_AliasInsideOrphanDirectory_FailsNamingTheFile(t *testing.T) {
	root := newKnowStore(t)
	writeNoteFiles(t, root, map[string]string{"lost-dir/other-id.md": "---\ntitle: Lost note\naliases: [dup-id]\n---\n"})

	_, stderr, exitCode := runCLI(t, root, "know", "add", "--id", "dup-id", "--title", "Duplicate")

	want := `.capcom/knowledge/lost-dir/other-id.md: id "dup-id" is already an alias of this file`
	if exitCode != ExitError || !strings.Contains(stderr, want) {
		t.Errorf("exit = %d stderr = %q, want it to contain %q", exitCode, stderr, want)
	}
	if noteFileExists(t, root, "dup-id.md") {
		t.Error("dup-id.md was written although an orphaned Note has it as an alias")
	}
}

// breakNoteFile puts the title line of the Note file at a slash path below .capcom/knowledge/ inside
// a git conflict hunk, so the file does not parse.
func breakNoteFile(t *testing.T, root string, name string) {
	t.Helper()
	writeNoteFiles(t, root, map[string]string{name: withConflictAroundTitle(readNoteFile(t, root, name))})
}

func TestKnowAdd_AliasOfUnparseableNote_FailsExistsNamingTheFile(t *testing.T) {
	root := newKnowStore(t)
	mustRun(t, root, "know", "mv", "release-flow", "release-steps")
	breakNoteFile(t, root, "release-steps.md")

	stdout, _, exitCode := runCLI(t, root, "know", "add", "--json", "--id", "release-flow", "--title", "Duplicate")

	failure, _ := decodeEnvelope(t, stdout)["error"].(map[string]any)
	wantMessage := `id "release-flow" may be an alias of Note release-steps, whose file does not parse: fix it first`
	if exitCode != ExitError || failure["code"] != string(CodeExists) ||
		failure["path"] != ".capcom/knowledge/release-steps.md" || failure["message"] != wantMessage {
		t.Errorf("exit = %d error = %v, want exists at release-steps.md with %q", exitCode, failure, wantMessage)
	}
	if noteFileExists(t, root, "release-flow.md") {
		t.Error("release-flow.md was written although an unparseable Note lists it as an alias")
	}
}

func TestKnowAdd_BesideUnparseableNoteWithOtherAlias_WritesAndWarnsOnce(t *testing.T) {
	root := newKnowStore(t)
	mustRun(t, root, "know", "mv", "release-flow", "release-steps")
	breakNoteFile(t, root, "release-steps.md")

	stdout, stderr, exitCode := runCLI(t, root, "know", "add", "--id", "good-note", "--title", "Good note")

	if exitCode != ExitOK {
		t.Fatalf("exit = %d stderr = %q", exitCode, stderr)
	}
	if !noteFileExists(t, root, "good-note.md") {
		t.Error("good-note.md was not written")
	}
	assertWarnedOnce(t, stdout+stderr, "warning: .capcom/knowledge/release-steps.md:")
}

func TestKnowAdd_BlockFile_RefreshesItAndNamesIt(t *testing.T) {
	root := newBlockFileStore(t, importingAgentsGuide)
	mustRun(t, root, "agents")

	stdout := mustRun(t, root, "know", "add", "--id", "api-design", "--title", "API design")

	if !strings.HasSuffix(stdout, "refreshed: "+customBlockFile+"\n") {
		t.Errorf("know add = %q; want the refresh of %s", stdout, customBlockFile)
	}
	if !strings.Contains(readGuideFile(t, root, customBlockFile), "- `api-design`: API design\n") {
		t.Errorf("%s =\n%s\nwant the new top-level Note listed", customBlockFile, readGuideFile(t, root, customBlockFile))
	}
	if got := readAgentsGuide(t, root); got != importingAgentsGuide {
		t.Errorf("AGENTS.md = %q; want it untouched", got)
	}
	if output, _, exitCode := runCLI(t, root, "check"); exitCode != ExitOK {
		t.Errorf("check after know add = %d\n%s", exitCode, output)
	}
}
