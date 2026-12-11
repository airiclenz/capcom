package hooks_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/hooks"
)

// codexSessionStartGroup and codexPreCompactGroup are the groups Merge adds to the Codex events, as
// they are laid out inside an event's array.
const (
	codexSessionStartGroup = `      {
        "matcher": "startup|resume|clear",
        "hooks": [
          {
            "type": "command",
            "command": "capcom prime"
          }
        ]
      }`
	codexPreCompactGroup = `      {
        "matcher": "manual|auto",
        "hooks": [
          {
            "type": "command",
            "command": "capcom prime"
          }
        ]
      }`
)

// codexMerged is the hooks member Merge writes into Codex content without hooks.
const codexMerged = `  "hooks": {
    "SessionStart": [
` + codexSessionStartGroup + `
    ],
    "PreCompact": [
` + codexPreCompactGroup + `
    ]
  }`

func TestMerge_UsableContent_AddsTheMissingGroups(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		wantMerged string
	}{
		{"empty content", "", "{\n" + codexMerged + "\n}\n"},
		{"null", " null\n", "{\n" + codexMerged + "\n}\n"},
		{
			"member order and value bytes kept",
			`{"z": 1.50, "hooks": {"Stop": [{"x":1}]}, "a": "<&>"}`,
			`{
  "z": 1.50,
  "hooks": {
    "Stop": [
      {
        "x": 1
      }
    ],
    "SessionStart": [
` + codexSessionStartGroup + `
    ],
    "PreCompact": [
` + codexPreCompactGroup + `
    ]
  },
  "a": "<&>"
}
`,
		},
		{
			"foreign group shape kept",
			`{"hooks": {"SessionStart": ["not a group", {"hooks": "x"}]}}`,
			`{
  "hooks": {
    "SessionStart": [
      "not a group",
      {
        "hooks": "x"
      },
` + codexSessionStartGroup + `
    ],
    "PreCompact": [
` + codexPreCompactGroup + `
    ]
  }
}
`,
		},
		{
			"event already running capcom prime",
			`{"hooks": {"PreCompact": [{"hooks": [{"type": "command", "command": "capcom prime"}]}]}}`,
			`{
  "hooks": {
    "PreCompact": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "capcom prime"
          }
        ]
      }
    ],
    "SessionStart": [
` + codexSessionStartGroup + `
    ]
  }
}
`,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			merged, isAdded, err := hooks.Merge([]byte(testCase.content), hooks.Codex)

			if err != nil || !isAdded || string(merged) != testCase.wantMerged {
				t.Errorf("Merge = %v, %v, merged:\n%s\nwant true, nil, merged:\n%s", isAdded, err, merged, testCase.wantMerged)
			}
		})
	}
}

// TestMerge_UnusableContent_FailsWithPathAndLine pins capcom's own wording. A syntax error's
// message carries the JSON decoder's prose after capcom's prefix, which differs between the
// encoding/json v1 and v2 decoders, so that case matches the prefix only: isPrefix marks it.
func TestMerge_UnusableContent_FailsWithPathAndLine(t *testing.T) {
	cases := []struct {
		name     string
		content  string
		want     hooks.Error
		isPrefix bool
	}{
		{
			"syntax error",
			"{\n  \"a\": 1,\n  oops\n}\n",
			hooks.Error{Path: ".codex/hooks.json", Line: 3, Message: "invalid settings: "},
			true,
		},
		{
			"not an object",
			"[1, 2]\n",
			hooks.Error{Path: ".codex/hooks.json", Message: "invalid settings: must be a JSON object"},
			false,
		},
		{
			"trailing data",
			"{} {}\n",
			hooks.Error{Path: ".codex/hooks.json", Message: "invalid settings: unexpected data after the JSON object"},
			false,
		},
		{
			"hooks not an object",
			`{"hooks": [1]}`,
			hooks.Error{Path: ".codex/hooks.json", Message: "hooks must be a JSON object"},
			false,
		},
		{
			"event not an array",
			`{"hooks": {"PreCompact": {}}}`,
			hooks.Error{Path: ".codex/hooks.json", Message: "hooks.PreCompact must be an array of hook groups"},
			false,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			merged, _, err := hooks.Merge([]byte(testCase.content), hooks.Codex)

			var failure *hooks.Error
			if !errors.As(err, &failure) || merged != nil ||
				failure.Path != testCase.want.Path || failure.Line != testCase.want.Line ||
				!messageMatches(failure.Message, testCase.want.Message, testCase.isPrefix) {
				t.Errorf("Merge = %q, %v; want nil, %+v (message prefix only: %v)", merged, err, testCase.want, testCase.isPrefix)
			}
		})
	}
}

