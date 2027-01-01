package hooks_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/hooks"
)

// piSource reads the extension the package embeds.
func piSource(t *testing.T) string {
	t.Helper()
	content, err := os.ReadFile("pi_extension.ts")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	return string(content)
}

func TestMergePi_BlankContent_ReturnsTheExtension(t *testing.T) {
	want := piSource(t)
	for _, content := range []string{"", " \n\t\n"} {
		merged, status, err := hooks.MergePi([]byte(content))

		if err != nil || status != hooks.Added || string(merged) != want {
			t.Errorf("MergePi(%q) = %q, %v, merged:\n%s\nwant added, nil and the extension", content, status, err, merged)
		}
	}
}

func TestMergePi_RunsCapcomPrime_ReportsPresentAndChangesNothing(t *testing.T) {
	source := piSource(t)
	cases := []struct {
		name    string
		content string
	}{
		{"as written", source},
		{"edited by its owner", strings.Replace(source, "10_000", "20_000", 1) + "// ours\n"},
		{"checked out with CRLF", strings.ReplaceAll(source, "\n", "\r\n")},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			merged, status, err := hooks.MergePi([]byte(testCase.content))

			if err != nil || status != hooks.Present || string(merged) != testCase.content {
				t.Errorf("MergePi = %q, %v; merged:\n%s\nwant present and the content unchanged", status, err, merged)
			}
		})
	}
}

func TestMergePi_ForeignContent_FailsWithThePath(t *testing.T) {
	_, status, err := hooks.MergePi([]byte("export default function other() {}\n"))

	var failure *hooks.Error
	if !errors.As(err, &failure) || failure.Path != hooks.PiPath || status != "" {
		t.Errorf("MergePi = %q, %v, want no status and an *Error at %s", status, err, hooks.PiPath)
	}
}

func TestInstallPi_NoFile_WritesItOnceAndInspectWritesNothing(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(hooks.PiPath))

	inspected, inspectErr := hooks.InspectPi(root)
	_, statErr := os.Stat(path)
	first, firstErr := hooks.InstallPi(root)
	content, readErr := os.ReadFile(path)
	second, secondErr := hooks.InstallPi(root)

	if inspectErr != nil || inspected != hooks.Added || !os.IsNotExist(statErr) {
		t.Errorf("InspectPi = %q, %v, stat %v; want added and no file", inspected, inspectErr, statErr)
	}
	if firstErr != nil || first != hooks.Added || readErr != nil || string(content) != piSource(t) {
		t.Errorf("InstallPi = %q, %v, file %v:\n%s\nwant added and the extension", first, firstErr, readErr, content)
	}
	if secondErr != nil || second != hooks.Present {
		t.Errorf("second InstallPi = %q, %v, want present", second, secondErr)
	}
}
