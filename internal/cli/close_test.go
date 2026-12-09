package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/nodefile"
)

// closedPrefix matches the closed time capcom writes: RFC3339 UTC to the second.
const closedPrefix = "closed: 20"

// shippedConfig names no status done: its done category is "shipped" and its todo one "triage".
const shippedConfig = `statuses:
  triage: todo
  open: todo
  shipped: done
  binned: dropped
`

func TestClose_SeveralIDsOneAlreadyClosed_ClosesTheRestAndReportsEach(t *testing.T) {
	root := newWriteStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "close", "--kv", "login-flow", "shipped-fix", "former-name",
		"--reason", "merged in abc123")

	want := "ID=login-flow\nSTATUS=closed\nID=shipped-fix\nSTATUS=already_closed\nID=renamed-issue\nSTATUS=closed\n"
	if exitCode != ExitOK || stderr != "" || stdout != want {
		t.Fatalf("exit = %d stderr = %q\nstdout = %q\nwant     %q", exitCode, stderr, stdout, want)
	}
	login := readClosedStoreFile(t, root, "login-flow.md")
	if !strings.Contains(login, "status: done\n") || !strings.Contains(login, closedPrefix) ||
		!strings.Contains(login, "reason: merged in abc123\n") {
		t.Errorf("login-flow.md = %q", login)
	}
	if shipped := readClosedStoreFile(t, root, "shipped-fix.md"); !strings.Contains(shipped, "reason: finished\n") {
		t.Errorf("already closed shipped-fix.md was rewritten: %q", shipped)
	}
}

func TestClose_OneIDMissing_ClosesTheOthersAndExitsNotFound(t *testing.T) {
	root := newWriteStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "close", "--kv", "no-such-issue", "login-flow", "--reason", "done")

	want := "ID=no-such-issue\nSTATUS=not_found\nID=login-flow\nSTATUS=closed\n"
	if exitCode != ExitNotFound || stderr != "" || stdout != want {
		t.Errorf("exit = %d stderr = %q\nstdout = %q\nwant     %q", exitCode, stderr, stdout, want)
	}
}

func TestClose_WithoutReason_FailsAndWritesNothing(t *testing.T) {
	cases := map[string][]string{
		"no flag":     {"close", "login-flow"},
		"blank flag":  {"close", "login-flow", "--reason", "  "},
		"reopen flag": {"reopen", "shipped-fix"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			root := newWriteStore(t)
			before := readStoreFile(t, root, "login-flow.md")

			_, stderr, exitCode := runCLI(t, root, args...)

			if exitCode == ExitOK || !strings.Contains(stderr, "--reason") {
				t.Errorf("exit = %d stderr = %q, want a failure naming --reason", exitCode, stderr)
			}
			if after := readStoreFile(t, root, "login-flow.md"); after != before {
				t.Errorf("login-flow.md changed:\n%s", after)
			}
		})
	}
}

func TestClose_AsDropped_SetsTheDroppedStatus(t *testing.T) {
	root := newWriteStore(t)

	mustRun(t, root, "close", "login-flow", "--status", "dropped", "--reason", "superseded")

	content := readClosedStoreFile(t, root, "login-flow.md")
	if !strings.Contains(content, "status: dropped\n") || !strings.Contains(content, "reason: superseded\n") {
		t.Errorf("login-flow.md = %q", content)
	}
}

func TestClose_StatusNotClosed_FailsInvalid(t *testing.T) {
	root := newWriteStore(t)

	stdout, _, exitCode := runCLI(t, root, "close", "--json", "login-flow", "--status", "parked", "--reason", "x")

	envelope := decodeEnvelope(t, stdout)
	if code := envelope["error"].(map[string]any)["code"]; exitCode != ExitError || code != string(CodeInvalid) {
		t.Errorf("exit = %d envelope = %v, want invalid", exitCode, envelope)
	}
}

