package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// mergeConflicted merges branch into the current branch of root, expecting git to stop on a
// conflict.
func mergeConflicted(t *testing.T, root, branch string) {
	t.Helper()
	command := exec.Command("git", "merge", "-q", "--no-edit", branch)
	command.Dir = root
	if output, err := command.CombinedOutput(); err == nil {
		t.Fatalf("git merge %s: merged cleanly, want a conflict\n%s", branch, output)
	}
}

func TestUnmergedFiles_ModifyDeleteAndBothModified_ListsEachStage(t *testing.T) {
	root := newRepo(t)
	commitFile(t, root, "store/gone.md", "base gone\n")
	commitFile(t, root, "store/both.md", "base both\n")
	commitFile(t, root, "elsewhere.md", "base elsewhere\n")
	base := revParse(t, root, "HEAD")
	git(t, root, "checkout", "-q", "-b", "theirs")
	commitFile(t, root, "store/gone.md", "theirs gone\n")
	commitFile(t, root, "store/both.md", "theirs both\n")
	commitFile(t, root, "elsewhere.md", "theirs elsewhere\n")
	git(t, root, "checkout", "-q", "-")
	git(t, root, "rm", "-q", "store/gone.md")
	commitFile(t, root, "store/both.md", "ours both\n")
	commitFile(t, root, "elsewhere.md", "ours elsewhere\n")
	mergeConflicted(t, root, "theirs")
	subdirectory := filepath.Join(root, "store")

	files, err := UnmergedFiles(subdirectory, "store")

	if err != nil {
		t.Fatalf("UnmergedFiles: %v", err)
	}
	want := []UnmergedFile{
		{
			Path:   "store/both.md",
			Base:   revParse(t, root, base+":store/both.md"),
			Ours:   revParse(t, root, "HEAD:store/both.md"),
			Theirs: revParse(t, root, "theirs:store/both.md"),
		},
		{
			Path:   "store/gone.md",
			Base:   revParse(t, root, base+":store/gone.md"),
			Theirs: revParse(t, root, "theirs:store/gone.md"),
		},
	}
	if !reflect.DeepEqual(files, want) {
		t.Errorf("UnmergedFiles = %+v\nwant %+v", files, want)
	}
}

func TestUnmergedFiles_NoMergeInProgress_IsEmpty(t *testing.T) {
	root := newRepo(t)
	commitFile(t, root, "store/a.md", "a\n")

	files, err := UnmergedFiles(root, "store")

	if err != nil || len(files) != 0 {
		t.Errorf("UnmergedFiles = %+v, %v; want none and no error", files, err)
	}
}

func TestUnmergedFiles_NotARepository_ReturnsTheGitError(t *testing.T) {
	dir := t.TempDir()
	setHermeticGitEnv(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("a\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	_, err := UnmergedFiles(dir, "a.md")

	if err == nil {
		t.Error("UnmergedFiles outside a repository: want an error")
	}
}
