package briefing

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/agents"
	"github.com/airiclenz/capcom/internal/check"
	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/elsewhere"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/lock"
	"github.com/airiclenz/capcom/internal/proc"
	"github.com/airiclenz/capcom/internal/store"
)

// briefingConfig declares a doing status, so the Briefing has issues in progress to list.
const briefingConfig = `statuses:
  open: todo
  active: doing
  parked: waiting
  done: done
  dropped: dropped
`

// newBriefingRepo creates a git repository in a temp dir, writes files into it (named by slash
// paths relative to its root) and returns the root. It isolates git from user and system
// configuration (ADR 0007), so its tests do not call t.Parallel.
func newBriefingRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	environment := map[string]string{
		"GIT_CONFIG_GLOBAL":       os.DevNull,
		"GIT_CONFIG_NOSYSTEM":     "1",
		"GIT_CEILING_DIRECTORIES": filepath.Dir(root),
		"GIT_AUTHOR_NAME":         "Test Author",
		"GIT_AUTHOR_EMAIL":        "author@example.com",
		"GIT_COMMITTER_NAME":      "Test Committer",
		"GIT_COMMITTER_EMAIL":     "committer@example.com",
	}
	for key, value := range environment {
		t.Setenv(key, value)
	}
	runGit(t, root, "init", "-q", "-b", "main")
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	return root
}

// runGit runs git with args in root and fails the test when it fails.
func runGit(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
}

// briefingStore is a store with planned (its plan file present), unplanned, in-progress and closed
// issues and a Note with one broken Ref, keyed by slash path relative to the worktree root.
func briefingStore() map[string]string {
	return map[string]string{
		".capcom/config.yaml":                       briefingConfig,
		".capcom/issues/plan-work.md":               readyIssue("open", 1, "plan: 2026-10-12 - 00 - work-plan\n"),
		".capcom/issues/quick-fix.md":               readyIssue("open", 0, ""),
		".capcom/issues/side-quest.md":              readyIssue("open", 3, ""),
		".capcom/issues/busy-work.md":               readyIssue("active", 2, ""),
		".capcom/issues/shipped-it.md":              readyIssue("done", 2, ""),
		".capcom/knowledge/build-notes.md":          "---\ntitle: Build notes\nrefs: [go.mod, gone.go]\n---\n",
		"docs/plans/2026-10-12 - 00 - work-plan.md": "# Plan\n",
		"go.mod": "module example\n",
	}
}

// entryIDs returns the id of every entry, in order.
func entryIDs(entries []index.Entry) []string {
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	return ids
}

// failedSections returns the section of every failure, in order.
func failedSections(failures []Failure) []Section {
	sections := make([]Section, 0, len(failures))
	for _, failure := range failures {
		sections = append(sections, failure.Section)
	}
	return sections
}

func TestCompose_FixtureStore_ReturnsEverySection(t *testing.T) {
	root := newBriefingRepo(t, briefingStore())

	got := Compose(root, time.Now())

	if len(got.Failures) != 0 || got.Work == nil || got.LockOverview == nil || got.Health == nil {
		t.Fatalf("Compose = %+v; want every section and no failure", got)
	}
	if planned := entryIDs(got.Work.ReadyPlanned); !slices.Equal(planned, []string{"plan-work"}) {
		t.Errorf("ReadyPlanned = %v, want [plan-work]", planned)
	}
	if unplanned := entryIDs(got.Work.ReadyUnplanned); !slices.Equal(unplanned, []string{"quick-fix", "side-quest"}) {
		t.Errorf("ReadyUnplanned = %v, want [quick-fix side-quest]", unplanned)
	}
	if doing := entryIDs(got.Work.Doing); !slices.Equal(doing, []string{"busy-work"}) {
		t.Errorf("Doing = %v, want [busy-work]", doing)
	}
	if overview := got.LockOverview; len(overview.Locks) != 0 || got.Elsewhere != nil {
		t.Errorf("Locks = %v, Elsewhere = %v; want no lock and nothing elsewhere", overview.Locks, got.Elsewhere)
	}
	if overview := got.LockOverview; overview.Key != lock.MainWorktreeKey || overview.State != lock.StateFree {
		t.Errorf("lock %q is %q, want %q free", overview.Key, overview.State, lock.MainWorktreeKey)
	}
	wantRef := check.Problem{Path: ".capcom/knowledge/build-notes.md", Line: 3, Code: diagnose.BrokenRef}
	if got.Health.ProblemCount != 1 || len(got.Health.BrokenRefs) != 1 ||
		got.Health.BrokenRefs[0].Path != wantRef.Path || got.Health.BrokenRefs[0].Line != wantRef.Line ||
		got.Health.BrokenRefs[0].Code != wantRef.Code {
		t.Errorf("Health = %+v; want one problem, the broken ref at %s:%d", got.Health, wantRef.Path, wantRef.Line)
	}
	if got.Health.UnsharedRefs == nil || len(got.Health.UnsharedRefs) != 0 {
		t.Errorf("UnsharedRefs = %#v, want empty and not nil", got.Health.UnsharedRefs)
	}
}

