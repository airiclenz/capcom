package nodestore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/knowledge"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// newIssueID is the id the Create tests give a new issue.
const newIssueID = "parser-fix"

// buildIssue returns a build function for Create giving the canonical issue without its Aliases,
// as status sets it.
func buildIssue(t *testing.T, status string) func() (issue.Issue, error) {
	t.Helper()
	node, err := issue.Parse("node.md", []byte(canonicalIssue))
	if err != nil {
		t.Fatal(err)
	}
	node.Aliases = nil
	node.Status = status
	return func() (issue.Issue, error) { return node, nil }
}

// nodeFiles returns every file below dir, relative to it; none when dir does not exist.
func nodeFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return fs.SkipAll
		}
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(dir, path)
		files = append(files, relative)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestCreate_FreeIDAtTheTop_WritesTheNode(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeNodeFile(t, s.IssuesDir(), "other-node.md", canonicalIssue)

	written, problems, err := Issues(s, nil).Create(newIssueID, "", buildIssue(t, "open"))

	if err != nil || len(problems) != 0 {
		t.Fatalf("Create = %v, %v; want no failure and no problems", problems, err)
	}
	data, err := os.ReadFile(filepath.Join(s.IssuesDir(), newIssueID+".md"))
	if err != nil {
		t.Fatal(err)
	}
	want := Written{ID: newIssueID, Path: ".capcom/issues/parser-fix.md", ETag: nodefile.ETag(data)}
	if written != want {
		t.Errorf("Written = %+v, want %+v", written, want)
	}
	if strings.Contains(string(data), "aliases:") || !strings.Contains(string(data), "title: Fix the parser") {
		t.Errorf("file =\n%s\nwant the built issue", data)
	}
}

func TestCreate_FilePlantedAfterTheClaimCheck_FailsAsTakenAndKeepsIt(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	planted := "planted by another session\n"
	build := buildIssue(t, "open")
	plantingBuild := func() (issue.Issue, error) {
		writeNodeFile(t, s.IssuesDir(), newIssueID+".md", planted)
		return build()
	}

	_, _, err := Issues(s, nil).Create(newIssueID, "", plantingBuild)

	assertExists(".capcom/issues/parser-fix.md", newIssueID, "already taken by issue parser-fix")(t, err)
	data, readErr := os.ReadFile(filepath.Join(s.IssuesDir(), newIssueID+".md"))
	if readErr != nil || string(data) != planted {
		t.Errorf("planted file = %q, %v; want it unchanged", data, readErr)
	}
	if files := nodeFiles(t, s.IssuesDir()); len(files) != 1 {
		t.Errorf("issues dir holds %v, want only the planted file", files)
	}
}

// removingReadFS is the disk, except that it removes the file at path right before its read
// number removeAt, counting from 1 in reads, as another session moving the file away would.
type removingReadFS struct {
	nodefile.Disk
	path     string
	removeAt int
	reads    *int
}

// ReadRegularFile reads path from the disk, first removing it when it is f.path at read f.removeAt.
func (f removingReadFS) ReadRegularFile(path string) ([]byte, error) {
	if path == f.path {
		*f.reads++
		if *f.reads == f.removeAt {
			if err := os.Remove(path); err != nil {
				return nil, err
			}
		}
	}
	return nodefile.ReadRegularFile(path)
}

func TestCreate_NodeFileGoneBeforeARead_WritesTheNode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		removeAt int
	}{
		{"gone before the Tree load reads it", 1},
		{"gone before the claim reads it again", 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			gone := writeNodeFile(t, s.IssuesDir(), "other-node.md", canonicalIssue)
			reads := 0
			issues := Issues(s, nil).WithFS(removingReadFS{path: gone, removeAt: test.removeAt, reads: &reads})

			written, problems, err := issues.Create(newIssueID, "", buildIssue(t, "open"))

			if err != nil || len(problems) != 0 || written.Path != ".capcom/issues/parser-fix.md" {
				t.Fatalf("Create = %+v, %v, %v; want parser-fix.md written with no problems", written, problems, err)
			}
			if reads != test.removeAt {
				t.Errorf("other-node.md read %d times, want %d: the last read finds it gone", reads, test.removeAt)
			}
		})
	}
}

