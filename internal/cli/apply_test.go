package cli

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// applyFile is the name the apply tests write their apply file under, in the store's root.
const applyFile = "batch.yaml"

// newApplyStore creates a store with blocker open, waiting open and depending on blocker, other
// open and shipped done.
func newApplyStore(t *testing.T) string {
	t.Helper()
	root := newIssueStore(t, map[string]string{
		"blocker.md": readIssue("Blocker", "open", "", "\nThe blocker.\n"),
		"waiting.md": readIssue("Waiting", "open", "deps: [blocker]\n", "\nThe waiting one.\n"),
		"other.md":   readIssue("Other", "open", "", "\nThe other.\n"),
	})
	writeClosedIssueFiles(t, root, map[string]string{"shipped.md": readIssue("Shipped", "done", "", "\nShipped.\n")})
	return root
}

// writeApplyFile writes content as root's apply file.
func writeApplyFile(t *testing.T, root string, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, applyFile), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

// capcomFiles returns the content of every file below root's .capcom directory, keyed by its slash
// path relative to root.
func capcomFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(filepath.Join(root, ".capcom"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		files[filepath.ToSlash(relative)] = string(data)
		return err
	})
	if err != nil {
		t.Fatalf("WalkDir: %v", err)
	}
	return files
}

// threeCreates creates alpha, beta waiting for alpha, and gamma waiting for both.
const threeCreates = `- op: create
  id: alpha
  title: Alpha
  body: The alpha.
  acceptance: Alpha works.
- op: create
  id: beta
  title: Beta
  body: The beta.
  acceptance: Beta works.
  dep: alpha
- op: create
  id: gamma
  title: Gamma
  body: The gamma.
  acceptance: Gamma works.
  dep: [alpha, beta]
`

func TestApply_ThreeCreatesWithDeps_WritesThemInOneCall(t *testing.T) {
	root := newApplyStore(t)
	writeApplyFile(t, root, threeCreates)

	stdout := mustRun(t, root, "apply", applyFile)

	want := "1  create  alpha  created\n2  create  beta  created\n3  create  gamma  created\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if beta := readStoreFile(t, root, "beta.md"); !strings.Contains(beta, "deps: [alpha]") {
		t.Errorf("beta.md = %q, want deps: [alpha]", beta)
	}
	if gamma := readStoreFile(t, root, "gamma.md"); !strings.Contains(gamma, "deps: [alpha, beta]") {
		t.Errorf("gamma.md = %q, want deps: [alpha, beta]", gamma)
	}
}

func TestApply_CreateWithLabels_CarriesBothLabels(t *testing.T) {
	root := newApplyStore(t)
	writeApplyFile(t, root, "- op: create\n  id: alpha\n  title: Alpha\n  body: The alpha.\n  acceptance: A\n  labels: [a, b]\n")

	stdout := mustRun(t, root, "apply", applyFile)

	if want := "1  create  alpha  created\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if alpha := readStoreFile(t, root, "alpha.md"); !strings.Contains(alpha, "labels: [a, b]") {
		t.Errorf("alpha.md = %q, want labels: [a, b]", alpha)
	}
}

func TestApply_HelpExample_Applies(t *testing.T) {
	root := newIssueStore(t, nil)
	example := helpApplyFile(t, mustRun(t, root, "apply", "--help"))
	writeApplyFile(t, root, example)

	stdout := mustRun(t, root, "apply", applyFile)

	want := "1  create  parse-config  created\n2  create  load-plugins  created\n3  log  parse-config  logged\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	plugins := readStoreFile(t, root, "load-plugins.md")
	if !strings.Contains(plugins, "deps: [parse-config]") || !strings.Contains(plugins, "## Acceptance") {
		t.Errorf("load-plugins.md = %q, want deps: [parse-config] and an Acceptance section", plugins)
	}
	if config := readStoreFile(t, root, "parse-config.md"); !strings.Contains(config, "load-plugins now waits") {
		t.Errorf("parse-config.md = %q, want the log line", config)
	}
}