func TestClose_ConfigWithoutDoneStatus_UsesTheFirstDoneCategoryStatus(t *testing.T) {
	root := newIssueStore(t, nil)
	if err := os.WriteFile(filepath.Join(root, ".capcom", "config.yaml"), []byte(shippedConfig), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	writeIssueFiles(t, root, map[string]string{"login-flow.md": readIssue("Login flow", "open", "", "")})

	mustRun(t, root, "close", "login-flow", "--reason", "shipped in 1.2")

	if content := readStoreFile(t, root, "login-flow.md"); !strings.Contains(content, "status: shipped\n") {
		t.Fatalf("login-flow.md = %q", content)
	}
	mustRun(t, root, "reopen", "login-flow", "--reason", "regressed")
	if content := readStoreFile(t, root, "login-flow.md"); !strings.Contains(content, "status: triage\n") {
		t.Errorf("reopened login-flow.md = %q, want the first todo status", content)
	}
}

func TestReopen_ClosedIssue_ClearsClosingFieldsAndLogsTheReason(t *testing.T) {
	root := newWriteStore(t)

	mustRun(t, root, "reopen", "shipped-fix", "--reason", "the fix regressed")

	content := readStoreFile(t, root, "shipped-fix.md")
	want := "---\ntitle: Shipped fix\nstatus: open\ntype: task\npriority: 2\ncreated: 2026-10-11T09:00:00Z\n---\n" +
		"\nDone.\n\n## Log\n\n- " + today() + " Test Author: reopened: the fix regressed\n"
	if content != want {
		t.Errorf("shipped-fix.md = %q\nwant            %q", content, want)
	}
}

func TestReopen_OpenIssue_FailsInvalid(t *testing.T) {
	root := newWriteStore(t)

	_, stderr, exitCode := runCLI(t, root, "reopen", "login-flow", "--reason", "again")
	stdout, _, jsonExitCode := runCLI(t, root, "reopen", "--json", "login-flow", "--reason", "again")

	wantStderr := "capcom: .capcom/issues/login-flow.md: status \"open\" is in the todo category, " +
		"so the issue is not closed; only a closed issue can be reopened\nhint: capcom reopen --help\n"
	if exitCode != ExitError || stderr != wantStderr {
		t.Errorf("exit = %d\nstderr = %q\nwant     %q", exitCode, stderr, wantStderr)
	}
	failure, _ := decodeEnvelope(t, stdout)["error"].(map[string]any)
	if jsonExitCode != ExitError || failure["code"] != string(CodeInvalid) {
		t.Errorf("--json exit = %d error = %v, want invalid", jsonExitCode, failure)
	}
}

func TestClose_AlreadyClosed_KeepsClosedTimeAndReason(t *testing.T) {
	root := newWriteStore(t)
	before := readClosedStoreFile(t, root, "shipped-fix.md")

	text, textStderr, textExitCode := runCLI(t, root, "close", "shipped-fix", "--reason", "again")
	kv, kvStderr, kvExitCode := runCLI(t, root, "close", "--kv", "shipped-fix", "--reason", "again")

	if textExitCode != ExitOK || textStderr != "" || text != "shipped-fix  already_closed\n" {
		t.Errorf("text: exit = %d stderr = %q stdout = %q", textExitCode, textStderr, text)
	}
	if kvExitCode != ExitOK || kvStderr != "" || kv != "ID=shipped-fix\nSTATUS=already_closed\n" {
		t.Errorf("--kv: exit = %d stderr = %q stdout = %q", kvExitCode, kvStderr, kv)
	}
	if after := readClosedStoreFile(t, root, "shipped-fix.md"); after != before {
		t.Errorf("shipped-fix.md was rewritten:\n%s\nwant\n%s", after, before)
	}
}

// newInvalidFooStore creates an issue store where foo.md is invalid beside a valid foo-bar, and
// returns its root and the content of every issue file by slash path.
func newInvalidFooStore(t *testing.T) (string, map[string]string) {
	t.Helper()
	files := map[string]string{
		"foo.md":     "---\nstatus: open\n---\n",
		"foo-bar.md": readIssue("Foo bar", "open", "", ""),
	}
	root := newIssueStore(t, nil)
	writeIssueFiles(t, root, files)
	return root, files
}

func TestClose_IDOfInvalidFile_FailsNotFoundAndLeavesThePrefixMatchOpen(t *testing.T) {
	root, files := newInvalidFooStore(t)

	_, stderr, exitCode := runCLI(t, root, "close", "foo", "--reason", "x")

	if exitCode != ExitNotFound || !strings.Contains(stderr, `id "foo" not found: .capcom/issues/foo.md`) {
		t.Errorf("exit = %d stderr = %q, want not found naming foo.md", exitCode, stderr)
	}
	assertIssueFilesUnchanged(t, root, files)
}

func TestClose_AliasOfInvalidFile_FailsNotFoundAndLeavesThePrefixMatchOpen(t *testing.T) {
	files := map[string]string{
		"auth-rework.md": readIssue("Auth rework", "bogus", "aliases: [auth]\n", ""),
		"auth-tests.md":  readIssue("Auth tests", "open", "", ""),
	}
	root := newIssueStore(t, nil)
	writeIssueFiles(t, root, files)

	_, stderr, exitCode := runCLI(t, root, "close", "auth", "--reason", "x")

	want := `id "auth" not found: .capcom/issues/auth-rework.md is invalid`
	if exitCode != ExitNotFound || !strings.Contains(stderr, want) {
		t.Errorf("exit = %d stderr = %q, want not found naming auth-rework.md", exitCode, stderr)
	}
	assertIssueFilesUnchanged(t, root, files)
}

func TestClose_IDOfOversizeFile_FailsNotFoundAndLeavesThePrefixMatchOpen(t *testing.T) {
	oversize := readIssue("Foo", "open", "", "")
	files := map[string]string{
		"foo.md":     oversize + strings.Repeat("x", 1<<20+1-len(oversize)),
		"foo-bar.md": readIssue("Foo bar", "open", "", ""),
	}
	root := newIssueStore(t, nil)
	writeIssueFiles(t, root, files)

	_, stderr, exitCode := runCLI(t, root, "close", "foo", "--reason", "x")

	want := `id "foo" not found: .capcom/issues/foo.md is invalid`
	if exitCode != ExitNotFound || !strings.Contains(stderr, want) {
		t.Errorf("exit = %d stderr = %q, want not found naming foo.md", exitCode, stderr)
	}
	assertIssueFilesUnchanged(t, root, files)
}

func TestClose_DuplicatedID_FailsNamingBothFilesAndLeavesThePrefixMatchOpen(t *testing.T) {
	root, files := newDuplicateIssueStore(t)

	_, stderr, exitCode := runCLI(t, root, "close", "foo", "--reason", "x")

	assertDuplicateRefusal(t, root, stderr, exitCode, ".capcom/issues/foo.md", ".capcom/issues/sub-issue/foo.md")
	assertIssueFilesUnchanged(t, root, files)
}

func TestClose_LastDepThroughAlias_EndsWithNowReady(t *testing.T) {
	root := newDepStore(t)

	stdout := mustRun(t, root, "close", "db-schema", "--reason", "migrated")

	if want := "db-schema  closed\nnow ready: build-pipeline\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestClose_AsDropped_AlsoReadiesTheDependent(t *testing.T) {
	root := newDepStore(t)

	stdout := mustRun(t, root, "close", "db-schema", "--status", "dropped", "--reason", "not needed")

	if got := lastLine(stdout); got != "now ready: build-pipeline" {
		t.Errorf("last line = %q, want the now ready line", got)
	}
}

func TestClose_NothingReadied_PrintsNoNowReadyLine(t *testing.T) {
	root := newDepStore(t)

	stdout := mustRun(t, root, "close", "login-flow", "--reason", "done")

	if want := "login-flow  closed\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

// newShipStore extends newDepStore with ship-it, which needs both db-schema and login-flow.
func newShipStore(t *testing.T) string {
	t.Helper()
	root := newDepStore(t)
	writeIssueFiles(t, root, map[string]string{
		"ship-it.md": readIssue("Ship it", "open", "deps: [db-schema, login-flow]\n", ""),
	})
	return root
}

func TestClose_SeveralIDs_ReportsEachReadiedIDOnce(t *testing.T) {
	root := newShipStore(t)

	stdout := mustRun(t, root, "close", "db-schema", "login-flow", "--reason", "shipped")

	want := "db-schema  closed\nlogin-flow  closed\nnow ready: build-pipeline, ship-it\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestClose_JSON_CarriesNowReadyPerArgument(t *testing.T) {
	root := newShipStore(t)

	stdout, _, exitCode := runCLI(t, root, "close", "--json", "db-schema", "no-such-issue", "login-flow",
		"release-notes", "--reason", "shipped")

	data, _ := decodeEnvelope(t, stdout)["data"].([]any)
	want := map[string][]any{
		"db-schema":     {"build-pipeline"},
		"no-such-issue": {},
		"login-flow":    {"ship-it"},
		"release-notes": {},
	}
	if exitCode != ExitNotFound || len(data) != len(want) {
		t.Fatalf("exit = %d data = %v", exitCode, data)
	}
	for _, item := range data {
		record, _ := item.(map[string]any)
		id, _ := record["id"].(string)
		nowReady, isList := record["now_ready"].([]any)
		if !isList || !reflect.DeepEqual(nowReady, want[id]) {
			t.Errorf("%s now_ready = %#v, want %v", id, record["now_ready"], want[id])
		}
	}
}

func TestClose_HiddenDependent_IsNotReported(t *testing.T) {
	root := newIssueStore(t, nil)
	if err := os.WriteFile(filepath.Join(root, ".capcom", "config.yaml"), []byte(readyConfig), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	writeIssueFiles(t, root, map[string]string{
		"db-schema.md":      readIssue("Schema", "open", "", ""),
		"build-pipeline.md": readIssue("Build pipeline", "open", "deps: [db-schema]\n", ""),
		"deploy-prod.md":    readIssue("Deploy", "open", "labels: [owner-run]\ndeps: [db-schema]\n", ""),
	})

	stdout := mustRun(t, root, "close", "db-schema", "--reason", "migrated")

	if got := lastLine(stdout); got != "now ready: build-pipeline" {
		t.Errorf("last line = %q, want deploy-prod left out", got)
	}
}

// setBeforeCloseEdit installs hook as beforeCloseEdit for the rest of the test.
func setBeforeCloseEdit(t *testing.T, hook func(entry index.Entry)) {
	t.Helper()
	previous := beforeCloseEdit
	beforeCloseEdit = hook
	t.Cleanup(func() { beforeCloseEdit = previous })
}

func TestClose_ClosedByAnotherSessionAfterResolve_ReportsAlreadyClosedAndKeepsTheFile(t *testing.T) {
	closedElsewhere := "---\ntitle: Login flow\nstatus: done\ntype: task\npriority: 2\n" +
		"created: 2026-10-11T09:00:00Z\nclosed: 2026-01-01T00:00:00Z\nreason: elsewhere\n---\n"
	tests := []struct {
		name   string
		format []string
		want   string
	}{
		{name: "text", want: "login-flow  already_closed\n"},
		{name: "kv", format: []string{"--kv"}, want: "ID=login-flow\nSTATUS=already_closed\n"},
		{name: "json", format: []string{"--json"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newWriteStore(t)
			writeIssueFiles(t, root, map[string]string{
				"follow-up.md": readIssue("Follow up", "open", "deps: [login-flow]\n", ""),
			})
			setBeforeCloseEdit(t, func(entry index.Entry) {
				writeIssueFiles(t, root, map[string]string{entry.ID + ".md": closedElsewhere})
			})
			args := append([]string{"close"}, test.format...)
			args = append(args, "login-flow", "--reason", "shipped")

			stdout, stderr, exitCode := runCLI(t, root, args...)

			if exitCode != ExitOK || stderr != "" {
				t.Fatalf("exit = %d stderr = %q stdout = %q", exitCode, stderr, stdout)
			}
			if test.want != "" && stdout != test.want {
				t.Errorf("stdout = %q, want %q", stdout, test.want)
			}
			if test.want == "" {
				data, _ := decodeEnvelope(t, stdout)["data"].([]any)
				if len(data) != 1 {
					t.Fatalf("data = %v, want one record", data)
				}
				record, _ := data[0].(map[string]any)
				nowReady, isList := record["now_ready"].([]any)
				if record["outcome"] != outcomeAlreadyClosed || !isList || len(nowReady) != 0 {
					t.Errorf("data = %v, want outcome already_closed and now_ready []", data)
				}
			}
			if after := readStoreFile(t, root, "login-flow.md"); after != closedElsewhere {
				t.Errorf("login-flow.md =\n%s\nwant the file the other session wrote\n%s", after, closedElsewhere)
			}
		})
	}
}

func TestClose_IssueHoldingRelatedInAFormatOneStore_FailsItAndClosesTheOthers(t *testing.T) {
	login := readIssue("Login flow", "open", "related: [db-schema]\n", "")
	root := newIssueStore(t, map[string]string{
		"build-pipeline.md": readIssue("Build pipeline", "open", "", ""),
		"db-schema.md":      readIssue("Schema", "open", "", ""),
		"login-flow.md":     login,
	})
	const keylessConfig = "types: [bug, feature, task, chore]\n"
	writeStoreConfig(t, root, keylessConfig)

	stdout, _, exitCode := runCLI(t, root, "--json", "close", "login-flow", "build-pipeline", "--reason", "done")

	envelope := decodeEnvelope(t, stdout)
	failure, _ := envelope["error"].(map[string]any)
	message, _ := failure["message"].(string)
	const wantMessage = ".capcom/issues/login-flow.md: related needs store format 2, but the store declares format 1"
	const wantHint = "ask the user before raising it for everyone: capcom upgrade --format 2"
	if exitCode != ExitError || failure["code"] != string(CodeInvalid) || message != wantMessage ||
		failure["hint"] != wantHint {
		t.Errorf("exit = %d error = %v; want invalid %q hinting %q", exitCode, failure, wantMessage, wantHint)
	}
	if config := readStoreConfig(t, root); config != keylessConfig {
		t.Errorf("config.yaml = %q; want it unchanged", config)
	}
	if after := readStoreFile(t, root, "login-flow.md"); after != login {
		t.Errorf("login-flow.md = %q; want it unchanged", after)
	}
	if build := readStoreFile(t, root, "build-pipeline.md"); !strings.Contains(build, "status: done\n") {
		t.Errorf("build-pipeline.md = %q; want it closed", build)
	}
}

func TestClose_StandingIssue_IsRefusedNamingTheMark(t *testing.T) {
	root := newStandingStore(t)
	before := readStoreFile(t, root, "feature-requests.md")

	stdout, stderr, exitCode := runCLI(t, root, "close", "feature-requests", "--reason", "done")

	want := fmt.Sprintf(standingRefusalText, "feature-requests", "feature-requests")
	if exitCode != ExitError || stdout != "" || stderr != want ||
		readStoreFile(t, root, "feature-requests.md") != before {
		t.Errorf("exit = %d stdout = %q\nstderr = %q\nwant     %q", exitCode, stdout, stderr, want)
	}
	wantHint := fmt.Sprintf(standingHint, "feature-requests")
	if hint := jsonErrorHint(t, root, "close", "feature-requests", "--reason", "done"); hint != wantHint {
		t.Errorf("--json hint = %q, want %q", hint, wantHint)
	}
}

func TestClose_StandingAndPlainIssueTogether_ClosesThePlainOneAndRefusesTheStanding(t *testing.T) {
	root := newStandingStore(t)
	before := readStoreFile(t, root, "feature-requests.md")

	stdout, stderr, exitCode := runCLI(t, root, "close", "feature-requests", "login-flow", "--reason", "done")

	// The refusal goes with a partial result, rendered before Run sees it, and keeps its own hint.
	want := fmt.Sprintf(standingRefusalText, "feature-requests", "feature-requests")
	if exitCode != ExitError || stdout != "login-flow  closed\n" || stderr != want {
		t.Errorf("exit = %d stdout = %q\nstderr = %q\nwant     %q", exitCode, stdout, stderr, want)
	}
	if readStoreFile(t, root, "feature-requests.md") != before {
		t.Error("the standing feature-requests.md was rewritten")
	}
	if login := readClosedStoreFile(t, root, "login-flow.md"); !strings.Contains(login, "status: done\n") {
		t.Errorf("login-flow.md = %q, want it closed", login)
	}
}

// commentedIssue is an open issue whose frontmatter holds a comment line above its status.
func commentedIssue(title string) string {
	return strings.Replace(readIssue(title, "open", "", ""), "status: open\n", "# why: customer outage\nstatus: open\n", 1)
}

func TestClose_FrontmatterComment_WarnsItIsDroppedInEveryFormat(t *testing.T) {
	root := newIssueStore(t, map[string]string{
		"text-issue.md": commentedIssue("Text"),
		"json-issue.md": commentedIssue("JSON"),
		"kv-issue.md":   commentedIssue("KV"),
	})
	const dropped = ": frontmatter comments are not kept; capcom writes frontmatter in canonical form"

	stdout, stderr, exitCode := runCLI(t, root, "close", "text-issue", "--reason", "fixed")
	jsonOut, _, jsonExit := runCLI(t, root, "close", "json-issue", "--reason", "fixed", "--json")
	kvOut, _, kvExit := runCLI(t, root, "close", "kv-issue", "--reason", "fixed", "--kv")

	wantText := "warning: .capcom/issues-closed/text-issue.md" + dropped + "\n"
	if exitCode != ExitOK || stderr != "" || strings.Count(stdout, wantText) != 1 {
		t.Errorf("close = %d stderr = %q\nstdout = %q; want the warning %q once", exitCode, stderr, stdout, wantText)
	}
	warnings, _ := decodeEnvelope(t, jsonOut)["warnings"].([]any)
	if wantJSON := ".capcom/issues-closed/json-issue.md" + dropped; jsonExit != ExitOK || len(warnings) != 1 ||
		warnings[0] != wantJSON {
		t.Errorf("close --json = %d, warnings %v; want [%s]", jsonExit, warnings, wantJSON)
	}
	if wantKV := "WARNING=.capcom/issues-closed/kv-issue.md" + dropped + "\n"; kvExit != ExitOK ||
		!strings.Contains(kvOut, wantKV) {
		t.Errorf("close --kv = %d\n%s\nwant the line %q", kvExit, kvOut, wantKV)
	}
	if text := readClosedStoreFile(t, root, "text-issue.md"); strings.Contains(text, "#") ||
		!strings.Contains(text, "reason: fixed\n") {
		t.Errorf("text-issue.md = %q; want it closed in canonical form", text)
	}
}

func TestClose_NoFrontmatterComment_WarnsNothing(t *testing.T) {
	root := newIssueStore(t, map[string]string{
		"plain-issue.md":  readIssue("Plain", "open", "", ""),
		"quoted-issue.md": readIssue(`"Fix # sign"`, "open", "", ""),
	})

	stdout, stderr, exitCode := runCLI(t, root, "close", "plain-issue", "quoted-issue", "--reason", "fixed")

	if exitCode != ExitOK || stderr != "" || strings.Contains(stdout, "warning:") {
		t.Errorf("close = %d stderr = %q\nstdout = %q; want no warning", exitCode, stderr, stdout)
	}
}

func TestUpdate_FrontmatterComment_WarnsItIsDropped(t *testing.T) {
	root := newIssueStore(t, map[string]string{"login-flow.md": commentedIssue("Login flow")})

	stdout, stderr, exitCode := runCLI(t, root, "update", "login-flow", "--priority", "1")

	want := "warning: .capcom/issues/login-flow.md: frontmatter comments are not kept; " +
		"capcom writes frontmatter in canonical form\n"
	if exitCode != ExitOK || stderr != "" || !strings.Contains(stdout, want) {
		t.Errorf("update = %d stderr = %q\nstdout = %q; want the warning %q", exitCode, stderr, stdout, want)
	}
}

// The paths of login-flow, child of epic, in each issue root of a newClosedRootLoginStore store.
const (
	openLoginPath   = ".capcom/issues/epic/login-flow.md"
	closedLoginPath = ".capcom/issues-closed/epic/login-flow.md"
)

// newClosedRootLoginStore creates a store at the closed-root format holding the open epic and its
// open child login-flow, below .capcom/issues/.
func newClosedRootLoginStore(t *testing.T) string {
	t.Helper()
	return newClosedRootStore(t,
		map[string]string{
			"epic.md":            readIssue("Epic", "open", "", ""),
			"epic/login-flow.md": readIssue("Login flow", "open", "", ""),
		},
		nil,
	)
}

// assertOnlyAt fails t unless the issue file exists at want, relative to the working tree root
// with forward slashes, and no longer at gone.
func assertOnlyAt(t *testing.T, root string, want string, gone string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(want))); err != nil {
		t.Errorf("%s: %v; want the issue file there", want, err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(gone))); !os.IsNotExist(err) {
		t.Errorf("%s: %v; want it gone", gone, err)
	}
}

// closeRecords returns the data records of a close --json envelope.
func closeRecords(t *testing.T, stdout string) []map[string]any {
	t.Helper()
	data, _ := decodeEnvelope(t, stdout)["data"].([]any)
	records := make([]map[string]any, 0, len(data))
	for _, item := range data {
		record, _ := item.(map[string]any)
		records = append(records, record)
	}
	return records
}

func TestClose_ClosedRootInUse_MovesTheFileAndNamesItsNewPath(t *testing.T) {
	root := newClosedRootLoginStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "close", "login-flow", "--reason", "shipped", "--json")

	records := closeRecords(t, stdout)
	if exitCode != ExitOK || stderr != "" || len(records) != 1 {
		t.Fatalf("exit = %d stderr = %q\nstdout = %q; want one record", exitCode, stderr, stdout)
	}
	if records[0]["outcome"] != outcomeClosed || records[0]["path"] != closedLoginPath {
		t.Errorf("record = %v; want outcome closed at %s", records[0], closedLoginPath)
	}
	assertOnlyAt(t, root, closedLoginPath, openLoginPath)
}