func TestCreate_ParentByAlias_WritesIntoItsChildrenDirectory(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeNodeFile(t, s.IssuesDir(), "parser-epic.md", canonicalIssue)

	written, _, err := Issues(s, nil).Create(newIssueID, "old-parser", buildIssue(t, "open"))

	if err != nil || written.Path != ".capcom/issues/parser-epic/parser-fix.md" {
		t.Errorf("Create = %+v, %v; want the file below parser-epic", written, err)
	}
}

func TestCreate_ParentRemovedBeforeTheWrite_FailsAtTheParentAndCreatesNoDirectory(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	parentPath := writeNodeFile(t, s.IssuesDir(), "parser-epic.md", canonicalIssue)
	build := buildIssue(t, "open")
	removingBuild := func() (issue.Issue, error) {
		if err := os.Remove(parentPath); err != nil {
			t.Fatal(err)
		}
		return build()
	}

	_, _, err := Issues(s, nil).Create(newIssueID, "parser-epic", removingBuild)

	var failure *FileError
	if !errors.As(err, &failure) || failure.Path != ".capcom/issues/parser-epic.md" {
		t.Fatalf("Create error = %#v, want a *FileError at the parent's file", err)
	}
	if files := nodeFiles(t, s.IssuesDir()); len(files) != 0 {
		t.Errorf("issues dir holds %v, want nothing", files)
	}
	_, statErr := os.Lstat(filepath.Join(s.IssuesDir(), "parser-epic"))
	if !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("children directory Lstat = %v, want it missing", statErr)
	}
}

func TestCreate_ParentRemovedBelowFormatTwo_LeavesTheFormatAlone(t *testing.T) {
	t.Parallel()
	s := storeAt(t, config.MissingFormat)
	const formatOne = "format: 1\n"
	configPath := writeNodeFile(t, s.Root, "config.yaml", formatOne)
	parentPath := writeNodeFile(t, s.IssuesDir(), "parser-epic.md", canonicalIssue)
	build := buildIssue(t, "open")
	removingBuild := func() (issue.Issue, error) {
		if err := os.Remove(parentPath); err != nil {
			t.Fatal(err)
		}
		node, err := build()
		node.Related = []string{"db-schema"}
		return node, err
	}

	written, _, err := Issues(s, nil).Create(newIssueID, "parser-epic", removingBuild)

	var failure *FileError
	if !errors.As(err, &failure) || failure.Path != ".capcom/issues/parser-epic.md" {
		t.Errorf("Written = %+v err = %v, want a *FileError at the parent's file, the parent re-check "+
			"refusing first", written, err)
	}
	if content := readFile(t, configPath); content != formatOne {
		t.Errorf("config.yaml = %q, want it unchanged", content)
	}
}

func TestPlace_ReplaceMissingTarget_FailsAtTheFileAndCreatesNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		relative string
	}{
		{name: "missing file", relative: "gone.md"},
		{name: "missing directory", relative: "gone-parent/gone.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			if err := os.MkdirAll(s.IssuesDir(), 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(s.IssuesDir(), filepath.FromSlash(tt.relative))

			_, err := Issues(s, nil).place(path, "gone", []byte(canonicalIssue), replaceFile)

			var failure *FileError
			if !errors.As(err, &failure) || failure.Path != ".capcom/issues/"+tt.relative {
				t.Fatalf("place error = %#v, want a *FileError at the file", err)
			}
			if files := nodeFiles(t, s.IssuesDir()); len(files) != 0 {
				t.Errorf("issues dir holds %v, want nothing", files)
			}
			_, statErr := os.Lstat(filepath.Join(s.IssuesDir(), "gone-parent"))
			if !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("gone-parent Lstat = %v, want it missing", statErr)
			}
		})
	}
}

