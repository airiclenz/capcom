package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
)

// fixtureReadyIssue is the issue every format fixture holds Ready: its only dependency is closed.
const fixtureReadyIssue = "release-script"

// fixtureOpenIssue is an open issue at the top of every format fixture, one a close can move.
const fixtureOpenIssue = "error-messages"

// fixtureEnvelope is the part of a --json envelope the format fixture tests read: the data, and
// the warnings, which a clean fixture store never draws.
type fixtureEnvelope struct {
	Data     json.RawMessage `json:"data"`
	Warnings []string        `json:"warnings"`
}

// fixtureNode is the id of one issue or Note in a --json list.
type fixtureNode struct {
	ID string `json:"id"`
}

// newerStoreDir is the package-relative directory of the store a newer capcom wrote: it holds no
// config.yaml, since its format key is written at test time as newerFormat, and it sits outside
// the format-<n> namespace, so a raised config.FormatVersion never takes it for its fixture.
var newerStoreDir = filepath.Join("testdata", "stores", "newer")

// copyFixtureStore copies the hand-written store testdata/stores/format-<format> into the .capcom
// directory of a fresh git repository and commits it, returning the repository's root.
func copyFixtureStore(t *testing.T, format int) string {
	t.Helper()
	root := copyStoreDir(t, fixtureStoreDir(format))
	commitFixtureStore(t, root, fmt.Sprintf("format %d fixture", format))
	return root
}

// copyStoreDir copies the package-relative store directory dir into the .capcom directory of a
// fresh git repository, uncommitted, and returns the repository's root.
func copyStoreDir(t *testing.T, dir string) string {
	t.Helper()
	source, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("Abs: %v", err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("no fixture store %s: %v", dir, err)
	}
	root := newGitRepo(t)
	target := filepath.Join(root, ".capcom")
	if err := os.CopyFS(target, os.DirFS(source)); err != nil {
		t.Fatalf("CopyFS %s: %v", source, err)
	}
	return root
}

// commitFixtureStore commits everything in the repository at root with message.
func commitFixtureStore(t *testing.T, root, message string) {
	t.Helper()
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", message)
}

// fixtureStoreDir is the package-relative directory of the fixture store for format.
func fixtureStoreDir(format int) string {
	return filepath.Join("testdata", "stores", fmt.Sprintf("format-%d", format))
}

// fixtureIDs returns the sorted ids of the markdown files below the fixture store's sub
// directories (issues and issues-closed, or knowledge), a missing one holding none: a node's id is
// its file name without .md.
func fixtureIDs(t *testing.T, format int, subs ...string) []string {
	t.Helper()
	var ids []string
	for _, sub := range subs {
		dir := filepath.Join(fixtureStoreDir(format), sub)
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
				ids = append(ids, strings.TrimSuffix(entry.Name(), ".md"))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("WalkDir %s: %v", dir, err)
		}
	}
	slices.Sort(ids)
	return ids
}

// runFixtureJSON runs a --json command in root, requires exit 0 and an envelope without warnings,
// and returns the envelope's data.
func runFixtureJSON(t *testing.T, root string, args ...string) json.RawMessage {
	t.Helper()
	stdout := mustRun(t, root, append(args, "--json")...)
	var envelope fixtureEnvelope
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("%v: decode: %v\n%s", args, err, stdout)
	}
	if len(envelope.Warnings) > 0 {
		t.Errorf("%v warnings = %q, want none", args, envelope.Warnings)
	}
	return envelope.Data
}

// fixtureNodeIDs decodes a --json list of issues or Notes into their sorted ids.
func fixtureNodeIDs(t *testing.T, data json.RawMessage) []string {
	t.Helper()
	var nodes []fixtureNode
	if err := json.Unmarshal(data, &nodes); err != nil {
		t.Fatalf("decode node list: %v\n%s", err, data)
	}
	ids := make([]string, 0, len(nodes))
	for _, node := range nodes {
		ids = append(ids, node.ID)
	}
	slices.Sort(ids)
	return ids
}

