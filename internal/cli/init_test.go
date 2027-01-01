package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/store"
)

// newGitRepo creates an empty git repository in a temp dir and returns its symlink-free root.
// It stops git from discovering a repository above the temp dir.
func newGitRepo(t testing.TB) string {
	t.Helper()
	root := outsideGitDir(t)
	setHermeticGitEnv(t)
	command := exec.Command("git", "init", "-q", root)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}
	return root
}

// outsideGitDir returns a symlink-free temp dir that git treats as outside any repository.
func outsideGitDir(t testing.TB) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	return dir
}

func TestInit_NewRepository_CreatesStore(t *testing.T) {
	root := newGitRepo(t)

	stdout, stderr, exitCode := runCLI(t, root, "init")

	if exitCode != ExitOK || stderr != "" {
		t.Fatalf("exit = %d stderr = %q", exitCode, stderr)
	}
	for _, path := range []string{"config.yaml", "issues", "knowledge"} {
		if _, err := os.Stat(filepath.Join(root, ".capcom", path)); err != nil {
			t.Errorf(".capcom/%s missing: %v", path, err)
		}
	}
	if !strings.Contains(stdout, "created .capcom/config.yaml\n") {
		t.Errorf("stdout = %q, want it to list the created config", stdout)
	}
}

func TestInit_NewStore_HintsAtCapcomAgents(t *testing.T) {
	root := newGitRepo(t)

	first := mustRun(t, root, "init")
	again := mustRun(t, root, "init")

	hint := "\nrun capcom agents to write the capcom block into AGENTS.md\n"
	if !strings.Contains(first, "\ncreated .capcom/config.yaml"+hint) {
		t.Errorf("init stdout:\n%s\nwant the hint line after the created paths", first)
	}
	if strings.Contains(again, hint) {
		t.Errorf("init on an existing store:\n%s\nwant no hint line", again)
	}
	if _, err := os.Stat(filepath.Join(root, "AGENTS.md")); !os.IsNotExist(err) {
		t.Errorf("init wrote AGENTS.md: %v", err)
	}
}

func TestInit_WrittenConfig_DeclaresCurrentFormat(t *testing.T) {
	root := newGitRepo(t)
	runCLI(t, root, "init")
	configPath := filepath.Join(root, ".capcom", "config.yaml")

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	opened, openErr := store.Open(root)

	formatLine := fmt.Sprintf("\nformat: %d\n", config.FormatVersion)
	if !strings.Contains(string(data), formatLine) || strings.Contains(string(data), "# format:") {
		t.Errorf("config.yaml = %q, want a real format: %d line and no commented one", data, config.FormatVersion)
	}
	if openErr != nil || opened.Config.Format != config.FormatVersion {
		t.Errorf("store.Open = %v, format %v; want format %d", openErr, opened, config.FormatVersion)
	}
}

func TestInit_ExistingStoreWithoutConfig_StaysAtFormatOne(t *testing.T) {
	root := newGitRepo(t)
	mustRun(t, root, "init")
	configPath := filepath.Join(root, ".capcom", "config.yaml")
	if err := os.Remove(configPath); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	writeNoteFiles(t, root, map[string]string{"old-flow.md": "---\ntitle: Old flow\nretired: true\n---\n"})

	initOut := mustRun(t, root, "init", "--merge-driver")
	checkOut, _, _ := runCLI(t, root, "check")

	data, err := os.ReadFile(configPath)
	if err != nil || string(data) != config.KeylessFile {
		t.Errorf("config.yaml = %q (%v), want config.KeylessFile", data, err)
	}
	if !strings.Contains(initOut, "\ncreated .capcom/config.yaml\n") {
		t.Errorf("init stdout:\n%s\nwant it to report created .capcom/config.yaml", initOut)
	}
	wantProblem := ".capcom/knowledge/old-flow.md:3: retired needs store format 3, " +
		"but the store declares format 1: " +
		"ask the user before raising it for everyone: capcom upgrade --format 3"
	if !strings.Contains("\n"+checkOut+"\n", "\n"+wantProblem+"\n") {
		t.Errorf("check stdout:\n%s\nwant the line:\n%s", checkOut, wantProblem)
	}
}

func TestInit_ReRun_IsNoOp(t *testing.T) {
	root := newGitRepo(t)
	runCLI(t, root, "init")

	stdout, _, exitCode := runCLI(t, root, "init", "--json")

	if exitCode != ExitOK {
		t.Fatalf("exit = %d\n%s", exitCode, stdout)
	}
	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	created, isList := data["created"].([]any)
	if !isList || len(created) != 0 {
		t.Errorf("created = %v, want an empty list", data["created"])
	}
	if want := filepath.Join(root, ".capcom"); data["root"] != want {
		t.Errorf("root = %v, want %s", data["root"], want)
	}
}