func TestCompose_PlanThatResolvesToNoFile_IsReadyUnplanned(t *testing.T) {
	files := briefingStore()
	files[".capcom/issues/lost-plan.md"] = readyIssue("open", 0, "plan: no-such-plan\n")
	root := newBriefingRepo(t, files)

	got := Compose(root, time.Now())

	if got.Work == nil {
		t.Fatalf("Compose = %+v; want the work section", got)
	}
	if planned := entryIDs(got.Work.ReadyPlanned); !slices.Equal(planned, []string{"plan-work"}) {
		t.Errorf("ReadyPlanned = %v, want [plan-work]", planned)
	}
	if unplanned := entryIDs(got.Work.ReadyUnplanned); !slices.Contains(unplanned, "lost-plan") {
		t.Errorf("ReadyUnplanned = %v, want it to hold lost-plan", unplanned)
	}
}

func TestCompose_RefToIgnoredFile_IsAnUnsharedRefNotABrokenOne(t *testing.T) {
	files := briefingStore()
	files["logs/.gitignore"] = "*.log\n"
	files["logs/build.log"] = "ignored\n"
	files[".capcom/knowledge/log-notes.md"] = "---\ntitle: Log notes\nrefs: [logs/build.log]\n---\n"
	root := newBriefingRepo(t, files)

	got := Compose(root, time.Now())

	if got.Health == nil {
		t.Fatalf("Compose = %+v; want the health section", got)
	}
	wantRef := check.Problem{Path: ".capcom/knowledge/log-notes.md", Line: 3, Code: diagnose.UnsharedRef}
	if got.Health.ProblemCount != 2 || len(got.Health.BrokenRefs) != 1 || len(got.Health.UnsharedRefs) != 1 ||
		got.Health.UnsharedRefs[0].Path != wantRef.Path || got.Health.UnsharedRefs[0].Line != wantRef.Line ||
		got.Health.UnsharedRefs[0].Code != wantRef.Code {
		t.Errorf("Health = %+v; want two problems, one broken ref and the unshared ref at %s:%d",
			got.Health, wantRef.Path, wantRef.Line)
	}
}

func TestCompose_BrokenRefsInRetiredSubtree_AreNotCounted(t *testing.T) {
	files := briefingStore()
	files[".capcom/config.yaml"] = briefingConfig + "format: 3\n"
	files[".capcom/knowledge/old-notes.md"] = "---\ntitle: Old notes\nretired: true\nrefs: [gone.go]\n---\n"
	files[".capcom/knowledge/old-notes/old-step.md"] = "---\ntitle: Old step\nrefs: [gone.go]\n---\n"
	root := newBriefingRepo(t, files)

	got := Compose(root, time.Now())

	if got.Health == nil {
		t.Fatalf("Compose = %+v; want the health section", got)
	}
	if got.Health.ProblemCount != 1 || len(got.Health.BrokenRefs) != 1 ||
		got.Health.BrokenRefs[0].Path != ".capcom/knowledge/build-notes.md" {
		t.Errorf("Health = %+v; want only the broken ref of build-notes", got.Health)
	}
}

func TestCompose_WithoutStore_FailsTheStoreAndLeavesEverySectionOut(t *testing.T) {
	root := newBriefingRepo(t, nil)

	got := Compose(root, time.Now())

	if sections := failedSections(got.Failures); !slices.Equal(sections, []Section{SectionStore}) {
		t.Errorf("failed sections = %v, want [store]", sections)
	}
	if got.Work != nil || got.LockOverview != nil || got.Health != nil || got.Elsewhere != nil {
		t.Errorf("Compose = %+v; want every section left out", got)
	}
}