// messageMatches reports whether message is want, or only starts with it when isPrefix is set.
func messageMatches(message, want string, isPrefix bool) bool {
	if isPrefix {
		return strings.HasPrefix(message, want)
	}
	return message == want
}

func TestMerge_SecondMerge_ChangesNothing(t *testing.T) {
	for _, target := range []hooks.Target{hooks.Claude, hooks.Codex} {
		t.Run(target.Path, func(t *testing.T) {
			first, _, err := hooks.Merge([]byte(`{"model": "x"}`), target)
			if err != nil {
				t.Fatalf("first Merge: %v", err)
			}

			second, isAdded, err := hooks.Merge(first, target)

			if err != nil || isAdded || string(second) != string(first) {
				t.Errorf("second Merge = %v, %v, merged:\n%s\nwant false, nil and the first result", isAdded, err, second)
			}
		})
	}
}

func TestSnippet_Claude_IsTheMergeOfEmptySettings(t *testing.T) {
	merged, _, err := hooks.Merge(nil, hooks.Claude)

	if snippet := hooks.Snippet(hooks.Claude); err != nil || string(snippet) != string(merged) {
		t.Errorf("Snippet = %s, want the merge of empty settings (err %v):\n%s", snippet, err, merged)
	}
}

func TestError_Error_NamesPathAndLine(t *testing.T) {
	cases := []struct {
		failure hooks.Error
		want    string
	}{
		{hooks.Error{Path: ".claude/settings.json", Line: 3, Message: "bad"}, ".claude/settings.json:3: bad"},
		{hooks.Error{Path: ".claude/settings.json", Message: "bad"}, ".claude/settings.json: bad"},
	}
	for _, testCase := range cases {
		if got := testCase.failure.Error(); got != testCase.want {
			t.Errorf("Error() = %q, want %q", got, testCase.want)
		}
	}
}

// claudeSettingsPath returns the path of the Claude Code settings file under root, its directory
// created.
func claudeSettingsPath(t *testing.T, root string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(hooks.Claude.Path))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	return path
}

func TestInstall_MissingSettings_CreatesTheFile(t *testing.T) {
	root := t.TempDir()

	status, err := hooks.Install(root, hooks.Claude)

	content, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(hooks.Claude.Path)))
	if err != nil || status != hooks.Added || readErr != nil || string(content) != string(hooks.Snippet(hooks.Claude)) {
		t.Errorf("Install = %q, %v; file %v %q; want added and the snippet", status, err, readErr, content)
	}
}

func TestInstall_ExistingSettings_KeepTheirMode(t *testing.T) {
	root := t.TempDir()
	path := claudeSettingsPath(t, root)
	before := []byte("{\"model\": \"x\"}\n")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	want, _, err := hooks.Merge(before, hooks.Claude)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}

	status, err := hooks.Install(root, hooks.Claude)

	content, readErr := os.ReadFile(path)
	if err != nil || status != hooks.Added || readErr != nil || string(content) != string(want) {
		t.Errorf("Install = %q, %v; file %v %q; want added and %q", status, err, readErr, content, want)
	}
	if info, err := os.Stat(path); runtime.GOOS != "windows" && (err != nil || info.Mode().Perm() != 0o600) {
		t.Errorf("settings mode = %v %v, want 0600 kept", info, err)
	}
}

func TestInstall_UnusableSettings_FailWithPathAndStayAsTheyAre(t *testing.T) {
	for _, unusable := range unusableFiles {
		t.Run(unusable.name, func(t *testing.T) {
			root := t.TempDir()
			path := claudeSettingsPath(t, root)
			unusable.make(t, path)
			wantType, wantSize := entryMode(t, path)

			status, err := hooks.Install(root, hooks.Claude)

			var failure *hooks.Error
			want := hooks.Error{Path: hooks.Claude.Path, Message: unusable.wantMessage}
			if !errors.As(err, &failure) || *failure != want || status != "" {
				t.Errorf("Install = %q, %v; want %+v", status, err, want)
			}
			if gotType, gotSize := entryMode(t, path); gotType != wantType || gotSize != wantSize {
				t.Errorf("settings entry = %v, %d bytes; want %v, %d bytes untouched", gotType, gotSize, wantType, wantSize)
			}
		})
	}
}

