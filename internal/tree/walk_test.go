package tree_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/airiclenz/capcom/internal/nodefile"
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

func TestLoad_TwoRoots_FileGoneFromTheOldRootBeforeItsRead_IsFoundInTheNewRoot(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "login-flow.md")
	if err := os.MkdirAll(closedRoot, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	oldPath := filepath.Join(openRoot, "login-flow.md")
	newPath := filepath.Join(closedRoot, "login-flow.md")
	// Moves the file to the closed root after the walk listed that root empty, and before the
	// open root's copy is read, as a close does: only a second walk finds it.
	movingRead := func(path string) ([]string, error) {
		if path == oldPath {
			if err := os.WriteFile(newPath, []byte("moved\n"), 0o644); err != nil {
				return nil, err
			}
			if err := os.Remove(path); err != nil {
				return nil, err
			}
		}
		_, err := os.ReadFile(path)
		return nil, err
	}

	loaded, err := tree.Load([]string{openRoot, closedRoot}, "issue", movingRead)

	if err != nil {
		t.Fatalf("Load = %v, want the file found where it went", err)
	}
	if node, err := loaded.Resolve("login-flow"); err != nil || node.Path != newPath {
		t.Errorf("Resolve(login-flow) = %+v, %v; want the node at %s", node, err, newPath)
	}
}

func TestWalk_TwoRoots_OneFileLinkedIntoBoth_IsListedOnceAndNoDuplicate(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "login-flow.md")
	oldPath := filepath.Join(openRoot, "login-flow.md")
	if err := os.MkdirAll(closedRoot, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	// A move between roots links the file at its new path before it removes the old one.
	if err := os.Link(oldPath, filepath.Join(closedRoot, "login-flow.md")); err != nil {
		t.Skipf("no hard links here: %v", err)
	}

	nodes, problems, walkErr := tree.Walk([]string{openRoot, closedRoot})
	loaded, loadErr := tree.Load([]string{openRoot, closedRoot}, "issue", nil)

	if walkErr != nil || problems != nil || len(nodes) != 1 || nodes[0].Path != oldPath {
		t.Errorf("Walk = %v, %v, %v; want the one node at %s", nodes, problems, walkErr, oldPath)
	}
	if loadErr != nil {
		t.Fatalf("Load = %v, want no duplicate id", loadErr)
	}
	if node, err := loaded.Resolve("login-flow"); err != nil || node.Path != oldPath {
		t.Errorf("Resolve(login-flow) = %+v, %v; want the node at %s", node, err, oldPath)
	}
}

func TestWalkLinked_TwoRoots_OneFileLinkedIntoBoth_ReturnsTheSecondName(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "login-flow.md", "search.md")
	oldPath := filepath.Join(openRoot, "login-flow.md")
	newPath := filepath.Join(closedRoot, "login-flow.md")
	if err := os.MkdirAll(closedRoot, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	// A move between roots links the file at its new path before it removes the old one.
	if err := os.Link(oldPath, newPath); err != nil {
		t.Skipf("no hard links here: %v", err)
	}

	nodes, linked, problems, err := tree.WalkLinked([]string{openRoot, closedRoot})

	if err != nil || problems != nil || len(nodes) != 2 {
		t.Fatalf("WalkLinked = %v, %v, %v; want the two nodes and no problem", nodes, problems, err)
	}
	if len(linked) != 1 || linked[0].Node.Path != newPath || linked[0].Node.ID != "login-flow" ||
		linked[0].Of != oldPath {
		t.Errorf("linked copies = %+v, want %s, a second name of %s", linked, newPath, oldPath)
	}
}