func TestCompose_BrokenIndexAndLocks_FailInOrderAndKeepTheRest(t *testing.T) {
	files := briefingStore()
	files[".git/capcom/index.db"] = strings.Repeat("not a database ", 512)
	files[".git/capcom/locks"] = "a file where the locks directory belongs\n"
	root := newBriefingRepo(t, files)

	got := Compose(root, time.Now())

	if sections := failedSections(got.Failures); !slices.Equal(sections, []Section{SectionIndex, SectionLocks}) {
		t.Errorf("failed sections = %v, want [index locks]", sections)
	}
	if got.Work != nil || got.LockOverview != nil || got.Health == nil {
		t.Errorf("Compose = %+v; want Work and LockOverview left out and Health kept", got)
	}
	if len(got.Failures) > 0 && !strings.HasSuffix(got.Failures[0].Err.Error(), "; run capcom reindex") {
		t.Errorf("index failure = %v; want it to end with the reindex hint", got.Failures[0].Err)
	}
}

func TestCompose_BusyIndex_IsOneIndexFailureWithoutTheReindexHint(t *testing.T) {
	original := openIndex
	t.Cleanup(func() { openIndex = original })
	busyErr := fmt.Errorf("index.db: %w", index.ErrBusy)
	openIndex = func(*store.Store, index.Mode, ...index.Option) (*index.Index, error) { return nil, busyErr }
	root := newBriefingRepo(t, briefingStore())

	got := Compose(root, time.Now())

	if sections := failedSections(got.Failures); !slices.Equal(sections, []Section{SectionIndex}) {
		t.Fatalf("failed sections = %v (failures %v), want [index]", sections, got.Failures)
	}
	if !errors.Is(got.Failures[0].Err, index.ErrBusy) {
		t.Errorf("index failure = %v, want it to match index.ErrBusy", got.Failures[0].Err)
	}
	if message := got.Failures[0].Err.Error(); strings.Contains(message, "run capcom reindex") {
		t.Errorf("index failure = %q; want no reindex hint", message)
	}
	if got.Work != nil || got.LockOverview == nil || got.Health == nil {
		t.Errorf("Compose = %+v; want Work left out and LockOverview and Health kept", got)
	}
}

func TestCompose_InvalidOwnLockRecord_IsOneLocksFailureAndKeepsTheOverview(t *testing.T) {
	files := briefingStore()
	files[".git/capcom/locks/_main.json"] = "not json"
	root := newBriefingRepo(t, files)

	got := Compose(root, time.Now())

	if sections := failedSections(got.Failures); !slices.Equal(sections, []Section{SectionLocks}) {
		t.Fatalf("failed sections = %v (failures %v), want [locks]", sections, got.Failures)
	}
	recordPath := filepath.Join(root, ".git", "capcom", "locks", "_main.json")
	if warning := got.Failures[0].Err.Error(); !strings.HasPrefix(warning, recordPath+": invalid lock record: ") {
		t.Errorf("locks failure = %q, want it to start with %q", warning, recordPath+": invalid lock record: ")
	}
	if got.LockOverview == nil || got.LockOverview.State != lock.StateInvalid {
		t.Errorf("LockOverview = %+v; want it kept, its worktree invalid", got.LockOverview)
	}
}

func TestCompose_ReadyOrDoingFails_FailsThatSectionAndKeepsTheRest(t *testing.T) {
	cases := []struct {
		name string
		fail func(error)
		want Section
	}{
		{
			name: "ready",
			fail: func(err error) {
				readyList = func(*index.Index, config.Config, ReadyOptions) ([]ReadyItem, error) { return nil, err }
			},
			want: SectionReady,
		},
		{
			name: "doing",
			fail: func(err error) {
				listIssues = func(*index.Index, index.Filter) ([]index.Entry, error) { return nil, err }
			},
			want: SectionDoing,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			originalReady, originalList := readyList, listIssues
			t.Cleanup(func() { readyList, listIssues = originalReady, originalList })
			sourceErr := errors.New(tc.name + " exploded")
			tc.fail(sourceErr)
			root := newBriefingRepo(t, briefingStore())

			got := Compose(root, time.Now())

			if sections := failedSections(got.Failures); !slices.Equal(sections, []Section{tc.want}) {
				t.Errorf("failed sections = %v, want [%s]", sections, tc.want)
			}
			if len(got.Failures) > 0 && !errors.Is(got.Failures[0].Err, sourceErr) {
				t.Errorf("failure = %v, want the %s error", got.Failures[0].Err, tc.name)
			}
			if got.Work != nil || got.LockOverview == nil || got.Health == nil {
				t.Errorf("Compose = %+v; want Work left out and LockOverview and Health kept", got)
			}
		})
	}
}

