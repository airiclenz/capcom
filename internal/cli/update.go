package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/frontmatter"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/ops"
)

// flagNoStanding clears the standing mark of the issue capcom update changes.
const flagNoStanding = "no-standing"

// updateAcceptanceWarning is the warning of an update whose body edits leave the issue without an
// Acceptance section; it takes the issue's id twice.
const updateAcceptanceWarning = `%s has no ## Acceptance section: add one with capcom update %s --body-append <text>`

// idPlaceholder stands in a hint for an issue id the failure does not know.
const idPlaceholder = "<id>"

// updateOptions holds the flags of one capcom update.
type updateOptions struct {
	title          string
	status         string
	issueType      string
	priority       int
	plan           string
	addLabels      []string
	removeLabels   []string
	bodyAppend     []string
	bodyAppendFile string
	replaceOld     []string
	replaceNew     []string
	ifMatch        string
	isStanding     bool
	isNotStanding  bool
	ext            []string
}

// The help text of capcom update.
const (
	updateLong = "Change an Issue's fields, labels or body in place; at least one flag that changes the Issue " +
		"is required.\n\n" +
		"--status moves it between statuses that are not closed: close and reopen cross into and out " +
		"of the closed categories.\n\n" +
		"--body-append and --body-append-file (- reads stdin) add to the end of the body, and " +
		"--body-replace-old with --body-replace-new replaces text that must occur exactly once.\n\n" +
		"--body-append and the --body-replace-old/--body-replace-new pair repeat: every pair applies " +
		"in order, each against the body the pairs before it left, then every append in order, and " +
		"when one pair fails nothing is written.\n\n" +
		"An update that edits the body of an open Issue that is not standing and leaves it without an " +
		"Acceptance section draws a warning.\n\n" +
		"--standing marks the Issue a standing Parent that only groups its children: it is never " +
		"Ready, and while it is marked a --status in the doing category is refused, as is close.\n\n" +
		"An Issue that is closed or in the doing category cannot be marked.\n\n" +
		"--no-standing clears the mark, and is applied before --status, so one call can clear it and " +
		"claim the Issue.\n\n" +
		"In a store below format 5, an update that leaves a standing line in the Issue fails, writes " +
		"nothing and names capcom upgrade --format 5: whether to raise the store's format for " +
		"everyone is the user's decision.\n\n" +
		"--ext key=value sets a key of the Issue's ext map, text another program keeps on it that " +
		"capcom never interprets, and --ext key= removes the key; it repeats, the last for a key " +
		"winning, and every key it does not name stays as it is. In a store below format 8, --ext " +
		"fails, writes nothing and names capcom upgrade.\n\n" +
		"--if-match refuses the write when the file no longer has the etag show printed.\n\n" +
		"capcom writes the frontmatter in canonical form, so comments in it are not kept; a write " +
		"that drops one warns, naming the file.\n\n" +
		"It prints the Issue's id, path and new etag."
	updateExample = "  capcom update login-timeout-race --priority 1 --add-label owner-run\n" +
		"  capcom update login-timeout-race --status active   # claim it: a status in the doing category\n" +
		"  capcom update login-timeout-race --body-append \"Seen on Safari only.\"\n" +
		"  capcom update login-timeout-race --body-replace-old \"Safari only\" --body-replace-new \"Safari and Firefox\"\n" +
		"  capcom update login-timeout-race --body-replace-old \"P2\" --body-replace-new \"P1\" --body-replace-old \"todo\" --body-replace-new \"done\"   # pairs apply in order\n" +
		"  capcom update feature-requests --standing   # only groups its children: never Ready\n" +
		"  capcom update feature-requests --no-standing --status active   # clear the mark and claim it\n" +
		"  capcom update renew-domain --ext due=2027-01-10 --ext start=   # set due, remove start"
)

