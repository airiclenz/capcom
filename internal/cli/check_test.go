package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/config"
)

// checkVerdictPattern matches the verdict line check ends its text with when it finds no problem.
var checkVerdictPattern = regexp.MustCompile(`^check: no problems \((1 config, )?\d+ issues?, \d+ Notes?\)$`)

// isCleanCheck reports whether stdout is check's text for a store without problems: before, then
// the verdict line alone.
func isCleanCheck(stdout string, before string) bool {
	rest, isPrefixed := strings.CutPrefix(stdout, before)
	verdict, isEnded := strings.CutSuffix(rest, "\n")
	return isPrefixed && isEnded && checkVerdictPattern.MatchString(verdict)
}

func TestCheck_CleanStore_PrintsOnlyTheVerdictAndExitsZero(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})

	stdout, stderr, exitCode := runCLI(t, root, "check")

	want := "check: no problems (1 config, 1 issue, 0 Notes)\n"
	if exitCode != ExitOK || stdout != want || stderr != "" {
		t.Fatalf("check = %d, stdout %q, stderr %q; want 0 and %q", exitCode, stdout, stderr, want)
	}
}

func TestCheck_CleanStoreWithSeveralNotes_CountsInThePlural(t *testing.T) {
	root := newKnowStore(t)
	writeIssueFiles(t, root, map[string]string{"valid-issue.md": validIssue})

	stdout, stderr, exitCode := runCLI(t, root, "check")

	want := "check: no problems (1 config, 2 issues, 5 Notes)\n"
	if exitCode != ExitOK || stdout != want || stderr != "" {
		t.Fatalf("check = %d, stdout %q, stderr %q; want 0 and %q", exitCode, stdout, stderr, want)
	}
}

func TestCheck_OneIssueAndOneNote_CountsInTheSingular(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	writeNoteFiles(t, root, map[string]string{"guide.md": "---\ntitle: Guide\n---\n"})

	stdout, _, exitCode := runCLI(t, root, "check")

	if want := "check: no problems (1 config, 1 issue, 1 Note)\n"; exitCode != ExitOK || stdout != want {
		t.Fatalf("check = %d, stdout %q; want 0 and %q", exitCode, stdout, want)
	}
}

func TestCheck_StoreWithoutConfig_LeavesTheConfigOutOfTheVerdict(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	if err := os.Remove(filepath.Join(root, ".capcom", "config.yaml")); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	stdout, _, exitCode := runCLI(t, root, "check")

	if want := "check: no problems (1 issue, 0 Notes)\n"; exitCode != ExitOK || stdout != want {
		t.Fatalf("check = %d, stdout %q; want 0 and %q", exitCode, stdout, want)
	}
}

func TestCheck_Problems_ListedOnePerLineAndExitOne(t *testing.T) {
	root := newIssueStore(t, map[string]string{
		"valid-issue.md": strings.Replace(validIssue, "type: task", "type: epic", 1),
		"Bad_Name.md":    validIssue,
		"other-issue.md": strings.Replace(validIssue, "priority: 2\n", "priority: 2\ndeps: [no-such-issue]\n", 1),
	})

	stdout, stderr, exitCode := runCLI(t, root, "check")

	want := ".capcom/issues/Bad_Name.md: invalid id \"Bad_Name\": upper-case letter \"B\"; ids are lower-case\n" +
		".capcom/issues/other-issue.md:6: dependency \"no-such-issue\" names no issue by id or by an alias only one issue has\n" +
		".capcom/issues/valid-issue.md:4: type \"epic\" is not declared in config; use one of [bug feature task chore]\n"
	if exitCode != ExitError || stdout != want || stderr != "" {
		t.Fatalf("check = %d, stdout:\n%s\nstderr %q; want 1 and\n%s", exitCode, stdout, stderr, want)
	}
}

func TestCheck_DuplicateIDWithChildren_ReportsTheDirectoryLeftOut(t *testing.T) {
	root := newIssueStore(t, nil)
	writeIssueFiles(t, root, map[string]string{
		"a.md":        validIssue,
		"a/x.md":      validIssue,
		"b.md":        validIssue,
		"b/x.md":      validIssue,
		"b/x/c2.md":   validIssue,
		"depender.md": strings.Replace(validIssue, "priority: 2\n", "priority: 2\ndeps: [c2, x]\n", 1),
	})

	stdout, stderr, exitCode := runCLI(t, root, "check")

	want := ".capcom/issues/a/x.md: duplicate id \"x\": also the id of .capcom/issues/b/x.md; both are left out\n" +
		".capcom/issues/b/x: directory left out: its node file x.md has a duplicate id\n" +
		".capcom/issues/b/x.md: duplicate id \"x\": also the id of .capcom/issues/a/x.md; both are left out\n"
	if exitCode != ExitError || stdout != want || stderr != "" {
		t.Fatalf("check = %d, stdout:\n%s\nstderr %q; want 1 and\n%s", exitCode, stdout, stderr, want)
	}
}