func TestCreate_ChildOfParentWhoseChildrenPathIsNotARealDirectory_FailsNamingItAndWritesNothing(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		// make puts the parent's children path at childrenDir; outside is a directory beyond the
		// store that a symlink points at.
		make func(t *testing.T, childrenDir string, outside string)
	}{
		{"symlink", func(t *testing.T, childrenDir string, outside string) {
			if runtime.GOOS == "windows" {
				t.Skip("symlink tests do not run on Windows")
			}
			if os.Geteuid() == 0 {
				t.Skip("symlink tests do not run as root")
			}
			if err := os.Symlink(outside, childrenDir); err != nil {
				t.Fatalf("Symlink(%s): %v", childrenDir, err)
			}
		}},
		{"regular file", func(t *testing.T, childrenDir string, _ string) {
			writeNodeFile(t, filepath.Dir(childrenDir), filepath.Base(childrenDir), "x\n")
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			outside := t.TempDir()
			writeNodeFile(t, s.IssuesDir(), "parser-epic.md", canonicalIssue)
			testCase.make(t, filepath.Join(s.IssuesDir(), "parser-epic"), outside)

			_, _, err := Issues(s, nil).Create(newIssueID, "parser-epic", buildIssue(t, "open"))

			var problem *tree.Error
			if !errors.As(err, &problem) || problem.Path != ".capcom/issues/parser-epic" ||
				!errors.Is(err, tree.ErrNotDirectory) {
				t.Fatalf("Create error = %v; want a *tree.Error at .capcom/issues/parser-epic", err)
			}
			if files := nodeFiles(t, outside); len(files) != 0 {
				t.Errorf("outside directory holds %v, want nothing", files)
			}
			if files := nodeFiles(t, s.IssuesDir()); len(files) != 2 {
				t.Errorf("issues dir holds %v, want only the parent and its children path", files)
			}
		})
	}
}

func TestCreate_UnrelatedTreeProblem_ReturnedRelativeToTheWorktree(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeNodeFile(t, filepath.Join(s.IssuesDir(), "stray-dir"), "stray-node.md", canonicalIssue)

	_, problems, err := Issues(s, nil).Create(newIssueID, "", buildIssue(t, "open"))

	if err != nil || len(problems) != 1 || problems[0].Path != ".capcom/issues/stray-dir" ||
		!errors.Is(problems[0], tree.ErrOrphanDirectory) {
		t.Errorf("Create = %v, %v; want the one orphan directory, relative", problems, err)
	}
}