func TestCompose_CheckFailsAndElsewhereWarns_FailInOrderAndKeepTheRest(t *testing.T) {
	original := runCheck
	t.Cleanup(func() { runCheck = original })
	checkErr := errors.New("check exploded")
	runCheck = func(*store.Store) ([]check.Problem, error) { return nil, checkErr }
	files := briefingStore()
	files[".git/refs/heads/ghost"] = strings.Repeat("0123456789", 4) + "\n"
	root := newBriefingRepo(t, files)

	got := Compose(root, time.Now())

	if sections := failedSections(got.Failures); !slices.Equal(sections, []Section{SectionCheck, SectionElsewhere}) {
		t.Fatalf("failed sections = %v (failures %v), want [check elsewhere]", sections, got.Failures)
	}
	if !errors.Is(got.Failures[0].Err, checkErr) {
		t.Errorf("check failure = %v, want the check error", got.Failures[0].Err)
	}
	if warning := got.Failures[1].Err.Error(); !strings.HasPrefix(warning, "elsewhere: list branches: ") {
		t.Errorf("Elsewhere warning = %q, want it to start with \"elsewhere: list branches: \"", warning)
	}
	if got.Health != nil || got.Work == nil || got.LockOverview == nil {
		t.Errorf("Compose = %+v; want Health left out and Work and LockOverview kept", got)
	}
}

func TestCompose_PanickingSource_IsOneInternalFailureAndNoSection(t *testing.T) {
	original := runCheck
	t.Cleanup(func() { runCheck = original })
	runCheck = func(*store.Store) ([]check.Problem, error) { panic("check exploded") }
	root := newBriefingRepo(t, briefingStore())

	got := Compose(root, time.Now())

	if len(got.Failures) != 1 || got.Failures[0].Section != SectionInternal ||
		got.Failures[0].Err.Error() != "internal error: check exploded" {
		t.Errorf("Failures = %+v; want one internal failure reading \"internal error: check exploded\"", got.Failures)
	}
	if got.Work != nil || got.LockOverview != nil || got.Health != nil || got.Elsewhere != nil {
		t.Errorf("Compose = %+v; want every section left out", got)
	}
}

func TestCompose_SourcePanicsAfterAFailure_KeepsTheFailuresBeforeIt(t *testing.T) {
	original := runCheck
	t.Cleanup(func() { runCheck = original })
	runCheck = func(*store.Store) ([]check.Problem, error) { panic("check exploded") }
	files := briefingStore()
	files[".git/capcom/locks"] = "a file where the locks directory belongs\n"
	files[".git/refs/heads/ghost"] = strings.Repeat("0123456789", 4) + "\n"
	root := newBriefingRepo(t, files)

	got := Compose(root, time.Now())

	if sections := failedSections(got.Failures); !slices.Equal(sections, []Section{SectionLocks, SectionInternal}) {
		t.Errorf("failed sections = %v (failures %v), want [locks prime]", sections, got.Failures)
	}
	if got.Work != nil || got.LockOverview != nil || got.Health != nil || got.Elsewhere != nil {
		t.Errorf("Compose = %+v; want every section left out", got)
	}
}