func TestInit_FromSubdirectory_CreatesStoreAtWorktreeRoot(t *testing.T) {
	root := newGitRepo(t)
	subdirectory := filepath.Join(root, "cmd", "tool")
	if err := os.MkdirAll(subdirectory, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	_, _, exitCode := runCLI(t, subdirectory, "init")

	if _, err := os.Stat(filepath.Join(root, ".capcom", "config.yaml")); exitCode != ExitOK || err != nil {
		t.Errorf("exit = %d, root config: %v", exitCode, err)
	}
}

func TestInit_OutsideGit_FailsInvalid(t *testing.T) {
	outside := outsideGitDir(t)

	stdout, _, exitCode := runCLI(t, outside, "--json", "init")

	envelope := decodeEnvelope(t, stdout)
	failure, _ := envelope["error"].(map[string]any)
	if exitCode != ExitError || failure["code"] != string(CodeInvalid) {
		t.Errorf("exit = %d envelope = %v, want %d and error.code invalid", exitCode, envelope, ExitError)
	}
	if message, _ := failure["message"].(string); !strings.Contains(message, "git repository") {
		t.Errorf("error = %v, want a message naming the git requirement", failure)
	}
}

func TestInit_InvalidExistingConfig_FailsWithPathAndLine(t *testing.T) {
	root := newGitRepo(t)
	runCLI(t, root, "init")
	content := "statuses:\n  open: todo\n  review: reviewing\n  done: done\n"
	if err := os.WriteFile(filepath.Join(root, ".capcom", "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	_, stderr, exitCode := runCLI(t, root, "init")

	if exitCode != ExitError || !strings.HasPrefix(stderr, "capcom: .capcom/config.yaml:3: ") {
		t.Errorf("exit = %d stderr = %q, want .capcom/config.yaml:3", exitCode, stderr)
	}
}

func TestVersion_OutsideGitBeforeInit_Succeeds(t *testing.T) {
	outside := outsideGitDir(t)

	_, stderr, exitCode := runCLI(t, outside, "version")

	if exitCode != ExitOK || stderr != "" {
		t.Errorf("exit = %d stderr = %q, want version to run outside git", exitCode, stderr)
	}
}

func TestStoreFailure_StoreCommandBeforeInit_IsNotInitialized(t *testing.T) {
	root := newGitRepo(t)

	_, err := store.Open(root)

	if failure := storeFailure(err); failure.Code != CodeNotInitialized || failure.ExitCode() != ExitError {
		t.Errorf("failure = %+v, want not_initialized exiting %d", failure, ExitError)
	}
}

func TestInit_Plain_PrintsTheHooksSnippetInTextModeOnly(t *testing.T) {
	root := newGitRepo(t)

	text, _, textExit := runCLI(t, root, "init")
	jsonOut, _, jsonExit := runCLI(t, root, "init", "--json")

	if textExit != ExitOK || !strings.Contains(text, claudeHooksSnippet()) ||
		!strings.Contains(text, `"matcher": "startup|resume|clear|compact"`) {
		t.Errorf("init = %d, stdout:\n%s\nwant the hooks snippet", textExit, text)
	}
	if jsonExit != ExitOK || strings.Contains(jsonOut, primeCommand) {
		t.Errorf("init --json = %d, stdout %s; want no snippet", jsonExit, jsonOut)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude")); !os.IsNotExist(err) {
		t.Errorf("plain init created .claude: %v", err)
	}
}

// settingsBefore is a Claude Code settings file in two-space layout whose keys are not in
// alphabetical order, with an existing SessionStart hook, shell operators and numbers.
const settingsBefore = `{
  "permissions": {
    "allow": [
      "Bash(make test && make lint)",
      "Bash(sort < in > out)"
    ]
  },
  "hooks": {
    "PostToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "gofmt -l . && echo '<ok>'",
            "timeout": 30
          }
        ]
      }
    ],
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "echo hi > /dev/null"
          }
        ]
      }
    ]
  },
  "cleanupPeriodDays": 1.50,
  "env": {
    "BIG": 12345678901234567890
  }
}
`

// settingsAfter is settingsBefore once init --claude-hooks merged the capcom prime hooks.
const settingsAfter = `{
  "permissions": {
    "allow": [
      "Bash(make test && make lint)",
      "Bash(sort < in > out)"
    ]
  },
  "hooks": {
    "PostToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "gofmt -l . && echo '<ok>'",
            "timeout": 30
          }
        ]
      }
    ],
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "echo hi > /dev/null"
          }
        ]
      },
      {
        "matcher": "startup|resume|clear|compact",
        "hooks": [
          {
            "type": "command",
            "command": "capcom prime"
          }
        ]
      }
    ],
    "PreCompact": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "capcom prime"
          }
        ]
      }
    ]
  },
  "cleanupPeriodDays": 1.50,
  "env": {
    "BIG": 12345678901234567890
  }
}
`

// writeClaudeSettings writes content as the .claude/settings.json of root.
func writeClaudeSettings(t *testing.T, root string, content string) string {
	t.Helper()
	path := filepath.Join(root, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestInitClaudeHooks_ExistingSettings_ChangesOnlyHooksAndIsIdempotent(t *testing.T) {
	root := newGitRepo(t)
	path := writeClaudeSettings(t, root, settingsBefore)

	first := mustRun(t, root, "init", "--claude-hooks")
	merged, err := os.ReadFile(path)
	second := mustRun(t, root, "init", "--claude-hooks")
	again, againErr := os.ReadFile(path)

	if err != nil || string(merged) != settingsAfter {
		t.Fatalf("settings.json = %v\n%s\nwant\n%s", err, merged, settingsAfter)
	}
	if againErr != nil || string(again) != settingsAfter {
		t.Errorf("a second init --claude-hooks changed settings.json:\n%s", again)
	}
	if !strings.HasSuffix(first, "added the capcom prime hooks to .claude/settings.json\n") ||
		!strings.HasSuffix(second, ".claude/settings.json already runs capcom prime\n") {
		t.Errorf("init --claude-hooks output = %q then %q", first, second)
	}
}

func TestInitClaudeHooks_NoSettings_CreatesThem(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--claude-hooks", "--json")

	content, err := os.ReadFile(filepath.Join(root, ".claude", "settings.json"))
	wantSnippet := claudeHooksSnippet()
	if err != nil || !strings.HasSuffix(wantSnippet, string(content)) {
		t.Errorf("settings.json = %v\n%s\nwant the snippet's settings", err, content)
	}
	if data := decodeEnvelope(t, stdout)["data"].(map[string]any); data["claude_hooks"] != claudeHooksAdded {
		t.Errorf("claude_hooks = %v, want %s", data["claude_hooks"], claudeHooksAdded)
	}
}

func TestInitClaudeHooks_UnusableSettings_FailWithPath(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		wantPrefix string
	}{
		{"syntax error", "{\n  \"a\": 1,\n  oops\n}\n", "capcom: .claude/settings.json:3: "},
		{"not an object", "[1, 2]\n", "capcom: .claude/settings.json: "},
		{"hooks not an object", "{\"hooks\": [1]}\n", "capcom: .claude/settings.json: hooks "},
		{"event not an array", "{\"hooks\": {\"PreCompact\": {}}}\n", "capcom: .claude/settings.json: hooks.PreCompact "},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newGitRepo(t)
			path := writeClaudeSettings(t, root, testCase.content)

			_, stderr, exitCode := runCLI(t, root, "init", "--claude-hooks")

			content, _ := os.ReadFile(path)
			if exitCode != ExitError || !strings.HasPrefix(stderr, testCase.wantPrefix) || string(content) != testCase.content {
				t.Errorf("init --claude-hooks = %d, stderr %q, file %q; want 1, %q and the file untouched",
					exitCode, stderr, content, testCase.wantPrefix)
			}
		})
	}
}

// codexHooksBefore is a Codex hooks file holding bd hooks, its group members not in capcom's order.
const codexHooksBefore = `{
  "hooks": {
    "PreCompact": [
      {
        "hooks": [
          {
            "command": "bd codex-hook PreCompact",
            "statusMessage": "Checking Beads context",
            "type": "command"
          }
        ],
        "matcher": "manual|auto"
      }
    ],
    "SessionStart": [
      {
        "hooks": [
          {
            "command": "bd codex-hook SessionStart",
            "statusMessage": "Loading Beads context",
            "type": "command"
          }
        ],
        "matcher": "startup|resume|clear"
      }
    ],
    "UserPromptSubmit": [
      {
        "hooks": [
          {
            "command": "bd codex-hook UserPromptSubmit",
            "type": "command"
          }
        ]
      }
    ]
  }
}
`

// codexHooksAfter is codexHooksBefore once init --codex-hooks merged the capcom prime hooks.
const codexHooksAfter = `{
  "hooks": {
    "PreCompact": [
      {
        "hooks": [
          {
            "command": "bd codex-hook PreCompact",
            "statusMessage": "Checking Beads context",
            "type": "command"
          }
        ],
        "matcher": "manual|auto"
      },
      {
        "matcher": "manual|auto",
        "hooks": [
          {
            "type": "command",
            "command": "capcom prime"
          }
        ]
      }
    ],
    "SessionStart": [
      {
        "hooks": [
          {
            "command": "bd codex-hook SessionStart",
            "statusMessage": "Loading Beads context",
            "type": "command"
          }
        ],
        "matcher": "startup|resume|clear"
      },
      {
        "matcher": "startup|resume|clear",
        "hooks": [
          {
            "type": "command",
            "command": "capcom prime"
          }
        ]
      }
    ],
    "UserPromptSubmit": [
      {
        "hooks": [
          {
            "command": "bd codex-hook UserPromptSubmit",
            "type": "command"
          }
        ]
      }
    ]
  }
}
`

// codexHooksNew is the Codex hooks file init --codex-hooks creates.
const codexHooksNew = `{
  "hooks": {
    "SessionStart": [
      {
        "matcher": "startup|resume|clear",
        "hooks": [
          {
            "type": "command",
            "command": "capcom prime"
          }
        ]
      }
    ],
    "PreCompact": [
      {
        "matcher": "manual|auto",
        "hooks": [
          {
            "type": "command",
            "command": "capcom prime"
          }
        ]
      }
    ]
  }
}
`

// writeCodexHooks writes content as the .codex/hooks.json of root.
func writeCodexHooks(t *testing.T, root string, content string) string {
	t.Helper()
	path := filepath.Join(root, ".codex", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestInitCodexHooks_NoHooksFile_CreatesIt(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--codex-hooks", "--json")

	content, err := os.ReadFile(filepath.Join(root, ".codex", "hooks.json"))
	if err != nil || string(content) != codexHooksNew {
		t.Errorf("hooks.json = %v\n%s\nwant\n%s", err, content, codexHooksNew)
	}
	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	if _, isClaude := data["claude_hooks"]; data["codex_hooks"] != claudeHooksAdded || isClaude {
		t.Errorf("data = %v, want codex_hooks %s and no claude_hooks", data, claudeHooksAdded)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude")); !os.IsNotExist(err) {
		t.Errorf("init --codex-hooks created .claude: %v", err)
	}
}

func TestInitCodexHooks_ExistingHooks_KeepsThemInOrderAndIsIdempotent(t *testing.T) {
	root := newGitRepo(t)
	path := writeCodexHooks(t, root, codexHooksBefore)

	first := mustRun(t, root, "init", "--codex-hooks")
	merged, err := os.ReadFile(path)
	second := mustRun(t, root, "init", "--codex-hooks", "--json")
	again, againErr := os.ReadFile(path)

	if err != nil || string(merged) != codexHooksAfter {
		t.Fatalf("hooks.json = %v\n%s\nwant\n%s", err, merged, codexHooksAfter)
	}
	if againErr != nil || string(again) != codexHooksAfter {
		t.Errorf("a second init --codex-hooks changed hooks.json:\n%s", again)
	}
	wantFirst := "added the capcom prime hooks to .codex/hooks.json\n" + codexFeatureNote
	if !strings.Contains(first, wantFirst) {
		t.Errorf("init --codex-hooks output = %q, want it to contain %q", first, wantFirst)
	}
	if data := decodeEnvelope(t, second)["data"].(map[string]any); data["codex_hooks"] != claudeHooksPresent {
		t.Errorf("re-run codex_hooks = %v, want %s", data["codex_hooks"], claudeHooksPresent)
	}
}

func TestInitCodexHooks_UnusableHooksFile_FailsWithPath(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		wantPrefix string
	}{
		{"syntax error", "{\n  \"a\": 1,\n  oops\n}\n", "capcom: .codex/hooks.json:3: "},
		{"not an object", "[1, 2]\n", "capcom: .codex/hooks.json: "},
		{"hooks not an object", "{\"hooks\": [1]}\n", "capcom: .codex/hooks.json: hooks "},
		{"event not an array", "{\"hooks\": {\"PreCompact\": {}}}\n", "capcom: .codex/hooks.json: hooks.PreCompact "},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newGitRepo(t)
			path := writeCodexHooks(t, root, testCase.content)

			_, stderr, exitCode := runCLI(t, root, "init", "--codex-hooks")

			content, _ := os.ReadFile(path)
			if exitCode != ExitError || !strings.HasPrefix(stderr, testCase.wantPrefix) || string(content) != testCase.content {
				t.Errorf("init --codex-hooks = %d, stderr %q, file %q; want 1, %q and the file untouched",
					exitCode, stderr, content, testCase.wantPrefix)
			}
		})
	}
}

func TestInitCodexHooks_WithoutClaudeHooks_StillPrintsTheClaudeSnippet(t *testing.T) {
	root := newGitRepo(t)
	plainRoot := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--codex-hooks")
	plain := mustRun(t, plainRoot, "init")

	if !strings.HasSuffix(stdout, codexFeatureNote+"\n"+claudeHooksSnippet()) {
		t.Errorf("init --codex-hooks stdout:\n%s\nwant the Codex note, then the Claude snippet as plain init prints it", stdout)
	}
	if !strings.HasSuffix(plain, "\n"+claudeHooksSnippet()) || strings.Contains(plain, codexFeatureNote) || strings.Contains(plain, codexHooksPath) {
		t.Errorf("plain init stdout:\n%s\nwant the Claude snippet and nothing about Codex", plain)
	}
	if _, err := os.Stat(filepath.Join(plainRoot, ".codex")); !os.IsNotExist(err) {
		t.Errorf("plain init created .codex: %v", err)
	}
}

// The lines init --apogee-hooks prints after its added or present line, exactly as the user reads
// them.
const (
	wantApogeeAdopt   = "apogee asks to adopt reaction capcom-prime at the next session start\n"
	wantApogeeVersion = "needs apogee v0.28.0 or later; an older apogee ignores the capcom-prime entry\n"
)

// apogeeConfigNew is the .apogee/config.yaml init --apogee-hooks creates.
const apogeeConfigNew = `reactions:
  - id: capcom-prime
    on: [session-started, compaction-finished]
    advise: ["capcom", "prime"]
`

// apogeeConfigBefore is a project apogee config with another key, a reaction and a trailing comment.
const apogeeConfigBefore = `model: local
reactions:
  - id: vet
    on: [turn-finished]
    run: [go, vet, ./...]
# end of reactions
`

// apogeeConfigAfter is apogeeConfigBefore once init --apogee-hooks added the capcom prime reaction.
const apogeeConfigAfter = `model: local
reactions:
  - id: vet
    on: [turn-finished]
    run: [go, vet, ./...]
  - id: capcom-prime
    on: [session-started, compaction-finished]
    advise: ["capcom", "prime"]
# end of reactions
`

// writeApogeeConfig writes content as the .apogee/config.yaml of root.
func writeApogeeConfig(t *testing.T, root string, content string) string {
	t.Helper()
	path := filepath.Join(root, ".apogee", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestInitApogeeHooks_NoConfig_CreatesIt(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--apogee-hooks", "--json")

	content, err := os.ReadFile(filepath.Join(root, ".apogee", "config.yaml"))
	if err != nil || string(content) != apogeeConfigNew {
		t.Errorf("config.yaml = %v\n%s\nwant\n%s", err, content, apogeeConfigNew)
	}
	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	_, isClaude := data["claude_hooks"]
	_, isCodex := data["codex_hooks"]
	if data["apogee_hooks"] != claudeHooksAdded || isClaude || isCodex {
		t.Errorf("data = %v, want apogee_hooks %s and no claude_hooks or codex_hooks", data, claudeHooksAdded)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude")); !os.IsNotExist(err) {
		t.Errorf("init --apogee-hooks created .claude: %v", err)
	}
}

func TestInitApogeeHooks_ExistingConfig_KeepsItsEntriesAndIsIdempotent(t *testing.T) {
	root := newGitRepo(t)
	path := writeApogeeConfig(t, root, apogeeConfigBefore)

	first := mustRun(t, root, "init", "--apogee-hooks")
	merged, err := os.ReadFile(path)
	second := mustRun(t, root, "init", "--apogee-hooks")
	secondJSON := mustRun(t, root, "init", "--apogee-hooks", "--json")
	again, againErr := os.ReadFile(path)

	if err != nil || string(merged) != apogeeConfigAfter {
		t.Fatalf("config.yaml = %v\n%s\nwant\n%s", err, merged, apogeeConfigAfter)
	}
	if againErr != nil || string(again) != apogeeConfigAfter {
		t.Errorf("a second init --apogee-hooks changed config.yaml:\n%s", again)
	}
	wantFirst := "added the capcom prime reaction to .apogee/config.yaml\n" + wantApogeeAdopt + wantApogeeVersion
	if !strings.Contains(first, wantFirst) {
		t.Errorf("init --apogee-hooks output = %q, want it to contain %q", first, wantFirst)
	}
	wantSecond := ".apogee/config.yaml already runs capcom prime\n" + wantApogeeAdopt + wantApogeeVersion
	if !strings.Contains(second, wantSecond) {
		t.Errorf("re-run output = %q, want it to contain %q", second, wantSecond)
	}
	if data := decodeEnvelope(t, secondJSON)["data"].(map[string]any); data["apogee_hooks"] != claudeHooksPresent {
		t.Errorf("re-run apogee_hooks = %v, want %s", data["apogee_hooks"], claudeHooksPresent)
	}
}

func TestInitApogeeHooks_UnusableConfig_FailsWithPath(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		wantStderr string
	}{
		{"broken YAML", "allow:\n  - go test\nmodel: \"x\n",
			"capcom: .apogee/config.yaml:3: invalid config: found unexpected end of stream\nhint: capcom init --help\n"},
		{"flow reactions list", "allow: [go test]\nreactions: []\n",
			"capcom: .apogee/config.yaml:2: reactions must be a block list; add the capcom-prime entry by hand\nhint: capcom init --help\n"},
		{"broken YAML without a line", "a: b: c\n",
			"capcom: .apogee/config.yaml: invalid config: yaml: mapping values are not allowed in this context\nhint: capcom init --help\n"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newGitRepo(t)
			path := writeApogeeConfig(t, root, testCase.content)

			_, stderr, exitCode := runCLI(t, root, "init", "--apogee-hooks")

			content, _ := os.ReadFile(path)
			if exitCode != ExitError || stderr != testCase.wantStderr || string(content) != testCase.content {
				t.Errorf("init --apogee-hooks = %d, stderr %q, file %q; want 1, %q and the file untouched",
					exitCode, stderr, content, testCase.wantStderr)
			}
		})
	}
}

func TestInitApogeeHooks_WithoutClaudeHooks_StillPrintsTheClaudeSnippet(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--apogee-hooks")

	if !strings.HasSuffix(stdout, wantApogeeVersion+"\n"+claudeHooksSnippet()) {
		t.Errorf("init --apogee-hooks stdout:\n%s\nwant the apogee lines, then the Claude snippet as plain init prints it", stdout)
	}
}

func TestInitApogeeHooks_WithTheOtherHookFlags_WritesAllThreeFiles(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--claude-hooks", "--codex-hooks", "--apogee-hooks", "--json")

	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	if data["claude_hooks"] != claudeHooksAdded || data["codex_hooks"] != claudeHooksAdded || data["apogee_hooks"] != claudeHooksAdded {
		t.Errorf("data = %v, want claude_hooks, codex_hooks and apogee_hooks all %s", data, claudeHooksAdded)
	}
	for _, path := range []string{".claude/settings.json", ".codex/hooks.json", ".apogee/config.yaml"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			t.Errorf("init with all three hook flags wrote no %s: %v", path, err)
		}
	}
}

