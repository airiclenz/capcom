package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
)

// formatLine is the format key line of a config.yaml that declares format.
func formatLine(format int) string {
	return fmt.Sprintf("\nformat: %d\n", format)
}

func TestUpgrade_FormatFourToFive_RaisesAndListsFormatFive(t *testing.T) {
	root := copyFixtureStore(t, config.FormatAgents)

	stdout := mustRun(t, root, "upgrade", "--format", "5")

	want := "store format 4 → 5\n" +
		"  5: " + config.FormatAdditions(config.FormatAgents, config.FormatStanding)[0].Adds + "\n" +
		"capcom releases that read at most format 4 can no longer read this store\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if got := readStoreConfig(t, root); !strings.Contains(got, formatLine(config.FormatStanding)) {
		t.Errorf("config.yaml = %q, want it to declare format %d", got, config.FormatStanding)
	}
}

func TestUpgrade_NoFormat_RaisesToTheNewestListingEachAddedFormat(t *testing.T) {
	root := copyFixtureStore(t, config.FormatSupersession)

	stdout := mustRun(t, root, "upgrade")

	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	wantHead := fmt.Sprintf("store format %d → %d", config.FormatSupersession, config.FormatVersion)
	wantTail := fmt.Sprintf("capcom releases that read at most format %d can no longer read this store",
		config.FormatVersion-1)
	if lines[0] != wantHead || lines[len(lines)-1] != wantTail {
		t.Fatalf("stdout = %q, want it to open with %q and end with %q", stdout, wantHead, wantTail)
	}
	for format := config.FormatSupersession + 1; format <= config.FormatVersion; format++ {
		if !strings.Contains(stdout, fmt.Sprintf("\n  %d: ", format)) {
			t.Errorf("stdout = %q, want a line for format %d", stdout, format)
		}
	}
	if got := readStoreConfig(t, root); !strings.Contains(got, formatLine(config.FormatVersion)) {
		t.Errorf("config.yaml = %q, want it to declare format %d", got, config.FormatVersion)
	}
}

func TestUpgrade_StoreAtOrAboveTheTarget_ExitsZeroAndWritesNothing(t *testing.T) {
	cases := []struct {
		name   string
		store  int
		target int
	}{
		{"at the target", config.FormatAgents, config.FormatAgents},
		{"above the target", config.FormatStanding, config.FormatSupersession},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := copyFixtureStore(t, testCase.store)
			before := readStoreConfig(t, root)

			stdout := mustRun(t, root, "upgrade", "--format", fmt.Sprint(testCase.target))

			if want := fmt.Sprintf("store is already at format %d\n", testCase.store); stdout != want {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}
			if after := readStoreConfig(t, root); after != before {
				t.Errorf("config.yaml changed:\nbefore %q\nafter  %q", before, after)
			}
		})
	}
}

func TestUpgrade_FormatOutsideTheKnownFormats_IsAUsageError(t *testing.T) {
	for _, target := range []int{0, config.FormatVersion + 1} {
		t.Run(fmt.Sprintf("format %d", target), func(t *testing.T) {
			root := copyFixtureStore(t, config.FormatAgents)
			before := readStoreConfig(t, root)

			stdout, stderr, exitCode := runCLI(t, root, "upgrade", "--format", fmt.Sprint(target))

			if exitCode != ExitUsage || stdout != "" || !strings.Contains(stderr, "--format") {
				t.Errorf("exit = %d stdout = %q stderr = %q, want %d, empty and a --format failure",
					exitCode, stdout, stderr, ExitUsage)
			}
			if after := readStoreConfig(t, root); after != before {
				t.Errorf("config.yaml changed:\nbefore %q\nafter  %q", before, after)
			}
		})
	}
}

func TestUpgrade_NoConfigFile_CreatesOneAtTheTarget(t *testing.T) {
	root := copyFixtureStore(t, config.MissingFormat)
	if err := os.Remove(filepath.Join(root, ".capcom", "config.yaml")); err != nil {
		t.Fatalf("Remove config.yaml: %v", err)
	}
	commitFixtureStore(t, root, "drop config.yaml")

	stdout := mustRun(t, root, "upgrade", "--format", fmt.Sprint(config.FormatSupersession))

	if !strings.HasPrefix(stdout, fmt.Sprintf("store format %d → %d\n", config.MissingFormat, config.FormatSupersession)) {
		t.Errorf("stdout = %q, want it to raise format %d to %d", stdout, config.MissingFormat, config.FormatSupersession)
	}
	if got := readStoreConfig(t, root); got != fmt.Sprintf("format: %d\n", config.FormatSupersession) {
		t.Errorf("config.yaml = %q, want it to hold only the format key at %d", got, config.FormatSupersession)
	}
}

