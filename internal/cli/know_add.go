package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/agents"
	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/knowledge"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/ops"
)

// Flags of capcom know add.
const (
	flagRef = "ref"
)

// Help text of capcom know add.
const (
	knowAddLong = "Add a Note with the id given by --id, a kebab slug of 1 to 4 words that capcom never " +
		"generates, and the title given by --title; both are required.\n\n" +
		"--parent files it below another Note, and --label and --ref set its Labels and Refs. Its " +
		"markdown body comes from --body, taken literally, or --body-file, which reads a file, - for " +
		"stdin; the two exclude each other.\n\n" +
		"A --ref inside the git directory is refused, since a clone never has it; one that does not " +
		"resolve here, or that git ignores, is written with a warning, as capcom check fails on it.\n\n" +
		"It prints the new Note's id, path and etag, and a refreshed line when it rewrote the capcom " +
		"block in the file agents.file names (AGENTS.md by default)."
	knowAddExample = "  capcom know add --id release-steps --title \"How a release is cut\" --ref docs/releasing.md   # a Note that depends on a file\n" +
		"  capcom know add --id release-tags --parent release-steps --title \"Tagging a release\" --label release   # below release-steps\n" +
		"  capcom know add --id release-gate --title \"The release gate\" --body \"Run the gate before tagging.\"   # body inline\n" +
		"  capcom know add --id adr-0031 --title \"ADR 0031: one index per worktree\" --body-file -   # body from stdin"
)

// kindNoteWrite is the --json kind of every command that writes a Note.
const kindNoteWrite = "note-write"

// knowAddOptions holds the flags of one capcom know add.
type knowAddOptions struct {
	id       string
	title    string
	parent   string
	labels   []string
	refs     []string
	body     string
	bodyFile string
}

// newKnowAddCommand writes a new Note file. The id is always the caller's choice, never generated.
func (a *app) newKnowAddCommand() *cobra.Command {
	options := &knowAddOptions{}
	cmd := &cobra.Command{
		Use:         "add --id <slug> --title <title>",
		Short:       "Add a Note with a chosen id",
		Long:        knowAddLong,
		Example:     knowAddExample,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annotationIndex: indexRefresh},
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			result, err := a.addNote(cmd, options)
			if err != nil {
				return err
			}
			return a.emit(cmd, result)
		}),
	}
	flags := cmd.Flags()
	flags.StringVar(&options.id, flagID, "", "the new Note's id: a kebab slug of 1 to 4 words (required)")
	flags.StringVar(&options.title, flagTitle, "", "the Note's title (required)")
	flags.StringVar(&options.parent, flagParent, "", "add the Note below this one")
	a.completeFlag(cmd, flagParent, completeIDValue(noteIDs))
	flags.StringSliceVar(&options.labels, flagLabel, nil, "labels; repeat or separate with commas")
	flags.StringArrayVar(&options.refs, flagRef, nil, "a path or path#symbol the Note depends on; repeat for more")
	flags.StringVar(&options.body, flagBody, "", "the markdown body, taken literally")
	flags.StringVar(&options.bodyFile, flagBodyFile, "", "file holding the markdown body; - reads stdin")
	_ = cmd.MarkFlagRequired(flagID)    // fails only for an undefined flag
	_ = cmd.MarkFlagRequired(flagTitle) // fails only for an undefined flag
	cmd.MarkFlagsMutuallyExclusive(flagBody, flagBodyFile)
	return cmd
}

