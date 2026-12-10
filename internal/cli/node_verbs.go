package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/knowledge"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/tree"
)

// nodeVerbs describes one Tree kind to the verbs built for both kinds by one generic constructor
// each, capcom mv and know mv, capcom rm and know rm, and to the write path createNode runs for
// know add. It holds the kind's writes and everything the commands of the
// two kinds differ in: their wording, the kind's Descriptor, the write
// and remove results, how a failed removal is typed, what is rendered after a write, and whether
// --kv and --drop-deps are registered.
type nodeVerbs[T any] struct {
	// kind returns the node store of the kind's Tree, which createNode writes through; nil for the
	// issue Tree, whose writes go through ops.
	kind func(a *app) *nodestore.Kind[T]
	// moveNode moves the node ref names to destination, refusing a stale ifMatch, as
	// nodestore.Kind.Move does: through ops.Ops.MoveIssue for an issue.
	moveNode func(
		a *app,
		ref string,
		destination nodestore.Destination,
		ifMatch string,
	) (nodestore.Moved, tree.Errors, error)
	// removeNode removes the node ref names, refusing a stale ifMatch, as nodestore.Kind.Remove
	// does: through ops.Ops.RemoveIssue for an issue.
	removeNode func(a *app, ref string, ifMatch string, shouldDropDeps bool) (nodestore.Removed, tree.Errors, error)
	// commandPath is the mv command as typed after capcom ("mv", "know mv"), naming it in usage
	// errors.
	commandPath string
	// flagNoun is the kind's noun in flag help ("issue", "Note").
	flagNoun string
	// showCommand prints a node's etag ("show", "know show"); the --if-match help names it.
	showCommand string
	// descriptor describes the kind without a store, so the command tree builds before a store is
	// open; its noun phrase ("an issue", "a Note") names the kind in the Short of mv and rm, and
	// its ref keys name the reference fields in the warning for a file whose references could not
	// be checked. The issue Descriptor is built from a zero config.Config, so its
	// Validate is not the store's: never validate through it.
	descriptor nodestore.Descriptor[T]
	// writeResult is the result of a command that wrote a node: its id, path and new etag.
	writeResult func(id string, path string, etag string) output.Result
	// removeResult is the result of a command that removed a node.
	removeResult func(removed nodestore.Removed) output.Result
	// idKind is the kind of node the verbs' id arguments name.
	idKind idKind
	// removeFailure types a failure of the removal of a node.
	removeFailure func(a *app, err error) error
	// afterWrite renders the Effects a write returned onto its result; nil when the kind has
	// nothing to render.
	afterWrite func(a *app, result *output.Result, effects nodestore.Effects)
	// hasKV reports whether the kind's verbs take --kv: only where results carry KV records.
	hasKV bool
	// hasDropDeps reports whether the kind's rm takes --drop-deps, which removes the deps entries
	// of the nodes that depend on the removed one instead of refusing the removal.
	hasDropDeps bool
	// hasRefs reports whether the kind's node files carry Refs, so a move that could not check
	// one of them for the moved node's references left its Refs unchecked too.
	hasRefs bool
	// mvHelp and rmHelp are the Long and Example help text of the kind's mv and rm.
	mvHelp commandHelp
	rmHelp commandHelp
}

// commandHelp is the Long and Example help text of a command built from a nodeVerbs.
type commandHelp struct {
	long    string
	example string
}

// issueVerbs describes the issue Tree: capcom mv and rm.
var issueVerbs = nodeVerbs[issue.Issue]{
	moveNode:      moveIssue,
	removeNode:    removeIssue,
	commandPath:   "mv",
	flagNoun:      "issue",
	showCommand:   "show",
	descriptor:    nodestore.IssueDescriptor(config.Config{}),
	writeResult:   writeResult,
	removeResult:  issueRemoveResult,
	idKind:        issueIDs,
	removeFailure: (*app).issueRemovalFailure,
	hasKV:         true,
	hasDropDeps:   true,
	hasRefs:       false,
	mvHelp:        issueMvHelp,
	rmHelp:        issueRmHelp,
}