func TestInit_WithoutApogeeHooks_NamesNothingOfApogee(t *testing.T) {
	cases := []struct {
		name  string
		flags []string
	}{
		{"plain", nil},
		{"claude hooks", []string{"--claude-hooks"}},
		{"codex hooks", []string{"--codex-hooks"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newGitRepo(t)
			jsonRoot := newGitRepo(t)

			text := mustRun(t, root, append([]string{"init"}, testCase.flags...)...)
			jsonOut := mustRun(t, jsonRoot, append([]string{"init", "--json"}, testCase.flags...)...)

			for _, apogeeText := range []string{".apogee/config.yaml", "capcom prime reaction", wantApogeeAdopt, wantApogeeVersion} {
				if strings.Contains(text, apogeeText) {
					t.Errorf("init %v stdout names %q:\n%s", testCase.flags, apogeeText, text)
				}
			}
			if _, isApogee := decodeEnvelope(t, jsonOut)["data"].(map[string]any)["apogee_hooks"]; isApogee {
				t.Errorf("init %v --json data carries apogee_hooks: %s", testCase.flags, jsonOut)
			}
			for _, dir := range []string{root, jsonRoot} {
				if _, err := os.Stat(filepath.Join(dir, ".apogee")); !os.IsNotExist(err) {
					t.Errorf("init %v created .apogee: %v", testCase.flags, err)
				}
			}
		})
	}
}