// addNote adds the Note the flags describe through ops.Notes.Add, which refuses a malformed --ref,
// or one inside the git directory, before the Note's id is weighed against the tree, and reads the
// body last. It reports the etag of the bytes written, with a warning for every tree problem that
// concerns neither the Note's path nor its parent, unless the index refresh already warned about
// it, one per git conflict marker its body brought in (app.conflictMarkerWarnings), then the
// outcome of the sync hook (addSyncEffects) and a warning for every --ref that does not resolve
// here or that git ignores. A Note added at the top of the tree refreshes a stale capcom block of
// the configured block file through the sync hook (see noteOps). The write is noted for the Tree
// lock warning (app.noteKindWrite).
func (a *app) addNote(cmd *cobra.Command, options *knowAddOptions) (output.Result, error) {
	written, err := a.noteOps().Add(ops.NewNote{
		ID:     options.id,
		Parent: options.parent,
		Title:  options.title,
		Labels: options.labels,
		Refs:   options.refs,
		Body:   func() (string, error) { return newNoteBody(cmd, options) },
	})
	if err != nil {
		return output.Result{}, a.kindFailure(err, noteIDs)
	}
	a.noteKindWrite(noteIDs, written.ID)
	result := noteWriteResult(written.ID, written.Path, written.ETag)
	result.Warnings = append(result.Warnings, a.unwarnedTreeProblems(written.Problems)...)
	result.Warnings = append(result.Warnings, a.conflictMarkerWarnings(nodefile.ReadRegularFile, written.Path)...)
	a.addSyncEffects(&result, written.Effects)
	result.Warnings = append(result.Warnings, refWarnings(written.Unresolved, written.Path)...)
	return result, nil
}

// refWarnings renders the Findings an ops.Notes write reports on the Refs it added as warnings at
// notePath, the Note file written: "path: ref "<ref>": message", one per Ref.
func refWarnings(findings []knowledge.Finding, notePath string) []string {
	warnings := make([]string, 0, len(findings))
	for _, finding := range findings {
		finding.Path = notePath
		warnings = append(warnings, finding.String())
	}
	return warnings
}

// noteWriteResult is the result of a command that wrote a Note: its id, path and new etag.
func noteWriteResult(id string, path string, etag string) output.Result {
	return output.Result{
		Kind: kindNoteWrite,
		Data: map[string]string{"id": id, "path": path, "etag": etag},
		Text: fmt.Sprintf("id: %s\npath: %s\netag: %s\n", id, path, etag),
	}
}

// notes is the node store of the Knowledge tree, resolving Note arguments through resolver, with
// syncAgents as its sync hook: each Note write that may have changed the Knowledge top level (a
// Create at the top, and every Edit, Move and Remove) refreshes the capcom block of the configured
// block file (agents.file, AGENTS.md by default), so check stays green.
func (a *app) notes(resolver nodestore.Resolver) *nodestore.Kind[knowledge.Note] {
	return nodestore.Notes(a.store, resolver).WithSync(a.syncAgents)
}

// noteOps returns the shared Note writes (internal/ops) on the store, resolving references through
// the index, with syncAgents as their sync hook, as notes has.
func (a *app) noteOps() *ops.Notes {
	return ops.NewNotes(a.store, a.issueIndex, a.syncAgents)
}

// syncAgents refreshes the capcom block of the configured block file, reporting whether it was
// stale and so rewritten. Only a stale block is rewritten; a block file without the block is left
// alone.
func (a *app) syncAgents() (bool, error) {
	status, err := syncAgentsBlock(a.store, agents.ModeRefresh)
	if err != nil {
		return false, err
	}
	return status.State == agents.StateStale, nil
}

// addSyncEffects renders the outcome of the block file sync hook a Note write ran (see notes) onto
// result, a noteWriteResult, a noteRemoveResult or the moveResult of know mv. The Note is already
// written, so a failed refresh is a warning, not a failed command; a refresh is reported in the
// text, naming the configured block file, and as an agents key in the --json data.
func (a *app) addSyncEffects(result *output.Result, effects nodestore.Effects) {
	if effects.SyncFailure != nil {
		warning := flatten(agentsFailure(effects.SyncFailure).Error()) + "; the capcom block was not refreshed"
		result.Warnings = append(result.Warnings, warning)
		return
	}
	if !effects.IsSynced {
		return
	}
	switch data := result.Data.(type) {
	case map[string]string:
		data["agents"] = blockRefreshed
	case *noteRemoveData:
		data.Agents = blockRefreshed
	case *moveData:
		data.Agents = blockRefreshed
	}
	result.Text += "refreshed: " + a.store.Config.Agents.File + "\n"
}

// newNoteBody returns the text of --body, or of the --body-file when one is given: the text
// ops.Notes.Add shapes into the new Note's body.
func newNoteBody(cmd *cobra.Command, options *knowAddOptions) (string, error) {
	if options.bodyFile == "" {
		return options.body, nil
	}
	return readTextInput(cmd, flagBodyFile, options.bodyFile)
}