// TestFormatFixture_Reads proves capcom still reads a store of every format it ever wrote: each
// hand-written fixture, using only the keys its format allows, checks clean with no issue moved
// between the roots, reindexes, and lists its issues and Notes, from issues-closed/ too, through
// list, ready, prime and know tree. It loops to config.FormatVersion, so raising the format without
// adding its fixture fails here.
func TestFormatFixture_Reads(t *testing.T) {
	for format := config.MissingFormat; format <= config.FormatVersion; format++ {
		t.Run(fmt.Sprintf("format-%d", format), func(t *testing.T) {
			root := copyFixtureStore(t, format)
			wantIssues := fixtureIDs(t, format, "issues", "issues-closed")
			wantNotes := fixtureIDs(t, format, "knowledge")

			if problems := runFixtureJSON(t, root, "check"); string(problems) != "[]" {
				t.Errorf("check problems = %s, want none", problems)
			}
			if status := gitOutput(t, root, "status", "--porcelain"); status != "" {
				t.Errorf("git status --porcelain after check = %q, want no issue moved", status)
			}

			var reindex struct {
				Issues int `json:"issues"`
			}
			if err := json.Unmarshal(runFixtureJSON(t, root, "reindex"), &reindex); err != nil {
				t.Fatalf("decode reindex: %v", err)
			}
			if reindex.Issues != len(wantIssues) {
				t.Errorf("reindex issues = %d, want %d", reindex.Issues, len(wantIssues))
			}

			if got := fixtureNodeIDs(t, runFixtureJSON(t, root, "list", "--all")); !slices.Equal(got, wantIssues) {
				t.Errorf("list --all ids = %q, want %q", got, wantIssues)
			}

			ready := fixtureNodeIDs(t, runFixtureJSON(t, root, "ready"))
			if !slices.Contains(ready, fixtureReadyIssue) {
				t.Errorf("ready ids = %q, want them to hold %q", ready, fixtureReadyIssue)
			}
			for _, id := range ready {
				if !slices.Contains(wantIssues, id) {
					t.Errorf("ready id %q is not a fixture issue", id)
				}
			}

			if prime := runFixtureJSON(t, root, "prime"); !strings.Contains(string(prime), `"id":"`+fixtureReadyIssue+`"`) {
				t.Errorf("prime = %s, want it to name %q", prime, fixtureReadyIssue)
			}

			if got := fixtureNodeIDs(t, runFixtureJSON(t, root, "know", "tree", "--retired")); !slices.Equal(got, wantNotes) {
				t.Errorf("know tree --retired ids = %q, want %q", got, wantNotes)
			}
		})
	}
}

// TestFormatFixture_LogKeepsFormat proves a write that needs no newer format leaves a store at its
// own: capcom log on each fixture, the oldest included, keeps config.yaml byte for byte and warns
// of no raise.
func TestFormatFixture_LogKeepsFormat(t *testing.T) {
	for format := config.MissingFormat; format <= config.FormatVersion; format++ {
		t.Run(fmt.Sprintf("format-%d", format), func(t *testing.T) {
			root := copyFixtureStore(t, format)
			before := readStoreConfig(t, root)

			stdout := mustRun(t, root, "log", fixtureReadyIssue, "Drafted the release script.")

			if after := readStoreConfig(t, root); after != before {
				t.Errorf("config.yaml after log =\n%s\nwant it unchanged:\n%s", after, before)
			}
			if strings.Contains(stdout, "store format raised") {
				t.Errorf("log stdout = %q, want no format raise warning", stdout)
			}
		})
	}
}

// TestFormatFixture_Close_LandsInTheRootOfTheFormat proves close moves an issue only in a store
// that keeps closed issues apart: on each fixture it leaves config.yaml as it was, and the closed
// file sits in .capcom/issues-closed/ from config.FormatClosedDir on and in .capcom/issues/ below
// it, with nothing left at the other path.
func TestFormatFixture_Close_LandsInTheRootOfTheFormat(t *testing.T) {
	for format := config.MissingFormat; format <= config.FormatVersion; format++ {
		t.Run(fmt.Sprintf("format-%d", format), func(t *testing.T) {
			root := copyFixtureStore(t, format)
			before := readStoreConfig(t, root)
			want, gone := ".capcom/issues/"+fixtureOpenIssue+".md", ".capcom/issues-closed/"+fixtureOpenIssue+".md"
			if format >= config.FormatClosedDir {
				want, gone = gone, want
			}

			mustRun(t, root, "close", fixtureOpenIssue, "--reason", "Reworded the errors.")

			if after := readStoreConfig(t, root); after != before {
				t.Errorf("config.yaml after close =\n%s\nwant it unchanged:\n%s", after, before)
			}
			assertOnlyAt(t, root, want, gone)
		})
	}
}

// assertFormatRefused runs the write args with --json in root, a store committed clean, and
// requires it to fail invalid because key needs store format needed while the store declares
// declared, its message ending in that and its hint naming capcom upgrade --format needed, with
// nothing written: git status --porcelain stays empty, config.yaml included.
func assertFormatRefused(t *testing.T, root string, key string, needed int, declared int, args ...string) {
	t.Helper()
	stdout, _, exitCode := runCLI(t, root, append([]string{"--json"}, args...)...)

	failure, _ := decodeEnvelope(t, stdout)["error"].(map[string]any)
	message, _ := failure["message"].(string)
	wantMessage := fmt.Sprintf("%s needs store format %d, but the store declares format %d", key, needed, declared)
	wantHint := fmt.Sprintf("ask the user before raising it for everyone: capcom upgrade --format %d", needed)
	if exitCode != ExitError || failure["code"] != string(CodeInvalid) ||
		!strings.HasSuffix(message, wantMessage) || failure["hint"] != wantHint {
		t.Errorf("%v: exit = %d error = %v; want invalid %q hinting %q", args, exitCode, failure, wantMessage, wantHint)
	}
	if status := gitOutput(t, root, "status", "--porcelain"); status != "" {
		t.Errorf("%v: git status --porcelain = %q, want nothing written", args, status)
	}
}