func TestCompose_EverySourceFails_FailsInSourceOrder(t *testing.T) {
	originalIndex, originalCheck := openIndex, runCheck
	t.Cleanup(func() { openIndex, runCheck = originalIndex, originalCheck })
	openIndex = func(*store.Store, index.Mode, ...index.Option) (*index.Index, error) {
		return nil, errors.New("index exploded")
	}
	runCheck = func(*store.Store) ([]check.Problem, error) { return nil, errors.New("check exploded") }
	files := briefingStore()
	files[".git/capcom/locks"] = "a file where the locks directory belongs\n"
	files[".git/refs/heads/ghost"] = strings.Repeat("0123456789", 4) + "\n"
	root := newBriefingRepo(t, files)

	got := Compose(root, time.Now())

	want := []Section{SectionIndex, SectionLocks, SectionCheck, SectionElsewhere}
	if sections := failedSections(got.Failures); !slices.Equal(sections, want) {
		t.Errorf("failed sections = %v (failures %v), want %v", sections, got.Failures, want)
	}
	if got.Work != nil || got.LockOverview != nil || got.Health != nil || got.Elsewhere != nil {
		t.Errorf("Compose = %+v; want every section left out", got)
	}
}

func TestCompose_ReadyListAndCheck_RunAtTheSameTime(t *testing.T) {
	originalReady, originalCheck := readyList, runCheck
	t.Cleanup(func() { readyList, runCheck = originalReady, originalCheck })
	readyStarted, checkStarted := make(chan struct{}), make(chan struct{})
	// awaitOther fails unless the other source starts within the timeout, which a sequential
	// Compose never lets it do.
	awaitOther := func(other <-chan struct{}, name string) error {
		select {
		case <-other:
			return nil
		case <-time.After(5 * time.Second):
			return fmt.Errorf("%s never started alongside", name)
		}
	}
	readyList = func(opened *index.Index, cfg config.Config, options ReadyOptions) ([]ReadyItem, error) {
		close(readyStarted)
		if err := awaitOther(checkStarted, "check"); err != nil {
			return nil, err
		}
		return originalReady(opened, cfg, options)
	}
	runCheck = func(s *store.Store) ([]check.Problem, error) {
		close(checkStarted)
		if err := awaitOther(readyStarted, "the Ready-list"); err != nil {
			return nil, err
		}
		return originalCheck(s)
	}
	root := newBriefingRepo(t, briefingStore())

	got := Compose(root, time.Now())

	if len(got.Failures) != 0 {
		t.Errorf("Failures = %v; want none, the Ready-list and check read at the same time", got.Failures)
	}
	if got.Work == nil || got.Health == nil {
		t.Errorf("Compose = %+v; want Work and Health kept", got)
	}
}

func TestCompose_IssueChangedOnAnotherBranch_ReportsItElsewhere(t *testing.T) {
	root := newBriefingRepo(t, briefingStore())
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "store")
	runGit(t, root, "switch", "-q", "-c", "feature")
	newIssue := filepath.Join(root, ".capcom", "issues", "new-idea.md")
	if err := os.WriteFile(newIssue, []byte(readyIssue("open", 2, "")), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "new idea")
	runGit(t, root, "switch", "-q", "main")

	got := Compose(root, time.Now())

	want := []elsewhere.Entry{{
		ID:     "new-idea",
		Branch: "feature",
		Change: elsewhere.Added,
		Path:   ".capcom/issues/new-idea.md",
	}}
	if len(got.Failures) != 0 || !slices.Equal(got.Elsewhere, want) {
		t.Errorf("Elsewhere = %+v, failures %v; want %+v", got.Elsewhere, got.Failures, want)
	}
}

// staleBlockGuide is an AGENTS.md whose Managed block differs from the one capcom renders.
const staleBlockGuide = "# Guide\n\n" + agents.BeginMarker + "\nAn old block.\n" + agents.EndMarker + "\n"

// writeCurrentBlock writes the current Managed block to the block file of the store at root.
func writeCurrentBlock(t *testing.T, root string) {
	t.Helper()
	opened, err := store.Open(root)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	_, err = agents.Sync(opened.WorktreeRoot, opened.Config.Agents.File, opened.KnowledgeDir(),
		agents.ShapeOf(opened), agents.ModeWrite)
	if err != nil {
		t.Fatalf("agents.Sync: %v", err)
	}
}