// helpApplyFile cuts the example apply file out of the apply --help output: the block of lines
// indented four spaces that starts at the first "    - op: " line, with that indent removed.
func helpApplyFile(t *testing.T, help string) string {
	t.Helper()
	const indent = "    "
	var lines []string
	for _, line := range strings.Split(help, "\n") {
		switch {
		case lines == nil && !strings.HasPrefix(line, indent+"- op: "):
		case line == "" || strings.HasPrefix(line, indent):
			lines = append(lines, strings.TrimPrefix(line, indent))
		default:
			return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
		}
	}
	if lines == nil {
		t.Fatalf("apply --help shows no example apply file:\n%s", help)
	}
	return strings.Join(lines, "\n")
}

func TestApply_FailingOperation_LeavesStoreUntouchedAndNamesIt(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "unknown op last",
			content: threeCreates + "- op: reopen\n  id: shipped\n",
			want:    applyFile + ":18: operation 4: ",
		},
		{
			name:    "unknown id in the middle",
			content: "- op: log\n  id: other\n  text: progress\n- op: update\n  id: no-such-issue\n  priority: 1\n- op: close\n  id: blocker\n  reason: done\n",
			want:    applyFile + ":4: operation 2 (update): ",
		},
		{
			name:    "a close of a Closed issue first",
			content: "- op: close\n  id: shipped\n  reason: again\n- op: log\n  id: other\n  text: progress\n",
			want:    applyFile + ":1: operation 1 (close): ",
		},
		{
			name:    "a stale if-match",
			content: "- op: log\n  id: other\n  text: progress\n- op: dep add\n  id: other\n  dep: blocker\n  if-match: 0000000000000000\n",
			want:    applyFile + ":4: operation 2 (dep add): .capcom/issues/other.md: etag 0000000000000000",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newApplyStore(t)
			writeApplyFile(t, root, test.content)
			before := capcomFiles(t, root)

			_, stderr, exitCode := runCLI(t, root, "apply", applyFile)

			if exitCode == ExitOK {
				t.Fatalf("exit = 0, want a failure")
			}
			if !strings.Contains(stderr, test.want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, test.want)
			}
			if after := capcomFiles(t, root); !maps.Equal(after, before) {
				t.Errorf(".capcom/ changed:\nbefore = %v\nafter = %v", before, after)
			}
		})
	}
}

func TestApply_IssueFileFailure_KeepsItsPathAndLine(t *testing.T) {
	root := newApplyStore(t)
	writeApplyFile(t, root, "- op: log\n  id: other\n  text: progress\n- op: update\n  id: other\n  title: \"\"\n")

	stdout, _, exitCode := runCLI(t, root, "apply", applyFile, "--json")

	if exitCode != ExitError {
		t.Fatalf("exit = %d, want %d\nstdout = %s", exitCode, ExitError, stdout)
	}
	failure := decodeEnvelope(t, stdout)["error"].(map[string]any)
	if failure["path"] != applyFile || failure["line"] != float64(4) || failure["code"] != "invalid" {
		t.Errorf("error = %v, want invalid at %s line 4", failure, applyFile)
	}
	want := "operation 2 (update): .capcom/issues/other.md:2: title is required"
	if failure["message"] != want {
		t.Errorf("message = %q, want %q", failure["message"], want)
	}
}

// closeAndCreate closes blocker, which makes waiting Ready, and creates delta.
const closeAndCreate = `- op: close
  id: blocker
  reason: fixed
- op: create
  id: delta
  title: Delta
  body: The delta.
  acceptance: Delta works.
`

func TestApply_DryRunText_ReportsTheRealOutcomeAndWritesNothing(t *testing.T) {
	root := newApplyStore(t)
	writeApplyFile(t, root, closeAndCreate)
	before := capcomFiles(t, root)

	dryRun := mustRun(t, root, "apply", applyFile, "--dry-run")
	isUntouched := maps.Equal(capcomFiles(t, root), before)
	real := mustRun(t, root, "apply", applyFile)

	if !isUntouched {
		t.Errorf("the dry run changed .capcom/")
	}
	want := "1  close  blocker  closed\n2  create  delta  created\nnow ready: waiting\n"
	if real != want {
		t.Errorf("real run = %q, want %q", real, want)
	}
	if dryRun != dryRunLine+"\n"+real {
		t.Errorf("dry run = %q, want %q", dryRun, dryRunLine+"\n"+real)
	}
}