// inspector is an installer's inspect variant and the installer itself, for the file at path,
// relative to the working tree root and slash-separated.
type inspector struct {
	name    string
	path    string
	inspect func(worktreeRoot string) (hooks.Status, error)
	install func(worktreeRoot string) (hooks.Status, error)
}

// targetInspector is Inspect and Install for target.
func targetInspector(target hooks.Target) inspector {
	return inspector{
		name:    "Inspect",
		path:    target.Path,
		inspect: func(root string) (hooks.Status, error) { return hooks.Inspect(root, target) },
		install: func(root string) (hooks.Status, error) { return hooks.Install(root, target) },
	}
}

// assertInspectFreshTree checks that the inspect variant reports Added in an empty working tree
// and leaves the file missing.
func assertInspectFreshTree(t *testing.T, in inspector) {
	t.Helper()
	root := t.TempDir()

	status, err := in.inspect(root)

	if err != nil || status != hooks.Added {
		t.Errorf("%s = %q, %v; want added", in.name, status, err)
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(in.path))); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s after %s: %v, want it still missing", in.path, in.name, err)
	}
}

// assertInspectAfterInstall checks that the inspect variant reports Present once the installer ran.
func assertInspectAfterInstall(t *testing.T, in inspector) {
	t.Helper()
	root := t.TempDir()
	if _, err := in.install(root); err != nil {
		t.Fatalf("install: %v", err)
	}

	status, err := in.inspect(root)

	if err != nil || status != hooks.Present {
		t.Errorf("%s = %q, %v; want present", in.name, status, err)
	}
}

// assertInspectFailsAsInstall checks that the inspect variant fails on the entry makeEntry puts at
// the file's path with the *hooks.Error the installer fails with, and leaves the entry as it is.
func assertInspectFailsAsInstall(t *testing.T, in inspector, makeEntry func(t *testing.T, path string)) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(in.path))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	makeEntry(t, path)
	wantType, wantSize := entryMode(t, path)

	status, err := in.inspect(root)

	if gotType, gotSize := entryMode(t, path); gotType != wantType || gotSize != wantSize {
		t.Errorf("entry = %v, %d bytes; want %v, %d bytes untouched", gotType, gotSize, wantType, wantSize)
	}
	_, installErr := in.install(root)
	var failure, installFailure *hooks.Error
	if !errors.As(err, &failure) || !errors.As(installErr, &installFailure) || *failure != *installFailure || status != "" {
		t.Errorf("%s = %q, %v; want the installer's %v", in.name, status, err, installErr)
	}
}

// contentEntry makes an entry maker writing content to the file at path.
func contentEntry(content string) func(t *testing.T, path string) {
	return func(t *testing.T, path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile(%s): %v", path, err)
		}
	}
}

func TestInspect_FreshTree_ReportsAddedAndWritesNothing(t *testing.T) {
	for _, target := range []hooks.Target{hooks.Claude, hooks.Codex} {
		t.Run(target.Path, func(t *testing.T) { assertInspectFreshTree(t, targetInspector(target)) })
	}
}

func TestInspect_AfterInstall_ReportsPresent(t *testing.T) {
	for _, target := range []hooks.Target{hooks.Claude, hooks.Codex} {
		t.Run(target.Path, func(t *testing.T) { assertInspectAfterInstall(t, targetInspector(target)) })
	}
}

func TestInspect_UnusableSettings_FailAsInstallAndStayAsTheyAre(t *testing.T) {
	for _, unusable := range unusableFiles {
		t.Run(unusable.name, func(t *testing.T) {
			assertInspectFailsAsInstall(t, targetInspector(hooks.Claude), unusable.make)
		})
	}
}

func TestInspect_RefusedSettings_FailAsInstallAndStayAsTheyAre(t *testing.T) {
	assertInspectFailsAsInstall(t, targetInspector(hooks.Claude), contentEntry("[]\n"))
}