func TestCompose_BlockFileWithoutTheBlock_NamesItAndAnyBlockLeavesItOut(t *testing.T) {
	const customBlockFile = "docs/GUIDE.md"
	customConfig := "format: 6\n" + briefingConfig + "agents:\n  file: " + customBlockFile + "\n"
	cases := []struct {
		name  string
		files map[string]string
		setup func(t *testing.T, root string)
		want  string
	}{
		{"no AGENTS.md", nil, nil, agents.FileName},
		{"AGENTS.md without markers", map[string]string{agents.FileName: "# Guide\n"}, nil, agents.FileName},
		{"current block", nil, writeCurrentBlock, ""},
		{"stale block", map[string]string{agents.FileName: staleBlockGuide}, nil, ""},
		{
			"agents.file without the block",
			map[string]string{".capcom/config.yaml": customConfig, agents.FileName: staleBlockGuide},
			nil, customBlockFile,
		},
		{"agents.file with the block", map[string]string{".capcom/config.yaml": customConfig}, writeCurrentBlock, ""},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			files := briefingStore()
			for name, content := range testCase.files {
				files[name] = content
			}
			root := newBriefingRepo(t, files)
			if testCase.setup != nil {
				testCase.setup(t, root)
			}

			got := Compose(root, time.Now())

			if len(got.Failures) != 0 || got.AgentsFileWithoutBlock != testCase.want {
				t.Errorf("AgentsFileWithoutBlock = %q (failures %v), want %q",
					got.AgentsFileWithoutBlock, got.Failures, testCase.want)
			}
		})
	}
}

func TestCompose_BlockFileLinkedOutsideTheTree_LeavesItOut(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("symlink tests do not run on Windows or as root")
	}
	root := newBriefingRepo(t, briefingStore())
	outside := filepath.Join(t.TempDir(), agents.FileName)
	if err := os.WriteFile(outside, []byte("# Elsewhere\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, agents.FileName)); err != nil {
		t.Skipf("Symlink: %v", err)
	}

	got := Compose(root, time.Now())

	if len(got.Failures) != 0 || got.AgentsFileWithoutBlock != "" {
		t.Errorf("AgentsFileWithoutBlock = %q (failures %v), want it empty", got.AgentsFileWithoutBlock, got.Failures)
	}
}

func TestCompose_TangledMarkers_LeaveTheBlockFileOutWithoutAFailure(t *testing.T) {
	files := briefingStore()
	files[agents.FileName] = agents.EndMarker + "\n" + agents.BeginMarker + "\n"
	root := newBriefingRepo(t, files)

	got := Compose(root, time.Now())

	if len(got.Failures) != 0 || got.AgentsFileWithoutBlock != "" {
		t.Errorf("AgentsFileWithoutBlock = %q (failures %v), want it empty and no failure",
			got.AgentsFileWithoutBlock, got.Failures)
	}
	if got.Health == nil || got.Health.ProblemCount != 2 {
		t.Errorf("Health = %+v, want the broken ref and the tangled markers counted", got.Health)
	}
}

func TestCompose_WebUIReader_SetsTheURL(t *testing.T) {
	root := newBriefingRepo(t, briefingStore())
	const url = "http://127.0.0.1:43210/?t=secret-token"
	var gotStore *store.Store

	got := Compose(root, time.Now(), WithWebUI(func(s *store.Store) (string, error) {
		gotStore = s
		return url, nil
	}))

	if got.WebUI != url || len(got.Failures) != 0 || got.Work == nil {
		t.Errorf("Compose = %+v; want WebUI %q, every section and no failure", got, url)
	}
	if gotStore == nil {
		t.Errorf("reader got no store, want the one Compose opened at %s", root)
	}
}

func TestCompose_StaleWebUIRecord_SetsNothing(t *testing.T) {
	root := newBriefingRepo(t, briefingStore())

	got := Compose(root, time.Now(), WithWebUI(func(*store.Store) (string, error) { return "", nil }))

	if got.WebUI != "" || len(got.Failures) != 0 {
		t.Errorf("Compose = %+v; want no WebUI and no failure", got)
	}
}

func TestCompose_WithoutWebUIReader_SetsNothing(t *testing.T) {
	root := newBriefingRepo(t, briefingStore())

	got := Compose(root, time.Now())

	if got.WebUI != "" || len(got.Failures) != 0 {
		t.Errorf("Compose = %+v; want no WebUI and no failure", got)
	}
}

