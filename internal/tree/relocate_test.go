package tree_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/airiclenz/capcom/internal/tree"
)

// mustLoadRoots loads the tree stored across roots, failing the test on any error.
func mustLoadRoots(t *testing.T, roots ...string) *tree.Tree {
	t.Helper()
	loaded, err := tree.Load(roots, "issue", nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return loaded
}

// relocateNode plans and applies the relocation of id to root in the tree stored across the open
// and the closed root, failing the test on any error or warning.
func relocateNode(t *testing.T, openRoot string, closedRoot string, id string, root string) *tree.Relocation {
	t.Helper()
	relocation, err := mustLoadRoots(t, openRoot, closedRoot).PlanRelocate(id, root)
	if err != nil {
		t.Fatalf("PlanRelocate(%s): %v", id, err)
	}
	warnings, err := relocation.Apply()
	if err != nil || len(warnings) > 0 {
		t.Fatalf("Apply(%s) = %v, %v", id, warnings, err)
	}
	return relocation
}

func TestPlanRelocate_NestedNodeToClosedRootAndBack_MirrorsItsPathAndRemovesEmptiedDirs(t *testing.T) {
	openRoot, closedRoot := twoRoots(t)
	base := filepath.Dir(openRoot)
	writeNodes(t, openRoot, "epic.md", "epic/story.md", "epic/story/task.md")

	closing := relocateNode(t, openRoot, closedRoot, "task", closedRoot)

	if want := filepath.Join(closedRoot, "epic", "story", "task.md"); closing.NewPath != want {
		t.Errorf("NewPath = %s, want %s", closing.NewPath, want)
	}
	wantClosed := map[string]string{
		"issues/":                          "",
		"issues/epic.md":                   "x\n",
		"issues/epic/":                     "",
		"issues/epic/story.md":             "x\n",
		"issues-closed/":                   "",
		"issues-closed/epic/":              "",
		"issues-closed/epic/story/":        "",
		"issues-closed/epic/story/task.md": "x\n",
	}
	if got := snapshotDir(t, base); !reflect.DeepEqual(got, wantClosed) {
		t.Errorf("after closing:\n%v\nwant\n%v", got, wantClosed)
	}
	if node, isFound := mustLoadRoots(t, openRoot, closedRoot).Lookup("task"); !isFound || node.ParentID != "story" {
		t.Errorf("task: found = %t parent = %q, want story", isFound, node.ParentID)
	}

	relocateNode(t, openRoot, closedRoot, "task", openRoot)

	wantReopened := map[string]string{
		"issues/":                   "",
		"issues/epic.md":            "x\n",
		"issues/epic/":              "",
		"issues/epic/story.md":      "x\n",
		"issues/epic/story/":        "",
		"issues/epic/story/task.md": "x\n",
		"issues-closed/":            "",
	}
	if got := snapshotDir(t, base); !reflect.DeepEqual(got, wantReopened) {
		t.Errorf("after reopening:\n%v\nwant\n%v", got, wantReopened)
	}
}

func TestPlanRelocate_LastTopLevelNode_KeepsBothRootDirectories(t *testing.T) {
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, closedRoot, "lone-node.md")
	if err := os.Mkdir(openRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	relocateNode(t, openRoot, closedRoot, "lone-node", openRoot)
	relocateNode(t, openRoot, closedRoot, "lone-node", closedRoot)

	want := map[string]string{"issues/": "", "issues-closed/": "", "issues-closed/lone-node.md": "x\n"}
	if got := snapshotDir(t, filepath.Dir(openRoot)); !reflect.DeepEqual(got, want) {
		t.Errorf("tree = %v, want %v", got, want)
	}
}

func TestPlanRelocate_ChildInTheOtherRoot_StaysWhereItIs(t *testing.T) {
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "parent-node.md", "parent-node/open-child.md")

	relocateNode(t, openRoot, closedRoot, "parent-node", closedRoot)

	want := map[string]string{
		"issues/":                          "",
		"issues/parent-node/":              "",
		"issues/parent-node/open-child.md": "x\n",
		"issues-closed/":                   "",
		"issues-closed/parent-node.md":     "x\n",
	}
	if got := snapshotDir(t, filepath.Dir(openRoot)); !reflect.DeepEqual(got, want) {
		t.Errorf("tree = %v, want %v", got, want)
	}
	node, isFound := mustLoadRoots(t, openRoot, closedRoot).Lookup("open-child")
	if !isFound || node.ParentID != "parent-node" {
		t.Errorf("open-child: found = %t parent = %q, want parent-node", isFound, node.ParentID)
	}
}