func TestCreate_Refusals_WriteNothing(t *testing.T) {
	t.Parallel()
	errBuild := errors.New("no body")

	tests := []struct {
		name   string
		id     string
		parent string
		// setup writes the files of the tree below dir, the issues directory.
		setup  func(t *testing.T, dir string)
		build  func(t *testing.T) func() (issue.Issue, error)
		assert func(t *testing.T, err error)
	}{
		{
			name:   "invalid id",
			id:     "Not_Valid",
			assert: assertIs(tree.ErrInvalidID),
		},
		{
			name: "id taken by a node",
			id:   newIssueID,
			setup: func(t *testing.T, dir string) {
				writeNodeFile(t, dir, newIssueID+".md", canonicalIssue)
			},
			assert: assertExists(".capcom/issues/parser-fix.md", "parser-fix", "is already taken by issue"),
		},
		{
			name: "id an alias of a node",
			id:   "old-parser",
			setup: func(t *testing.T, dir string) {
				writeNodeFile(t, dir, "parser-epic.md", canonicalIssue)
			},
			assert: assertExists(".capcom/issues/parser-epic.md", "parser-epic", "is already an alias of issue"),
		},
		{
			name: "id taken inside an orphan directory",
			id:   newIssueID,
			setup: func(t *testing.T, dir string) {
				writeNodeFile(t, filepath.Join(dir, "stray-dir"), newIssueID+".md", canonicalIssue)
			},
			assert: assertExists(
				".capcom/issues/stray-dir/parser-fix.md",
				"parser-fix",
				"inside the orphan directory .capcom/issues/stray-dir",
			),
		},
		{
			name: "id an alias of a dropped duplicate-id file",
			id:   "old-bar",
			setup: func(t *testing.T, dir string) {
				writeDuplicateIDFiles(t, dir, droppedIssue("aliases: [old-bar]\n"))
			},
			assert: assertExists(
				".capcom/issues/sub/foo.md",
				"foo",
				`id "old-bar" is already an alias of this file, left out for the duplicate id "foo"`,
			),
		},
		{
			name: "id maybe an alias of an unparseable dropped duplicate-id file",
			id:   "old-bar",
			setup: func(t *testing.T, dir string) {
				writeDuplicateIDFiles(t, dir, unparseable(droppedIssue("aliases: [old-bar]\n")))
			},
			assert: assertExists(".capcom/issues/sub/foo.md", "foo", "may be an alias of issue foo, whose file does not parse"),
		},
		{
			name: "duplicated id",
			id:   "foo",
			setup: func(t *testing.T, dir string) {
				writeDuplicateIDFiles(t, dir, plainIssue)
			},
			assert: func(t *testing.T, err error) {
				t.Helper()
				var failure *ExistsError
				if !errors.As(err, &failure) || failure.Holder != "foo" ||
					(failure.Path != ".capcom/issues/foo.md" && failure.Path != ".capcom/issues/sub/foo.md") {
					t.Errorf("err = %v, want an *ExistsError naming either file of foo", err)
				}
			},
		},
		{
			name: "id maybe an alias of an unparseable node",
			id:   "old-parser",
			setup: func(t *testing.T, dir string) {
				writeNodeFile(t, dir, "broken-node.md", unparseable(canonicalIssue))
			},
			assert: assertExists(
				".capcom/issues/broken-node.md",
				"broken-node",
				"may be an alias of issue broken-node, whose file does not parse",
			),
		},
		{
			name:   "unknown parent",
			id:     newIssueID,
			parent: "no-such-parent",
			assert: assertIs(tree.ErrNotFound),
		},
		{
			name: "orphan directory where the children go",
			id:   newIssueID,
			setup: func(t *testing.T, dir string) {
				writeNodeFile(t, filepath.Join(dir, newIssueID), "child-node.md", canonicalIssue)
			},
			assert: func(t *testing.T, err error) {
				t.Helper()
				var problems tree.Errors
				if !errors.As(err, &problems) || len(problems) != 1 ||
					problems[0].Path != ".capcom/issues/parser-fix" {
					t.Errorf("err = %v, want the blocking orphan directory, relative", err)
				}
			},
		},
		{
			name: "build failure",
			id:   newIssueID,
			build: func(*testing.T) func() (issue.Issue, error) {
				return func() (issue.Issue, error) { return issue.Issue{}, errBuild }
			},
			assert: assertIs(errBuild),
		},
		{
			name: "invalid node",
			id:   newIssueID,
			build: func(t *testing.T) func() (issue.Issue, error) {
				return buildIssue(t, "undeclared")
			},
			assert: func(t *testing.T, err error) {
				t.Helper()
				var failure *FileError
				if !errors.As(err, &failure) || failure.Path != ".capcom/issues/parser-fix.md" ||
					failure.Line == 0 {
					t.Errorf("err = %v, want a *FileError at the new file, with a line", err)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			if test.setup != nil {
				test.setup(t, s.IssuesDir())
			}
			build := buildIssue(t, "open")
			if test.build != nil {
				build = test.build(t)
			}
			before := nodeFiles(t, s.IssuesDir())

			_, _, err := Issues(s, nil).Create(test.id, test.parent, build)

			test.assert(t, err)
			if after := nodeFiles(t, s.IssuesDir()); len(after) != len(before) {
				t.Errorf("files %v after the refusal, want %v", after, before)
			}
		})
	}
}

func TestCreate_NoteIDMaybeAnAliasOfAnUnparseableNote_NamesANote(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeNodeFile(t, s.KnowledgeDir(), "broken-rule.md", unparseable(canonicalNote))
	build := func() (knowledge.Note, error) { return knowledge.Note{Title: "Rule"}, nil }

	_, _, err := Notes(s, nil).Create("old-rule", "", build)

	assertExists(".capcom/knowledge/broken-rule.md", "broken-rule", "may be an alias of Note broken-rule")(t, err)
}

// droppedIssue is plainIssue with extra lines added to its frontmatter.
func droppedIssue(extra string) string {
	return strings.Replace(plainIssue, "---\n", "---\n"+extra, 1)
}

// writeDuplicateIDFiles writes foo.md and sub.md below dir, and sub/foo.md with content, so that
// the id foo is repeated and tree.Load leaves sub/foo.md out for it. sub.md keeps sub/ from being an
// orphan directory, which would be refused first.
func writeDuplicateIDFiles(t *testing.T, dir string, content string) {
	t.Helper()
	writeNodeFile(t, dir, "foo.md", plainIssue)
	writeNodeFile(t, dir, "sub.md", plainIssue)
	writeNodeFile(t, filepath.Join(dir, "sub"), "foo.md", content)
}

// assertIs returns an assertion that err wraps target.
func assertIs(target error) func(t *testing.T, err error) {
	return func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, target) {
			t.Errorf("err = %v, want %v", err, target)
		}
	}
}