// wantCopilotVersion is the line init --copilot-hooks prints after its added or present line,
// exactly as the user reads it.
const wantCopilotVersion = "needs GitHub Copilot CLI 1.0.22 or later\n"

// copilotHooksNew is the .github/hooks/capcom.json init --copilot-hooks creates.
const copilotHooksNew = `{
  "version": 1,
  "hooks": {
    "sessionStart": [
      {
        "type": "command",
        "command": "capcom prime --additional-context"
      }
    ]
  }
}
`

// copilotHooksBefore is a GitHub Copilot hooks file with a sessionStart hook of its own and another
// event.
const copilotHooksBefore = `{
  "version": 1,
  "hooks": {
    "sessionStart": [
      {
        "type": "command",
        "bash": "./scripts/setup.sh"
      }
    ],
    "postToolUse": [
      {
        "type": "command",
        "bash": "./scripts/log.sh"
      }
    ]
  }
}
`

// copilotHooksAfter is copilotHooksBefore once init --copilot-hooks added the capcom prime hook.
const copilotHooksAfter = `{
  "version": 1,
  "hooks": {
    "sessionStart": [
      {
        "type": "command",
        "bash": "./scripts/setup.sh"
      },
      {
        "type": "command",
        "command": "capcom prime --additional-context"
      }
    ],
    "postToolUse": [
      {
        "type": "command",
        "bash": "./scripts/log.sh"
      }
    ]
  }
}
`

