package cli

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/ops"
	"github.com/airiclenz/capcom/internal/rawfm"
)

const (
	// stdinPath is the file path that makes readTextInput read standard input.
	stdinPath = "-"
	// kindIssueWrite is the --json kind of every command that writes an issue.
	kindIssueWrite = "issue-write"
	// droppedCommentsWarning is the warning of a write that rewrote a file whose frontmatter held a
	// YAML comment (app.warnEffects): the file, relative to the working tree root.
	droppedCommentsWarning = "%s: frontmatter comments are not kept; capcom writes frontmatter in canonical form"
	// leftDirWarning is the warning of a write that relocated an issue's file and could not remove a
	// directory the move emptied (app.warnEffects): the directory, relative to the working tree root,
	// and why.
	leftDirWarning = "%s: emptied directory not removed: %s"
	// conflictsUncheckedWarning is the warning of a written file that could not be read back for
	// git conflict markers (app.conflictMarkerWarnings): the file and why.
	conflictsUncheckedWarning = "%s: not checked for git conflict markers: %s"
)

// ops returns the shared writes (internal/ops) on the issues of the store, resolving references
// through the issue index.
func (a *app) ops() *ops.Ops {
	return ops.New(a.store, a.issueIndex)
}

// editIssue changes the issue arg names through ops.EditIssue, which resolves arg through the
// index, refuses with conflict when ifMatch is set and is not the file's etag, applies change to the
// parsed issue, then validates and writes the result atomically (Kind.Edit). It returns the issue
// written: its id, path and new etag; a failure is typed as written types it.
func (a *app) editIssue(
	arg string,
	ifMatch string,
	change func(issue.Issue) (issue.Issue, error),
) (nodestore.Written, error) {
	edited, err := a.ops().EditIssue(arg, ifMatch, change)
	return a.written(issueIDs, edited, err)
}

// editNode runs kind.Edit through ops.EditNode and types its outcome as written does for idKind,
// the kind of node kind holds.
func editNode[T any](
	a *app,
	kind *nodestore.Kind[T],
	idKind idKind,
	arg string,
	ifMatch string,
	change func(T) (T, error),
) (nodestore.Written, error) {
	edited, err := ops.EditNode(kind, arg, ifMatch, change)
	return a.written(idKind, edited, err)
}

// written types the outcome of an ops write for the command. An edit of a file whose frontmatter
// held a comment adds droppedCommentsWarning to the warnings the command's result renders, and
// one that relocated an issue's file the Notes it could not check and the emptied directories it
// left (app.warnEffects); a file left holding a git conflict marker, such as one a body
// brought in, adds the warning capcom check gives for it (app.conflictMarkerWarnings). The write
// is noted for the Tree lock warning (app.noteKindWrite), naming the Issue it wrote, or no Issue
// for a Note's. A failure is typed by writeFailure for kind, the kind of node written, with the id
// the Written still names when the node resolved, and is not noted.
func (a *app) written(kind idKind, written nodestore.Written, err error) (nodestore.Written, error) {
	if err != nil {
		return nodestore.Written{}, a.writeFailure(kind, written.ID, err)
	}
	a.noteKindWrite(kind, written.ID)
	a.warnEffects(written.ID, written.Effects)
	conflicts := a.conflictMarkerWarnings(nodefile.ReadRegularFile, written.Path)
	a.writeWarnings = append(a.writeWarnings, conflicts...)
	return written, nil
}

// conflictMarkerWarnings returns the warning capcom check gives for each git conflict marker in
// the node file at path, relative to the working tree root, once a write has put it there:
// "path:line: message". read reads the file by its absolute path: nodefile.ReadRegularFile from
// disk, or the staged content of a batch. A marker a body brings in is written as it is, since a
// write never refuses one, so check would fail on it. A file read cannot read gives the one
// conflictsUncheckedWarning instead.
func (a *app) conflictMarkerWarnings(read func(string) ([]byte, error), path string) []string {
	data, err := read(a.absoluteIssuePath(path))
	if err != nil {
		return []string{fmt.Sprintf(conflictsUncheckedWarning, path, a.worktreeRelativeText(err.Error()))}
	}
	markers := rawfm.ConflictMarkers(data)
	warnings := make([]string, 0, len(markers))
	for _, marker := range markers {
		finding := diagnose.Finding{
			Path:    path,
			Line:    marker.Line,
			Code:    diagnose.Conflict,
			Message: rawfm.ConflictMessage(marker),
		}
		warnings = append(warnings, finding.String())
	}
	return warnings
}

// noteKindWrite notes a write of a node of kind (app.noteWrite): an Issue's names ids, the Issue's
// id, or a move's old id and new, and a Note's names no Issue.
func (a *app) noteKindWrite(kind idKind, ids ...string) {
	if kind != issueIDs {
		a.noteWrite()
		return
	}
	a.noteWrite(ids...)
}

// warnEffects adds to the command's write warnings the warnings of the write of the node id names
// that effects records: droppedCommentsWarning for each file whose frontmatter comments it
// dropped, unreadWarning for each Note whose Refs its relocation of the node file could not check
// against the old path (unwalkedDirReason when the Note is the Knowledge directory, which could not
// be walked) and leftDirWarning for each emptied directory it could not remove. It adds nothing when
// effects records none.
func (a *app) warnEffects(id string, effects nodestore.Effects) {
	a.warnEffectsAt(id, effects, nil)
}