// newUpdateCommand changes the fields and body of one issue. Only the flags given change
// anything; a status change into or out of a closed category is refused, since close and reopen
// own those moves.
func (a *app) newUpdateCommand() *cobra.Command {
	options := &updateOptions{}
	cmd := &cobra.Command{
		Use:               "update <id|alias|prefix>",
		Short:             "Change an issue's fields or body",
		Long:              updateLong,
		Example:           updateExample,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeIssueIDs(1),
		Annotations:       map[string]string{annotationIndex: indexRefresh},
		RunE: runE(func(cmd *cobra.Command, args []string) error {
			if !hasAnyFlag(cmd, flagTitle, flagStatus, flagType, flagPriority, flagPlan, flagAddLabel,
				flagRemoveLabel, flagBodyAppend, flagBodyAppendFile, flagBodyReplaceOld, flagStanding,
				flagNoStanding, flagExt) {
				return output.UsageErrorf("update needs at least one flag that changes the issue")
			}
			if err := options.bodyEdits().checkPairs(); err != nil {
				return err
			}
			written, err := a.updateIssue(cmd, args[0], options)
			if err != nil {
				return err
			}
			result := writeResult(written.ID, written.Path, written.ETag)
			if hasAnyFlag(cmd, flagBodyAppend, flagBodyAppendFile, flagBodyReplaceOld) {
				result.Warnings = a.acceptanceWarnings(nodefile.ReadRegularFile, written.ID, written.Path,
					updateAcceptanceWarning)
			}
			if cmd.Flags().Changed(flagPlan) {
				result.Warnings = append(result.Warnings,
					missingPlanWarnings(written.Path, a.ops().MissingPlan(options.plan))...)
			}
			return a.emit(cmd, result)
		}),
	}
	flags := cmd.Flags()
	flags.StringVar(&options.title, flagTitle, "", "new title")
	flags.StringVar(&options.status, flagStatus, "", "new status, not in a closed category (use close or reopen)")
	a.completeFlag(cmd, flagStatus, completeStatuses(isOpenCategory))
	flags.StringVar(&options.issueType, flagType, "", "new type")
	a.completeFlag(cmd, flagType, completeTypes)
	flags.IntVar(&options.priority, flagPriority, 0, "new priority, 0 (most urgent) to 4")
	flags.StringVar(&options.plan, flagPlan, "", "new plan basename; empty clears it")
	flags.StringSliceVar(&options.addLabels, flagAddLabel, nil, "labels to add")
	flags.StringSliceVar(&options.removeLabels, flagRemoveLabel, nil, "labels to remove")
	flags.StringArrayVar(&options.bodyAppend, flagBodyAppend, nil,
		"text to append to the body, taken literally; repeat to append several in order")
	flags.StringVar(&options.bodyAppendFile, flagBodyAppendFile, "", "file to append to the body; - reads stdin")
	flags.StringArrayVar(&options.replaceOld, flagBodyReplaceOld, nil,
		"body text to replace; must occur exactly once; repeat with --body-replace-new for several pairs")
	flags.StringArrayVar(&options.replaceNew, flagBodyReplaceNew, nil,
		"text that replaces the --body-replace-old in the same position")
	flags.StringVar(&options.ifMatch, flagIfMatch, "", "only write when the file's etag is this one (see show)")
	flags.BoolVar(&options.isStanding, flagStanding, false, "mark the issue standing: it only groups its children")
	flags.BoolVar(&options.isNotStanding, flagNoStanding, false, "clear the issue's standing mark")
	flags.StringArrayVar(&options.ext, flagExt, nil, extFlagUsage)
	cmd.MarkFlagsMutuallyExclusive(flagBodyAppend, flagBodyAppendFile)
	cmd.MarkFlagsMutuallyExclusive(flagStanding, flagNoStanding)
	cmd.MarkFlagsRequiredTogether(flagBodyReplaceOld, flagBodyReplaceNew)
	return a.withKV(cmd)
}