// writeCopilotHooks writes content as the .github/hooks/capcom.json of root.
func writeCopilotHooks(t *testing.T, root string, content string) string {
	t.Helper()
	path := filepath.Join(root, ".github", "hooks", "capcom.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestInitCopilotHooks_NoHooksFile_CreatesIt(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--copilot-hooks", "--json")

	content, err := os.ReadFile(filepath.Join(root, ".github", "hooks", "capcom.json"))
	if err != nil || string(content) != copilotHooksNew {
		t.Errorf("capcom.json = %v\n%s\nwant\n%s", err, content, copilotHooksNew)
	}
	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	_, isClaude := data["claude_hooks"]
	_, isCodex := data["codex_hooks"]
	_, isApogee := data["apogee_hooks"]
	if data["copilot_hooks"] != claudeHooksAdded || isClaude || isCodex || isApogee {
		t.Errorf("data = %v, want copilot_hooks %s and no claude_hooks, codex_hooks or apogee_hooks", data, claudeHooksAdded)
	}
	for _, dir := range []string{".claude", ".codex", ".apogee"} {
		if _, err := os.Stat(filepath.Join(root, dir)); !os.IsNotExist(err) {
			t.Errorf("init --copilot-hooks created %s: %v", dir, err)
		}
	}
}

func TestInitCopilotHooks_ExistingHooksFile_KeepsItsEntriesAndIsIdempotent(t *testing.T) {
	root := newGitRepo(t)
	path := writeCopilotHooks(t, root, copilotHooksBefore)

	first := mustRun(t, root, "init", "--copilot-hooks")
	merged, err := os.ReadFile(path)
	second := mustRun(t, root, "init", "--copilot-hooks")
	secondJSON := mustRun(t, root, "init", "--copilot-hooks", "--json")
	again, againErr := os.ReadFile(path)

	if err != nil || string(merged) != copilotHooksAfter {
		t.Fatalf("capcom.json = %v\n%s\nwant\n%s", err, merged, copilotHooksAfter)
	}
	if againErr != nil || string(again) != copilotHooksAfter {
		t.Errorf("a second init --copilot-hooks changed capcom.json:\n%s", again)
	}
	wantFirst := "added the capcom prime hook to .github/hooks/capcom.json\n" + wantCopilotVersion
	if !strings.Contains(first, wantFirst) {
		t.Errorf("init --copilot-hooks output = %q, want it to contain %q", first, wantFirst)
	}
	wantSecond := ".github/hooks/capcom.json already runs capcom prime --additional-context\n" + wantCopilotVersion
	if !strings.Contains(second, wantSecond) {
		t.Errorf("re-run output = %q, want it to contain %q", second, wantSecond)
	}
	if data := decodeEnvelope(t, secondJSON)["data"].(map[string]any); data["copilot_hooks"] != claudeHooksPresent {
		t.Errorf("re-run copilot_hooks = %v, want %s", data["copilot_hooks"], claudeHooksPresent)
	}
}

func TestInitCopilotHooks_UnusableHooksFile_FailsWithPath(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		wantPrefix string
	}{
		{"syntax error", "{\n  \"version\": 1,\n  oops\n}\n", "capcom: .github/hooks/capcom.json:3: "},
		{"version 2", "{\"version\": 2, \"hooks\": {}}\n", "capcom: .github/hooks/capcom.json: version must be 1"},
		{"hooks not an object", "{\"version\": 1, \"hooks\": []}\n", "capcom: .github/hooks/capcom.json: hooks "},
		{"sessionStart not an array", "{\"version\": 1, \"hooks\": {\"sessionStart\": {}}}\n",
			"capcom: .github/hooks/capcom.json: hooks.sessionStart "},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newGitRepo(t)
			path := writeCopilotHooks(t, root, testCase.content)

			_, stderr, exitCode := runCLI(t, root, "init", "--copilot-hooks")

			content, _ := os.ReadFile(path)
			if exitCode != ExitError || !strings.HasPrefix(stderr, testCase.wantPrefix) || string(content) != testCase.content {
				t.Errorf("init --copilot-hooks = %d, stderr %q, file %q; want 1, %q and the file untouched",
					exitCode, stderr, content, testCase.wantPrefix)
			}
		})
	}
}

func TestInitCopilotHooks_WithoutClaudeHooks_StillPrintsTheClaudeSnippet(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--copilot-hooks")

	if !strings.HasSuffix(stdout, wantCopilotVersion+"\n"+claudeHooksSnippet()) {
		t.Errorf("init --copilot-hooks stdout:\n%s\nwant the Copilot lines, then the Claude snippet as plain init prints it", stdout)
	}
}

func TestInitCopilotHooks_WithTheOtherHookFlags_WritesAllFourFiles(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--claude-hooks", "--codex-hooks", "--apogee-hooks", "--copilot-hooks", "--json")

	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	for _, key := range []string{"claude_hooks", "codex_hooks", "apogee_hooks", "copilot_hooks"} {
		if data[key] != claudeHooksAdded {
			t.Errorf("data[%s] = %v, want %s", key, data[key], claudeHooksAdded)
		}
	}
	for _, path := range []string{".claude/settings.json", ".codex/hooks.json", ".apogee/config.yaml", ".github/hooks/capcom.json"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			t.Errorf("init with all four hook flags wrote no %s: %v", path, err)
		}
	}
}

