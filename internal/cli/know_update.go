package cli

import (
	"errors"
	"slices"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/ops"
	"github.com/airiclenz/capcom/internal/reflist"
)

// Flags of know update beyond those it shares with capcom update.
const (
	flagAddRef             = "add-ref"
	flagRemoveRef          = "remove-ref"
	flagRetire             = "retire"
	flagUnretire           = "unretire"
	flagAddSupersededBy    = "add-superseded-by"
	flagRemoveSupersededBy = "remove-superseded-by"
)

// knowUpdateOptions holds the flags of one capcom know update.
type knowUpdateOptions struct {
	title            string
	addLabels        []string
	removeLabels     []string
	addRefs          []string
	removeRefs       []string
	isRetiring       bool
	isUnretiring     bool
	addSuccessors    []string
	removeSuccessors []string
	body             string
	bodyFile         string
	bodyAppend       []string
	bodyAppendFile   string
	replaceOld       []string
	replaceNew       []string
	ifMatch          string
}

// Help text of capcom know update.
const (
	knowUpdateLong = "Change one Note; only the flags given change anything, and at least one is required.\n\n" +
		"--title, --add-label, --remove-label, --add-ref and --remove-ref edit its frontmatter; an " +
		"--add-ref inside the git directory is refused, since a clone never has it, and one that does " +
		"not resolve here, or that git ignores, is written with a warning, as capcom check fails on " +
		"it.\n\n" +
		"--retire marks it retired, so it and its subtree leave browsing, --unretire clears that, and " +
		"--add-superseded-by names the Notes that replace it.\n\n" +
		"--body, taken literally, or --body-file replaces the whole body, --body-append and " +
		"--body-append-file add to it, and " +
		"--body-replace-old with --body-replace-new replaces text that occurs exactly once.\n\n" +
		"--body-append and the --body-replace-old/--body-replace-new pair repeat: every pair applies " +
		"in order, each against the body the pairs before it left, then every append in order, and " +
		"when one pair fails nothing is written.\n\n" +
		"It prints the Note's id, path and new etag."
	knowUpdateExample = "  capcom know update release-steps --add-label release --if-match <etag>   # etag from know show\n" +
		"  capcom know update adr-0012 --retire --add-superseded-by adr-0031   # replaced in whole\n" +
		"  capcom know update release-steps --body-append \"Run the gate first.\"   # add to the body\n" +
		"  capcom know update release-steps --body-replace-old \"v1\" --body-replace-new \"v2\" --body-replace-old \"draft\" --body-replace-new \"final\"   # pairs apply in order\n" +
		"  capcom know update release-steps --body \"Tag only after the gate passes.\"   # replace the whole body\n" +
		"  capcom know update release-steps --body-file notes.md   # the whole body from a file"
)

// noteInputs is what know update reads before it touches the Note: the whole new body of --body or
// --body-file and the text of --body-append-file.
type noteInputs struct {
	body       string
	appendFile string
}

// successorWords words know update's refusal of a Note superseded by itself.
var successorWords = refusalWords{self: "%s cannot be superseded by itself"}

