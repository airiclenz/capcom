package hooks_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/hooks"
)

// ompSource reads the extension the package embeds.
func ompSource(t *testing.T) string {
	t.Helper()
	content, err := os.ReadFile("omp_extension.ts")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	return string(content)
}

func TestMergeOMP_BlankContent_ReturnsTheExtension(t *testing.T) {
	want := ompSource(t)
	for _, content := range []string{"", " \n\t\n"} {
		merged, status, err := hooks.MergeOMP([]byte(content))

		if err != nil || status != hooks.Added || string(merged) != want {
			t.Errorf("MergeOMP(%q) = %q, %v, merged:\n%s\nwant added, nil and the extension", content, status, err, merged)
		}
	}
}

func TestMergeOMP_RunsCapcomPrime_ReportsPresentAndChangesNothing(t *testing.T) {
	source := ompSource(t)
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
			merged, status, err := hooks.MergeOMP([]byte(testCase.content))

			if err != nil || status != hooks.Present || string(merged) != testCase.content {
				t.Errorf("MergeOMP = %q, %v; merged:\n%s\nwant present and the content unchanged", status, err, merged)
			}
		})
	}
}

func TestMergeOMP_ForeignContent_FailsWithThePath(t *testing.T) {
	_, status, err := hooks.MergeOMP([]byte("export default function other() {}\n"))

	var failure *hooks.Error
	if !errors.As(err, &failure) || failure.Path != hooks.OMPPath || status != "" {
		t.Errorf("MergeOMP = %q, %v, want no status and an *Error at %s", status, err, hooks.OMPPath)
	}
}

func TestInstallOMP_NoFile_WritesItOnceAndInspectWritesNothing(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(hooks.OMPPath))

	inspected, inspectErr := hooks.InspectOMP(root)
	_, statErr := os.Stat(path)
	first, firstErr := hooks.InstallOMP(root)
	content, readErr := os.ReadFile(path)
	second, secondErr := hooks.InstallOMP(root)

	if inspectErr != nil || inspected != hooks.Added || !os.IsNotExist(statErr) {
		t.Errorf("InspectOMP = %q, %v, stat %v; want added and no file", inspected, inspectErr, statErr)
	}
	if firstErr != nil || first != hooks.Added || readErr != nil || string(content) != ompSource(t) {
		t.Errorf("InstallOMP = %q, %v, file %v:\n%s\nwant added and the extension", first, firstErr, readErr, content)
	}
	if secondErr != nil || second != hooks.Present {
		t.Errorf("second InstallOMP = %q, %v, want present", second, secondErr)
	}
}
