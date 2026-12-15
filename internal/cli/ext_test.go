package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
)

// extIssue is the file name of the issue the ext tests write.
const extIssue = "renew-domain.md"

// newExtStore creates a store holding renew-domain, open, without an ext map.
func newExtStore(t *testing.T) string {
	t.Helper()
	return newIssueStore(t, map[string]string{extIssue: readIssue("Renew the domain", "open", "", "\nRenew it.\n")})
}

// assertExtBlock fails unless the issue file name in root holds block as its ext map.
func assertExtBlock(t *testing.T, root string, name string, block string) {
	t.Helper()
	content := readStoreFile(t, root, name)
	if !strings.Contains(content, block) {
		t.Errorf("%s =\n%s\nwant it to hold\n%s", name, content, block)
	}
}

// assertExtRefused fails unless running args in root fails as invalid with a message holding
// wantMessage, writing nothing.
func assertExtRefused(t *testing.T, root string, wantMessage string, args ...string) {
	t.Helper()
	before := capcomFiles(t, root)

	stdout, _, exitCode := runCLI(t, root, append([]string{"--json"}, args...)...)

	failure, _ := decodeEnvelope(t, stdout)["error"].(map[string]any)
	message, _ := failure["message"].(string)
	if exitCode != ExitError || failure["code"] != string(CodeInvalid) || !strings.Contains(message, wantMessage) {
		t.Errorf("%v: exit = %d error = %v; want invalid holding %q", args, exitCode, failure, wantMessage)
	}
	if after := capcomFiles(t, root); len(after) != len(before) || after[".capcom/issues/"+extIssue] !=
		before[".capcom/issues/"+extIssue] {
		t.Errorf("%v: the store changed", args)
	}
}

func TestCreate_Ext_WritesTheMapSortedAndLeavesAnUnsetKeyOut(t *testing.T) {
	root := newExtStore(t)

	mustRun(t, root, "create", "--id", "pay-invoice", "--title", "Pay the invoice",
		"--ext", "start=2026-12-20", "--ext", "due=2026-12-24", "--ext", "recur=x", "--ext", "recur=")

	assertExtBlock(t, root, "pay-invoice.md", "ext:\n  due: 2026-12-24\n  start: 2026-12-20\n---\n")
}

func TestUpdate_Ext_SetsOverwritesAndUnsets(t *testing.T) {
	root := newExtStore(t)
	steps := []struct {
		name string
		args []string
		want string
	}{
		{"set", []string{"--ext", "due=2026-12-24", "--ext", "start=2026-12-20"},
			"ext:\n  due: 2026-12-24\n  start: 2026-12-20\n"},
		{"overwrite", []string{"--ext", "due=2027-01-10"}, "ext:\n  due: 2027-01-10\n  start: 2026-12-20\n"},
		{"unset one", []string{"--ext", "start="}, "ext:\n  due: 2027-01-10\n---\n"},
		{"last wins", []string{"--ext", "due=", "--ext", "due=2027-02-01"}, "ext:\n  due: 2027-02-01\n---\n"},
	}

	for _, step := range steps {
		mustRun(t, root, append([]string{"update", "renew-domain"}, step.args...)...)

		assertExtBlock(t, root, extIssue, step.want)
	}
}

func TestUpdate_ExtUnsetsTheLastKey_DropsTheMap(t *testing.T) {
	root := newExtStore(t)
	mustRun(t, root, "update", "renew-domain", "--ext", "due=2026-12-24")

	mustRun(t, root, "update", "renew-domain", "--ext", "due=")

	if content := readStoreFile(t, root, extIssue); strings.Contains(content, "ext:") {
		t.Errorf("%s =\n%s\nwant no ext map", extIssue, content)
	}
}

func TestUpdate_ExtValueHoldingAComma_KeepsItWhole(t *testing.T) {
	root := newExtStore(t)

	mustRun(t, root, "update", "renew-domain", "--ext", "recur=FREQ=WEEKLY;BYDAY=MO,TU")

	assertExtBlock(t, root, extIssue, "ext:\n  recur: FREQ=WEEKLY;BYDAY=MO,TU\n")
}

func TestUpdate_ExtOnly_IsAChange(t *testing.T) {
	root := newExtStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "update", "renew-domain", "--ext", "due=2026-12-24")

	if exitCode != ExitOK {
		t.Fatalf("update exit = %d\nstdout = %s\nstderr = %s; want 0", exitCode, stdout, stderr)
	}
	assertExtBlock(t, root, extIssue, "ext:\n  due: 2026-12-24\n")
}

func TestExt_BadFlag_IsRefusedAndWritesNothing(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		wantMessage string
	}{
		{"update bad key", []string{"update", "renew-domain", "--ext", "Due=2026-12-24"},
			`--ext "Due": not an ext key`},
		{"update unset bad key", []string{"update", "renew-domain", "--ext", "Due="}, `--ext "Due": not an ext key`},
		{"update no equals", []string{"update", "renew-domain", "--ext", "due"}, `--ext "due": give key=value`},
		{"update value too long", []string{"update", "renew-domain", "--ext", "due=" + strings.Repeat("x", 1025)},
			`--ext "due": the value is over 1024 bytes`},
		{"create bad key", []string{"create", "--id", "pay-invoice", "--title", "Pay", "--ext", "due date=x"},
			`--ext "due date": not an ext key`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newExtStore(t)

			assertExtRefused(t, root, test.wantMessage, test.args...)
		})
	}
}