func TestApply_DryRunJSON_EqualsTheRealRunButForEtagAndDryRun(t *testing.T) {
	root := newApplyStore(t)
	writeApplyFile(t, root, closeAndCreate)

	dryRun := decodeEnvelope(t, mustRun(t, root, "apply", applyFile, "--dry-run", "--json"))
	real := decodeEnvelope(t, mustRun(t, root, "apply", applyFile, "--json"))

	if dryRun["kind"] != kindApply || real["kind"] != kindApply {
		t.Fatalf("kinds = %v and %v, want %s", dryRun["kind"], real["kind"], kindApply)
	}
	dryData, realData := dryRun["data"].(map[string]any), real["data"].(map[string]any)
	if dryData["dry_run"] != true || realData["dry_run"] != false {
		t.Errorf("dry_run = %v and %v, want true and false", dryData["dry_run"], realData["dry_run"])
	}
	for _, data := range []map[string]any{dryData, realData} {
		for _, operation := range data["ops"].([]any) {
			delete(operation.(map[string]any), "etag")
		}
		delete(data, "dry_run")
	}
	if !reflect.DeepEqual(dryData, realData) {
		t.Errorf("dry run data = %v, want the real run's %v", dryData, realData)
	}
	wantFirst := map[string]any{"index": float64(1), "line": float64(1), "op": "close", "id": "blocker", "outcome": "closed"}
	if first := realData["ops"].([]any)[0].(map[string]any); !maps.Equal(first, wantFirst) {
		t.Errorf("ops[0] = %v, want %v", first, wantFirst)
	}
}

func TestApply_KV_PrintsARecordPerOperation(t *testing.T) {
	root := newApplyStore(t)
	writeApplyFile(t, root, "- op: log\n  id: other\n  text: progress\n- op: dep add\n  id: other\n  dep: blocker\n")

	stdout := mustRun(t, root, "apply", applyFile, "--kv")

	for _, want := range []string{
		"INDEX=1\nLINE=1\nOP=log\nID=other\nETAG=",
		"STATUS=logged\nINDEX=2\nLINE=4\nOP=dep add\nID=other\nETAG=",
		"STATUS=dep_added\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want it to contain %q", stdout, want)
		}
	}
}

func TestApply_Stdin_ReadsTheApplyFile(t *testing.T) {
	root := newApplyStore(t)

	stdout, stderr, exitCode := runCLIWith(t, root, "- op: log\n  id: other\n  text: from stdin\n", nil, "apply", stdinPath)

	if exitCode != ExitOK {
		t.Fatalf("exit = %d\nstdout = %s\nstderr = %s", exitCode, stdout, stderr)
	}
	if other := readStoreFile(t, root, "other.md"); !strings.Contains(other, "from stdin") {
		t.Errorf("other.md = %q, want the log entry", other)
	}
}

func TestApply_StdinFailure_NamesStdin(t *testing.T) {
	root := newApplyStore(t)

	_, stderr, _ := runCLIWith(t, root, "- op: log\n  id: no-such-issue\n  text: lost\n", nil, "apply", stdinPath)

	if want := applyStdinName + ":1: operation 1 (log): "; !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
}

func TestApply_LockHeldForOneIssueOfTheBatch_WarnsOnce(t *testing.T) {
	root := newApplyStore(t)
	mustRun(t, root, "lock", "acquire", "--purpose", "other", "--holder", "other-session")
	writeApplyFile(t, root, "- op: log\n  id: other\n  text: progress\n- op: log\n  id: blocker\n  text: progress\n- op: log\n  id: other\n  text: more\n")

	dryRun := mustRun(t, root, "apply", applyFile, "--dry-run")
	real := mustRun(t, root, "apply", applyFile)

	if strings.Contains(dryRun, lockWarnAdvice) {
		t.Errorf("dry run = %q, want no lock warning", dryRun)
	}
	if strings.Count(real, lockWarnAdvice) != 1 {
		t.Errorf("stdout = %q, want exactly one lock warning", real)
	}
}