// newKnowUpdateCommand changes the title, labels, refs, retired flag, superseded-by list and body
// of one Note. Only the flags given change anything. --body and --body-file each replace the whole
// body and so exclude each other and the flags that edit it; --retire excludes --unretire.
func (a *app) newKnowUpdateCommand() *cobra.Command {
	options := &knowUpdateOptions{}
	cmd := &cobra.Command{
		Use:               "update <id|alias|prefix>",
		Short:             "Change a Note's title, labels, refs, retirement or body",
		Long:              knowUpdateLong,
		Example:           knowUpdateExample,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeNoteIDs(1),
		Annotations:       map[string]string{annotationIndex: indexRefresh},
		RunE: runE(func(cmd *cobra.Command, args []string) error {
			if !hasAnyFlag(cmd, flagTitle, flagAddLabel, flagRemoveLabel, flagAddRef, flagRemoveRef,
				flagRetire, flagUnretire, flagAddSupersededBy, flagRemoveSupersededBy,
				flagBody, flagBodyFile, flagBodyAppend, flagBodyAppendFile, flagBodyReplaceOld) {
				return output.UsageErrorf("know update needs at least one flag that changes the Note")
			}
			if err := options.bodyEdits().checkPairs(); err != nil {
				return err
			}
			inputs, err := readNoteInputs(cmd, options)
			if err != nil {
				return err
			}
			result, err := a.updateNote(cmd, args[0], options, inputs)
			if err != nil {
				return err
			}
			return a.emit(cmd, result)
		}),
	}
	flags := cmd.Flags()
	flags.StringVar(&options.title, flagTitle, "", "new title")
	flags.StringSliceVar(&options.addLabels, flagAddLabel, nil, "labels to add")
	flags.StringSliceVar(&options.removeLabels, flagRemoveLabel, nil, "labels to remove")
	flags.StringArrayVar(&options.addRefs, flagAddRef, nil, "a path or path#symbol to add to the refs; repeat for more")
	flags.StringArrayVar(&options.removeRefs, flagRemoveRef, nil, "a ref to remove; repeat for more")
	flags.BoolVar(&options.isRetiring, flagRetire, false, "mark the Note retired: it and its subtree leave browsing")
	flags.BoolVar(&options.isUnretiring, flagUnretire, false, "clear the Note's retired mark")
	flags.StringArrayVar(&options.addSuccessors, flagAddSupersededBy, nil,
		"the id, alias or prefix of a Note that replaces this one; repeat for more")
	flags.StringArrayVar(&options.removeSuccessors, flagRemoveSupersededBy, nil,
		"the id, alias or prefix of a superseded-by entry to remove; repeat for more")
	a.completeFlag(cmd, flagAddSupersededBy, completeIDValue(noteIDs))
	a.completeFlag(cmd, flagRemoveSupersededBy, completeIDValue(noteIDs))
	flags.StringVar(&options.body, flagBody, "", "the whole new markdown body, taken literally")
	flags.StringVar(&options.bodyFile, flagBodyFile, "", "file holding the whole new markdown body; - reads stdin")
	flags.StringArrayVar(&options.bodyAppend, flagBodyAppend, nil,
		"text to append to the body, taken literally; repeat to append several in order")
	flags.StringVar(&options.bodyAppendFile, flagBodyAppendFile, "", "file to append to the body; - reads stdin")
	flags.StringArrayVar(&options.replaceOld, flagBodyReplaceOld, nil,
		"body text to replace; must occur exactly once; repeat with --body-replace-new for several pairs")
	flags.StringArrayVar(&options.replaceNew, flagBodyReplaceNew, nil,
		"text that replaces the --body-replace-old in the same position")
	flags.StringVar(&options.ifMatch, flagIfMatch, "", "only write when the file's etag is this one (see know show)")
	cmd.MarkFlagsMutuallyExclusive(flagBodyAppend, flagBodyAppendFile)
	cmd.MarkFlagsMutuallyExclusive(flagBodyFile, flagBodyAppend)
	cmd.MarkFlagsMutuallyExclusive(flagBodyFile, flagBodyAppendFile)
	cmd.MarkFlagsMutuallyExclusive(flagBodyFile, flagBodyReplaceOld)
	cmd.MarkFlagsMutuallyExclusive(flagBody, flagBodyFile)
	cmd.MarkFlagsMutuallyExclusive(flagBody, flagBodyAppend)
	cmd.MarkFlagsMutuallyExclusive(flagBody, flagBodyAppendFile)
	cmd.MarkFlagsMutuallyExclusive(flagBody, flagBodyReplaceOld)
	cmd.MarkFlagsRequiredTogether(flagBodyReplaceOld, flagBodyReplaceNew)
	cmd.MarkFlagsMutuallyExclusive(flagRetire, flagUnretire)
	return cmd
}

// readNoteInputs takes the text of --body and reads the files --body-file and --body-append-file
// name, each only when given.
func readNoteInputs(cmd *cobra.Command, options *knowUpdateOptions) (noteInputs, error) {
	var inputs noteInputs
	var err error
	if cmd.Flags().Changed(flagBody) {
		inputs.body = options.body
	}
	if cmd.Flags().Changed(flagBodyFile) {
		if inputs.body, err = readTextInput(cmd, flagBodyFile, options.bodyFile); err != nil {
			return noteInputs{}, err
		}
	}
	if cmd.Flags().Changed(flagBodyAppendFile) {
		if inputs.appendFile, err = readTextInput(cmd, flagBodyAppendFile, options.bodyAppendFile); err != nil {
			return noteInputs{}, err
		}
	}
	return inputs, nil
}