func TestApply_Ext_SetsAndUnsetsTheMap(t *testing.T) {
	root := newExtStore(t)
	writeApplyFile(t, root, `- op: create
  id: pay-invoice
  title: Pay the invoice
  ext:
    due: 2026-12-24
    start:
- op: update
  id: renew-domain
  ext:
    due: 2026-12-24
    start: 2026-12-20
- op: update
  id: renew-domain
  ext:
    start: ""
    tracker-ref: "#42"
`)

	mustRun(t, root, "apply", applyFile)

	assertExtBlock(t, root, "pay-invoice.md", "ext:\n  due: 2026-12-24\n---\n")
	assertExtBlock(t, root, extIssue, "ext:\n  due: 2026-12-24\n  tracker-ref: \"#42\"\n---\n")
}

func TestApply_ExtBadKey_IsRefusedAsTheFlag(t *testing.T) {
	root := newExtStore(t)
	writeApplyFile(t, root, "- op: update\n  id: renew-domain\n  ext:\n    Due: 2026-12-24\n")

	assertExtRefused(t, root, `--ext "Due": not an ext key`, "apply", applyFile)
}

// TestExt_StoreBelowTheExtFormat_IsRefusedNamingUpgrade pins ADR 0023's format rule for every way
// to set the map: on a store of the format just below config.FormatExt, create --ext, update --ext
// and an apply file's ext each fail naming capcom upgrade and write nothing.
func TestExt_StoreBelowTheExtFormat_IsRefusedNamingUpgrade(t *testing.T) {
	const fromFormat = config.FormatExt - 1
	applyPath := filepath.Join(t.TempDir(), "ext.yaml")
	content := "- op: update\n  id: " + fixtureOpenIssue + "\n  ext:\n    due: 2026-12-24\n"
	if err := os.WriteFile(applyPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	tests := []struct {
		name string
		args []string
	}{
		{"create", []string{"create", "--id", "pay-invoice", "--title", "Pay", "--ext", "due=2026-12-24"}},
		{"update", []string{"update", fixtureOpenIssue, "--ext", "due=2026-12-24"}},
		{"apply", []string{"apply", applyPath}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := copyFixtureStore(t, fromFormat)

			assertFormatRefused(t, root, "ext", config.FormatExt, fromFormat, test.args...)
		})
	}
}

func TestShow_Ext_PrintsOneLinePerKeyAfterTheOtherFields(t *testing.T) {
	root := newExtStore(t)
	mustRun(t, root, "update", "renew-domain", "--ext", "recur=FREQ=WEEKLY", "--ext", "due=2026-12-24")

	stdout := mustRun(t, root, "show", "renew-domain")

	fields, _, _ := strings.Cut(stdout, "\n\n")
	if !strings.HasSuffix(fields, "\ncreated: 2026-10-11T09:00:00Z\next.due: 2026-12-24\next.recur: FREQ=WEEKLY") {
		t.Errorf("show =\n%s\nwant the fields to end in the ext lines, sorted by key", stdout)
	}
}

func TestShow_NoExt_PrintsNoExtLine(t *testing.T) {
	root := newExtStore(t)

	stdout := mustRun(t, root, "show", "renew-domain")

	if strings.Contains(stdout, extKeyPrefix) {
		t.Errorf("show =\n%s\nwant no ext line", stdout)
	}
}

func TestSearch_ExtValue_FindsNothing(t *testing.T) {
	root := newExtStore(t)
	mustRun(t, root, "update", "renew-domain", "--ext", "registrar=zanzibar")

	_, _, exitCode := runCLI(t, root, "search", "zanzibar")

	if exitCode != ExitNotFound {
		t.Errorf("search exit = %d, want %d: search ignores the ext map", exitCode, ExitNotFound)
	}
}

func TestJSON_IssueWithExt_OnlyShowCarriesIt(t *testing.T) {
	root := newIssueStore(t, map[string]string{
		extIssue:          readIssue("Renew the domain", "active", "ext:\n  due: 2026-12-24\n", "\nRenew it.\n"),
		"find-card.md":    readIssue("Find the card", "open", "ext:\n  due: 2026-12-20\n", ""),
		"pay-registry.md": readIssue("Pay the registry", "open", "deps: [find-card]\n", ""),
	})
	tests := []struct {
		id        string
		args      []string
		isCarried bool
	}{
		{"renew-domain", []string{"show", "renew-domain"}, true},
		{"find-card", []string{"next"}, true},
		{"renew-domain", []string{"list"}, false},
		{"renew-domain", []string{"list", "--tree"}, false},
		{"find-card", []string{"ready"}, false},
		{"renew-domain", []string{"search", "domain"}, false},
		{"renew-domain", []string{"prime"}, false},
		{"find-card", []string{"dep", "list", "pay-registry"}, false},
	}
	for _, test := range tests {
		t.Run(strings.Join(test.args, " "), func(t *testing.T) {
			stdout := mustRun(t, root, append([]string{"--json"}, test.args...)...)

			if !strings.Contains(stdout, `"`+test.id+`"`) {
				t.Fatalf("output does not name %s:\n%s", test.id, stdout)
			}
			if isCarried := strings.Contains(stdout, `"ext"`); isCarried != test.isCarried {
				t.Errorf("output carries ext: %v, want %v:\n%s", isCarried, test.isCarried, stdout)
			}
		})
	}
}