func TestClose_ClosedRootInUse_TextAndKVNameNoPath(t *testing.T) {
	tests := []struct {
		name   string
		format []string
		want   string
	}{
		{name: "text", want: "login-flow  closed\nnow ready: epic\n"},
		{name: "kv", format: []string{"--kv"}, want: "ID=login-flow\nSTATUS=closed\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newClosedRootLoginStore(t)
			args := append([]string{"close", "login-flow", "--reason", "shipped"}, test.format...)

			stdout, stderr, exitCode := runCLI(t, root, args...)

			if exitCode != ExitOK || stderr != "" || stdout != test.want {
				t.Errorf("exit = %d stderr = %q\nstdout = %q\nwant     %q", exitCode, stderr, stdout, test.want)
			}
			assertOnlyAt(t, root, closedLoginPath, openLoginPath)
		})
	}
}

func TestClose_ClosedRootInUse_SameIDTwice_ReportsTheSecondAlreadyClosedAtTheNewPath(t *testing.T) {
	root := newClosedRootLoginStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "close", "login-flow", "login-flow", "--reason", "shipped", "--json")

	records := closeRecords(t, stdout)
	if exitCode != ExitOK || stderr != "" || len(records) != 2 {
		t.Fatalf("exit = %d stderr = %q\nstdout = %q; want two records", exitCode, stderr, stdout)
	}
	second := records[1]
	if second["outcome"] != outcomeAlreadyClosed || second["path"] != closedLoginPath ||
		second["etag"] != records[0]["etag"] {
		t.Errorf("second record = %v; want already_closed at %s with the first's etag %v",
			second, closedLoginPath, records[0]["etag"])
	}
}

