package gitx

import (
	"fmt"
	"strings"
)

// Stages of an unmerged path in git's index.
const (
	stageBase   = "1"
	stageOurs   = "2"
	stageTheirs = "3"
)

// unmergedEntryFields are the fields of an `ls-files -u` entry's header: "<mode> <object> <stage>".
const unmergedEntryFields = 3

// UnmergedFile is a path a merge left unmerged in git's index, with the blob each stage holds for
// it: the common ancestor's (Base), the current branch's (Ours) and the merged branch's (Theirs).
// A stage git holds no entry for is empty, as Ours or Theirs is for the side that deleted the file
// in a modify/delete conflict.
type UnmergedFile struct {
	// Path is relative to the worktree root, with forward slashes.
	Path   string
	Base   string
	Ours   string
	Theirs string
}

// UnmergedFiles lists the paths below pathspecs that git's index holds unmerged, in git's path
// order, each with the object name of every stage it holds. Paths and pathspecs are relative to
// the worktree root wherever in the worktree dir lies; no pathspec lists every unmerged path. It
// only reads the index, so a merge in progress is left as it is.
func UnmergedFiles(dir string, pathspecs ...string) ([]UnmergedFile, error) {
	args := []string{"ls-files", "-u", "-z", "--full-name", "--"}
	topLevel := make([]string, 0, len(pathspecs))
	for _, pathspec := range pathspecs {
		topLevel = append(topLevel, ":(top)"+pathspec)
	}
	output, err := run(dir, append(args, topLevel...)...)
	if err != nil {
		return nil, err
	}

	var files []UnmergedFile
	for _, entry := range strings.Split(strings.TrimSuffix(output, "\x00"), "\x00") {
		if entry == "" {
			continue
		}
		header, path, hasPath := strings.Cut(entry, "\t")
		fields := strings.Fields(header)
		if !hasPath || len(fields) != unmergedEntryFields {
			return nil, fmt.Errorf("git ls-files -u in %s: unexpected entry %q", dir, entry)
		}
		if len(files) == 0 || files[len(files)-1].Path != path {
			files = append(files, UnmergedFile{Path: path})
		}
		file := &files[len(files)-1]
		switch object, stage := fields[1], fields[2]; stage {
		case stageBase:
			file.Base = object
		case stageOurs:
			file.Ours = object
		case stageTheirs:
			file.Theirs = object
		default:
			return nil, fmt.Errorf("git ls-files -u in %s: unexpected stage in %q", dir, entry)
		}
	}
	return files, nil
}