// noteVerbs describes the Knowledge tree: capcom know add, know mv and know rm. Its node store refreshes the
// capcom block of the configured block file after each write (see notes), and afterWrite renders that refresh.
var noteVerbs = nodeVerbs[knowledge.Note]{
	kind: func(a *app) *nodestore.Kind[knowledge.Note] {
		return a.notes(nil)
	},
	moveNode:     moveNote,
	removeNode:   removeNote,
	commandPath:  "know mv",
	flagNoun:     "Note",
	showCommand:  "know show",
	descriptor:   nodestore.NoteDescriptor(),
	writeResult:  noteWriteResult,
	removeResult: noteRemoveResult,
	idKind:       noteIDs,
	removeFailure: func(a *app, err error) error {
		return a.kindFailure(err, noteIDs)
	},
	afterWrite:  (*app).addSyncEffects,
	hasKV:       false,
	hasDropDeps: false,
	hasRefs:     true,
	mvHelp:      noteMvHelp,
	rmHelp:      noteRmHelp,
}

// newMvCommand builds capcom mv or know mv, as verbs says: it renames a node, moves it below
// another, or both. A rename keeps the old id as an Alias and rewrites every reference
// (verbs.descriptor's ref keys) that named the node; the node's subtree moves with it. capcom moves files with a
// plain file-system rename and never runs git.
func newMvCommand[T any](a *app, verbs nodeVerbs[T]) *cobra.Command {
	options := &mvOptions{}
	cmd := &cobra.Command{
		Use:         "mv <id|alias|prefix> [<new-id>] [--parent <id|alias|prefix|.>] [--if-match <etag>]",
		Short:       "Rename " + verbs.descriptor.NounPhrase + " or move it below another",
		Long:        verbs.mvHelp.long,
		Example:     verbs.mvHelp.example,
		Args:        cobra.RangeArgs(1, 2),
		Annotations: map[string]string{annotationIndex: indexRefresh},
		RunE: runE(func(cmd *cobra.Command, args []string) error {
			options.isReparented = cmd.Flags().Changed(flagParent)
			if len(args) == 1 && !options.isReparented {
				return output.UsageErrorf("%s needs a new id, --parent, or both", verbs.commandPath)
			}
			result, err := move(a, verbs, args, options)
			if err != nil {
				return err
			}
			return a.emit(cmd, result)
		}),
	}
	// Only the first argument completes: the second is a new id, which an existing one never is.
	cmd.ValidArgsFunction = completeIDs(verbs.idKind, 1)
	flags := cmd.Flags()
	flags.StringVar(
		&options.parent,
		flagParent,
		"",
		"move the "+verbs.flagNoun+" below this one; . moves it to the top of the tree",
	)
	a.completeFlag(cmd, flagParent, completeIDValue(verbs.idKind))
	flags.StringVar(
		&options.ifMatch,
		flagIfMatch,
		"",
		"only move when the file's etag is this one (see "+verbs.showCommand+")",
	)
	if verbs.hasKV {
		return a.withKV(cmd)
	}
	return cmd
}

// move moves the node args[0] names, through the kind's moveNode, to the new id args[1], when
// given, and below options.parent, when reparented. It refuses with conflict, before anything moves, when --if-match is set and is
// not the node file's etag, and, taking the move back, when a node file it rewrites changed while
// it ran. The result names the node's new id, path and etag and the Notes whose Refs the move
// rewrote (moveResult), with a warning for every tree problem that concerns neither the node, its
// new path nor the new parent, for every node file whose references or Refs could not be checked
// (movedUnreadWarnings), for an emptied old parent directory it could not remove and for every
// file it rewrote whose frontmatter comments it dropped (app.warnEffects); verbs.afterWrite
// then renders the write's Effects. The move is noted for the Tree lock warning under its old id
// and its new (app.noteKindWrite).
func move[T any](
	a *app,
	verbs nodeVerbs[T],
	args []string,
	options *mvOptions,
) (output.Result, error) {
	destination, err := moveDestination(args, options.parent, options.isReparented)
	if err != nil {
		return output.Result{}, err
	}
	moved, problems, err := verbs.moveNode(a, args[0], destination, options.ifMatch)
	if err != nil {
		return output.Result{}, a.kindFailure(err, verbs.idKind)
	}
	a.noteKindWrite(verbs.idKind, moved.OldID, moved.ID)
	result := moveResult(verbs, moved)
	indexWarnings, warnings := a.movedWarnings(moved, problems)
	a.indexWarnings = indexWarnings
	result.Warnings = append(result.Warnings, warnings...)
	knowledgeDir := a.store.Relative(a.store.KnowledgeDir())
	result.Warnings = append(result.Warnings, movedUnreadWarnings(verbs, moved, knowledgeDir)...)
	result.Warnings = append(result.Warnings, cleanupWarnings(moved.LeftInPlace)...)
	a.warnEffects(moved.ID, moved.Effects)
	if verbs.afterWrite != nil {
		verbs.afterWrite(a, &result, moved.Effects)
	}
	return result, nil
}