func TestApply_LockHeldForTheOnlyIssueOfTheBatch_IsSilent(t *testing.T) {
	root := newApplyStore(t)
	mustRun(t, root, "lock", "acquire", "--purpose", "other", "--holder", "other-session")
	writeApplyFile(t, root, "- op: log\n  id: other\n  text: progress\n")

	stdout := mustRun(t, root, "apply", applyFile)

	if strings.Contains(stdout, lockWarnAdvice) {
		t.Errorf("stdout = %q, want no lock warning", stdout)
	}
}

func TestApply_OutsideGitJSON_SaysToRunCapcomInsideTheRepository(t *testing.T) {
	dir := outsideGitDir(t)
	writeApplyFile(t, dir, threeCreates)

	stdout, _, exitCode := runCLI(t, dir, "--json", "apply", applyFile)

	failure, _ := decodeEnvelope(t, stdout)["error"].(map[string]any)
	want := map[string]any{
		"code":    string(CodeInvalid),
		"message": "working directory " + dir + " is not inside a git repository",
		"hint":    "run capcom from inside the repository",
	}
	if exitCode != ExitError || !reflect.DeepEqual(failure, want) {
		t.Errorf("exit = %d error = %v, want %d and %v", exitCode, failure, ExitError, want)
	}
	if strings.Contains(stdout, "--help") {
		t.Errorf("stdout = %q, want no --help hint outside git", stdout)
	}
}

// newClosedRootApplyStore creates a store at the store format that keeps closed issues apart, with
// blocker open, waiting open and depending on blocker, and other open, and a Note whose refs name
// blocker's file.
func newClosedRootApplyStore(t *testing.T) string {
	t.Helper()
	root := newClosedRootStore(t, map[string]string{
		"blocker.md": readIssue("Blocker", "open", "", "\nThe blocker.\n"),
		"waiting.md": readIssue("Waiting", "open", "deps: [blocker]\n", "\nThe waiting one.\n"),
		"other.md":   readIssue("Other", "open", "", "\nThe other.\n"),
	}, nil)
	writeNoteFiles(t, root, map[string]string{
		"blocker-notes.md": "---\ntitle: Blocker notes\nrefs: [.capcom/issues/blocker.md]\n---\n",
	})
	return root
}

// closeTwo closes blocker, which makes waiting Ready, and other.
const closeTwo = `- op: close
  id: blocker
  reason: fixed
- op: close
  id: other
  reason: done
`

func TestApply_ClosedRootInUse_ClosingTwoIssues_MovesBoth(t *testing.T) {
	root := newClosedRootApplyStore(t)
	writeApplyFile(t, root, closeTwo)

	stdout, stderr, exitCode := runCLI(t, root, "apply", applyFile)

	if exitCode != ExitOK || stderr != "" {
		t.Fatalf("exit = %d, stderr = %q; want 0 and no warning", exitCode, stderr)
	}
	if want := "1  close  blocker  closed\n2  close  other  closed\nnow ready: waiting\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	files := capcomFiles(t, root)
	for _, id := range []string{"blocker", "other"} {
		if content, isMoved := files[".capcom/issues-closed/"+id+".md"]; !isMoved || !strings.Contains(content, "status: done") {
			t.Errorf("%s in the closed issues' directory = %q %v, want it closed there", id, content, isMoved)
		}
		if _, isLeft := files[".capcom/issues/"+id+".md"]; isLeft {
			t.Errorf("%s still in .capcom/issues/", id)
		}
	}
	want := "refs: [.capcom/issues-closed/blocker.md]\n"
	if note := readNoteFile(t, root, "blocker-notes.md"); !strings.Contains(note, want) {
		t.Errorf("blocker-notes.md = %q; want it to contain %q", note, want)
	}
}