// assertExists returns an assertion that err is an *ExistsError at path, held by holder, whose
// message contains text.
func assertExists(path string, holder string, text string) func(t *testing.T, err error) {
	return func(t *testing.T, err error) {
		t.Helper()
		var failure *ExistsError
		if !errors.As(err, &failure) || failure.Path != path || failure.Holder != holder ||
			!strings.Contains(failure.Message, text) {
			t.Errorf("err = %v, want an *ExistsError at %s held by %s saying %q", err, path, holder, text)
		}
	}
}

func TestCreate_StandingIssueBelowTheStandingFormat_FailsAndWritesNothing(t *testing.T) {
	t.Parallel()
	s := storeAt(t, config.FormatAgents)
	declared := fmt.Sprintf("format: %d\n", config.FormatAgents)
	configPath := writeNodeFile(t, s.Root, "config.yaml", declared)
	node, err := issue.Parse("node.md", []byte(canonicalIssue))
	if err != nil {
		t.Fatal(err)
	}
	node.Aliases = nil
	node.IsStanding = true

	_, _, err = Issues(s, nil).Create(newIssueID, "", func() (issue.Issue, error) {
		return node, nil
	})

	wantPath := ".capcom/issues/" + newIssueID + ".md"
	assertFormatRefusal(wantPath, keyStanding, config.FormatStanding, config.FormatAgents)(t, err)
	if files := nodeFiles(t, s.IssuesDir()); len(files) != 0 {
		t.Errorf("issues dir holds %v, want nothing", files)
	}
	if content := readFile(t, configPath); content != declared {
		t.Errorf("config.yaml = %q, want it unchanged", content)
	}
}

func TestCreate_StandingIssueAtTheStandingFormat_WritesIt(t *testing.T) {
	t.Parallel()
	s := storeAt(t, config.FormatStanding)
	node, err := issue.Parse("node.md", []byte(canonicalIssue))
	if err != nil {
		t.Fatal(err)
	}
	node.Aliases = nil
	node.IsStanding = true

	written, _, err := Issues(s, nil).Create(newIssueID, "", func() (issue.Issue, error) {
		return node, nil
	})

	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if content := readFile(t, filepath.Join(s.WorktreeRoot, written.Path)); !strings.Contains(content, "standing: true") {
		t.Errorf("issue file =\n%s\nwant it standing", content)
	}
}