// newRmCommand builds capcom rm or know rm, as verbs says: it deletes one node file. A node with
// children, or whose children directory holds anything, is refused, so removal never leaves an
// orphan directory; with verbs.hasDropDeps, so is a node other nodes depend on, and --drop-deps
// removes those deps entries instead. Every other reference to the node is dropped, and its
// Aliases go with the file. capcom deletes the file itself and never runs git.
func newRmCommand[T any](a *app, verbs nodeVerbs[T]) *cobra.Command {
	options := &rmOptions{}
	use := "rm <id|alias|prefix> [--if-match <etag>]"
	if verbs.hasDropDeps {
		use += " [--" + flagDropDeps + "]"
	}
	cmd := &cobra.Command{
		Use:         use,
		Short:       "Remove " + verbs.descriptor.NounPhrase + " that has no children",
		Long:        verbs.rmHelp.long,
		Example:     verbs.rmHelp.example,
		Args:        cobra.ExactArgs(1),
		Annotations: map[string]string{annotationIndex: indexRefresh},
		RunE: runE(func(cmd *cobra.Command, args []string) error {
			result, err := remove(a, verbs, args[0], options)
			if err != nil {
				return err
			}
			return a.emit(cmd, result)
		}),
	}
	cmd.ValidArgsFunction = completeIDs(verbs.idKind, 1)
	flags := cmd.Flags()
	flags.StringVar(
		&options.ifMatch,
		flagIfMatch,
		"",
		"only remove when the file's etag is this one (see "+verbs.showCommand+")",
	)
	if verbs.hasDropDeps {
		flags.BoolVar(
			&options.shouldDropDeps,
			flagDropDeps,
			false,
			"remove the deps entries of the issues that depend on it instead of refusing",
		)
	}
	if verbs.hasKV {
		return a.withKV(cmd)
	}
	return cmd
}

// remove removes the node arg names through the kind's removeNode, which deletes its file together
// with the node's own children directory when that is empty, then the parent's children directory
// when the removal emptied it, and drops every other node's references naming it. It refuses
// before anything changes, see nodestore.Kind.Remove, and, taking the removal back, when a file it
// rewrites changed while it ran. The result names the removed file and the nodes whose references
// were dropped, with a warning for every tree problem that concerns neither the node nor its
// parent, for every node file whose references could not be checked, for every Note Ref the
// removal broke (app.brokenRefWarnings), for an emptied parent directory left in place and for
// every file it rewrote whose frontmatter comments it dropped (app.warnEffects);
// verbs.afterWrite then renders the write's Effects. The removal is noted for the Tree lock
// warning (app.noteKindWrite).
func remove[T any](
	a *app,
	verbs nodeVerbs[T],
	arg string,
	options *rmOptions,
) (output.Result, error) {
	removed, problems, err := verbs.removeNode(a, arg, options.ifMatch, options.shouldDropDeps)
	if err != nil {
		return output.Result{}, verbs.removeFailure(a, err)
	}
	a.noteKindWrite(verbs.idKind, removed.ID)
	result := verbs.removeResult(removed)
	result.Warnings = append(result.Warnings, a.unwarnedTreeProblems(problems)...)
	unread := unreadWarnings(removed.Unread, verbs.descriptor.RefKeys(), removed.ID)
	result.Warnings = append(result.Warnings, unread...)
	result.Warnings = append(result.Warnings, a.brokenRefWarnings(removed)...)
	result.Warnings = append(result.Warnings, cleanupWarnings(removed.LeftInPlace)...)
	a.warnEffects(removed.ID, removed.Effects)
	if verbs.afterWrite != nil {
		verbs.afterWrite(a, &result, removed.Effects)
	}
	return result, nil
}