func TestClose_ClosedRootInUse_SameIDTwiceAsText_ExitsZero(t *testing.T) {
	root := newClosedRootLoginStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "close", "login-flow", "login-flow", "--reason", "shipped")

	want := "login-flow  closed\nlogin-flow  already_closed\nnow ready: epic\n"
	if exitCode != ExitOK || stderr != "" || stdout != want {
		t.Errorf("exit = %d stderr = %q\nstdout = %q\nwant     %q", exitCode, stderr, stdout, want)
	}
}

func TestClose_ClosedRootInUse_ClosedAndMovedByAnotherSession_ReportsAlreadyClosedThere(t *testing.T) {
	root := newClosedRootLoginStore(t)
	closedElsewhere := readIssue("Login flow", "done", "", "")
	setBeforeCloseEdit(t, func(entry index.Entry) {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(entry.Path))); err != nil {
			t.Fatalf("Remove: %v", err)
		}
		writeClosedIssueFiles(t, root, map[string]string{"epic/login-flow.md": closedElsewhere})
	})

	stdout, stderr, exitCode := runCLI(t, root, "close", "login-flow", "--reason", "shipped", "--json")

	records := closeRecords(t, stdout)
	if exitCode != ExitOK || stderr != "" || len(records) != 1 {
		t.Fatalf("exit = %d stderr = %q\nstdout = %q; want one record", exitCode, stderr, stdout)
	}
	wantETag := nodefile.ETag([]byte(closedElsewhere))
	if record := records[0]; record["outcome"] != outcomeAlreadyClosed || record["path"] != closedLoginPath ||
		record["etag"] != wantETag {
		t.Errorf("record = %v; want already_closed at %s with etag %s", record, closedLoginPath, wantETag)
	}
	if after := readOptionalFile(t, filepath.Join(root, filepath.FromSlash(closedLoginPath))); after != closedElsewhere {
		t.Errorf("%s = %q; want the file the other session wrote", closedLoginPath, after)
	}
}