func TestCheck_JSONWithProblems_IsKindCheckWithProblemList(t *testing.T) {
	root := newIssueStore(t, map[string]string{
		"valid-issue.md": strings.Replace(validIssue, "status: open", "status: wip", 1),
	})

	stdout, _, exitCode := runCLI(t, root, "check", "--json")

	envelope := decodeEnvelope(t, stdout)
	if exitCode != ExitError || envelope["kind"] != "check" || envelope["error"] != nil {
		t.Fatalf("check --json = %d, %v; want exit 1, kind check, no error member", exitCode, envelope)
	}
	want := []any{map[string]any{
		"path":    ".capcom/issues/valid-issue.md",
		"line":    float64(3),
		"code":    "field",
		"message": "status \"wip\" is not declared in config; use one of [open active parked done dropped]",
	}}
	if !reflect.DeepEqual(envelope["data"], want) {
		t.Errorf("data = %v, want %v", envelope["data"], want)
	}
}

// A problem no single line is to blame for still carries "line": 0, so every element of check's
// data has the same four keys.
func TestCheck_JSONProblemWithoutALine_CarriesLineZero(t *testing.T) {
	root := newIssueStore(t, nil)
	writeIssueFiles(t, root, map[string]string{"lonely/child.md": validIssue})

	stdout, _, exitCode := runCLI(t, root, "check", "--json")

	envelope := decodeEnvelope(t, stdout)
	want := []any{map[string]any{
		"path":    ".capcom/issues/lonely",
		"line":    float64(0),
		"code":    "orphan-directory",
		"message": "directory without its node file: no lonely.md beside it; left out",
	}}
	if exitCode != ExitError || !reflect.DeepEqual(envelope["data"], want) {
		t.Errorf("check --json = %d, data %v; want 1 and %v", exitCode, envelope["data"], want)
	}
}

// The raw bytes of one element pin what a decoded map cannot: the key order path, line, code,
// message, and a line of 0 written out rather than left out.
func TestCheck_JSONProblem_RawBytesKeepKeyOrderAndLineZero(t *testing.T) {
	root := newIssueStore(t, nil)
	writeIssueFiles(t, root, map[string]string{"lonely/child.md": validIssue})

	stdout, _, exitCode := runCLI(t, root, "check", "--json")

	var envelope struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("stdout is not a JSON envelope: %v\n%s", err, stdout)
	}
	want := `{"path":".capcom/issues/lonely","line":0,"code":"orphan-directory",` +
		`"message":"directory without its node file: no lonely.md beside it; left out"}`
	if exitCode != ExitError || len(envelope.Data) != 1 || string(envelope.Data[0]) != want {
		t.Errorf("check --json = %d, data %s; want 1 and [%s]", exitCode, envelope.Data, want)
	}
}

func TestCheck_JSONCleanStore_IsAnEmptyList(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})

	stdout, _, exitCode := runCLI(t, root, "check", "--json")

	envelope := decodeEnvelope(t, stdout)
	if data, isList := envelope["data"].([]any); exitCode != ExitOK || !isList || len(data) != 0 {
		t.Fatalf("check --json = %d, data %v; want 0 and []", exitCode, envelope["data"])
	}
	if strings.Contains(stdout, "no problems") {
		t.Errorf("check --json = %s, want no verdict text", stdout)
	}
}

func TestCheck_WithoutStore_FailsNotInitialized(t *testing.T) {
	root := newGitRepo(t)

	_, stderr, exitCode := runCLI(t, root, "check")

	if exitCode != ExitError || !strings.Contains(stderr, "capcom init") {
		t.Fatalf("check = %d, stderr %q; want 1 naming capcom init", exitCode, stderr)
	}
}

func TestCheck_StaleAgentsBlock_ReportedAtTheMarkerLine(t *testing.T) {
	root := newKnowStore(t)
	mustRun(t, root, "agents")
	writeNoteFiles(t, root, map[string]string{"api-design.md": "---\ntitle: API design\n---\n"})

	stdout, _, exitCode := runCLI(t, root, "check")

	want := "AGENTS.md:1: the capcom block is out of date; run capcom agents to refresh it\n"
	if exitCode != ExitError || stdout != want {
		t.Errorf("check = %d, stdout %q; want 1 and %q", exitCode, stdout, want)
	}
}