const (
	// unreadFileReason is why a node file's references were not checked: it does not parse.
	unreadFileReason = "the file does not parse"
	// unwalkedDirReason is why no Note's Refs were checked: the Knowledge directory cannot be read.
	unwalkedDirReason = "the directory cannot be read"
)

// unreadWarnings renders one warning per node file in paths, which does not parse, so its entries
// naming the node id under every one of refKeys were not checked.
func unreadWarnings(paths []string, refKeys []string, id string) []string {
	warnings := make([]string, 0, len(paths))
	for _, path := range paths {
		warnings = append(warnings, unreadWarning(path, refKeys, id, unreadFileReason))
	}
	return warnings
}

// movedUnreadWarnings renders one warning per file moved could not check, naming only the keys
// left unchecked in it: a node file of the kind that does not parse (moved.Unread) left its
// reference fields unchecked, and its Refs too when the kind carries them (verbs.hasRefs); a Note
// moved.UnreadNotes names left only its Refs. moved.UnreadNotes may name knowledgeDir, the
// Knowledge directory relative to the working tree root, when it could not be walked: its warning
// says so instead of naming a file that does not parse.
func movedUnreadWarnings[T any](verbs nodeVerbs[T], moved nodestore.Moved, knowledgeDir string) []string {
	keys := verbs.descriptor.RefKeys()
	if verbs.hasRefs {
		keys = append(slices.Clone(keys), refsKey)
	}
	warnings := unreadWarnings(moved.Unread, keys, moved.OldID)
	for _, path := range moved.UnreadNotes {
		reason := unreadNoteReason(path, knowledgeDir)
		warnings = append(warnings, unreadWarning(path, []string{refsKey}, moved.OldID, reason))
	}
	return warnings
}

// unreadNoteReason is why the Refs of the Note at path were not checked: unwalkedDirReason when
// path is knowledgeDir, the Knowledge directory relative to the working tree root, which could not
// be walked, and unreadFileReason otherwise.
func unreadNoteReason(path string, knowledgeDir string) string {
	if path == knowledgeDir {
		return unwalkedDirReason
	}
	return unreadFileReason
}

// unreadWarning is the warning for path, whose entries naming the node id under every one of
// refKeys were not checked, for reason.
func unreadWarning(path string, refKeys []string, id string, reason string) string {
	return fmt.Sprintf("%s: %s not checked for %s: %s", path, joinKeys(refKeys), id, reason)
}

// joinKeys joins keys as a message lists them: "a", "a and b", "a, b and c".
func joinKeys(keys []string) string {
	if len(keys) < 2 {
		return strings.Join(keys, "")
	}
	return strings.Join(keys[:len(keys)-1], ", ") + " and " + keys[len(keys)-1]
}

// createNode writes the new node build returns under id, below parent when it is set, through the
// kind's node store, which refuses before build runs when id is invalid or already named, see
// nodestore.Kind.Create. The result names the new node's id, path and etag, with a warning for
// every tree problem that concerns neither the node's path nor its parent, unless the index
// refresh already warned about it, one per git conflict marker its body brought in
// (app.conflictMarkerWarnings); verbs.afterWrite then renders the write's Effects. The write is
// noted for the Tree lock warning (app.noteKindWrite).
func createNode[T any](
	a *app,
	verbs nodeVerbs[T],
	id string,
	parent string,
	build func() (T, error),
) (output.Result, error) {
	written, problems, err := verbs.kind(a).Create(id, parent, build)
	if err != nil {
		return output.Result{}, a.kindFailure(err, verbs.idKind)
	}
	a.noteKindWrite(verbs.idKind, written.ID)
	result := verbs.writeResult(written.ID, written.Path, written.ETag)
	result.Warnings = append(result.Warnings, a.unwarnedTreeProblems(problems)...)
	result.Warnings = append(result.Warnings, a.conflictMarkerWarnings(nodefile.ReadRegularFile, written.Path)...)
	if verbs.afterWrite != nil {
		verbs.afterWrite(a, &result, written.Effects)
	}
	return result, nil
}
