package cli

import (
	"strings"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/tree"
)

const (
	// rootParentArg is the --parent value of mv and know mv that moves a node to the top of its
	// tree.
	rootParentArg = "."
	// refsKey is a Note's Refs field as a warning names it.
	refsKey = "refs"
)

// issueMvHelp is the help text of capcom mv.
var issueMvHelp = commandHelp{
	long: "Rename an Issue, move it below another Issue, or both; --parent . moves it to the top of the " +
		"tree.\n\n" +
		"A rename keeps the old id as an Alias, so old citations still resolve, and rewrites every deps " +
		"entry that named the Issue.\n\n" +
		"Its children move with it. A rename or a move rewrites every Note Ref naming the Issue's " +
		"file, its children directory or a path below it to the new path, keeping any #symbol.\n\n" +
		"capcom renames the files itself and never runs git.\n\n" +
		"It prints the Issue's new id, path and etag, and refs_rewritten: the Notes whose Refs it " +
		"rewrote.",
	example: "  capcom mv refresh-retry token-refresh-retry          # the old id stays an alias\n" +
		"  capcom mv login-timeout-race --parent login-flow     # file it below login-flow\n" +
		"  capcom mv login-timeout-race --parent .              # back to the top of the tree",
}

// noteMvHelp is the help text of capcom know mv.
var noteMvHelp = commandHelp{
	long: "Rename a Note, move it below another Note, or both; --parent . moves it to the top of the " +
		"Knowledge tree.\n\n" +
		"A rename keeps the old id as an Alias, so old citations still resolve, and rewrites every " +
		"superseded-by entry that named the Note.\n\n" +
		"Its children move with it. A rename or a move rewrites every Note Ref naming the Note's " +
		"file, its children directory or a path below it to the new path, keeping any #symbol.\n\n" +
		"capcom renames the files itself and never runs git.\n\n" +
		"It prints the Note's new id, path and etag, and refs_rewritten: the Notes whose Refs it " +
		"rewrote.",
	example: "  capcom know mv release-steps cutting-a-release        # the old id stays an alias\n" +
		"  capcom know mv release-tags --parent .                # to the top of the tree\n" +
		"  capcom know mv release-tags --parent cutting-a-release --if-match <etag>   # etag from know show",
}

// mvOptions holds the flags of one capcom mv or know mv.
type mvOptions struct {
	parent       string
	isReparented bool
	ifMatch      string
}

// moveDestination is the nodestore.Destination of mv and know mv: the new id args[1], when given,
// and parent, when isReparented, rootParentArg naming the top of the tree. An empty or
// whitespace-only parent, when isReparented, is a usage error: only rootParentArg moves to the top.
func moveDestination(args []string, parent string, isReparented bool) (nodestore.Destination, error) {
	if isReparented && strings.TrimSpace(parent) == "" {
		return nodestore.Destination{}, output.UsageErrorf("--parent needs an id or %q", rootParentArg)
	}
	destination := nodestore.Destination{Parent: parent, IsReparented: isReparented}
	if len(args) == 2 {
		destination.ID = args[1]
	}
	if parent == rootParentArg {
		destination.Parent = ""
	}
	return destination, nil
}

// moveIssue moves the issue ref names to destination through ops (ops.Ops.MoveIssue): the moveNode
// of capcom mv.
func moveIssue(
	a *app,
	ref string,
	destination nodestore.Destination,
	ifMatch string,
) (nodestore.Moved, tree.Errors, error) {
	return a.ops().MoveIssue(ref, destination, ifMatch)
}

// moveNote moves the Note ref names to destination through ops.Notes.Move, whose sync hook
// refreshes the capcom block of the configured block file: the moveNode of know mv.
func moveNote(
	a *app,
	ref string,
	destination nodestore.Destination,
	ifMatch string,
) (nodestore.Moved, tree.Errors, error) {
	return a.noteOps().Move(ref, destination, ifMatch)
}

// movedWarnings renders problems, the tree problems a move returned, as warnings once the move has
// been applied, leaving out every problem the index refresh already warned about. A path inside
// the moved node's children directory, in any root of its tree, is renamed to where that file now
// lives, in problems and in
// indexWarnings alike, so no warning names a file by a path that no longer exists. indexWarnings
// are renamed copies of the index refresh's warnings, to be rendered in place of them; the
// report itself is left as it is.
func (a *app) movedWarnings(
	moved nodestore.Moved,
	problems tree.Errors,
) (indexWarnings []diagnose.Finding, warnings []string) {
	var warned tree.Errors
	for _, problem := range problems {
		if !a.isIndexWarnedAbout(problem) {
			warned = append(warned, problem)
		}
	}
	indexWarnings = make([]diagnose.Finding, 0, len(a.indexReport.Warnings))
	for _, warning := range a.indexReport.Warnings {
		warning.Path = movedPathIn(warning.Path, moved.ChildrenDirs)
		indexWarnings = append(indexWarnings, warning)
	}
	for _, problem := range warned {
		problem.Path = movedPathIn(problem.Path, moved.ChildrenDirs)
		problem.Other = movedPathIn(problem.Other, moved.ChildrenDirs)
	}
	return indexWarnings, treeProblemWarnings(warned)
}

// movedPathIn returns path renamed by the first of dirs, a moved node's children directories in
// every root with forward slashes, that it lies inside, or path unchanged when it lies inside none.
func movedPathIn(path string, dirs []tree.DirRename) string {
	for _, dir := range dirs {
		if moved := movedPath(path, dir.Old+"/", dir.New+"/"); moved != path {
			return moved
		}
	}
	return path
}

// movedPath returns path with its leading oldDir replaced by newDir, or path unchanged when it
// does not lie inside oldDir. All three use forward slashes; both directories end in one.
func movedPath(path string, oldDir string, newDir string) string {
	if rest, isInside := strings.CutPrefix(path, oldDir); isInside {
		return newDir + rest
	}
	return path
}

// moveData is the --json data of mv and know mv: the moved node's new id, path and etag, the ids
// of the Notes whose Refs the move rewrote, always present, and whether the capcom block of
// AGENTS.md was refreshed, set only by know mv on a refresh. Its keys are in the order a write of
// either kind prints them.
type moveData struct {
	ETag          string   `json:"etag"`
	ID            string   `json:"id"`
	Path          string   `json:"path"`
	RefsRewritten []string `json:"refs_rewritten"`
	Agents        string   `json:"agents,omitempty"`
}

// moveResult is the result of mv or know mv: the moved node's new id, path and etag as a write of
// its kind (verbs.writeResult) reports them, and the ids of the Notes whose Refs the move rewrote,
// in walk order: a refs_rewritten line in text when there are any, refs_rewritten in --json and
// REFS_REWRITTEN in --kv, always.
func moveResult[T any](verbs nodeVerbs[T], moved nodestore.Moved) output.Result {
	rewritten := make([]string, 0, len(moved.RefsRewritten))
	for _, path := range moved.RefsRewritten {
		rewritten = append(rewritten, tree.IDOf(path))
	}
	result := verbs.writeResult(moved.ID, moved.Path, moved.ETag)
	result.Data = &moveData{ETag: moved.ETag, ID: moved.ID, Path: moved.Path, RefsRewritten: rewritten}
	if len(rewritten) > 0 {
		result.Text += "refs_rewritten: " + flowList(rewritten) + "\n"
	}
	for position := range result.KV {
		pair := output.KVPair{Key: "REFS_REWRITTEN", Value: flowList(rewritten)}
		result.KV[position].Pairs = append(result.KV[position].Pairs, pair)
	}
	return result
}
