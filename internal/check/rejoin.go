package check

import (
	"bytes"
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/airiclenz/capcom/internal/gitx"
	"github.com/airiclenz/capcom/internal/mergedriver"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// nodeFileExtension ends the name of every node file of the issue tree.
const nodeFileExtension = ".md"

// baseLabelSuffix follows the unmerged path in the label of the base version of a rejoin's text
// merge, as the merge driver's fallback labels do.
const baseLabelSuffix = " (base)"

// Rejoined is an issue Rejoin merged back into one file.
type Rejoined struct {
	ID string
	// Path is the file that holds the merged issue, relative to the working tree root with forward
	// slashes: the copy git merged into the other root.
	Path string
}

// splitIssue is an issue a merge left in both roots of the issue tree: the copy git left unmerged
// with the blob of its common ancestor, and the copy at the mirrored path in the other root.
type splitIssue struct {
	file gitx.UnmergedFile
	// unmergedPath and mirroredPath are the two copies' absolute paths; unmergedRoot is the root
	// below which the unmerged copy lies.
	unmergedPath string
	unmergedRoot string
	mirroredPath string
}

// Rejoin merges back each issue a merge left in both roots of the issue tree of the opened store
// s, and returns each issue it merged, ordered by id. Such an issue is one whose file git's index
// holds unmerged with its common ancestor and one side's version only, as a close on one branch
// and an edit on the other leave it when git does not pair the move as a rename: git keeps the
// edited copy at the old path, unmerged, and the moved copy at the mirrored path in the other
// root. Rejoin merges the ancestor and the two copies as the Log merge driver does, with the side
// git's index names as ours, writes the result over the moved copy and deletes the edited one,
// removing the directories that deletion empties below its root. Heal then moves the result to
// the root its merged status calls for; a result with conflict markers stays where it is, for Run
// to report.
//
// It does nothing below the store format that keeps closed issues apart, and leaves an issue
// alone when either copy is missing or cannot be read, and when the moved copy is itself
// unmerged. It stages nothing and runs no writing git command (ADR 0004): the index still holds
// the old path unmerged until the user stages the result. A git or base blob read that fails, and a
// write that fails, stop it, returning the issues already merged with the failure.
func Rejoin(s *store.Store) ([]Rejoined, error) {
	pathspecs := s.IssuesPathspec()
	if !s.ClosedRootInUse() || pathspecs == nil {
		return nil, nil
	}
	unmerged, err := gitx.UnmergedFiles(s.WorktreeRoot, pathspecs...)
	if err != nil {
		return nil, err
	}

	isUnmerged := make(map[string]bool, len(unmerged))
	for _, file := range unmerged {
		isUnmerged[file.Path] = true
	}
	var rejoined []Rejoined
	for _, file := range unmerged {
		split, isSplit := findSplitIssue(s, file, isUnmerged)
		if !isSplit {
			continue
		}
		merged, isMerged, err := rejoinIssue(s, split)
		if err != nil {
			return sortedRejoins(rejoined), err
		}
		if isMerged {
			rejoined = append(rejoined, merged)
		}
	}
	return sortedRejoins(rejoined), nil
}

// findSplitIssue returns the issue file, unmerged in git's index, as a split issue: one whose
// index holds the common ancestor and exactly one side, whose copy lies below one root of s's
// issue tree, and whose mirrored path in the other root holds a file git's index does not hold
// unmerged. It reports false for any other file.
func findSplitIssue(s *store.Store, file gitx.UnmergedFile, isUnmerged map[string]bool) (splitIssue, bool) {
	hasOneSide := (file.Ours == "") != (file.Theirs == "")
	if file.Base == "" || !hasOneSide || !strings.HasSuffix(file.Path, nodeFileExtension) {
		return splitIssue{}, false
	}
	unmergedPath := filepath.Join(s.WorktreeRoot, filepath.FromSlash(file.Path))
	roots := s.IssueRoots()
	for index, root := range roots {
		relative, isInside := store.RelativePath(root, unmergedPath)
		if !isInside {
			continue
		}
		mirroredPath := filepath.Join(roots[len(roots)-1-index], filepath.FromSlash(relative))
		if isUnmerged[s.Relative(mirroredPath)] {
			return splitIssue{}, false
		}
		return splitIssue{file: file, unmergedPath: unmergedPath, unmergedRoot: root, mirroredPath: mirroredPath}, true
	}
	return splitIssue{}, false
}

// rejoinIssue merges the split issue's common ancestor and its two copies, writes the result over
// the mirrored copy and deletes the unmerged one, and returns what it did. It reports false, having
// changed nothing, when either copy cannot be read; a base blob git cannot give, and a failed write
// or deletion, fail it.
func rejoinIssue(s *store.Store, split splitIssue) (Rejoined, bool, error) {
	unmergedCopy, err := nodefile.ReadRegularFile(split.unmergedPath)
	if err != nil {
		return Rejoined{}, false, nil
	}
	mirroredCopy, err := nodefile.ReadRegularFile(split.mirroredPath)
	if err != nil {
		return Rejoined{}, false, nil
	}
	base, err := readBaseBlob(s, split.file)
	if err != nil {
		return Rejoined{}, false, err
	}

	unmergedFile, mirroredFile := split.file.Path, s.Relative(split.mirroredPath)
	ours, theirs := mirroredCopy, unmergedCopy
	labels := gitx.MergeLabels{Base: unmergedFile + baseLabelSuffix, Ours: mirroredFile, Theirs: unmergedFile}
	if split.file.Ours != "" {
		ours, theirs = unmergedCopy, mirroredCopy
		labels.Ours, labels.Theirs = unmergedFile, mirroredFile
	}
	merged, _, err := mergedriver.MergeVersions(base, ours, theirs, labels)
	if err != nil {
		return Rejoined{}, false, fmt.Errorf("merge %s into %s: %w", unmergedFile, mirroredFile, err)
	}
	if err := nodefile.ReplaceFileVerbatim(split.mirroredPath, bytes.NewReader(merged)); err != nil {
		return Rejoined{}, false, err
	}
	if err := os.Remove(split.unmergedPath); err != nil {
		return Rejoined{}, false, err
	}
	removeEmptiedDirs(filepath.Dir(split.unmergedPath), split.unmergedRoot)
	return Rejoined{ID: tree.IDOf(split.unmergedPath), Path: mirroredFile}, true, nil
}

// readBaseBlob returns the content of the common ancestor git's index holds for file.
func readBaseBlob(s *store.Store, file gitx.UnmergedFile) ([]byte, error) {
	blobs, err := gitx.ReadBlobs(s.WorktreeRoot, []string{file.Base}, nodefile.MaxNodeFileSize)
	if err != nil {
		return nil, err
	}
	blob := blobs[file.Base]
	if blob.Err != nil {
		return nil, fmt.Errorf("read the common ancestor of %s: %w", file.Path, blob.Err)
	}
	return blob.Data, nil
}

// removeEmptiedDirs removes dir and each directory above it that is left empty, up to but never
// including root, best effort: one that holds an entry or cannot be removed stops it.
func removeEmptiedDirs(dir string, root string) {
	for dir != root && strings.HasPrefix(dir, root+string(filepath.Separator)) {
		if err := (nodefile.Disk{}).RemoveEmptyDir(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

// sortedRejoins returns rejoined ordered by id.
func sortedRejoins(rejoined []Rejoined) []Rejoined {
	slices.SortFunc(rejoined, func(a, b Rejoined) int { return cmp.Compare(a.ID, b.ID) })
	return rejoined
}