func TestCheck_UnreachedAgentGuide_ReportedAtItsPath(t *testing.T) {
	root := newKnowStore(t)
	mustRun(t, root, "agents")
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("# Claude\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	stdout, _, exitCode := runCLI(t, root, "check")

	want := "CLAUDE.md: does not reach the capcom block in AGENTS.md; run capcom agents to add @AGENTS.md\n"
	if exitCode != ExitError || stdout != want {
		t.Errorf("check = %d, stdout %q; want 1 and %q", exitCode, stdout, want)
	}
}

func TestCheck_WithoutAgentsGuide_ExitsZero(t *testing.T) {
	root := newKnowStore(t)

	stdout, _, exitCode := runCLI(t, root, "check")

	if _, err := os.Stat(filepath.Join(root, "AGENTS.md")); exitCode != ExitOK || !isCleanCheck(stdout, "") || !os.IsNotExist(err) {
		t.Errorf("check = %d, stdout %q, AGENTS.md stat %v; want 0, the verdict alone, no AGENTS.md", exitCode, stdout, err)
	}
}

func TestCheck_LogMergeConflict_ReportsEachMarkerAndExitsOne(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-q", "-m", "base")
	runGit(t, root, "checkout", "-q", "-b", "other-branch")
	mustRun(t, root, "log", "valid-issue", "found the cause")
	runGit(t, root, "commit", "-q", "-a", "-m", "log on other-branch")
	runGit(t, root, "checkout", "-q", "-")
	mustRun(t, root, "log", "valid-issue", "reproduced it")
	runGit(t, root, "commit", "-q", "-a", "-m", "log on the base branch")
	merge := exec.Command("git", "merge", "-q", "other-branch")
	merge.Dir = root
	if output, err := merge.CombinedOutput(); err == nil {
		t.Fatalf("git merge succeeded, want a conflict:\n%s", output)
	}

	stdout, _, exitCode := runCLI(t, root, "check")

	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if exitCode != ExitError || len(lines) != 3 {
		t.Fatalf("check = %d, stdout:\n%s\nwant 1 and three conflict marker lines", exitCode, stdout)
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, ".capcom/issues/valid-issue.md:") || !strings.Contains(line, "git conflict marker") {
			t.Errorf("line %q, want .capcom/issues/valid-issue.md:<line>: git conflict marker ...", line)
		}
	}
}

func TestCheck_ConfigWithSecondDocument_ReportsItsLine(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	writeStoreConfig(t, root, "types: [bug, feature, task, chore]\n---\ncolour: blue\n")

	stdout, _, exitCode := runCLI(t, root, "check")

	want := ".capcom/config.yaml:2: only one YAML document is allowed\n"
	if exitCode != ExitError || stdout != want {
		t.Errorf("check = %d, stdout %q; want 1 and %q", exitCode, stdout, want)
	}
}

func TestCheck_FrontmatterWithSecondDocument_ReportsItsLine(t *testing.T) {
	second := strings.Replace(validIssue, "priority: 2\n", "priority: 2\n--- \nupdated: today\n", 1)
	root := newIssueStore(t, map[string]string{"valid-issue.md": second})

	stdout, _, exitCode := runCLI(t, root, "check")

	want := ".capcom/issues/valid-issue.md:6: only one YAML document is allowed\n"
	if exitCode != ExitError || stdout != want {
		t.Errorf("check = %d, stdout %q; want 1 and %q", exitCode, stdout, want)
	}
}

func TestCheck_RelatedInFormatOneStore_ReportsFormatTooOld(t *testing.T) {
	related := strings.Replace(validIssue, "priority: 2\n", "priority: 2\nrelated: [other-issue]\n", 1)
	root := newIssueStore(t, map[string]string{"valid-issue.md": related, "other-issue.md": validIssue})
	writeStoreConfig(t, root, "format: 1\n")

	stdout, stderr, exitCode := runCLI(t, root, "check")

	want := ".capcom/issues/valid-issue.md:6: related needs store format 2, but the store declares format 1: " +
		"ask the user before raising it for everyone: capcom upgrade --format 2\n"
	if exitCode != ExitError || stdout != want || stderr != "" {
		t.Errorf("check = %d, stdout %q, stderr %q; want 1 and %q", exitCode, stdout, stderr, want)
	}
}

func TestCheck_StandingIssueInDoingStatus_ReportsStandingAndExitsOne(t *testing.T) {
	standing := strings.Replace(validIssue, "status: open", "status: active", 1)
	standing = strings.Replace(standing, "priority: 2\n", "priority: 2\nstanding: true\n", 1)
	root := newIssueStore(t, map[string]string{"area-issue.md": standing})
	writeStoreConfig(t, root, fmt.Sprintf("format: %d\n", config.FormatStanding))

	stdout, stderr, exitCode := runCLI(t, root, "check")

	want := ".capcom/issues/area-issue.md:6: " +
		"standing issue has status \"active\" in the doing category; " +
		"a standing issue only groups its children and is never claimed or closed: " +
		"move it out of that category, or run capcom update area-issue --no-standing\n"
	if exitCode != ExitError || stdout != want || stderr != "" {
		t.Errorf("check = %d, stdout %q, stderr %q; want 1 and %q", exitCode, stdout, stderr, want)
	}
}

func TestCheck_Help_SaysWritesAreValidatedAndWhenToRunIt(t *testing.T) {
	stdout := mustRun(t, "", "check", "--help")

	help := strings.Join(strings.Fields(stdout), " ")
	for _, want := range []string{
		"A write made through a capcom command is already validated",
		"warns with check's own words for it",
		"Run check after a hand edit of a store file, after a merge, and before committing hand-edited store files.",
		"check prints a warning: line for it, naming capcom know seed --update, and the exit code stays as it is without it.",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("check --help = %q, want it to say %q", stdout, want)
		}
	}
}