func TestRelocationApply_MoveFails_TakesBackTheDirectoriesItMade(t *testing.T) {
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "epic.md", "epic/story.md", "epic/story/task.md")
	before := snapshotDir(t, filepath.Dir(openRoot))
	relocation, err := mustLoadRoots(t, openRoot, closedRoot).PlanRelocate("task", closedRoot)
	if err != nil {
		t.Fatalf("PlanRelocate: %v", err)
	}
	tree.SetLink(t, func(string, string) error { return fs.ErrExist })

	_, err = relocation.Apply()

	if !errors.Is(err, tree.ErrMoveTarget) {
		t.Fatalf("Apply = %v, want tree.ErrMoveTarget", err)
	}
	if got := snapshotDir(t, filepath.Dir(openRoot)); !reflect.DeepEqual(got, before) {
		t.Errorf("tree = %v, want it unchanged: %v", got, before)
	}
}

func TestRelocationApply_ParentRemovedBeforeApply_FailsCreatingNoDirectory(t *testing.T) {
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "epic.md", "epic/task.md")
	relocation, err := mustLoadRoots(t, openRoot, closedRoot).PlanRelocate("task", closedRoot)
	if err != nil {
		t.Fatalf("PlanRelocate: %v", err)
	}
	if err := os.Remove(filepath.Join(openRoot, "epic.md")); err != nil {
		t.Fatal(err)
	}
	before := snapshotDir(t, filepath.Dir(openRoot))

	_, err = relocation.Apply()

	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Apply = %v, want fs.ErrNotExist for the removed parent", err)
	}
	if got := snapshotDir(t, filepath.Dir(openRoot)); !reflect.DeepEqual(got, before) {
		t.Errorf("tree = %v, want it unchanged: %v", got, before)
	}
}

func TestPlanRelocate_IntoItsOwnRoot_PlansNothing(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "open-node.md")

	relocation, err := mustLoadRoots(t, openRoot, closedRoot).PlanRelocate("open-node", openRoot)

	if err != nil || relocation.NewPath != relocation.Node.Path {
		t.Fatalf("PlanRelocate = %+v, %v; want NewPath = Node.Path", relocation, err)
	}
	if warnings, err := relocation.Apply(); err != nil || len(warnings) > 0 {
		t.Errorf("Apply = %v, %v", warnings, err)
	}
}

func TestPlanRelocate_UnknownNodeOrRoot_Refused(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "open-node.md")
	loaded := mustLoadRoots(t, openRoot, closedRoot)

	if _, err := loaded.PlanRelocate("missing-node", closedRoot); !errors.Is(err, tree.ErrNotFound) {
		t.Errorf("unknown node: err = %v, want tree.ErrNotFound", err)
	}
	elsewhere := filepath.Join(filepath.Dir(openRoot), "elsewhere")
	if _, err := loaded.PlanRelocate("open-node", elsewhere); err == nil {
		t.Errorf("unknown root: err = nil, want a refusal naming %s", elsewhere)
	}
}

func TestPathIn_BelowAParentInTheOtherRoot_IsTheMirroredPath(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "epic.md")
	writeNodes(t, closedRoot, "epic/done-story.md")
	loaded := mustLoadRoots(t, openRoot, closedRoot)
	cases := []struct {
		name     string
		root     string
		parentID string
		want     string
	}{
		{"open root, open parent", openRoot, "epic", filepath.Join(openRoot, "epic", "new-node.md")},
		{"closed root, open parent", closedRoot, "epic", filepath.Join(closedRoot, "epic", "new-node.md")},
		{"open root, closed parent", openRoot, "done-story", filepath.Join(openRoot, "epic", "done-story", "new-node.md")},
		{"closed root, top level", closedRoot, "", filepath.Join(closedRoot, "new-node.md")},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := loaded.PathIn(testCase.root, "new-node", testCase.parentID)

			if err != nil || got != testCase.want {
				t.Errorf("PathIn = %s, %v; want %s", got, err, testCase.want)
			}
		})
	}
}