// TestFormatFixture_StandingNeedsUpgrade pins ADR 0019 on a real store of the format just below
// config.FormatStanding: creating a standing issue fails naming capcom upgrade and writes nothing;
// once capcom upgrade raises the store, the same create succeeds.
func TestFormatFixture_StandingNeedsUpgrade(t *testing.T) {
	const fromFormat = config.FormatStanding - 1
	root := copyFixtureStore(t, fromFormat)
	create := []string{"create", "--id", "feature-requests", "--title", "Feature requests", "--standing"}

	assertFormatRefused(t, root, "standing", config.FormatStanding, fromFormat, create...)
	mustRun(t, root, "upgrade", "--format", strconv.Itoa(config.FormatStanding))
	mustRun(t, root, create...)

	if content := readStoreFile(t, root, "feature-requests.md"); !strings.Contains(content, "standing: true") {
		t.Errorf("feature-requests.md = %q, want it standing", content)
	}
}

// TestFormatFixture_ApplyNeedingNewerFormat_WritesNothing proves an apply file is all or none
// against the store format: on the format-4 fixture, a second operation creating a standing issue
// fails the whole batch, and the first operation's issue is not written either.
func TestFormatFixture_ApplyNeedingNewerFormat_WritesNothing(t *testing.T) {
	const fromFormat = config.FormatStanding - 1
	root := copyFixtureStore(t, fromFormat)
	path := filepath.Join(t.TempDir(), "issues.yaml")
	content := "- op: create\n  id: first-request\n  title: First request\n" +
		"- op: create\n  id: feature-requests\n  title: Feature requests\n  standing: true\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	assertFormatRefused(t, root, "standing", config.FormatStanding, fromFormat, "apply", path)
}

// fixtureExtBlock is the ext map the format-8 fixture's fixtureOpenIssue carries, as written.
const fixtureExtBlock = "ext:\n  due: 2026-02-01\n  tracker-ref: \"#42\"\n"

// TestFormatFixture_ExtNeedsUpgrade pins ADR 0023 on a real store of the format just below
// config.FormatExt holding an issue with an ext map: check reports it format-too-old at the ext
// line, a write to the issue fails naming capcom upgrade and writes nothing; once capcom upgrade
// raises the store, check is clean and the same write succeeds, keeping the map.
func TestFormatFixture_ExtNeedsUpgrade(t *testing.T) {
	const fromFormat = config.FormatExt - 1
	root := copyFixtureStore(t, fromFormat)
	name := fixtureOpenIssue + ".md"
	content := strings.Replace(readStoreFile(t, root, name), "---\n\n", fixtureExtBlock+"---\n\n", 1)
	writeIssueFiles(t, root, map[string]string{name: content})
	commitFixtureStore(t, root, "add an ext map")
	logArgs := []string{"log", fixtureOpenIssue, "Drafted the new wording."}

	stdout, stderr, exitCode := runCLI(t, root, "check")

	want := fmt.Sprintf(".capcom/issues/%s:10: ext needs store format %d, but the store declares format %d: "+
		"ask the user before raising it for everyone: capcom upgrade --format %d\n",
		name, config.FormatExt, fromFormat, config.FormatExt)
	if exitCode != ExitError || stdout != want || stderr != "" {
		t.Errorf("check = %d, stdout %q, stderr %q; want 1 and %q", exitCode, stdout, stderr, want)
	}
	assertFormatRefused(t, root, "ext", config.FormatExt, fromFormat, logArgs...)

	mustRun(t, root, "upgrade", "--format", strconv.Itoa(config.FormatExt))
	if problems := runFixtureJSON(t, root, "check"); string(problems) != "[]" {
		t.Errorf("check problems after upgrade = %s, want none", problems)
	}
	mustRun(t, root, logArgs...)

	if after := readStoreFile(t, root, name); !strings.Contains(after, fixtureExtBlock) {
		t.Errorf("%s after log =\n%s\nwant it to keep\n%s", name, after, fixtureExtBlock)
	}
}