// outdatedSeedStore returns the root of a store seeded with the made-up base set in which one Note
// is as an earlier capcom seeded it, and the warning capcom check gives for that Note when it runs
// with that set (runSeedCLI).
func outdatedSeedStore(t *testing.T) (root string, warning string) {
	t.Helper()
	root = newSeedStore(t)
	set := madeUpSeed(t)
	outdated := seedChildren(t, set)[0]
	mustRunMadeUpSeed(t, root, "know", "seed")
	outdateSeededNote(t, root, set, outdated)
	warning = fmt.Sprintf(
		".capcom/knowledge/%s: seeded Note %s is outdated: capcom know seed --update replaces it, "+
			"capcom know seed --show %s prints the new text",
		seededChildFile(set, outdated), outdated.ID, outdated.ID,
	)
	return root, warning
}

func TestCheck_SeededStore_PrintsOnlyTheVerdictAndExitsZero(t *testing.T) {
	root := newSeedStore(t)
	mustRun(t, root, "know", "seed")

	stdout, stderr, exitCode := runCLI(t, root, "check")

	if exitCode != ExitOK || !isCleanCheck(stdout, "") || stderr != "" {
		t.Fatalf("check = %d, stdout %q, stderr %q; want 0 and the verdict alone", exitCode, stdout, stderr)
	}
}

func TestCheck_OutdatedSeededNote_WarnsOnStdoutAndExitsZero(t *testing.T) {
	root, warning := outdatedSeedStore(t)

	stdout, stderr, exitCode := runSeedCLI(t, root, loadMadeUpSeed, "check")

	if want := "warning: " + warning + "\n"; exitCode != ExitOK || !isCleanCheck(stdout, want) || stderr != "" {
		t.Fatalf("check = %d, stdout:\n%s\nstderr %q; want 0 and\n%sthen the verdict", exitCode, stdout, stderr, want)
	}
}

func TestCheck_JSONWithOutdatedSeededNote_CarriesTheWarningAndNoProblem(t *testing.T) {
	root, warning := outdatedSeedStore(t)

	stdout, _, exitCode := runSeedCLI(t, root, loadMadeUpSeed, "check", "--json")

	var envelope struct {
		Kind     string            `json:"kind"`
		Data     []json.RawMessage `json:"data"`
		Error    json.RawMessage   `json:"error"`
		Warnings []string          `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("Unmarshal: %v\n%s", err, stdout)
	}
	if exitCode != ExitOK || envelope.Kind != "check" || len(envelope.Data) != 0 || envelope.Error != nil {
		t.Errorf("check --json = %d: %s\nwant 0, kind check, no problem and no error", exitCode, stdout)
	}
	if want := []string{warning}; !reflect.DeepEqual(envelope.Warnings, want) {
		t.Errorf("warnings = %q, want %q", envelope.Warnings, want)
	}
}

func TestCheck_ProblemAndOutdatedSeededNote_KeepsTheProblemListAndExitOne(t *testing.T) {
	root := newSeedStore(t)
	mustRunMadeUpSeed(t, root, "know", "seed")
	writeNoteFile(t, root, "broken-note.md", "---\ntitle: [unclosed\n---\n")
	problemLines, _, problemExit := runSeedCLI(t, root, loadMadeUpSeed, "check")
	if problemExit != ExitError || problemLines == "" {
		t.Fatalf("check = %d, stdout %q; want 1 and the problem of the unparseable Note", problemExit, problemLines)
	}
	set := madeUpSeed(t)
	outdated := seedChildren(t, set)[0]
	outdateSeededNote(t, root, set, outdated)

	stdout, stderr, exitCode := runSeedCLI(t, root, loadMadeUpSeed, "check")

	wantWarning := "warning: .capcom/knowledge/" + seededChildFile(set, outdated) + ": seeded Note " + outdated.ID + " is outdated: "
	if exitCode != ExitError || stderr != "" ||
		!strings.HasPrefix(stdout, wantWarning) || !strings.HasSuffix(stdout, "\n"+problemLines) ||
		strings.Count(stdout, "\n") != strings.Count(problemLines, "\n")+1 {
		t.Fatalf("check = %d, stdout:\n%s\nstderr %q; want 1, the warning line, then\n%s",
			exitCode, stdout, stderr, problemLines)
	}
}

// missingAcceptanceStore returns the root of a store holding an open issue with an Acceptance
// section, an open issue with a Rules section in its place, a standing issue and a closed issue
// without one, and the one warning capcom check gives for them.
func missingAcceptanceStore(t *testing.T) (root string, warning string) {
	t.Helper()
	const rulesBody = "\n## Rules\n\n- It works\n"
	root = newIssueStore(t, map[string]string{
		"valid-issue.md":   validIssue,
		"rules-instead.md": strings.Replace(validIssue, acceptanceSection, rulesBody, 1),
		"grouping.md":      strings.Replace(validIssue, "---\n"+acceptanceSection, "standing: true\n---\n"+rulesBody, 1),
	})
	closed := "---\ntitle: Finished\nstatus: done\ntype: task\npriority: 2\ncreated: 2026-10-11T09:00:00Z\n" +
		"closed: 2026-10-12T09:00:00Z\nreason: finished\n---\n" + rulesBody
	closedDir := filepath.Join(root, ".capcom", "issues-closed")
	if err := os.MkdirAll(closedDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(closedDir, "finished.md"), []byte(closed), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	warning = ".capcom/issues/rules-instead.md: issue rules-instead has no ## Acceptance section: " +
		"add one with capcom update rules-instead --body-append <text>"
	return root, warning
}

func TestCheck_OpenIssueWithoutAcceptance_WarnsOnStdoutAndExitsZero(t *testing.T) {
	root, warning := missingAcceptanceStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "check")

	want := "warning: " + warning + "\n" + "check: no problems (1 config, 4 issues, 0 Notes)\n"
	if exitCode != ExitOK || stdout != want || stderr != "" {
		t.Fatalf("check = %d, stdout:\n%s\nstderr %q; want 0 and\n%s", exitCode, stdout, stderr, want)
	}
}

func TestCheck_JSONWithOpenIssueWithoutAcceptance_CarriesTheWarningAndNoProblem(t *testing.T) {
	root, warning := missingAcceptanceStore(t)

	stdout, _, exitCode := runCLI(t, root, "check", "--json")

	var envelope struct {
		Kind     string            `json:"kind"`
		Data     []json.RawMessage `json:"data"`
		Error    json.RawMessage   `json:"error"`
		Warnings []string          `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("Unmarshal: %v\n%s", err, stdout)
	}
	if exitCode != ExitOK || envelope.Kind != "check" || len(envelope.Data) != 0 || envelope.Error != nil {
		t.Errorf("check --json = %d: %s\nwant 0, kind check, no problem and no error", exitCode, stdout)
	}
	if want := []string{warning}; !reflect.DeepEqual(envelope.Warnings, want) {
		t.Errorf("warnings = %q, want %q", envelope.Warnings, want)
	}
}