// updateIssue applies the changed flags to the issue arg names through ops.UpdateIssue, which
// checks their values before arg resolves and reads --body-append-file only once they pass. A flag
// that changes nothing, such as --no-standing=false, still passes hasAnyFlag, so an update the
// flags leave empty rewrites the issue as it is rather than meet ops' no-change refusal. An --ext
// that is no key=value fails before anything is read.
func (a *app) updateIssue(cmd *cobra.Command, arg string, options *updateOptions) (nodestore.Written, error) {
	change, err := issueUpdate(cmd, options)
	if err != nil {
		return nodestore.Written{}, err
	}
	if change.IsEmpty() {
		return a.editIssue(arg, options.ifMatch, func(target issue.Issue) (issue.Issue, error) {
			return target, nil
		})
	}
	written, err := a.ops().UpdateIssue(arg, options.ifMatch, change)
	var value *ops.ValueError
	if errors.As(err, &value) {
		return nodestore.Written{}, valueFailure(err, invalidErrorf)
	}
	return a.written(issueIDs, written, err)
}

// issueUpdate returns the ops.IssueUpdate the changed flags describe, refusing an --ext that is no
// key=value. --standing sets the mark it gives, and --no-standing clears it unless given false; the
// two are mutually exclusive.
func issueUpdate(cmd *cobra.Command, options *updateOptions) (ops.IssueUpdate, error) {
	flags := cmd.Flags()
	edits := options.bodyEdits()
	ext, err := parseExtFlags(options.ext)
	if err != nil {
		return ops.IssueUpdate{}, err
	}
	change := ops.IssueUpdate{
		AddLabels:    options.addLabels,
		RemoveLabels: options.removeLabels,
		Replacements: edits.replacements(),
		Appends:      edits.appends,
		SetExt:       ext.set,
		UnsetExt:     ext.unset,
	}
	if flags.Changed(flagTitle) {
		change.Title = &options.title
	}
	if flags.Changed(flagStatus) {
		change.Status = &options.status
	}
	if flags.Changed(flagType) {
		change.Type = &options.issueType
	}
	if flags.Changed(flagPriority) {
		change.Priority = &options.priority
	}
	if flags.Changed(flagPlan) {
		change.Plan = &options.plan
	}
	switch {
	case flags.Changed(flagStanding):
		change.IsStanding = &options.isStanding
	case flags.Changed(flagNoStanding) && options.isNotStanding:
		isStanding := false
		change.IsStanding = &isStanding
	}
	if flags.Changed(flagBodyAppendFile) {
		change.AppendText = func() (string, error) {
			return readTextInput(cmd, flagBodyAppendFile, options.bodyAppendFile)
		}
	}
	return change, nil
}

// bodyEdits returns the --body-replace-old/--body-replace-new pairs and the --body-append texts
// of the update, in the order given.
func (o *updateOptions) bodyEdits() bodyEdits {
	return bodyEdits{olds: o.replaceOld, news: o.replaceNew, appends: o.bodyAppend}
}

// statusChangeFailure types a refusal from issue.SetStatus, issue.SetStanding, issue.Close or
// issue.Reopen as invalid, worded for the commands: the wording stays here because the hints name
// the update, close and reopen verbs. id names the issue in the hint, such as the update that
// clears a standing issue's mark; an empty id stays the <id> placeholder. Any other error, such as
// a failure to name the Log entry's author, is invalid with its own message.
func statusChangeFailure(id string, err error) error {
	var refusal *issue.StatusError
	if !errors.As(err, &refusal) {
		return output.Errorf(output.CodeInvalid, "%s", err.Error())
	}
	if id == "" {
		id = idPlaceholder
	}
	switch {
	case errors.Is(refusal, issue.ErrLeavesClosed):
		return &output.Error{
			Code:    output.CodeInvalid,
			Message: fmt.Sprintf("status %q is closed; only a reopen moves the issue out of it", refusal.Status),
			Hint:    fmt.Sprintf("capcom reopen %s --%s <text>", id, flagReason),
		}
	case errors.Is(refusal, issue.ErrEntersClosed):
		return &output.Error{
			Code: output.CodeInvalid,
			Message: fmt.Sprintf(
				"status %q is in the %s category; only a close moves the issue into it",
				refusal.Status,
				refusal.Category,
			),
			Hint: fmt.Sprintf("capcom close %s --%s <text>", id, flagReason),
		}
	case errors.Is(refusal, issue.ErrNotClosed):
		return output.Errorf(
			output.CodeInvalid,
			"status %q is in the %s category, so the issue is not closed; only a closed issue can be reopened",
			refusal.Status,
			refusal.Category,
		)
	case errors.Is(refusal, issue.ErrStanding):
		return &output.Error{
			Code:    output.CodeInvalid,
			Message: "the issue is standing: it only groups its children and is never claimed or closed",
			Hint:    fmt.Sprintf("capcom update %s --%s", id, flagNoStanding),
		}
	case errors.Is(refusal, issue.ErrStandingNotOpen):
		return output.Errorf(
			output.CodeInvalid,
			"status %q is in the %s category; only an issue that is neither closed nor in the doing category can be marked standing",
			refusal.Status,
			refusal.Category,
		)
	}
	return output.Errorf(output.CodeInvalid, "%s", err.Error())
}