func TestInit_WithoutCopilotHooks_NamesNothingOfCopilot(t *testing.T) {
	cases := []struct {
		name  string
		flags []string
	}{
		{"plain", nil},
		{"claude hooks", []string{"--claude-hooks"}},
		{"codex hooks", []string{"--codex-hooks"}},
		{"apogee hooks", []string{"--apogee-hooks"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newGitRepo(t)
			jsonRoot := newGitRepo(t)

			text := mustRun(t, root, append([]string{"init"}, testCase.flags...)...)
			jsonOut := mustRun(t, jsonRoot, append([]string{"init", "--json"}, testCase.flags...)...)

			for _, copilotText := range []string{".github/hooks", "GitHub Copilot CLI", "--additional-context", wantCopilotVersion} {
				if strings.Contains(text, copilotText) {
					t.Errorf("init %v stdout names %q:\n%s", testCase.flags, copilotText, text)
				}
			}
			if _, isCopilot := decodeEnvelope(t, jsonOut)["data"].(map[string]any)["copilot_hooks"]; isCopilot {
				t.Errorf("init %v --json data carries copilot_hooks: %s", testCase.flags, jsonOut)
			}
			for _, dir := range []string{root, jsonRoot} {
				if _, err := os.Stat(filepath.Join(dir, ".github")); !os.IsNotExist(err) {
					t.Errorf("init %v created .github: %v", testCase.flags, err)
				}
			}
		})
	}
}