func TestCheck_FormatSixStore_ClosedIssueWithoutAcceptanceUnderIssues_WarnsNothing(t *testing.T) {
	root := copyFixtureStore(t, 6)
	closed, err := os.ReadFile(filepath.Join(root, ".capcom", "issues", "drop-legacy-flag.md"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(closed), "status: done") || strings.Contains(string(closed), "Acceptance") {
		t.Fatalf("fixture drop-legacy-flag is no closed issue without an Acceptance section:\n%s", closed)
	}

	stdout, stderr, exitCode := runCLI(t, root, "check")

	if exitCode != ExitOK || strings.Contains(stdout+stderr, "Acceptance") {
		t.Fatalf("check = %d, stdout:\n%s\nstderr %q; want 0 and no Acceptance warning", exitCode, stdout, stderr)
	}
}

// nearMissIssue is an open issue with an Acceptance section whose body names valid-issue as
// `valid-isue` on its line 13, and nearMissWarning is the warning capcom check gives for it in
// near-miss.md.
const (
	nearMissIssue   = validIssue + "\nSee `valid-isue` for the cause.\n"
	nearMissWarning = ".capcom/issues/near-miss.md:13: `valid-isue` names no issue or Note; closest: valid-issue"
)

func TestCheck_BacktickedNearMissOfAnID_WarnsOnStdoutAndExitsZero(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue, "near-miss.md": nearMissIssue})

	stdout, stderr, exitCode := runCLI(t, root, "check")

	if want := "warning: " + nearMissWarning + "\n"; exitCode != ExitOK || !isCleanCheck(stdout, want) || stderr != "" {
		t.Fatalf("check = %d, stdout:\n%s\nstderr %q; want 0 and\n%sthen the verdict", exitCode, stdout, stderr, want)
	}
}

func TestCheck_UnparsedFileAndNearMiss_ListsTheProblemsAndExitsOne(t *testing.T) {
	root := newIssueStore(t, map[string]string{
		"valid-issue.md": validIssue,
		"near-miss.md":   nearMissIssue,
		"broken.md":      "no frontmatter at all\nSee `valid-isue` too.\n",
	})

	stdout, stderr, exitCode := runCLI(t, root, "check")

	if exitCode != ExitError || stderr != "" ||
		!strings.HasPrefix(stdout, "warning: "+nearMissWarning+"\n.capcom/issues/broken.md:") {
		t.Fatalf("check = %d, stdout:\n%s\nstderr %q; want 1, the one warning, then the problems of broken.md",
			exitCode, stdout, stderr)
	}
}

func TestPrime_OutdatedSeededNote_CountsNoCheckProblem(t *testing.T) {
	root, _ := outdatedSeedStore(t)

	stdout, _, exitCode := runSeedCLI(t, root, loadMadeUpSeed, "prime")

	if exitCode != ExitOK || !strings.Contains(stdout, "check: no problems\n") {
		t.Errorf("prime = %d, stdout:\n%s\nwant 0 and \"check: no problems\"", exitCode, stdout)
	}
	if strings.Contains(stdout, "is outdated") {
		t.Errorf("prime stdout:\n%s\nwant no mention of the outdated seeded Note", stdout)
	}
}