func TestCompose_WebUIReaderFails_IsOneFailureLastInSourceOrder(t *testing.T) {
	originalCheck := runCheck
	t.Cleanup(func() { runCheck = originalCheck })
	runCheck = func(*store.Store) ([]check.Problem, error) { return nil, errors.New("check exploded") }
	root := newBriefingRepo(t, briefingStore())
	readErr := errors.New("read /x/ui-web.json: is a directory")

	got := Compose(root, time.Now(), WithWebUI(func(*store.Store) (string, error) { return "", readErr }))

	want := []Section{SectionCheck, SectionWebUI}
	if sections := failedSections(got.Failures); !slices.Equal(sections, want) {
		t.Fatalf("failed sections = %v (failures %v), want %v", sections, got.Failures, want)
	}
	if got.Failures[1].Err != readErr || got.WebUI != "" || got.Work == nil || got.LockOverview == nil {
		t.Errorf("Compose = %+v; want the reader's error, no WebUI and the other sections kept", got)
	}
}

func TestCompose_WithoutStore_NeverRunsTheWebUIReader(t *testing.T) {
	root := newBriefingRepo(t, nil)
	isRun := false

	got := Compose(root, time.Now(), WithWebUI(func(*store.Store) (string, error) {
		isRun = true
		return "http://127.0.0.1:1/?t=t", nil
	}))

	if isRun || got.WebUI != "" {
		t.Errorf("reader run %v, WebUI %q; want the reader skipped on a store failure", isRun, got.WebUI)
	}
}

// briefingJoinRecord is a join record for the board at 127.0.0.1:43211 with lead as its default
// name, two messages unread for lead when it was last seen.
const briefingJoinRecord = `{"address":"http://127.0.0.1:43211/?t=join-token","name":"lead",` +
	`"names":{"lead":{"cursor":3,"unread":2,"seen":"2026-12-19T10:00:00Z"},` +
	`"peer":{"cursor":1,"unread":7}}}`

func TestCompose_HostedAndJoinRecords_SetTheBoard(t *testing.T) {
	self, isFound := proc.Lookup(os.Getpid())
	if !isFound {
		t.Skip("proc.Lookup cannot read processes on " + runtime.GOOS)
	}
	files := briefingStore()
	files[".git/capcom/board.json"] = fmt.Sprintf(
		`{"pid":%d,"started":%q,"addr":"127.0.0.1:43210","token":"host-token"}`, self.PID, self.Started)
	files[".git/capcom/board-join.json"] = briefingJoinRecord
	root := newBriefingRepo(t, files)

	got := Compose(root, time.Now())

	if len(got.Failures) != 0 || got.Board == nil {
		t.Fatalf("Compose = %+v; want the board and no failure", got)
	}
	if want := "http://127.0.0.1:43210/?t=host-token"; got.Board.Hosting != want {
		t.Errorf("Hosting = %q, want %q", got.Board.Hosting, want)
	}
	wantJoin := BoardJoin{Name: "lead", Unread: 2, Seen: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	if joined := got.Board.Joined; joined == nil || joined.Name != wantJoin.Name ||
		joined.Unread != wantJoin.Unread || !joined.Seen.Equal(wantJoin.Seen) {
		t.Errorf("Joined = %+v, want %+v", got.Board.Joined, wantJoin)
	}
}

func TestCompose_NoBoardRecords_LeavesTheBoardOut(t *testing.T) {
	root := newBriefingRepo(t, briefingStore())

	got := Compose(root, time.Now())

	if got.Board != nil || len(got.Failures) != 0 {
		t.Errorf("Board = %+v, failures %v; want no board and no failure", got.Board, got.Failures)
	}
}

func TestCompose_CorruptJoinRecord_IsOneBoardFailureAndKeepsTheRest(t *testing.T) {
	files := briefingStore()
	files[".git/capcom/board-join.json"] = "{not json\n"
	root := newBriefingRepo(t, files)

	got := Compose(root, time.Now())

	if sections := failedSections(got.Failures); !slices.Equal(sections, []Section{SectionBoard}) {
		t.Fatalf("failed sections = %v (failures %v), want [board]", sections, got.Failures)
	}
	if !strings.Contains(got.Failures[0].Err.Error(), "board-join.json") {
		t.Errorf("failure %q, want it to name board-join.json", got.Failures[0].Err)
	}
	if got.Board != nil || got.Work == nil || got.LockOverview == nil || got.Health == nil {
		t.Errorf("Compose = %+v; want no board and every other section", got)
	}
}
