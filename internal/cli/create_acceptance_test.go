package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// newAcceptanceStore creates newWriteStore's store plus an open issue and a standing one, each
// with a body that has no Acceptance section.
func newAcceptanceStore(t *testing.T) string {
	t.Helper()
	root := newWriteStore(t)
	writeIssueFiles(t, root, map[string]string{
		"bare-one.md":     readIssue("Bare one", "open", "", "\nNo way to tell it is done.\n"),
		"standing-one.md": readIssue("Standing one", "open", "standing: true\n", "\nGroups its children.\n"),
	})
	return root
}

// jsonWarnings runs capcom with args and --json in root, failing the test unless it exits 0, and
// returns the envelope's warnings.
func jsonWarnings(t *testing.T, root string, stdin string, args ...string) []string {
	t.Helper()
	stdout, stderr, exitCode := runCLIWith(t, root, stdin, nil, append(args, "--json")...)
	if exitCode != ExitOK {
		t.Fatalf("exit = %d stderr = %q", exitCode, stderr)
	}
	raw, _ := decodeEnvelope(t, stdout)["warnings"].([]any)
	warnings := make([]string, 0, len(raw))
	for _, warning := range raw {
		warnings = append(warnings, fmt.Sprint(warning))
	}
	return warnings
}

func TestCreate_BodyWithoutAcceptance_WarnsNamingTheFlag(t *testing.T) {
	createWarning := fmt.Sprintf(createAcceptanceWarning, "new-one", "new-one")
	cases := []struct {
		name  string
		stdin string
		args  []string
		want  []string
	}{
		{
			name: "acceptance flag",
			args: []string{"--body", "What.", "--acceptance", "It works"},
		},
		{
			name: "body with an acceptance heading",
			args: []string{"--body", "What.\n\n### acceptance\n\n- It works\n"},
		},
		{
			name: "rules instead of acceptance",
			args: []string{"--body", "## Rules\n\n- It works\n"},
			want: []string{createWarning},
		},
		{
			name: "acceptance heading only inside a fence",
			args: []string{"--body", "```\n## Acceptance\n```\n"},
			want: []string{createWarning},
		},
		{
			name:  "body file without acceptance",
			stdin: "What.\n\n## Why\n\nBecause.\n",
			args:  []string{"--body-file", "-"},
			want:  []string{createWarning},
		},
		{
			name: "standing without acceptance",
			args: []string{"--body", "Groups its children.", "--standing"},
		},
		{
			name: "no body",
			want: []string{fmt.Sprintf(emptyBodyWarning, "new-one", "new-one")},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := newWriteStore(t)
			args := append([]string{"create", "--id", "new-one", "--title", "New one"}, tc.args...)

			warnings := jsonWarnings(t, root, tc.stdin, args...)

			if !slices.Equal(warnings, tc.want) {
				t.Errorf("warnings = %q, want %q", warnings, tc.want)
			}
		})
	}
}

func TestCreate_BodyWithoutAcceptance_WarnsInText(t *testing.T) {
	root := newWriteStore(t)

	stdout, stderr, exitCode := runCLI(t, root, "create", "--id", "new-one", "--title", "New one", "--body", "What.")

	if exitCode != ExitOK {
		t.Fatalf("exit = %d stderr = %q", exitCode, stderr)
	}
	want := "warning: " + fmt.Sprintf(createAcceptanceWarning, "new-one", "new-one") + "\n"
	if !strings.HasPrefix(stdout, want) {
		t.Errorf("stdout = %q, want it to open with %q", stdout, want)
	}
}

func TestUpdate_BodyEditLeavingNoAcceptance_Warns(t *testing.T) {
	bareWarning := fmt.Sprintf(updateAcceptanceWarning, "bare-one", "bare-one")
	cases := []struct {
		name  string
		stdin string
		args  []string
		want  []string
	}{
		{
			name: "body append leaves none",
			args: []string{"bare-one", "--body-append", "More detail."},
			want: []string{bareWarning},
		},
		{
			name:  "body append file leaves none",
			stdin: "More detail.\n",
			args:  []string{"bare-one", "--body-append-file", "-"},
			want:  []string{bareWarning},
		},
		{
			name: "body append adds one",
			args: []string{"bare-one", "--body-append", "## Acceptance\n\n- It works\n"},
		},
		{
			name: "body replace removes it",
			args: []string{"login-flow", "--body-replace-old", "## Acceptance", "--body-replace-new", "## Rules"},
			want: []string{fmt.Sprintf(updateAcceptanceWarning, "login-flow", "login-flow")},
		},
		{
			name: "no body flag",
			args: []string{"bare-one", "--priority", "1"},
		},
		{
			name: "standing issue",
			args: []string{"standing-one", "--body-append", "More detail."},
		},
		{
			name: "closed issue",
			args: []string{"shipped-fix", "--body-append", "More detail."},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := newAcceptanceStore(t)

			warnings := jsonWarnings(t, root, tc.stdin, append([]string{"update"}, tc.args...)...)

			if !slices.Equal(warnings, tc.want) {
				t.Errorf("warnings = %q, want %q", warnings, tc.want)
			}
		})
	}
}