// conflictedBody is a body carrying the git conflict markers a merge leaves, as an agent might
// paste it from a conflicted file.
const conflictedBody = "Text.\n<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> other\n"

func TestWrites_BodyWithConflictMarkers_WriteAndWarnLikeCheck(t *testing.T) {
	commands := map[string]struct {
		args []string
		path string
	}{
		"create": {
			[]string{"create", "--id", "new-one", "--title", "New one", "--body-file", "body.md", "--acceptance", "A"},
			".capcom/issues/new-one.md",
		},
		"update": {
			[]string{"update", "release-flow", "--body-append-file", "body.md"},
			".capcom/issues/release-flow.md",
		},
		"know add": {
			[]string{"know", "add", "--id", "merged-note", "--title", "Merged", "--body-file", "body.md"},
			".capcom/knowledge/merged-note.md",
		},
		"know update": {
			[]string{"know", "update", "release-flow", "--body-file", "body.md"},
			".capcom/knowledge/release-flow.md",
		},
		"apply": {[]string{"apply", applyFile}, ".capcom/issues/merged.md"},
	}
	for name, command := range commands {
		t.Run(name, func(t *testing.T) {
			root := newKnowStore(t)
			if err := os.WriteFile(filepath.Join(root, "body.md"), []byte(conflictedBody), 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			body := "    " + strings.ReplaceAll(strings.TrimSuffix(conflictedBody, "\n"), "\n", "\n    ")
			writeApplyFile(t, root, "- op: create\n  id: merged\n  title: Merged\n  body: |\n"+body+"\n  acceptance: A\n")

			stdout, stderr, exitCode := runCLI(t, root, append(command.args, "--json")...)
			checkOut, _, _ := runCLI(t, root, "check")

			var wantWarnings []any
			for _, line := range strings.Split(strings.TrimSuffix(checkOut, "\n"), "\n") {
				if strings.HasPrefix(line, command.path+":") {
					wantWarnings = append(wantWarnings, line)
				}
			}
			warnings, _ := decodeEnvelope(t, stdout)["warnings"].([]any)
			if exitCode != ExitOK || len(wantWarnings) != 3 || !reflect.DeepEqual(warnings, wantWarnings) {
				t.Errorf("exit = %d stderr = %q warnings = %v, want the three check lines %v",
					exitCode, stderr, warnings, wantWarnings)
			}
		})
	}
}

func TestApply_DryRunWithConflictMarkers_WarnsAndWritesNothing(t *testing.T) {
	root := newKnowStore(t)
	writeApplyFile(t, root, "- op: create\n  id: merged\n  title: Merged\n  body: |\n    <<<<<<< HEAD\n    ours\n"+
		"    =======\n    theirs\n    >>>>>>> other\n  acceptance: A\n")

	stdout, stderr, exitCode := runCLI(t, root, "apply", applyFile, "--dry-run", "--json")

	warnings, _ := decodeEnvelope(t, stdout)["warnings"].([]any)
	wantFirst := `.capcom/issues/merged.md:9: git conflict marker "<<<<<<< HEAD"; ` +
		"resolve the conflict and delete the markers"
	if exitCode != ExitOK || len(warnings) != 3 || warnings[0] != wantFirst {
		t.Errorf("apply --dry-run = %d stderr = %q warnings = %v, want three conflict marker warnings, the first %q",
			exitCode, stderr, warnings, wantFirst)
	}
	if _, err := os.Stat(filepath.Join(root, ".capcom", "issues", "merged.md")); !os.IsNotExist(err) {
		t.Errorf("merged.md stat = %v, want it not written", err)
	}
}

func TestWrites_BodyWithoutConflictMarkers_DoNotWarn(t *testing.T) {
	root := newKnowStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "update", "release-flow", "--body-append",
		"A setext heading\n=======\n\n```\n<<<<<<< HEAD\n```", "--json")

	warnings, _ := decodeEnvelope(t, stdout)["warnings"].([]any)
	if exitCode != ExitOK || len(warnings) != 0 {
		t.Errorf("update = %d stderr = %q warnings = %v, want none", exitCode, stderr, warnings)
	}
}

// newMisplacedStore creates a store at the format that keeps closed issues apart holding shipped,
// hand-edited to done under .capcom/issues/, and back, hand-edited to open under
// .capcom/issues-closed/, with the Note guide naming shipped's file.
func newMisplacedStore(t *testing.T) string {
	t.Helper()
	root := newClosedRootStore(t,
		map[string]string{"shipped.md": readIssue("Shipped", "done", "", "")},
		map[string]string{"back.md": readIssue("Back", "open", "", acceptanceSection)},
	)
	writeNoteFiles(t, root, map[string]string{
		"guide.md": "---\ntitle: Guide\nrefs: [.capcom/issues/shipped.md]\n---\n",
	})
	return root
}

