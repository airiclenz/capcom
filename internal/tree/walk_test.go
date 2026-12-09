package tree_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/airiclenz/capcom/internal/tree"
)

// twoRoots returns the paths of an open and a closed root in a fresh directory, neither created.
func twoRoots(t *testing.T) (openRoot string, closedRoot string) {
	t.Helper()
	base := t.TempDir()
	return filepath.Join(base, "issues"), filepath.Join(base, "issues-closed")
}

// problemPaths returns the Path of every problem that wraps target, in order.
func problemPaths(problems tree.Errors, target error) []string {
	var paths []string
	for _, problem := range problems {
		if errors.Is(problem, target) {
			paths = append(paths, problem.Path)
		}
	}
	return paths
}

func TestWalk_TwoRoots_ClosedChildUnderAnOpenParent_IsItsChild(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "login-flow.md")
	writeNodes(t, closedRoot, "login-flow/fix-token.md")

	nodes, problems, err := tree.Walk([]string{openRoot, closedRoot})

	if err != nil || problems != nil {
		t.Fatalf("Walk = %v, %v; want no problems", problems, err)
	}
	want := []tree.Node{
		{ID: "login-flow", Path: filepath.Join(openRoot, "login-flow.md")},
		{
			ID:       "fix-token",
			Path:     filepath.Join(closedRoot, "login-flow", "fix-token.md"),
			ParentID: "login-flow",
		},
	}
	if !reflect.DeepEqual(nodes, want) {
		t.Errorf("Walk nodes = %v\nwant %v", nodes, want)
	}
}

func TestLoad_TwoRoots_ClosedChildUnderAnOpenParent_IsAChildOfIt(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "login-flow.md", "login-flow/add-form.md")
	writeNodes(t, closedRoot, "login-flow/fix-token.md")

	loaded, err := tree.Load([]string{openRoot, closedRoot}, "issue", nil)

	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	got, want := ids(loaded.ChildrenOf("login-flow")), []string{"add-form", "fix-token"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ChildrenOf(login-flow) = %v, want %v", got, want)
	}
}

func TestWalk_TwoRoots_OrphanDirectoryInBoth_IsAProblemInEach(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "keep-me.md", "lost-dir/open-child.md")
	writeNodes(t, closedRoot, "lost-dir/closed-child.md")

	nodes, problems, err := tree.Walk([]string{openRoot, closedRoot})

	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if got, want := ids(nodes), []string{"keep-me"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Walk ids = %v, want %v", got, want)
	}
	want := []string{filepath.Join(openRoot, "lost-dir"), filepath.Join(closedRoot, "lost-dir")}
	got := problemPaths(problems, tree.ErrOrphanDirectory)
	if !reflect.DeepEqual(got, want) || len(problems) != len(want) {
		t.Errorf("Walk problems = %v, want an orphan directory at %v", problems, want)
	}
}

func TestClaimant_TwoRoots_FindsAnOrphanFileInEitherRoot(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "lost-dir/open-child.md")
	writeNodes(t, closedRoot, "lost-dir/closed-child.md")
	loaded, err := tree.Load([]string{openRoot, closedRoot}, "issue", nil)
	var problems tree.Errors
	if !errors.As(err, &problems) {
		t.Fatalf("Load = %v, want the orphan directories as problems", err)
	}

	for _, testCase := range []struct {
		name string
		path string
	}{
		{name: "open-child", path: filepath.Join(openRoot, "lost-dir", "open-child.md")},
		{name: "closed-child", path: filepath.Join(closedRoot, "lost-dir", "closed-child.md")},
	} {
		claim, isFound, err := loaded.Claimant(testCase.name, "", nil)
		if err != nil || !isFound || claim.Path != testCase.path || claim.Kind != tree.OrphanClaim {
			t.Errorf("Claimant(%s) = %+v, %v, %v; want the orphan file %s",
				testCase.name, claim, isFound, err, testCase.path)
		}
	}
}