func TestClose_ClosedRootInUse_FrontmatterComment_WarnsAtTheNewPath(t *testing.T) {
	root := newClosedRootStore(t, map[string]string{"commented.md": commentedIssue("Commented")}, nil)

	stdout, stderr, exitCode := runCLI(t, root, "close", "commented", "--reason", "fixed")

	want := "warning: .capcom/issues-closed/commented.md: frontmatter comments are not kept; " +
		"capcom writes frontmatter in canonical form\n"
	if exitCode != ExitOK || stderr != "" || strings.Count(stdout, want) != 1 {
		t.Errorf("close = %d stderr = %q\nstdout = %q; want the warning %q once", exitCode, stderr, stdout, want)
	}
}

func TestClose_ClosedRootInUse_UnparseableNote_WarnsItsRefsAreNotCheckedInTextAndJSON(t *testing.T) {
	const warning = ".capcom/knowledge/broken-note.md: refs not checked for login-flow: the file does not parse"
	tests := []struct {
		name   string
		format []string
	}{
		{name: "text"},
		{name: "json", format: []string{"--json"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newClosedRootLoginStore(t)
			writeNoteFiles(t, root, map[string]string{"broken-note.md": "no frontmatter\n"})
			args := append([]string{"close", "login-flow", "--reason", "shipped"}, test.format...)

			stdout, stderr, exitCode := runCLI(t, root, args...)

			if exitCode != ExitOK || stderr != "" {
				t.Fatalf("close = %d stderr = %q\nstdout = %q", exitCode, stderr, stdout)
			}
			if test.format == nil {
				if count := strings.Count(stdout, "warning: "+warning+"\n"); count != 1 {
					t.Errorf("stdout = %q; want the warning %q once", stdout, warning)
				}
			} else {
				warnings, _ := decodeEnvelope(t, stdout)["warnings"].([]any)
				count := 0
				for _, found := range warnings {
					if found == warning {
						count++
					}
				}
				if count != 1 {
					t.Errorf("warnings = %v; want %q once", warnings, warning)
				}
			}
			assertOnlyAt(t, root, closedLoginPath, openLoginPath)
		})
	}
}