// checkMovedLines are the lines check prints for newMisplacedStore's two moves, in id order.
var checkMovedLines = []string{
	"moved: back -> .capcom/issues/back.md",
	"moved: shipped -> .capcom/issues-closed/shipped.md",
}

func TestCheck_ClosedRootInUse_HandEditedStatus_MovesBothWaysAndExitsZero(t *testing.T) {
	root := newMisplacedStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "check")

	want := strings.Join(checkMovedLines, "\n") + "\n" + "check: no problems (1 config, 2 issues, 1 Note)\n"
	if exitCode != ExitOK || stdout != want || stderr != "" {
		t.Fatalf("check = %d, stdout:\n%s\nstderr %q; want 0 and\n%s", exitCode, stdout, stderr, want)
	}
	for name, isPresent := range map[string]bool{
		".capcom/issues/back.md":           true,
		".capcom/issues-closed/back.md":    false,
		".capcom/issues-closed/shipped.md": true,
		".capcom/issues/shipped.md":        false,
	} {
		if _, isFound := readRootFile(t, root, name); isFound != isPresent {
			t.Errorf("%s present = %v, want %v", name, isFound, isPresent)
		}
	}
	if note, _ := readRootFile(t, root, ".capcom/knowledge/guide.md"); !strings.Contains(note, "refs: [.capcom/issues-closed/shipped.md]") {
		t.Errorf("guide = %q, want its ref to follow shipped", note)
	}
	if again := mustRun(t, root, "check"); !isCleanCheck(again, "") {
		t.Errorf("second check = %q, want the verdict alone once healed", again)
	}
}

func TestCheck_ClosedRootInUse_UnparseableNote_WarnsItsRefsAreNotCheckedOncePerMovedIssue(t *testing.T) {
	root := newMisplacedStore(t)
	writeNoteFiles(t, root, map[string]string{"broken-note.md": "no frontmatter\n"})

	stdout, _, _ := runCLI(t, root, "check")

	for _, id := range []string{"back", "shipped"} {
		warning := "warning: .capcom/knowledge/broken-note.md: refs not checked for " + id + ": the file does not parse\n"
		if count := strings.Count(stdout, warning); count != 1 {
			t.Errorf("check stdout:\n%s\nwant the warning %q once", stdout, warning)
		}
	}
	if _, isFound := readRootFile(t, root, ".capcom/issues-closed/shipped.md"); !isFound {
		t.Errorf("shipped was not moved to the closed issues root")
	}
}