func TestApply_ClosedRootInUse_WriteThenClose_WarnsAtTheMovedPath(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "applied", args: []string{"apply", applyFile}},
		{name: "dry run", args: []string{"apply", applyFile, "--dry-run"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newClosedRootApplyStore(t)
			writeApplyFile(t, root, "- op: log\n  id: blocker\n  text: found the cause\n"+
				"- op: update\n  id: other\n  plan: no-such-plan\n"+closeTwo)

			stdout, stderr, exitCode := runCLI(t, root, test.args...)

			if exitCode != ExitOK || stderr != "" {
				t.Fatalf("exit = %d, stderr = %q; want 0 and nothing on stderr", exitCode, stderr)
			}
			if strings.Contains(stdout, "not checked for git conflict markers") {
				t.Errorf("stdout = %q; want no unchecked-file warning for the logged issue", stdout)
			}
			if want := "warning: .capcom/issues-closed/other.md: plan "; !strings.Contains(stdout, want) {
				t.Errorf("stdout = %q; want it to contain %q", stdout, want)
			}
			if stale := ".capcom/issues/"; strings.Contains(stdout, stale) {
				t.Errorf("stdout = %q; want no warning naming a path below %q", stdout, stale)
			}
		})
	}
}

func TestApply_ClosedRootInUse_LogDroppingCommentsThenClose_WarnsAtTheMovedPath(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "applied", args: []string{"apply", applyFile}},
		{name: "dry run", args: []string{"apply", applyFile, "--dry-run"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newClosedRootApplyStore(t)
			writeIssueFiles(t, root, map[string]string{
				"other.md": readIssue("Other", "open", "# a reviewer's comment\n", "\nThe other.\n"),
			})
			writeApplyFile(t, root, "- op: log\n  id: other\n  text: found the cause\n"+closeTwo)

			stdout, stderr, exitCode := runCLI(t, root, test.args...)

			if exitCode != ExitOK || stderr != "" {
				t.Fatalf("exit = %d, stderr = %q; want 0 and nothing on stderr", exitCode, stderr)
			}
			want := "warning: .capcom/issues-closed/other.md: frontmatter comments are not kept; " +
				"capcom writes frontmatter in canonical form"
			if !strings.Contains(stdout, want) {
				t.Errorf("stdout = %q; want it to contain %q", stdout, want)
			}
			if stale := ".capcom/issues/"; strings.Contains(stdout, stale) {
				t.Errorf("stdout = %q; want no warning naming a path below %q", stdout, stale)
			}
		})
	}
}

func TestApply_ClosedRootInUse_FailingThirdOperation_MovesNeither(t *testing.T) {
	root := newClosedRootApplyStore(t)
	writeApplyFile(t, root, closeTwo+"- op: update\n  id: no-such-issue\n  priority: 1\n")
	before := capcomFiles(t, root)

	_, stderr, exitCode := runCLI(t, root, "apply", applyFile)

	if exitCode == ExitOK {
		t.Fatalf("exit = 0, want a failure")
	}
	if want := applyFile + ":7: operation 3 (update): "; !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
	if after := capcomFiles(t, root); !maps.Equal(after, before) {
		t.Errorf(".capcom/ changed:\nbefore = %v\nafter = %v", before, after)
	}
	if _, err := os.Lstat(filepath.Join(root, ".capcom", "issues-closed")); !os.IsNotExist(err) {
		t.Errorf(".capcom/issues-closed: Lstat err = %v, want it missing", err)
	}
}