func TestInitCopilotHooks_WrittenHookCommand_PrintsTheAdditionalContext(t *testing.T) {
	root := newGitRepo(t)
	mustRun(t, root, "init", "--copilot-hooks")
	content, err := os.ReadFile(filepath.Join(root, ".github", "hooks", "capcom.json"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var hooksFile struct {
		Hooks struct {
			SessionStart []struct {
				Command string `json:"command"`
			} `json:"sessionStart"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(content, &hooksFile); err != nil || len(hooksFile.Hooks.SessionStart) != 1 {
		t.Fatalf("capcom.json = %v\n%s\nwant one sessionStart hook", err, content)
	}
	words := strings.Fields(hooksFile.Hooks.SessionStart[0].Command)
	if len(words) == 0 || words[0] != "capcom" {
		t.Fatalf("sessionStart command = %q, want it to start with capcom", hooksFile.Hooks.SessionStart[0].Command)
	}

	stdout, stderr, exitCode := runCLI(t, root, words[1:]...)

	var briefing struct {
		AdditionalContext string `json:"additionalContext"`
	}
	if exitCode != ExitOK || json.Unmarshal([]byte(stdout), &briefing) != nil || briefing.AdditionalContext == "" {
		t.Errorf("capcom %v = %d, stdout %q, stderr %q; want 0 and a non-empty additionalContext",
			words[1:], exitCode, stdout, stderr)
	}
}

// The git config lines init --merge-driver prints, exactly as the user runs them.
const (
	wantDriverName    = `git config merge.capcom-log.name "capcom Log merge"`
	wantDriverCommand = `git config merge.capcom-log.driver "capcom merge-driver %O %A %B %P %S %X %Y"`
)

// wantMergeDriverLines is the capcom-log merge driver lines init --merge-driver writes to
// .gitattributes, the open issues root's then the closed one's, each ended with ending.
func wantMergeDriverLines(ending string) string {
	return ".capcom/issues/**/*.md merge=capcom-log" + ending +
		".capcom/issues-closed/**/*.md merge=capcom-log" + ending
}

// writeGitattributes writes content to .gitattributes at root with the given permissions.
func writeGitattributes(t *testing.T, root string, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(root, ".gitattributes")
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	return path
}

func TestInitMergeDriver_NoGitattributes_CreatesItOnAnExistingStore(t *testing.T) {
	root := newGitRepo(t)
	plain := mustRun(t, root, "init")
	_, plainErr := os.Stat(filepath.Join(root, ".gitattributes"))

	stdout := mustRun(t, root, "init", "--merge-driver")

	content, err := os.ReadFile(filepath.Join(root, ".gitattributes"))
	if err != nil || string(content) != wantMergeDriverLines("\n") {
		t.Errorf(".gitattributes = %v %q, want the merge driver lines of both issue roots", err, content)
	}
	if !os.IsNotExist(plainErr) || strings.Contains(plain, "merge.capcom-log") {
		t.Errorf("plain init wrote .gitattributes (%v) or printed the driver config:\n%s", plainErr, plain)
	}
	wantText := "added the capcom-log merge driver to .gitattributes\n" +
		"git uses the capcom-log merge driver only once it is configured; run:\n" +
		"  " + wantDriverName + "\n  " + wantDriverCommand + "\n"
	if !strings.Contains(stdout, wantText) {
		t.Errorf("init --merge-driver stdout:\n%s\nwant it to contain:\n%s", stdout, wantText)
	}
}

func TestInitMergeDriver_ExistingGitattributes_KeepsItsBytesAndAddsTheLineOnce(t *testing.T) {
	root := newGitRepo(t)
	before := "* text=auto eol=lf\n*.png   binary"
	path := writeGitattributes(t, root, before, 0o644)

	first := mustRun(t, root, "init", "--merge-driver", "--json")
	merged, err := os.ReadFile(path)
	second := mustRun(t, root, "init", "--merge-driver", "--json")
	again, againErr := os.ReadFile(path)

	want := before + "\n" + wantMergeDriverLines("\n")
	if err != nil || string(merged) != want {
		t.Fatalf(".gitattributes = %v %q, want %q", err, merged, want)
	}
	if againErr != nil || string(again) != want {
		t.Errorf("a second init --merge-driver changed .gitattributes: %q", again)
	}
	firstData := decodeEnvelope(t, first)["data"].(map[string]any)
	secondData := decodeEnvelope(t, second)["data"].(map[string]any)
	if firstData["merge_driver"] != claudeHooksAdded || secondData["merge_driver"] != claudeHooksPresent {
		t.Errorf("merge_driver = %v then %v, want %s then %s",
			firstData["merge_driver"], secondData["merge_driver"], claudeHooksAdded, claudeHooksPresent)
	}
	if fmt.Sprint(secondData["git_config"]) != fmt.Sprint([]any{wantDriverName, wantDriverCommand}) {
		t.Errorf("git_config = %v, want both git config commands", secondData["git_config"])
	}
}

func TestInitMergeDriver_CRLFGitattributes_StayCRLFAndKeepTheirMode(t *testing.T) {
	root := newGitRepo(t)
	before := "* text=auto\r\n*.sh eol=lf\r\n"
	path := writeGitattributes(t, root, before, 0o600)

	stdout := mustRun(t, root, "init", "--merge-driver")

	content, err := os.ReadFile(path)
	want := before + wantMergeDriverLines("\r\n")
	if err != nil || string(content) != want {
		t.Errorf(".gitattributes = %v %q, want %q", err, content, want)
	}
	if info, err := os.Stat(path); runtime.GOOS != "windows" && (err != nil || info.Mode().Perm() != 0o600) {
		t.Errorf(".gitattributes mode = %v %v, want 0600 kept", info, err)
	}
	if !strings.Contains(stdout, wantDriverName+"\n") || !strings.Contains(stdout, wantDriverCommand+"\n") {
		t.Errorf("init --merge-driver stdout:\n%s\nwant both git config lines", stdout)
	}
}

// wantOMPStart is the line init --omp-hooks prints after its added or present line, exactly as the
// user reads it.
const wantOMPStart = "OMP loads it only when started in the root of the working tree\n"

func TestInitOMPHooks_NoExtension_WritesOnlyItAndIsIdempotent(t *testing.T) {
	root := newGitRepo(t)
	path := filepath.Join(root, ".omp", "extensions", "capcom.ts")

	first := mustRun(t, root, "init", "--omp-hooks")
	written, err := os.ReadFile(path)
	second := mustRun(t, root, "init", "--omp-hooks")
	secondJSON := mustRun(t, root, "init", "--omp-hooks", "--json")
	again, againErr := os.ReadFile(path)

	if err != nil || !strings.Contains(string(written), `pi.exec("capcom", ["prime"]`) {
		t.Fatalf("capcom.ts = %v\n%s\nwant the extension running capcom prime", err, written)
	}
	if againErr != nil || string(again) != string(written) {
		t.Errorf("a second init --omp-hooks changed capcom.ts:\n%s", again)
	}
	if want := "added the capcom prime extension to .omp/extensions/capcom.ts\n" + wantOMPStart; !strings.Contains(first, want) {
		t.Errorf("init --omp-hooks output = %q, want it to contain %q", first, want)
	}
	if want := ".omp/extensions/capcom.ts already runs capcom prime\n" + wantOMPStart; !strings.Contains(second, want) {
		t.Errorf("re-run output = %q, want it to contain %q", second, want)
	}
	data := decodeEnvelope(t, secondJSON)["data"].(map[string]any)
	if data["omp_hooks"] != claudeHooksPresent {
		t.Errorf("re-run omp_hooks = %v, want %s", data["omp_hooks"], claudeHooksPresent)
	}
	for _, dir := range []string{".claude", ".codex", ".apogee", ".github"} {
		if _, err := os.Stat(filepath.Join(root, dir)); !os.IsNotExist(err) {
			t.Errorf("init --omp-hooks created %s: %v", dir, err)
		}
	}
}

func TestInitOMPHooks_ForeignExtension_FailsWithPathAndKeepsIt(t *testing.T) {
	root := newGitRepo(t)
	path := filepath.Join(root, ".omp", "extensions", "capcom.ts")
	const foreign = "export default function other() {}\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(foreign), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	_, stderr, exitCode := runCLI(t, root, "init", "--omp-hooks")

	content, _ := os.ReadFile(path)
	if exitCode != ExitError || !strings.HasPrefix(stderr, "capcom: .omp/extensions/capcom.ts: ") || string(content) != foreign {
		t.Errorf("init --omp-hooks = %d, stderr %q, file %q; want 1, the path named and the file untouched", exitCode, stderr, content)
	}
}

func TestInit_WithoutOMPHooks_NamesNothingOfOMP(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--claude-hooks", "--codex-hooks", "--apogee-hooks", "--copilot-hooks", "--json")

	if _, isOMP := decodeEnvelope(t, stdout)["data"].(map[string]any)["omp_hooks"]; isOMP {
		t.Errorf("init without --omp-hooks carries omp_hooks: %s", stdout)
	}
	if _, err := os.Stat(filepath.Join(root, ".omp")); !os.IsNotExist(err) {
		t.Errorf("init without --omp-hooks created .omp: %v", err)
	}
}

// wantPiStart is the line init --pi-hooks prints after its added or present line, exactly as the
// user reads it.
const wantPiStart = "pi loads it only when started in the root of the working tree, once you trust the project\n"

func TestInitPiHooks_NoExtension_WritesOnlyItAndIsIdempotent(t *testing.T) {
	root := newGitRepo(t)
	path := filepath.Join(root, ".pi", "extensions", "capcom.ts")

	first := mustRun(t, root, "init", "--pi-hooks")
	written, err := os.ReadFile(path)
	second := mustRun(t, root, "init", "--pi-hooks")
	secondJSON := mustRun(t, root, "init", "--pi-hooks", "--json")
	again, againErr := os.ReadFile(path)

	if err != nil || !strings.Contains(string(written), `pi.exec("capcom", ["prime"]`) {
		t.Fatalf("capcom.ts = %v\n%s\nwant the extension running capcom prime", err, written)
	}
	if againErr != nil || string(again) != string(written) {
		t.Errorf("a second init --pi-hooks changed capcom.ts:\n%s", again)
	}
	if want := "added the capcom prime extension to .pi/extensions/capcom.ts\n" + wantPiStart; !strings.Contains(first, want) {
		t.Errorf("init --pi-hooks output = %q, want it to contain %q", first, want)
	}
	if want := ".pi/extensions/capcom.ts already runs capcom prime\n" + wantPiStart; !strings.Contains(second, want) {
		t.Errorf("re-run output = %q, want it to contain %q", second, want)
	}
	data := decodeEnvelope(t, secondJSON)["data"].(map[string]any)
	if data["pi_hooks"] != claudeHooksPresent {
		t.Errorf("re-run pi_hooks = %v, want %s", data["pi_hooks"], claudeHooksPresent)
	}
	for _, dir := range []string{".claude", ".codex", ".apogee", ".github", ".omp"} {
		if _, err := os.Stat(filepath.Join(root, dir)); !os.IsNotExist(err) {
			t.Errorf("init --pi-hooks created %s: %v", dir, err)
		}
	}
}

func TestInitPiHooks_ForeignExtension_FailsWithPathAndKeepsIt(t *testing.T) {
	root := newGitRepo(t)
	path := filepath.Join(root, ".pi", "extensions", "capcom.ts")
	const foreign = "export default function other() {}\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(foreign), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	_, stderr, exitCode := runCLI(t, root, "init", "--pi-hooks")

	content, _ := os.ReadFile(path)
	if exitCode != ExitError || !strings.HasPrefix(stderr, "capcom: .pi/extensions/capcom.ts: ") || string(content) != foreign {
		t.Errorf("init --pi-hooks = %d, stderr %q, file %q; want 1, the path named and the file untouched", exitCode, stderr, content)
	}
}

func TestInit_WithoutPiHooks_NamesNothingOfPi(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--claude-hooks", "--codex-hooks", "--apogee-hooks", "--copilot-hooks", "--omp-hooks", "--json")

	if _, isPi := decodeEnvelope(t, stdout)["data"].(map[string]any)["pi_hooks"]; isPi {
		t.Errorf("init without --pi-hooks carries pi_hooks: %s", stdout)
	}
	if _, err := os.Stat(filepath.Join(root, ".pi")); !os.IsNotExist(err) {
		t.Errorf("init without --pi-hooks created .pi: %v", err)
	}
}

// initDryRunFlags are the seven installer flags init --dry-run reports on.
var initDryRunFlags = []string{"--claude-hooks", "--codex-hooks", "--apogee-hooks", "--copilot-hooks", "--omp-hooks", "--pi-hooks", "--merge-driver"}

// initDryRunKeys are the initData keys of the seven installer flags.
var initDryRunKeys = []string{"claude_hooks", "codex_hooks", "apogee_hooks", "copilot_hooks", "omp_hooks", "pi_hooks", "merge_driver"}

// initDryRunFiles are the files the seven installer flags write, relative to the working tree root.
var initDryRunFiles = []string{".claude/settings.json", ".codex/hooks.json", ".apogee/config.yaml", ".github/hooks/capcom.json", ".omp/extensions/capcom.ts", ".pi/extensions/capcom.ts", ".gitattributes"}

// assertTreeHoldsOnlyGit fails unless the working tree at root holds nothing but .git.
func assertTreeHoldsOnlyGit(t *testing.T, root string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != ".git" {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Errorf("working tree holds %v, want only .git", names)
	}
}

func TestInitDryRun_FreshRepository_WritesNothingAndReportsWouldAdd(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, append([]string{"init", "--dry-run", "--json"}, initDryRunFlags...)...)

	assertTreeHoldsOnlyGit(t, root)
	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	for _, key := range initDryRunKeys {
		if data[key] != claudeHooksWouldAdd {
			t.Errorf("data[%s] = %v, want %s", key, data[key], claudeHooksWouldAdd)
		}
	}
	wantCreated := []any{".capcom", ".capcom/issues", ".capcom/knowledge", ".capcom/config.yaml"}
	if created := data["created"]; fmt.Sprint(created) != fmt.Sprint(wantCreated) {
		t.Errorf("created = %v, want %v", created, wantCreated)
	}
	if data["dry_run"] != true {
		t.Errorf("dry_run = %v, want true", data["dry_run"])
	}
	if gitConfig, has := data["git_config"]; has {
		t.Errorf("git_config = %v, want it left out on a dry run", gitConfig)
	}
	if want := filepath.Join(root, ".capcom"); data["root"] != want {
		t.Errorf("root = %v, want %s", data["root"], want)
	}
}

func TestInitDryRun_AfterInit_ReportsEveryFlagPresent(t *testing.T) {
	root := newGitRepo(t)
	mustRun(t, root, append([]string{"init"}, initDryRunFlags...)...)
	before := make(map[string]string, len(initDryRunFiles))
	for _, path := range initDryRunFiles {
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatalf("init wrote no %s: %v", path, err)
		}
		before[path] = string(content)
	}

	stdout := mustRun(t, root, append([]string{"init", "--dry-run", "--json"}, initDryRunFlags...)...)

	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	for _, key := range initDryRunKeys {
		if data[key] != claudeHooksPresent {
			t.Errorf("data[%s] = %v, want %s", key, data[key], claudeHooksPresent)
		}
	}
	if created, isList := data["created"].([]any); !isList || len(created) != 0 {
		t.Errorf("created = %v, want an empty list", data["created"])
	}
	if gitConfig, has := data["git_config"]; has {
		t.Errorf("git_config = %v, want it left out on a dry run", gitConfig)
	}
	for _, path := range initDryRunFiles {
		content, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if string(content) != before[path] {
			t.Errorf("a dry run changed %s", path)
		}
	}
}

func TestInitDryRun_FreshRepository_PrintsOnlyTheWouldLines(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, append([]string{"init", "--dry-run"}, initDryRunFlags...)...)

	want := "dry run: nothing written\n" +
		"would create .capcom\n" +
		"would create .capcom/issues\n" +
		"would create .capcom/knowledge\n" +
		"would create .capcom/config.yaml\n" +
		"would add the capcom prime hooks to .claude/settings.json\n" +
		"would add the capcom prime hooks to .codex/hooks.json\n" +
		"would add the capcom prime reaction to .apogee/config.yaml\n" +
		"would add the capcom prime hook to .github/hooks/capcom.json\n" +
		"would add the capcom prime extension to .omp/extensions/capcom.ts\n" +
		"would add the capcom prime extension to .pi/extensions/capcom.ts\n" +
		"would add the capcom-log merge driver to .gitattributes\n"
	if stdout != want {
		t.Errorf("init --dry-run stdout:\n%s\nwant exactly:\n%s", stdout, want)
	}
	assertTreeHoldsOnlyGit(t, root)
}

func TestInitDryRun_AfterInit_PrintsTheAlreadyLines(t *testing.T) {
	root := newGitRepo(t)
	mustRun(t, root, append([]string{"init"}, initDryRunFlags...)...)

	stdout := mustRun(t, root, append([]string{"init", "--dry-run"}, initDryRunFlags...)...)

	want := "dry run: nothing written\n" +
		".claude/settings.json already runs capcom prime\n" +
		".codex/hooks.json already runs capcom prime\n" +
		".apogee/config.yaml already runs capcom prime\n" +
		".github/hooks/capcom.json already runs capcom prime --additional-context\n" +
		".omp/extensions/capcom.ts already runs capcom prime\n" +
		".pi/extensions/capcom.ts already runs capcom prime\n" +
		".gitattributes already sets the capcom-log merge driver\n"
	if stdout != want {
		t.Errorf("init --dry-run stdout:\n%s\nwant exactly:\n%s", stdout, want)
	}
}

func TestInitDryRun_Plain_PrintsNoSnippetAndNoAgentsHint(t *testing.T) {
	root := newGitRepo(t)

	stdout := mustRun(t, root, "init", "--dry-run")

	want := "dry run: nothing written\n" +
		"would create .capcom\n" +
		"would create .capcom/issues\n" +
		"would create .capcom/knowledge\n" +
		"would create .capcom/config.yaml\n"
	if stdout != want {
		t.Errorf("init --dry-run stdout:\n%s\nwant exactly:\n%s", stdout, want)
	}
	assertTreeHoldsOnlyGit(t, root)
}

func TestInitDryRun_UnusableSettings_FailsAsInitDoes(t *testing.T) {
	root := newGitRepo(t)
	content := "{\n  \"a\": 1,\n  oops\n}\n"
	writeClaudeSettings(t, root, content)

	_, dryStderr, dryExitCode := runCLI(t, root, "init", "--dry-run", "--claude-hooks")
	_, statErr := os.Stat(filepath.Join(root, ".capcom"))
	_, stderr, exitCode := runCLI(t, root, "init", "--claude-hooks")

	if dryExitCode != exitCode || dryStderr != stderr || exitCode != ExitError {
		t.Errorf("init --dry-run --claude-hooks = %d %q; init --claude-hooks = %d %q; want the same failure",
			dryExitCode, dryStderr, exitCode, stderr)
	}
	if !os.IsNotExist(statErr) {
		t.Errorf("the failed dry run created .capcom: %v", statErr)
	}
}