func TestLoad_TwoRoots_FileMovedBetweenTheWalkAndItsRead_IsFoundWhereItWent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		isLinked bool
	}{
		{"the walk listed the old name alone", false},
		{"the walk listed both names of the one file", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			openRoot, closedRoot := twoRoots(t)
			writeNodes(t, openRoot, "login-flow.md")
			oldPath := filepath.Join(openRoot, "login-flow.md")
			newPath := filepath.Join(closedRoot, "login-flow.md")
			if err := os.MkdirAll(closedRoot, 0o755); err != nil {
				t.Fatalf("MkdirAll: %v", err)
			}
			if test.isLinked {
				if err := os.Link(oldPath, newPath); err != nil {
					t.Skipf("no hard links here: %v", err)
				}
			}
			// The move ends right before the first read of the old name: the link, then the removal.
			moveOnRead := func(path string) ([]string, error) {
				if path == oldPath {
					if !test.isLinked {
						if err := os.Link(oldPath, newPath); err != nil {
							return nil, err
						}
					}
					if err := os.Remove(oldPath); err != nil {
						return nil, err
					}
				}
				_, err := os.ReadFile(path)
				return nil, err
			}

			loaded, err := tree.Load([]string{openRoot, closedRoot}, "issue", moveOnRead)

			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if node, err := loaded.Resolve("login-flow"); err != nil || node.Path != newPath {
				t.Errorf("Resolve(login-flow) = %+v, %v; want the node at %s", node, err, newPath)
			}
		})
	}
}

// sharedIDFS is the disk, except that an Lstat of alias answers with the Lstat of target, as a
// file system that gives no file a unique id makes two files look like one.
type sharedIDFS struct {
	nodefile.Disk
	alias  string
	target string
}

// Lstat returns os.Lstat of path, or of f.target when path is f.alias.
func (f sharedIDFS) Lstat(path string) (fs.FileInfo, error) {
	if path == f.alias {
		path = f.target
	}
	return os.Lstat(path)
}

func TestLoad_TwoRoots_SameFileByLstat_IsOneNodeOnlyWhenTheBytesMatch(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		closed       string
		wantProblems int
	}{
		{"the same bytes: one file under two names", "x\n", 0},
		{"other bytes: two files", "y\n", 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			openRoot, closedRoot := twoRoots(t)
			writeNodes(t, openRoot, "login-flow.md")
			writeNodes(t, closedRoot, "login-flow.md")
			closedPath := filepath.Join(closedRoot, "login-flow.md")
			if err := os.WriteFile(closedPath, []byte(test.closed), 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			fsys := sharedIDFS{alias: closedPath, target: filepath.Join(openRoot, "login-flow.md")}

			_, err := tree.LoadContentFS(fsys, []string{openRoot, closedRoot}, "issue", nil)

			var problems tree.Errors
			errors.As(err, &problems)
			if len(problems) != test.wantProblems || (err != nil && problems == nil) {
				t.Errorf("LoadContentFS = %v, want %d duplicate id problems", err, test.wantProblems)
			}
		})
	}
}

func TestWalk_TwoRoots_ReopenBetweenTheRootListings_StartsOverAndFindsIt(t *testing.T) {
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, closedRoot, "login-flow.md")
	writeNodes(t, openRoot, "other.md")
	isMoved := false
	// The reopen lands after the open root is listed and before the closed root is.
	tree.SetReadDir(t, func(path string) ([]fs.DirEntry, error) {
		if path == closedRoot && !isMoved {
			isMoved = true
			if err := os.Rename(filepath.Join(closedRoot, "login-flow.md"), filepath.Join(openRoot, "login-flow.md")); err != nil {
				return nil, err
			}
		}
		return os.ReadDir(path)
	})

	nodes, problems, err := tree.Walk([]string{openRoot, closedRoot})

	if err != nil || problems != nil {
		t.Fatalf("Walk = %v, %v; want no failure and no problem", problems, err)
	}
	if got, want := ids(nodes), []string{"login-flow", "other"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Walk ids = %v, want %v: the reopened issue found in the open root", got, want)
	}
}