// warnEffectsAt is warnEffects naming each file whose frontmatter comments the write dropped at the
// path movedTo maps it to, where it maps it: a file a later write of the same batch moved, such as a
// close to the closed issues' root, is named where it ends up.
func (a *app) warnEffectsAt(id string, effects nodestore.Effects, movedTo map[string]string) {
	for _, path := range effects.DroppedComments.Paths() {
		if moved, isMoved := movedTo[path]; isMoved {
			path = moved
		}
		a.writeWarnings = append(a.writeWarnings, fmt.Sprintf(droppedCommentsWarning, path))
	}
	knowledgeDir := a.store.Relative(a.store.KnowledgeDir())
	for _, path := range effects.UncheckedNotes.Paths() {
		reason := unreadNoteReason(path, knowledgeDir)
		a.writeWarnings = append(a.writeWarnings, unreadWarning(path, []string{refsKey}, id, reason))
	}
	for _, dir := range effects.LeftDirs.Dirs() {
		a.writeWarnings = append(a.writeWarnings, fmt.Sprintf(leftDirWarning, dir.Path, dir.Reason))
	}
}

// writeFailure types the failure of an ops write on the node of kind id names. A refusal of the
// change itself (*ops.ChangeError) is worded by statusChangeFailure when it is a status rule's
// refusal, by replacementFailure when it is a body replacement's, and by kindFailure otherwise,
// and placed at the node's file when it names no file, so a refusal of the change still names the
// file. Any other failure is typed by kindFailure.
func (a *app) writeFailure(kind idKind, id string, err error) *output.Error {
	var refusal *ops.ChangeError
	if !errors.As(err, &refusal) {
		return a.kindFailure(err, kind)
	}
	var statusRefusal *issue.StatusError
	var replacementRefusal *ops.ReplacementError
	failure := a.kindFailure(refusal.Err, kind)
	switch {
	case errors.As(refusal.Err, &statusRefusal):
		failure = output.AsError(statusChangeFailure(id, refusal.Err))
	case errors.As(refusal.Err, &replacementRefusal):
		failure = replacementFailure(replacementRefusal)
	}
	if failure.Path == "" {
		failure.Path = refusal.Path
	}
	return failure
}

// bodyEdits holds the repeatable body edits of one update: the --body-replace-old texts and the
// --body-replace-new texts that pair with them by position, and the --body-append texts, each in
// the order given.
type bodyEdits struct {
	olds    []string
	news    []string
	appends []string
}

// checkPairs returns a usage error naming both counts when the old and new texts of the
// replacement pairs differ in number; nil when every old text has its new one.
func (e bodyEdits) checkPairs() error {
	if len(e.olds) == len(e.news) {
		return nil
	}
	return output.UsageErrorf(
		"%d --%s and %d --%s given; give them in pairs",
		len(e.olds),
		flagBodyReplaceOld,
		len(e.news),
		flagBodyReplaceNew,
	)
}

// apply returns body with every replacement pair applied in order, each against the body the
// pairs before it left, then every append in order (ops.EditBody). It fails, returning no body,
// with the usage error of checkPairs when the pairs are uneven, and with the *ops.ReplacementError
// of a pair whose old text is empty or does not occur exactly once, which writeFailure words, so a
// failed edit writes nothing.
func (e bodyEdits) apply(body string) (string, error) {
	if err := e.checkPairs(); err != nil {
		return "", err
	}
	return ops.EditBody(body, e.replacements(), e.appends)
}

// replacements returns the replacement pairs, each old text with the new text in its position;
// checkPairs has already refused uneven pairs.
func (e bodyEdits) replacements() []ops.Replacement {
	pairs := make([]ops.Replacement, 0, len(e.olds))
	for index, old := range e.olds {
		pairs = append(pairs, ops.Replacement{Old: old, New: e.news[index]})
	}
	return pairs
}

// replacementFailure words a replacement pair ops.EditBody refused, as invalid naming the pair by
// its position from 1 and its old text.
func replacementFailure(refusal *ops.ReplacementError) *output.Error {
	return output.Errorf(
		output.CodeInvalid,
		"--%s #%d %q: %s",
		flagBodyReplaceOld,
		refusal.Index+1,
		refusal.Old,
		refusal.Err.Error(),
	)
}

// readTextInput reads the file at path, which the flag named flag gave, or stdin when path is "-".
// Errors name the file; a missing file hints retrying the command with the text on stdin.
func readTextInput(cmd *cobra.Command, flag string, path string) (string, error) {
	if path == stdinPath {
		data, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return "", output.Errorf(output.CodeInvalid, "read stdin: %v", err)
		}
		return string(data), nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", &output.Error{
			Code:    output.CodeNotFound,
			Path:    path,
			Message: "no such file",
			Hint:    "capcom <command> --" + flag + " " + stdinPath,
		}
	}
	if err != nil {
		return "", &output.Error{Code: output.CodeInvalid, Path: path, Message: err.Error()}
	}
	return string(data), nil
}

// writeResult is the result of a command that wrote an issue: its id, path and new etag.
func writeResult(id string, path string, etag string) output.Result {
	return output.Result{
		Kind: kindIssueWrite,
		Data: map[string]string{"id": id, "path": path, "etag": etag},
		Text: fmt.Sprintf("id: %s\npath: %s\netag: %s\n", id, path, etag),
		KV:   []output.KVRecord{{Pairs: []output.KVPair{{Key: "ID", Value: id}, {Key: "PATH", Value: path}, {Key: "ETAG", Value: etag}}}},
	}
}