// TestFormatFixture_WritesKeepExt proves every write that does not touch an issue's ext map keeps
// it byte for byte: on the format-8 fixture, update, log, a rename, close and reopen each rewrite
// the issue holding one, and after each the file still carries the map as written.
func TestFormatFixture_WritesKeepExt(t *testing.T) {
	const renamed = "parse-error-lines"
	root := copyFixtureStore(t, config.FormatExt)
	steps := []struct {
		name string
		args []string
		read func(t *testing.T, root string, name string) string
		file string
	}{
		{"update", []string{"update", fixtureOpenIssue, "--priority", "2"}, readStoreFile, fixtureOpenIssue},
		{"log", []string{"log", fixtureOpenIssue, "Drafted the new wording."}, readStoreFile, fixtureOpenIssue},
		{"mv", []string{"mv", fixtureOpenIssue, renamed}, readStoreFile, renamed},
		{"close", []string{"close", renamed, "--reason", "Reworded the errors."}, readClosedStoreFile, renamed},
		{"reopen", []string{"reopen", renamed, "--reason", "One error still lacks its line."}, readStoreFile, renamed},
	}
	if content := readStoreFile(t, root, fixtureOpenIssue+".md"); !strings.Contains(content, fixtureExtBlock) {
		t.Fatalf("fixture %s.md =\n%s\nwant it to carry\n%s", fixtureOpenIssue, content, fixtureExtBlock)
	}

	for _, step := range steps {
		mustRun(t, root, step.args...)

		if content := step.read(t, root, step.file+".md"); !strings.Contains(content, fixtureExtBlock) {
			t.Errorf("%s.md after %s =\n%s\nwant it to keep\n%s", step.file, step.name, content, fixtureExtBlock)
		}
	}
}

// TestFormatFixture_NewerFormatRefused proves every command refuses a store one format past
// config.FormatVersion with the same message: prime as its one warning, exiting 0; check as its one
// config problem, exiting 1; every other command as its error, writing nothing.
func TestFormatFixture_NewerFormatRefused(t *testing.T) {
	const issueFile = "newer-issue.md"
	tests := []struct {
		name string
		args []string
	}{
		{name: "reindex", args: []string{"reindex"}},
		{name: "list", args: []string{"list"}},
		{name: "ready", args: []string{"ready"}},
		{name: "know tree", args: []string{"know", "tree"}},
		{name: "show", args: []string{"show", "newer-issue"}},
		{name: "log", args: []string{"log", "newer-issue", "A note a newer store must not take."}},
		{name: "create", args: []string{"create", "--id", "new-issue", "--title", "New issue"}},
	}
	root := copyStoreDir(t, newerStoreDir)
	writeNewerFormatConfig(t, root)
	commitFixtureStore(t, root, fmt.Sprintf("format %d store", newerFormat))
	issueBefore := readStoreFile(t, root, issueFile)

	t.Run("prime", func(t *testing.T) {
		stdout, stderr, exitCode := runCLI(t, root, "prime")

		if exitCode != ExitOK || stderr != "" || stdout != "warning: store: "+newerFormatMessage+"\n" {
			t.Errorf("prime = %d, stdout %q, stderr %q; want 0 and one too-new store warning", exitCode, stdout, stderr)
		}
	})
	t.Run("check", func(t *testing.T) {
		stdout, stderr, exitCode := runCLI(t, root, "check")

		if exitCode != ExitError || stdout != newerFormatMessage+"\n" || stderr != "" {
			t.Errorf("check = %d, stdout %q, stderr %q; want 1 and the too-new config problem", exitCode, stdout, stderr)
		}
	})
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stdout, stderr, exitCode := runCLI(t, root, test.args...)

			if exitCode == ExitOK || stdout != "" || !strings.HasPrefix(stderr, "capcom: "+newerFormatMessage+"\n") {
				t.Errorf("%v = %d, stdout %q, stderr %q; want a failure carrying %q", test.args, exitCode, stdout, stderr, newerFormatMessage)
			}
		})
	}

	if issueAfter := readStoreFile(t, root, issueFile); issueAfter != issueBefore {
		t.Errorf("%s after the refused commands =\n%s\nwant it unchanged:\n%s", issueFile, issueAfter, issueBefore)
	}
	if _, err := os.Stat(filepath.Join(root, ".capcom", "issues", "new-issue.md")); !os.IsNotExist(err) {
		t.Errorf("new-issue.md stat err = %v, want the refused create to write no file", err)
	}
}

// TestFormatFixture_CurrentFormatHasFixture fails when the newest store format has no fixture: a
// raised config.FormatVersion needs its testdata/stores/format-<n> store, declaring that format.
func TestFormatFixture_CurrentFormatHasFixture(t *testing.T) {
	path := filepath.Join(fixtureStoreDir(config.FormatVersion), "config.yaml")

	data, err := os.ReadFile(path)

	if err != nil {
		t.Fatalf("no fixture store for store format %d: %v", config.FormatVersion, err)
	}
	if want := fmt.Sprintf("\nformat: %d\n", config.FormatVersion); !strings.Contains(string(data), want) {
		t.Errorf("%s does not declare format %d", path, config.FormatVersion)
	}
}