func TestCreate_NoteWithSupersededByBelowFormatThree_FailsAndWritesNothing(t *testing.T) {
	t.Parallel()
	s := storeAt(t, config.FormatRelated)
	configPath := writeNodeFile(t, s.Root, "config.yaml", "format: 2\n")
	note, err := knowledge.Parse("node.md", []byte(canonicalNote))
	if err != nil {
		t.Fatal(err)
	}
	note.Aliases = nil

	_, _, err = Notes(s, nil).Create("quoting", "", func() (knowledge.Note, error) {
		return note, nil
	})

	assertFormatRefusal(".capcom/knowledge/quoting.md", keyRetired, config.FormatSupersession,
		config.FormatRelated)(t, err)
	if files := nodeFiles(t, s.KnowledgeDir()); len(files) != 0 {
		t.Errorf("knowledge dir holds %v, want nothing", files)
	}
	if content := readFile(t, configPath); content != "format: 2\n" {
		t.Errorf("config.yaml = %q, want it unchanged", content)
	}
}

// listingFS is the disk, counting the directories listed through it.
type listingFS struct {
	nodefile.FS
	listed *atomic.Int64
}

// ReadDir counts dir as listed and lists it on the disk.
func (f listingFS) ReadDir(dir string) ([]fs.DirEntry, error) {
	f.listed.Add(1)
	return f.FS.ReadDir(dir)
}

// stubClaims is a claims source that gives one answer for every name, counting how often it is
// asked.
type stubClaims struct {
	claim   tree.Claim
	isFound bool
	isClean bool
	err     error
	asked   atomic.Int64
}

// holder is the stub's ClaimsFunc.
func (c *stubClaims) holder(string) (tree.Claim, bool, bool, error) {
	c.asked.Add(1)
	return c.claim, c.isFound, c.isClean, c.err
}

// claimedIssues returns the issue store of s through a listingFS counting on listed, resolving
// through resolver and asking claims who holds a name.
func claimedIssues(
	s *store.Store,
	resolver Resolver,
	claims *stubClaims,
	listed *atomic.Int64,
) *Kind[issue.Issue] {
	listing := listingFS{FS: nodefile.Disk{}, listed: listed}
	return Issues(s, resolver).WithFS(listing).WithClaims(claims.holder)
}

func TestCreate_CleanClaimsSource_RefusesAHeldIDAsTheTreeLoadDoesListingNoDirectory(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		id    string
		file  string
		claim tree.Claim
	}{
		{
			name:  "held as an id",
			id:    newIssueID,
			file:  newIssueID + ".md",
			claim: tree.Claim{Path: filepath.FromSlash(".capcom/issues/parser-fix.md"), Holder: newIssueID},
		},
		{
			name: "held as an alias",
			id:   "old-parser",
			file: "parser-epic.md",
			claim: tree.Claim{
				Path:    filepath.FromSlash(".capcom/issues/parser-epic.md"),
				Holder:  "parser-epic",
				IsAlias: true,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			writeNodeFile(t, s.IssuesDir(), test.file, canonicalIssue)
			_, _, treeErr := Issues(s, nil).Create(test.id, "", buildIssue(t, "open"))
			claims := &stubClaims{claim: test.claim, isFound: true, isClean: true}
			var listed atomic.Int64

			_, _, err := claimedIssues(s, fakeResolver{}, claims, &listed).Create(test.id, "", buildIssue(t, "open"))

			var refusal, treeRefusal *ExistsError
			if !errors.As(err, &refusal) || !errors.As(treeErr, &treeRefusal) || *refusal != *treeRefusal {
				t.Errorf("Create error = %v, want the tree load's %v", err, treeErr)
			}
			if claims.asked.Load() != 1 || listed.Load() != 0 {
				t.Errorf("claims asked %d times, %d directories listed; want 1 and none",
					claims.asked.Load(), listed.Load())
			}
		})
	}
}