func TestApply_ClosedRootInUse_DryRun_MovesNothing(t *testing.T) {
	root := newClosedRootApplyStore(t)
	writeApplyFile(t, root, closeTwo)
	before := capcomFiles(t, root)

	stdout := mustRun(t, root, "apply", applyFile, "--dry-run")

	want := dryRunLine + "\n1  close  blocker  closed\n2  close  other  closed\nnow ready: waiting\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if after := capcomFiles(t, root); !maps.Equal(after, before) {
		t.Errorf(".capcom/ changed:\nbefore = %v\nafter = %v", before, after)
	}
	if _, err := os.Lstat(filepath.Join(root, ".capcom", "issues-closed")); !os.IsNotExist(err) {
		t.Errorf(".capcom/issues-closed: Lstat err = %v, want it missing", err)
	}
}

func TestApply_OpLeavingNoAcceptance_WarnsOnceInItsCommandsWording(t *testing.T) {
	createWarning := fmt.Sprintf(createAcceptanceWarning, "new-one", "new-one")
	updateWarning := fmt.Sprintf(updateAcceptanceWarning, "bare-one", "bare-one")
	const createBare = "- op: create\n  id: new-one\n  title: New one\n  body: No way to tell it is done.\n"
	cases := []struct {
		name    string
		content string
		want    []string
	}{
		{
			name:    "create without acceptance",
			content: createBare,
			want:    []string{createWarning},
		},
		{
			name:    "create with acceptance",
			content: createBare + "  acceptance: It works.\n",
		},
		{
			name:    "update of the priority only",
			content: "- op: update\n  id: bare-one\n  priority: 1\n",
		},
		{
			name:    "standing create",
			content: createBare + "  standing: true\n",
		},
		{
			name:    "create then an update appending acceptance",
			content: createBare + "- op: update\n  id: new-one\n  body-append: \"## Acceptance\\n\\n- It works.\"\n",
		},
		{
			name:    "create then a close",
			content: createBare + "- op: close\n  id: new-one\n  reason: done\n",
		},
		{
			name:    "create without a body",
			content: "- op: create\n  id: new-one\n  title: New one\n",
			want:    []string{fmt.Sprintf(emptyBodyWarning, "new-one", "new-one")},
		},
		{
			name:    "create without a body then an update appending one",
			content: "- op: create\n  id: new-one\n  title: New one\n- op: update\n  id: new-one\n  body-append: More.\n",
			want:    []string{fmt.Sprintf(emptyBodyWarning, "new-one", "new-one")},
		},
		{
			name:    "create then an update appending rules",
			content: createBare + "- op: update\n  id: new-one\n  body-append: \"## Rules\\n\\n- It works.\"\n",
			want:    []string{createWarning},
		},
		{
			name:    "update appending to an issue without acceptance",
			content: "- op: update\n  id: bare-one\n  body-append: More.\n",
			want:    []string{updateWarning},
		},
		{
			name:    "update replacing in an issue without acceptance",
			content: "- op: update\n  id: bare-one\n  body-replace-old: No way\n  body-replace-new: Still no way\n",
			want:    []string{updateWarning},
		},
		{
			name:    "two updates appending to an issue without acceptance",
			content: "- op: update\n  id: bare-one\n  body-append: More.\n- op: update\n  id: bare-one\n  body-append: Even more.\n",
			want:    []string{updateWarning},
		},
		{
			name:    "update appending to a standing issue",
			content: "- op: update\n  id: standing-one\n  body-append: More.\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := newAcceptanceStore(t)
			writeApplyFile(t, root, tc.content)

			warnings := jsonWarnings(t, root, "", "apply", applyFile)

			if !slices.Equal(warnings, tc.want) {
				t.Errorf("warnings = %q, want %q", warnings, tc.want)
			}
		})
	}
}

func TestApply_DryRunOfACreateWithoutAcceptance_WarnsInText(t *testing.T) {
	root := newAcceptanceStore(t)
	writeApplyFile(t, root, "- op: create\n  id: new-one\n  title: New one\n  body: What.\n")

	stdout := mustRun(t, root, "apply", applyFile, "--dry-run")

	want := "warning: " + fmt.Sprintf(createAcceptanceWarning, "new-one", "new-one") + "\n"
	if !strings.HasPrefix(stdout, want) {
		t.Errorf("stdout = %q, want it to open with %q", stdout, want)
	}
}