// The capcom-log merge driver lines of .gitattributes: the open issues root's, which init writes,
// and the closed issues root's, which an upgrade across store format 7 adds beside it.
const (
	openRootMergeLine   = ".capcom/issues/**/*.md merge=capcom-log\n"
	closedRootMergeLine = ".capcom/issues-closed/**/*.md merge=capcom-log\n"
)

// releasesLine is the line capcom upgrade ends with after raising a store to format target.
func releasesLine(target int) string {
	return fmt.Sprintf("capcom releases that read at most format %d can no longer read this store", target-1)
}

func TestUpgrade_AcrossFormatSeven_MovesEveryClosedIssueToTheClosedRoot(t *testing.T) {
	root := copyFixtureStore(t, config.FormatBlockFile)
	mustRun(t, root, "close", "tokenizer", "--reason", "written")
	writeGitattributes(t, root, "* text=auto\n"+openRootMergeLine, 0o644)

	stdout := mustRun(t, root, "upgrade", "--format", fmt.Sprint(config.FormatClosedDir))

	for _, moved := range []string{"drop-legacy-flag.md", "parser-rewrite/tokenizer.md"} {
		wantLine := "moved: " + strings.TrimSuffix(filepath.Base(moved), ".md") + " -> .capcom/issues-closed/" + moved + "\n"
		if !strings.Contains(stdout, wantLine) {
			t.Errorf("stdout = %q, want the line %q", stdout, wantLine)
		}
		if _, err := os.Stat(filepath.Join(root, ".capcom", "issues-closed", filepath.FromSlash(moved))); err != nil {
			t.Errorf("issues-closed/%s: %v, want the moved issue", moved, err)
		}
		if _, err := os.Stat(filepath.Join(root, ".capcom", "issues", filepath.FromSlash(moved))); !os.IsNotExist(err) {
			t.Errorf("issues/%s: %v, want it gone", moved, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".capcom", "issues", "parser-rewrite", "grammar.md")); err != nil {
		t.Errorf("issues/parser-rewrite/grammar.md: %v, want the open child left in place", err)
	}
	wantAdded := "added " + strings.TrimSuffix(closedRootMergeLine, "\n") + " to .gitattributes\n"
	if !strings.Contains(stdout, wantAdded) {
		t.Errorf("stdout = %q, want the line %q", stdout, wantAdded)
	}
	if got := lastLine(stdout); got != releasesLine(config.FormatClosedDir) {
		t.Errorf("last line = %q, want %q", got, releasesLine(config.FormatClosedDir))
	}
	if checked := mustRun(t, root, "check"); !isCleanCheck(checked, "") {
		t.Errorf("check after the upgrade = %q, want a clean store", checked)
	}
}

func TestUpgrade_AcrossFormatSeven_JSONListsTheMovedIDsAndTheGitattributesLine(t *testing.T) {
	root := copyFixtureStore(t, config.FormatBlockFile)
	writeGitattributes(t, root, openRootMergeLine, 0o644)

	stdout := mustRun(t, root, "upgrade", "--json")

	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	if fmt.Sprint(data["moved"]) != "[drop-legacy-flag]" || data["gitattributes"] != true {
		t.Errorf("data = %v, want moved [drop-legacy-flag] and gitattributes true", data)
	}
}

func TestUpgrade_StoreAtFormatSeven_MovesNothing(t *testing.T) {
	root := copyFixtureStore(t, config.FormatClosedDir)
	closed := filepath.Join(root, ".capcom", "issues-closed", "drop-legacy-flag.md")
	misplaced := filepath.Join(root, ".capcom", "issues", "drop-legacy-flag.md")
	if err := os.Rename(closed, misplaced); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	commitFixtureStore(t, root, "misplace a closed issue")

	stdout := mustRun(t, root, "upgrade", "--format", fmt.Sprint(config.FormatClosedDir), "--json")

	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	if data["changed"] != false || fmt.Sprint(data["moved"]) != "[]" || data["gitattributes"] != false {
		t.Errorf("data = %v, want changed false, moved [] and gitattributes false", data)
	}
	if _, err := os.Stat(misplaced); err != nil {
		t.Errorf("issues/drop-legacy-flag.md: %v, want it left where it is", err)
	}
}

func TestUpgrade_BelowFormatSeven_MovesNothing(t *testing.T) {
	root := copyFixtureStore(t, config.FormatAgents)
	writeGitattributes(t, root, openRootMergeLine, 0o644)

	stdout := mustRun(t, root, "upgrade", "--format", fmt.Sprint(config.FormatBlockFile), "--json")

	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	if fmt.Sprint(data["moved"]) != "[]" || data["gitattributes"] != false {
		t.Errorf("data = %v, want moved [] and gitattributes false", data)
	}
	if _, err := os.Stat(filepath.Join(root, ".capcom", "issues", "drop-legacy-flag.md")); err != nil {
		t.Errorf("issues/drop-legacy-flag.md: %v, want it left in place", err)
	}
	if content := readGitattributes(t, root); content != openRootMergeLine {
		t.Errorf(".gitattributes = %q, want it unchanged", content)
	}
}

func TestUpgrade_AcrossFormatSeven_AddsTheClosedRootsMergeLineOnlyBesideTheOpenRootsOnce(t *testing.T) {
	cases := []struct {
		name        string
		content     string
		wantContent string
		wantAdded   bool
	}{
		{"without the open root's line", "* text=auto\n", "* text=auto\n", false},
		{"with the open root's line", openRootMergeLine, openRootMergeLine + closedRootMergeLine, true},
		{"with both lines", openRootMergeLine + closedRootMergeLine, openRootMergeLine + closedRootMergeLine, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := copyFixtureStore(t, config.FormatBlockFile)
			writeGitattributes(t, root, testCase.content, 0o644)

			stdout := mustRun(t, root, "upgrade", "--json")

			data := decodeEnvelope(t, stdout)["data"].(map[string]any)
			if data["gitattributes"] != testCase.wantAdded {
				t.Errorf("gitattributes = %v, want %v", data["gitattributes"], testCase.wantAdded)
			}
			if content := readGitattributes(t, root); content != testCase.wantContent {
				t.Errorf(".gitattributes = %q, want %q", content, testCase.wantContent)
			}
		})
	}
}