func TestClose_ClosedRootInUse_EmptiedDirectoryNotRemovable_WarnsItIsLeftInTextAndJSON(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission tests do not run on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("permission tests do not run as root")
	}
	const prefix = ".capcom/issues/epic: emptied directory not removed: "
	tests := []struct {
		name   string
		format []string
	}{
		{name: "text"},
		{name: "json", format: []string{"--json"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newClosedRootLoginStore(t)
			issuesDir := filepath.Join(root, ".capcom", "issues")
			if err := os.Chmod(issuesDir, 0o555); err != nil {
				t.Fatalf("Chmod: %v", err)
			}
			t.Cleanup(func() { _ = os.Chmod(issuesDir, 0o755) })
			args := append([]string{"close", "login-flow", "--reason", "shipped"}, test.format...)

			stdout, stderr, exitCode := runCLI(t, root, args...)

			if exitCode != ExitOK || stderr != "" {
				t.Fatalf("close = %d stderr = %q\nstdout = %q", exitCode, stderr, stdout)
			}
			var warnings []string
			if test.format == nil {
				for _, line := range strings.Split(stdout, "\n") {
					if warning, isWarning := strings.CutPrefix(line, "warning: "); isWarning {
						warnings = append(warnings, warning)
					}
				}
			} else {
				found, _ := decodeEnvelope(t, stdout)["warnings"].([]any)
				for _, warning := range found {
					text, _ := warning.(string)
					warnings = append(warnings, text)
				}
			}
			if len(warnings) != 1 || !strings.HasPrefix(warnings[0], prefix) ||
				!strings.Contains(warnings[0], "permission denied") || strings.Contains(warnings[0], root) {
				t.Errorf("warnings = %q; want one %q... naming the permission failure, no absolute path", warnings, prefix)
			}
			assertOnlyAt(t, root, closedLoginPath, openLoginPath)
		})
	}
}