func TestLoad_TwoRoots_SameIDInBoth_IsADuplicateNamingBothFiles(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "login-flow.md")
	writeNodes(t, closedRoot, "login-flow.md")

	loaded, err := tree.Load([]string{openRoot, closedRoot}, "issue", nil)

	var problems tree.Errors
	if !errors.As(err, &problems) || len(problems) != 1 || !errors.Is(problems[0], tree.ErrDuplicate) {
		t.Fatalf("Load = %v, want one duplicate id", err)
	}
	got := []string{problems[0].Path, problems[0].Other}
	files := []string{filepath.Join(openRoot, "login-flow.md"), filepath.Join(closedRoot, "login-flow.md")}
	if !reflect.DeepEqual(got, files) && !reflect.DeepEqual(got, []string{files[1], files[0]}) {
		t.Errorf("duplicate names %v, want both %v", got, files)
	}
	if nodes := loaded.Nodes(); len(nodes) != 0 {
		t.Errorf("Nodes = %v, want none: both files are left out", nodes)
	}
}

func TestWalk_TwoRoots_MissingRoot_WalksAsEmpty(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "login-flow.md", "login-flow/add-form.md", "orphan-dir/lost.md")

	oneNodes, oneProblems, oneErr := tree.Walk([]string{openRoot})
	nodes, problems, err := tree.Walk([]string{openRoot, closedRoot})

	if err != nil || oneErr != nil {
		t.Fatalf("Walk = %v, one root %v; want no error", err, oneErr)
	}
	if !reflect.DeepEqual(nodes, oneNodes) || !reflect.DeepEqual(problems, oneProblems) {
		t.Errorf("Walk = %v, %v\nwant the one root's %v, %v", nodes, problems, oneNodes, oneProblems)
	}
}

func TestWalk_TwoRoots_EveryRootMissing_WalksEmpty(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)

	nodes, problems, err := tree.Walk([]string{openRoot, closedRoot})

	if nodes != nil || problems != nil || err != nil {
		t.Errorf("Walk = %v, %v, %v; want nothing", nodes, problems, err)
	}
}

func TestLoad_TwoRoots_RepeatedIDChildrenDirInTheOtherRoot_IsLeftOut(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "twice.md", "parent.md", "parent/twice.md")
	writeNodes(t, closedRoot, "twice/closed-child.md")

	loaded, err := tree.Load([]string{openRoot, closedRoot}, "issue", nil)

	var problems tree.Errors
	if !errors.As(err, &problems) {
		t.Fatalf("Load = %v, want the repeated id as problems", err)
	}
	if got, want := ids(loaded.Nodes()), []string{"parent"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Nodes = %v, want %v", got, want)
	}
	wantDirs := []string{filepath.Join(closedRoot, "twice")}
	if got := problemPaths(problems, tree.ErrOrphanDirectory); !reflect.DeepEqual(got, wantDirs) {
		t.Errorf("directory problems at %v, want %v", got, wantDirs)
	}
	wantLeftOut := []string{"closed-child", "twice", "twice"}
	if got := ids(loaded.LeftOut()); !reflect.DeepEqual(got, wantLeftOut) {
		t.Errorf("LeftOut = %v, want %v", got, wantLeftOut)
	}
}

func TestPathFor_TwoRoots_TopLevel_LandsInTheFirstRoot(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, closedRoot, "done-issue.md")
	loaded, err := tree.Load([]string{openRoot, closedRoot}, "issue", nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	got, err := loaded.PathFor("new-issue", "")

	if want := filepath.Join(openRoot, "new-issue.md"); err != nil || got != want {
		t.Errorf("PathFor = %q, %v; want %q", got, err, want)
	}
	if got, want := loaded.Roots(), []string{openRoot, closedRoot}; !reflect.DeepEqual(got, want) {
		t.Errorf("Roots = %v, want %v", got, want)
	}
}