// reopenCreatingDirCases are reopens that create the directory of the moved file in the open
// root, at one level and at two: the closed tree's files and the reopened child's relative path.
var reopenCreatingDirCases = []struct {
	name   string
	closed []string
	child  string
}{
	{name: "one new level", closed: []string{"parent.md", "parent/child.md"}, child: "parent/child.md"},
	{
		name:   "two new levels",
		closed: []string{"grand.md", "grand/parent.md", "grand/parent/child.md"},
		child:  "grand/parent/child.md",
	},
}

// reopenOnChildDirListing writes the open root's other.md and the closed tree, and swaps the
// walk's listing so that the first listing of the closed root's copy of child's directory first
// moves child to the open root, creating the directories it needs there, as a reopen does.
func reopenOnChildDirListing(t *testing.T, openRoot string, closedRoot string, closed []string, child string) {
	t.Helper()
	writeNodes(t, openRoot, "other.md")
	writeNodes(t, closedRoot, closed...)
	closedPath := filepath.Join(closedRoot, filepath.FromSlash(child))
	openPath := filepath.Join(openRoot, filepath.FromSlash(child))
	isMoved := false
	tree.SetReadDir(t, func(path string) ([]fs.DirEntry, error) {
		if path == filepath.Dir(closedPath) && !isMoved {
			isMoved = true
			if err := os.MkdirAll(filepath.Dir(openPath), 0o755); err != nil {
				return nil, err
			}
			if err := os.Rename(closedPath, openPath); err != nil {
				return nil, err
			}
		}
		return os.ReadDir(path)
	})
}

func TestWalk_TwoRoots_ReopenCreatesTheDirectoryInTheOpenRoot_StartsOverAndFindsIt(t *testing.T) {
	for _, test := range reopenCreatingDirCases {
		t.Run(test.name, func(t *testing.T) {
			openRoot, closedRoot := twoRoots(t)
			reopenOnChildDirListing(t, openRoot, closedRoot, test.closed, test.child)

			nodes, problems, err := tree.Walk([]string{openRoot, closedRoot})

			if err != nil || problems != nil {
				t.Fatalf("Walk = %v, %v; want no failure and no problem", problems, err)
			}
			want := filepath.Join(openRoot, filepath.FromSlash(test.child))
			index := slices.IndexFunc(nodes, func(node tree.Node) bool { return node.ID == "child" })
			if index < 0 || nodes[index].Path != want || nodes[index].ParentID != "parent" {
				t.Errorf("Walk nodes = %v, want child of parent at %s", nodes, want)
			}
			if got := len(nodes); got != len(test.closed)+1 {
				t.Errorf("Walk found %d nodes, want %d: %v", got, len(test.closed)+1, nodes)
			}
		})
	}
}

func TestLoad_TwoRoots_ReopenCreatesTheDirectoryInTheOpenRoot_StartsOverAndFindsIt(t *testing.T) {
	for _, test := range reopenCreatingDirCases {
		t.Run(test.name, func(t *testing.T) {
			openRoot, closedRoot := twoRoots(t)
			reopenOnChildDirListing(t, openRoot, closedRoot, test.closed, test.child)

			loaded, err := tree.Load([]string{openRoot, closedRoot}, "issue", nil)

			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			node, err := loaded.Resolve("child")
			if want := filepath.Join(openRoot, filepath.FromSlash(test.child)); err != nil || node.Path != want {
				t.Errorf("Resolve(child) = %+v, %v; want the node at %s", node, err, want)
			}
		})
	}
}