func TestReopen_ClosedRootInUse_MovesTheFileBackAndNamesItsNewPath(t *testing.T) {
	tests := []struct {
		name   string
		format []string
		want   string
	}{
		{name: "text", want: "path: " + openLoginPath + "\n"},
		{name: "kv", format: []string{"--kv"}, want: "PATH=" + openLoginPath + "\n"},
		{name: "json", format: []string{"--json"}, want: `"path":"` + openLoginPath + `"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newClosedRootStore(t,
				map[string]string{"epic.md": readIssue("Epic", "open", "", "")},
				map[string]string{"epic/login-flow.md": readIssue("Login flow", "done", "", "")},
			)
			args := append([]string{"reopen", "login-flow", "--reason", "came back"}, test.format...)

			stdout, stderr, exitCode := runCLI(t, root, args...)

			if exitCode != ExitOK || stderr != "" || !strings.Contains(stdout, test.want) {
				t.Errorf("exit = %d stderr = %q\nstdout = %q; want it to contain %q", exitCode, stderr, stdout, test.want)
			}
			assertOnlyAt(t, root, openLoginPath, closedLoginPath)
		})
	}
}

func TestFinish_ClosedRootInUse_MovesTheFileAndFreesTheLock(t *testing.T) {
	root := newClosedRootStore(t, map[string]string{startIssue + ".md": readyIssue("Login flow", "open", 2, "")}, nil)
	token := startToken(t, root)

	stdout, stderr, exitCode := runCLI(t, root, "finish", startIssue, "--reason", "shipped", "--token", token, "--json")

	if exitCode != ExitOK || stderr != "" {
		t.Fatalf("exit = %d stderr = %q\n%s", exitCode, stderr, stdout)
	}
	want := `"path":".capcom/issues-closed/login-flow.md"`
	if !strings.Contains(stdout, want) {
		t.Errorf("stdout = %q; want it to contain %s", stdout, want)
	}
	assertOnlyAt(t, root, ".capcom/issues-closed/login-flow.md", ".capcom/issues/login-flow.md")
	if record := readOptionalFile(t, lockRecordPath(root)); record != "" {
		t.Errorf("lock record = %q, want the lock released", record)
	}
}