func TestUpgrade_AcrossFormatSevenWithoutGitattributes_CreatesNone(t *testing.T) {
	root := copyFixtureStore(t, config.FormatBlockFile)

	stdout := mustRun(t, root, "upgrade", "--json")

	if data := decodeEnvelope(t, stdout)["data"].(map[string]any); data["gitattributes"] != false {
		t.Errorf("gitattributes = %v, want false", data["gitattributes"])
	}
	if _, err := os.Stat(filepath.Join(root, ".gitattributes")); !os.IsNotExist(err) {
		t.Errorf(".gitattributes: %v, want none created", err)
	}
}

func TestUpgrade_UnusableGitattributes_WarnsAndStillRaises(t *testing.T) {
	cases := []struct {
		name        string
		make        func(t *testing.T, path string)
		wantMessage string
	}{
		{"symlink", symlinkGitattributes, "not a regular file"},
		{"directory", func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatalf("Mkdir: %v", err)
			}
		}, "not a regular file"},
		{"larger than 1 MiB", func(t *testing.T, path string) {
			oversized := openRootMergeLine + strings.Repeat("#", 1<<20)
			if err := os.WriteFile(path, []byte(oversized), 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
		}, "file is larger than 1 MiB"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := copyFixtureStore(t, config.FormatBlockFile)
			testCase.make(t, filepath.Join(root, ".gitattributes"))

			stdout, stderr, exitCode := runCLI(t, root, "upgrade")

			wantWarning := "warning: .gitattributes: " + testCase.wantMessage + "; "
			if exitCode != 0 || !strings.Contains(stdout+stderr, wantWarning) {
				t.Errorf("exit = %d stdout = %q stderr = %q, want 0 and a warning %q",
					exitCode, stdout, stderr, wantWarning)
			}
			if got := lastLine(stdout); got != releasesLine(config.FormatVersion) {
				t.Errorf("last line = %q, want %q", got, releasesLine(config.FormatVersion))
			}
			if got := readStoreConfig(t, root); !strings.Contains(got, formatLine(config.FormatVersion)) {
				t.Errorf("config.yaml = %q, want it to declare format %d", got, config.FormatVersion)
			}
		})
	}
}