// hasAnyFlag reports whether any of the named flags was given.
func hasAnyFlag(cmd *cobra.Command, names ...string) bool {
	for _, name := range names {
		if cmd.Flags().Changed(name) {
			return true
		}
	}
	return false
}

// refusedReadOp is the Op of the *fs.PathError nodefile.ReadRegularFile refuses a node file with,
// the words a refused read fails in.
const refusedReadOp = "read"

// readNodeFile reads the node file at path, relative to the working tree root with forward slashes
// (an index entry's Path), through reader, the Kind reader of its kind. A file that cannot be read,
// refused unread (not a regular file, or larger than 1 MiB) or not, is an invalid-input error at
// path, worded as nodefile.ReadRegularFile's *fs.PathError naming the file. A file that does not
// parse fails nothing here: its Reading carries the finding.
func readNodeFile[T any](a *app, reader nodestore.Reader[T], path string) (nodestore.Reading[T], error) {
	absolute := a.absoluteIssuePath(path)
	reading, err := reader.Read(absolute, path)
	if err == nil && !reading.IsRead() {
		refusal := errors.New(reading.Refusal[0].Message)
		err = &fs.PathError{Op: refusedReadOp, Path: absolute, Err: refusal}
	}
	if err != nil {
		return nodestore.Reading[T]{}, &output.Error{Code: output.CodeInvalid, Path: path, Message: err.Error()}
	}
	return reading, nil
}

// parseNodeFile reads the node file at path through reader as readNodeFile does, and fails as
// invalid at its file and line when the file does not parse. A field or alias finding fails
// nothing: the Reading keeps it, and the index already leaves such a file out.
func parseNodeFile[T any](a *app, reader nodestore.Reader[T], path string) (nodestore.Reading[T], error) {
	reading, err := readNodeFile(a, reader, path)
	if err != nil {
		return nodestore.Reading[T]{}, err
	}
	if !reading.IsParsed() {
		return nodestore.Reading[T]{}, a.parseFailure(reading.Parse[0])
	}
	return reading, nil
}

// absoluteIssuePath turns path, relative to the working tree root with forward slashes, into a
// native absolute path.
func (a *app) absoluteIssuePath(path string) string {
	return filepath.Join(a.store.WorktreeRoot, filepath.FromSlash(path))
}

// frontmatterFailure types an issue or Note file that cannot be parsed: invalid, at its file and
// line, both the path and the message naming the file relative to the working tree root. A path
// the parser was given relative, an index entry's, is kept as it is.
func (a *app) frontmatterFailure(err error) error {
	var failure *frontmatter.Error
	if errors.As(err, &failure) {
		return &output.Error{
			Code:    output.CodeInvalid,
			Path:    a.store.Relative(failure.Path),
			Line:    failure.Line,
			Message: a.worktreeRelativeText(failure.Message),
		}
	}
	return output.AsError(err)
}

// parseFailure types finding, the parse finding of a node file that does not parse, as
// frontmatterFailure types the parser's error: invalid, at its file and line, both the path and
// the message naming the file relative to the working tree root.
func (a *app) parseFailure(finding diagnose.Finding) error {
	return &output.Error{
		Code:    output.CodeInvalid,
		Path:    a.store.Relative(finding.Path),
		Line:    finding.Line,
		Message: a.worktreeRelativeText(finding.Message),
	}
}