func TestCheck_ClosedRootInUse_JSON_CarriesEachMoveAsAWarning(t *testing.T) {
	root := newMisplacedStore(t)

	stdout, _, exitCode := runCLI(t, root, "check", "--json")

	var envelope struct {
		Kind     string          `json:"kind"`
		Data     json.RawMessage `json:"data"`
		Warnings []string        `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("Unmarshal: %v\n%s", err, stdout)
	}
	if exitCode != ExitOK || envelope.Kind != "check" || string(envelope.Data) != "[]" {
		t.Errorf("check --json = %d: %s\nwant 0, kind check and an empty problem list", exitCode, stdout)
	}
	if !reflect.DeepEqual(envelope.Warnings, checkMovedLines) {
		t.Errorf("warnings = %q, want %q", envelope.Warnings, checkMovedLines)
	}
}

func TestCheck_ClosedRootInUse_HandEditToDoneWithABadDep_NamesTheProblemAtTheMovedFile(t *testing.T) {
	root := newClosedRootStore(t,
		map[string]string{"shipped.md": readIssue("Shipped", "done", "deps: [no-such-issue]\n", "")},
		nil,
	)

	stdout, _, exitCode := runCLI(t, root, "check")

	want := "moved: shipped -> .capcom/issues-closed/shipped.md\n" +
		".capcom/issues-closed/shipped.md:6: dependency \"no-such-issue\" names no issue by id or by an alias only one issue has\n"
	if exitCode != ExitError || stdout != want {
		t.Errorf("check = %d, stdout:\n%s\nwant 1 and\n%s", exitCode, stdout, want)
	}
}

func TestCheck_ClosedRootInUse_SameIDInBothRoots_ReportsItAndMovesNothing(t *testing.T) {
	root := newClosedRootStore(t,
		map[string]string{"dup-issue.md": readIssue("Open copy", "done", "", "")},
		map[string]string{"dup-issue.md": readIssue("Closed copy", "done", "", "")},
	)

	stdout, _, exitCode := runCLI(t, root, "check")

	if exitCode != ExitError || strings.Contains(stdout, "moved:") ||
		!strings.Contains(stdout, `.capcom/issues-closed/dup-issue.md: duplicate id "dup-issue"`) ||
		!strings.Contains(stdout, `.capcom/issues/dup-issue.md: duplicate id "dup-issue"`) {
		t.Errorf("check = %d, stdout:\n%s\nwant 1, both files named as a duplicate and no move", exitCode, stdout)
	}
	for _, name := range []string{".capcom/issues/dup-issue.md", ".capcom/issues-closed/dup-issue.md"} {
		if _, isFound := readRootFile(t, root, name); !isFound {
			t.Errorf("%s is gone, want both files left in place", name)
		}
	}
}

func TestCheck_ClosedRootInUse_MoveStoppedAfterItsLink_ReportsBothNamesAndMovesNothing(t *testing.T) {
	tests := []struct {
		name   string
		open   map[string]string
		closed map[string]string
		from   string
		to     string
	}{
		{
			"a close", map[string]string{"task.md": readIssue("Task", "open", "", "")}, nil,
			".capcom/issues/task.md", ".capcom/issues-closed/task.md",
		},
		{
			"a reopen", nil, map[string]string{"task.md": readIssue("Task", "done", "", "")},
			".capcom/issues-closed/task.md", ".capcom/issues/task.md",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newClosedRootStore(t, test.open, test.closed)
			from, to := filepath.Join(root, filepath.FromSlash(test.from)), filepath.Join(root, filepath.FromSlash(test.to))
			if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
				t.Fatal(err)
			}
			// A move killed between its link and its removal leaves the file under both names.
			if err := os.Link(from, to); err != nil {
				t.Skipf("no hard links here: %v", err)
			}

			stdout, _, exitCode := runCLI(t, root, "check")

			if exitCode != ExitError || strings.Contains(stdout, "moved:") || strings.Contains(stdout, "already here") ||
				!strings.Contains(stdout, test.from+`: duplicate id "task": the same file as `+test.to) ||
				!strings.Contains(stdout, test.to+`: duplicate id "task": the same file as `+test.from) {
				t.Errorf("check = %d, stdout:\n%s\nwant 1, both names reported as one file and no move", exitCode, stdout)
			}
			for _, path := range []string{from, to} {
				if _, err := os.Lstat(path); err != nil {
					t.Errorf("Lstat(%s) = %v, want both names left in place", path, err)
				}
			}
		})
	}
}

// linkedPairWait is how long TestList_ClosedRootInUse_MoveStoppedAfterItsLink_Warns waits after it
// links a pair: past the five seconds after which the index refresh warns about one.
const linkedPairWait = 6 * time.Second

func TestList_ClosedRootInUse_MoveStoppedAfterItsLink_Warns(t *testing.T) {
	root := newClosedRootStore(t, map[string]string{"task.md": readIssue("Task", "open", "", "")}, nil)
	from := filepath.Join(root, ".capcom", "issues", "task.md")
	to := filepath.Join(root, ".capcom", "issues-closed", "task.md")
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	// A close killed between its link and its removal leaves the file under both names.
	if err := os.Link(from, to); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	time.Sleep(linkedPairWait)

	stdout, _, exitCode := runCLI(t, root, "list")

	want := "warning: .capcom/issues-closed/task.md: the same file as .capcom/issues/task.md, under a second " +
		"name, as a move stopped after its link leaves it; run capcom check"
	if exitCode != ExitOK || strings.Count(stdout, want) != 1 || !strings.Contains(stdout, "task  open  P2  Task") {
		t.Errorf("list = %d, stdout:\n%s\nwant 0, the warning %q once and the task listed", exitCode, stdout, want)
	}
}

func TestCheck_ClosedRootInUse_CleanStore_PrintsOnlyTheVerdictAndExitsZero(t *testing.T) {
	root := newClosedRootStore(t,
		map[string]string{"open-task.md": readIssue("Open task", "open", "", acceptanceSection)},
		map[string]string{"shipped.md": readIssue("Shipped", "done", "", "")},
	)

	stdout, stderr, exitCode := runCLI(t, root, "check")

	want := "check: no problems (1 config, 2 issues, 0 Notes)\n"
	if exitCode != ExitOK || stdout != want || stderr != "" {
		t.Fatalf("check = %d, stdout %q, stderr %q; want 0 and %q", exitCode, stdout, stderr, want)
	}
}

func TestCheck_ClosedRootInUse_MoveUnderAForeignLock_Warns(t *testing.T) {
	root := newMisplacedStore(t)
	acquireToken(t, root, "other-session")

	stdout, _, exitCode := runCLI(t, root, "check")

	if exitCode != ExitOK || strings.Count(stdout, lockWarnAdvice) != 1 ||
		!strings.Contains(lockWarning(stdout), "locked by other-session (item 12)") {
		t.Errorf("check = %d, stdout:\n%s\nwant 0 and one lock warning naming other-session", exitCode, stdout)
	}
}

func TestCheck_ClosedRootInUse_NothingToMoveUnderAForeignLock_IsSilent(t *testing.T) {
	root := newClosedRootStore(t, map[string]string{"open-task.md": readIssue("Open task", "open", "", acceptanceSection)}, nil)
	acquireToken(t, root, "other-session")

	if stdout := mustRun(t, root, "check"); !isCleanCheck(stdout, "") {
		t.Errorf("check = %q, want the verdict alone: a check that moves nothing writes nothing", stdout)
	}
}