func TestWalk_TwoRoots_NonDirectoryOfTheNameInTheOpenRoot_WalksTheClosedDirectory(t *testing.T) {
	tests := []struct {
		name string
		// write makes the open root's entry named parent, which is not a directory.
		write func(t *testing.T, openRoot string, closedRoot string)
		// wantProblems are the paths of the problems the entry gives, relative to the open root.
		wantProblems []string
	}{
		{
			name:  "file without .md",
			write: func(t *testing.T, openRoot string, _ string) { writeNodes(t, openRoot, "parent") },
		},
		{
			name: "symlink to the closed directory",
			write: func(t *testing.T, openRoot string, closedRoot string) {
				makeSymlink(t, filepath.Join(closedRoot, "parent"), filepath.Join(openRoot, "parent"))
			},
			wantProblems: []string{"parent"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			openRoot, closedRoot := twoRoots(t)
			writeNodes(t, closedRoot, "parent.md", "parent/child.md")
			if err := os.MkdirAll(openRoot, 0o755); err != nil {
				t.Fatalf("MkdirAll: %v", err)
			}
			test.write(t, openRoot, closedRoot)

			nodes, problems, err := tree.Walk([]string{openRoot, closedRoot})

			if err != nil {
				t.Fatalf("Walk: %v", err)
			}
			want := []tree.Node{
				{ID: "parent", Path: filepath.Join(closedRoot, "parent.md")},
				{ID: "child", Path: filepath.Join(closedRoot, "parent", "child.md"), ParentID: "parent"},
			}
			if !reflect.DeepEqual(nodes, want) {
				t.Errorf("Walk nodes = %v\nwant %v", nodes, want)
			}
			var wantProblems []string
			for _, relative := range test.wantProblems {
				wantProblems = append(wantProblems, filepath.Join(openRoot, relative))
			}
			got := problemPaths(problems, tree.ErrNotRegular)
			if !reflect.DeepEqual(got, wantProblems) || len(problems) != len(wantProblems) {
				t.Errorf("Walk problems = %v, want one not regular at each of %v", problems, wantProblems)
			}
		})
	}
}

func TestWalk_TwoRoots_OrphanDirectoryInTheClosedRootOnly_IsOneProblemAtItsClosedPath(t *testing.T) {
	t.Parallel()
	openRoot, closedRoot := twoRoots(t)
	writeNodes(t, openRoot, "keep-me.md")
	writeNodes(t, closedRoot, "lost-dir/closed-child.md")

	nodes, problems, err := tree.Walk([]string{openRoot, closedRoot})

	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if got, want := ids(nodes), []string{"keep-me"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Walk ids = %v, want %v", got, want)
	}
	want := []string{filepath.Join(closedRoot, "lost-dir")}
	got := problemPaths(problems, tree.ErrOrphanDirectory)
	if !reflect.DeepEqual(got, want) || len(problems) != len(want) {
		t.Errorf("Walk problems = %v, want an orphan directory at %v only", problems, want)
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

// TestWalk_StatWorkers_OneOrEight_WalkTheSame sets the walk's pool size through SetWalkWorkers, so
// it never runs in parallel.
func TestWalk_StatWorkers_OneOrEight_WalkTheSame(t *testing.T) {
	root := t.TempDir()
	writeNodes(t, root,
		"alpha.md", "alpha/child.md", "alpha/child/grandchild.md",
		"beta.md", "beta/alpha.md",
		"gamma.md", "delta.md",
		"orphan/lost.md",
	)
	big := make([]byte, nodefile.MaxNodeFileSize+1)
	if err := os.WriteFile(filepath.Join(root, "big.md"), big, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	makeFIFO(t, filepath.Join(root, "pipe.md"))

	tree.SetWalkWorkers(t, 1)
	oneNodes, oneProblems, oneErr := tree.Walk([]string{root})
	tree.SetWalkWorkers(t, 8)
	nodes, problems, err := tree.Walk([]string{root})

	if err != nil || oneErr != nil {
		t.Fatalf("Walk = %v, one worker %v; want no error", err, oneErr)
	}
	if len(oneNodes) != 7 || len(oneProblems) != 3 {
		t.Fatalf("Walk with one worker = %v, %v; want 7 nodes and 3 problems", oneNodes, oneProblems)
	}
	if !reflect.DeepEqual(nodes, oneNodes) || !reflect.DeepEqual(problems, oneProblems) {
		t.Errorf("Walk with eight workers = %v, %v\nwant one worker's %v, %v", nodes, problems, oneNodes, oneProblems)
	}
}