// symlinkGitattributes makes path a symlink to a .gitattributes holding the open root's merge
// line outside the working tree, skipping the test where symlinks cannot be made.
func symlinkGitattributes(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests do not run on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("symlink tests do not run as root")
	}
	outside := filepath.Join(t.TempDir(), "gitattributes")
	if err := os.WriteFile(outside, []byte(openRootMergeLine), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Skipf("Symlink: %v", err)
	}
}

// readGitattributes returns the content of .gitattributes at root.
func readGitattributes(t *testing.T, root string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(root, ".gitattributes"))
	if err != nil {
		t.Fatalf("ReadFile .gitattributes: %v", err)
	}
	return string(content)
}

// fixtureBlockFile is the block file the format-6 fixture store's config.yaml names.
const fixtureBlockFile = "docs/agent-block.md"

func TestUpgrade_AcrossFormatSevenWithACurrentBlock_RefreshesItToNameBothRoots(t *testing.T) {
	root := copyFixtureStore(t, config.FormatBlockFile)
	writeAgentsGuide(t, root, "@"+fixtureBlockFile+"\n")
	mustRun(t, root, "agents")

	stdout := mustRun(t, root, "upgrade", "--format", fmt.Sprint(config.FormatClosedDir))

	if want := "refreshed: " + fixtureBlockFile + "\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout = %q, want the line %q", stdout, want)
	}
	if block := agentsBlockOf(t, readGuideFile(t, root, fixtureBlockFile)); !strings.Contains(block, "`.capcom/issues-closed/`") {
		t.Errorf("block =\n%s\nwant it to name .capcom/issues-closed/", block)
	}
	if checked := mustRun(t, root, "check"); !isCleanCheck(checked, "") {
		t.Errorf("check after the upgrade = %q, want a clean store", checked)
	}
}

func TestUpgrade_AcrossFormatSevenWithACurrentBlock_JSONSaysAgentsRefreshed(t *testing.T) {
	root := copyFixtureStore(t, config.FormatBlockFile)
	mustRun(t, root, "agents")

	stdout := mustRun(t, root, "upgrade", "--json")

	data := decodeEnvelope(t, stdout)["data"].(map[string]any)
	if data["agents"] != blockRefreshed {
		t.Errorf("data = %v, want agents %q", data, blockRefreshed)
	}
}

func TestUpgrade_AcrossFormatSevenWithAStaleBlock_LeavesItForCheckToReport(t *testing.T) {
	root := copyFixtureStore(t, config.FormatBlockFile)
	mustRun(t, root, "agents")
	guide := readGuideFile(t, root, fixtureBlockFile)
	stale := strings.Replace(guide, "Knowledge tree, top level", "Knowledge tree, edited by hand", 1)
	writeGuideFile(t, root, fixtureBlockFile, stale)

	stdout := mustRun(t, root, "upgrade", "--format", fmt.Sprint(config.FormatClosedDir))

	if strings.Contains(stdout, "refreshed:") {
		t.Errorf("stdout = %q, want no refreshed line", stdout)
	}
	if got := readGuideFile(t, root, fixtureBlockFile); got != stale {
		t.Errorf("%s =\n%s\nwant it left as it was", fixtureBlockFile, got)
	}
	stdout, _, exitCode := runCLI(t, root, "check")
	if exitCode == 0 || !strings.Contains(stdout, "the capcom block is out of date") {
		t.Errorf("check = %q (exit %d), want the stale block reported", stdout, exitCode)
	}
}

func TestUpgrade_BelowFormatSevenWithACurrentBlock_LeavesItUntouched(t *testing.T) {
	root := copyFixtureStore(t, config.FormatAgents)
	mustRun(t, root, "agents")
	before := readAgentsGuide(t, root)

	stdout := mustRun(t, root, "upgrade", "--format", fmt.Sprint(config.FormatBlockFile))

	if strings.Contains(stdout, "refreshed:") {
		t.Errorf("stdout = %q, want no refreshed line", stdout)
	}
	if got := readAgentsGuide(t, root); got != before {
		t.Errorf("AGENTS.md =\n%s\nwant it unchanged at format %d", got, config.FormatBlockFile)
	}
}