// updateNote changes the Note arg names through ops.Notes.Update, which resolves arg through the
// index, refuses with conflict when --if-match is set and is not the file's etag, applies the
// flags to the parsed Note, then validates and writes the result atomically (Kind.Edit), whose
// sync hook (see noteOps) then refreshes a stale capcom block of the configured block file. A
// superseded-by edit resolves arg through the index first. Every failure of the edit itself names
// the Note file: a superseded-by edit reflist refuses is typed by refusalFailure (successorFailure),
// the rest as app.written types them. An edit whose written file carries a retired or
// superseded-by line fails in a store below format 3, writing nothing, and names capcom upgrade
// (Kind.Edit, ADR 0019). The result warns of every added --add-ref that does not resolve here or
// that git ignores.
func (a *app) updateNote(
	cmd *cobra.Command,
	arg string,
	options *knowUpdateOptions,
	inputs noteInputs,
) (output.Result, error) {
	updated, err := a.noteOps().Update(arg, options.ifMatch, options.noteUpdate(cmd, inputs))
	written, err := a.written(noteIDs, updated.Written, a.successorFailure(err))
	if err != nil {
		return output.Result{}, err
	}
	result := noteWriteResult(written.ID, written.Path, written.ETag)
	result.Warnings = append(result.Warnings, refWarnings(updated.Unresolved, written.Path)...)
	a.addSyncEffects(&result, written.Effects)
	return result, nil
}

// successorFailure words err, a failure of ops.Notes.Update, when it is a superseded-by edit
// reflist refused: the *ops.ChangeError then carries the refusal as refusalFailure types it with
// no path, which app.written places at the Note file. Any other err is returned as it is.
func (a *app) successorFailure(err error) error {
	var change *ops.ChangeError
	var refusal *reflist.Refusal
	if !errors.As(err, &change) || !errors.As(change.Err, &refusal) {
		return err
	}
	return &ops.ChangeError{Path: change.Path, Err: a.refusalFailure(change.Err, noteIDs, "", successorWords)}
}

// noteResolver resolves a Note argument through the index: the Resolver of the Knowledge tree's
// node store.
type noteResolver struct {
	index *index.Index
}

// Resolve resolves arg to the Note it names, failing as index.Index.ResolveNote does.
func (r noteResolver) Resolve(arg string) (nodestore.Target, error) {
	entry, err := r.index.ResolveNote(arg)
	if err != nil {
		return nodestore.Target{}, err
	}
	return nodestore.Target{ID: entry.ID, Path: entry.Path}, nil
}

// noteUpdate returns the ops.NoteUpdate of the changed flags, with inputs as read: the whole body
// of --body or --body-file, and the --body-append-file text after every --body-append.
func (o *knowUpdateOptions) noteUpdate(cmd *cobra.Command, inputs noteInputs) ops.NoteUpdate {
	flags := cmd.Flags()
	update := ops.NoteUpdate{
		AddLabels:        o.addLabels,
		RemoveLabels:     o.removeLabels,
		AddRefs:          o.addRefs,
		RemoveRefs:       o.removeRefs,
		AddSuccessors:    o.addSuccessors,
		RemoveSuccessors: o.removeSuccessors,
		Replacements:     o.bodyEdits().replacements(),
		Appends:          o.bodyAppend,
	}
	if flags.Changed(flagTitle) {
		update.Title = &o.title
	}
	if o.isRetiring || o.isUnretiring {
		isRetired := o.isRetiring
		update.IsRetired = &isRetired
	}
	if flags.Changed(flagBody) || flags.Changed(flagBodyFile) {
		update.Body = &inputs.body
	}
	if flags.Changed(flagBodyAppendFile) {
		update.Appends = append(slices.Clone(o.bodyAppend), inputs.appendFile)
	}
	return update
}

// bodyEdits returns the --body-replace-old/--body-replace-new pairs and the --body-append texts
// of the know update, in the order given.
func (o *knowUpdateOptions) bodyEdits() bodyEdits {
	return bodyEdits{olds: o.replaceOld, news: o.replaceNew, appends: o.bodyAppend}
}