func TestCreate_CleanClaimsSource_WritesBelowTheResolvedParentListingNoDirectory(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeNodeFile(t, s.IssuesDir(), "parser-epic.md", canonicalIssue)
	resolver := fakeResolver{"old-parser": {ID: "parser-epic", Path: ".capcom/issues/parser-epic.md"}}
	claims := &stubClaims{isClean: true}
	var listed atomic.Int64

	written, problems, err := claimedIssues(s, resolver, claims, &listed).Create(newIssueID, "old-parser",
		buildIssue(t, "open"))

	if err != nil || written.Path != ".capcom/issues/parser-epic/parser-fix.md" || problems != nil {
		t.Fatalf("Create = %+v, %v, %v; want the new file below parser-epic and no problem", written, problems, err)
	}
	if claims.asked.Load() != 1 || listed.Load() != 0 {
		t.Errorf("claims asked %d times, %d directories listed; want 1 and none", claims.asked.Load(), listed.Load())
	}
}

func TestCreate_CleanClaimsSource_ChildrenPathARegularFile_FailsAsTheTreeLoadDoes(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeNodeFile(t, s.IssuesDir(), "parser-epic.md", canonicalIssue)
	writeNodeFile(t, s.IssuesDir(), "parser-epic", "x\n")
	_, _, treeErr := Issues(s, nil).Create(newIssueID, "parser-epic", buildIssue(t, "open"))
	resolver := fakeResolver{"parser-epic": {ID: "parser-epic", Path: ".capcom/issues/parser-epic.md"}}
	claims := &stubClaims{isClean: true}
	var listed atomic.Int64
	issues := claimedIssues(s, resolver, claims, &listed)

	_, _, err := issues.Create(newIssueID, "parser-epic", buildIssue(t, "open"))

	var problem *tree.Error
	if !errors.As(err, &problem) || problem.Path != ".capcom/issues/parser-epic" ||
		!errors.Is(err, tree.ErrNotDirectory) || treeErr == nil || err.Error() != treeErr.Error() {
		t.Fatalf("Create error = %v; want the tree load's %v", err, treeErr)
	}
	if claims.asked.Load() != 1 || listed.Load() != 0 {
		t.Errorf("claims asked %d times, %d directories listed; want 1 and none", claims.asked.Load(), listed.Load())
	}
	if files := nodeFiles(t, s.IssuesDir()); len(files) != 2 {
		t.Errorf("issues dir holds %v, want only the parent and its children path", files)
	}
}

func TestCreate_ClaimsSourceNotClean_LoadsTheTreeAndRefusesAsToday(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	writeNodeFile(t, filepath.Join(s.IssuesDir(), "stray-dir"), newIssueID+".md", canonicalIssue)
	claims := &stubClaims{isClean: false}
	var listed atomic.Int64

	_, _, err := claimedIssues(s, fakeResolver{}, claims, &listed).Create(newIssueID, "", buildIssue(t, "open"))

	var refusal *ExistsError
	if !errors.As(err, &refusal) || !strings.Contains(refusal.Message, "inside the orphan directory") {
		t.Errorf("Create error = %v, want the refusal of an id held inside an orphan directory", err)
	}
	if claims.asked.Load() != 1 || listed.Load() == 0 {
		t.Errorf("claims asked %d times, %d directories listed; want 1 and the tree listed",
			claims.asked.Load(), listed.Load())
	}
}

func TestCreate_ClaimsSourceFails_ReturnsItsFailureAndWritesNothing(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	errSource := errors.New("index unreadable")
	claims := &stubClaims{err: errSource}
	var listed atomic.Int64

	_, _, err := claimedIssues(s, fakeResolver{}, claims, &listed).Create(newIssueID, "", buildIssue(t, "open"))

	if !errors.Is(err, errSource) {
		t.Errorf("Create error = %v, want %v", err, errSource)
	}
	if files := nodeFiles(t, s.IssuesDir()); len(files) != 0 {
		t.Errorf("issues dir holds %v, want nothing", files)
	}
}
