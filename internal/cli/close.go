package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/ops"
)

// Flags of close and reopen; --status is shared with list and update.
const flagReason = "reason"

// Outcomes of closing one issue, the STATUS of its --kv record.
const (
	outcomeClosed        = "closed"
	outcomeAlreadyClosed = "already_closed"
)

// statusOptions holds the flags of one close or reopen.
type statusOptions struct {
	reason string
	status string
}

// closeData is one argument of close in the --json data: the issue it resolved to (the argument
// itself when it resolved to none) and what closing it did. Path and ETag are set when the issue
// was found; Path is where the file is after the command, and ETag its etag then. NowReady names the todo issues this
// argument's close made Ready, given the closes of the arguments before it; it is never null.
type closeData struct {
	ID       string   `json:"id"`
	Outcome  string   `json:"outcome"`
	Path     string   `json:"path,omitempty"`
	ETag     string   `json:"etag,omitempty"`
	NowReady []string `json:"now_ready"`
}

// The help text of capcom close.
const (
	closeLong = "Close one or more Issues, recording the reason on each; --reason is required.\n\n" +
		"Each Issue moves to the first done status, or to the done or dropped status --status names.\n\n" +
		"It prints one line per Issue with what happened to it, then a \"now ready:\" line naming the " +
		"Issues the close made Ready.\n\n" +
		"An argument that names no Issue, or names a standing Issue, is reported and fails the " +
		"command; the other Issues are still closed.\n\n" +
		"A standing Issue only groups its children: clear its mark with update --no-standing before " +
		"closing it."
	closeExample = "  capcom close login-timeout-race --reason \"Fixed in 3f2a1c9\"   # names the issues it made ready\n" +
		"  capcom close refresh-retry login-copy --reason \"Shipped with the login rework\"\n" +
		"  capcom close cache-warmup --status dropped --reason \"The CDN warms it now\""
)

// newCloseCommand closes each named issue: it moves the issue to a status in the done or dropped
// category and records the closed time and the reason. Every argument is handled on its own; an
// issue already Closed is reported and left as it is, and an argument that names no issue does not
// stop the others, though the command then exits with its code.
func (a *app) newCloseCommand() *cobra.Command {
	options := &statusOptions{}
	cmd := &cobra.Command{
		Use:               "close <id|alias|prefix>... --reason <text>",
		Short:             "Close issues, recording why",
		Long:              closeLong,
		Example:           closeExample,
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: completeIssueIDs(everyArgument),
		Annotations:       map[string]string{annotationIndex: indexRefresh},
		RunE: runE(func(cmd *cobra.Command, args []string) error {
			if err := requireReason(cmd, options.reason); err != nil {
				return err
			}
			status, err := targetStatus(
				cmd,
				options.status,
				a.store.Config,
				config.ClosedCategories()...,
			)
			if err != nil {
				return err
			}
			result, err := a.closeResult(args, status, options.reason)
			if err != nil {
				return err
			}
			return a.emit(cmd, result)
		}),
	}
	flags := cmd.Flags()
	flags.StringVar(&options.reason, flagReason, "", "why the issues are closed (required)")
	flags.StringVar(&options.status, flagStatus, "", "status in the done or dropped category (default: the first done status)")
	a.completeFlag(cmd, flagStatus, completeStatuses(config.Category.IsClosed))
	return a.withKV(cmd)
}

// closeResult closes every argument's issue and builds the result: a --json item, a text line and a
// --kv record per argument, and the joined failure of the arguments that name no issue. The text
// ends with a "now ready:" line naming the todo issues the closes made Ready, when there are any.
func (a *app) closeResult(args []string, status string, reason string) (output.Result, error) {
	closer, err := a.ops().NewCloser()
	if err != nil {
		return output.Result{}, err
	}
	var nowReady []string

	result := output.Result{Kind: "close", KV: []output.KVRecord{}}
	data := make([]closeData, 0, len(args))
	var text strings.Builder
	var messages []string
	closedAt := time.Now().UTC().Truncate(time.Second)
	handledPaths := map[string]string{}

	for _, arg := range args {
		outcome, failure, err := a.closeOne(closer, arg, status, reason, closedAt, handledPaths)
		if err != nil {
			return output.Result{}, err
		}
		if failure != nil {
			if result.Failure == nil {
				result.Failure = failure
			}
			messages = append(messages, failure.Error())
			data = append(data, closeData{ID: arg, Outcome: string(failure.Code), NowReady: []string{}})
			result.KV = append(result.KV, output.KVRecord{Pairs: []output.KVPair{{Key: "ID", Value: arg}}, Status: string(failure.Code)})
			continue
		}
		nowReady = append(nowReady, outcome.NowReady...)
		data = append(data, outcome)
		fmt.Fprintf(&text, "%s  %s\n", outcome.ID, outcome.Outcome)
		result.KV = append(result.KV, output.KVRecord{Pairs: []output.KVPair{{Key: "ID", Value: outcome.ID}}, Status: outcome.Outcome})
	}
	if len(nowReady) > 0 {
		fmt.Fprintf(&text, "now ready: %s\n", strings.Join(nowReady, ", "))
	}
	if result.Failure != nil {
		// The joined failure keeps the first failure's closest ids, so an unknown id is still
		// answered with a "did you mean", and its hint, so a standing issue still names the
		// update that clears its mark.
		joined := output.Errorf(result.Failure.Code, "%s", strings.Join(messages, failureSeparator))
		joined.Suggestions = result.Failure.Suggestions
		joined.Hint = result.Failure.Hint
		result.Failure = joined
	}
	result.Data = data
	result.Text = text.String()
	return result, nil
}

// issueNodes returns the Node of every usable issue in the index, Closed ones included.
func (a *app) issueNodes() ([]issue.Node, error) {
	return a.ops().IssueNodes()
}

// beforeCloseEdit runs in closeOne between the resolve of an argument to an issue that is not
// Closed and the edit that closes it. It is nil in production; tests set it to change the file at
// that moment.
var beforeCloseEdit func(entry index.Entry)

// closeOne closes the issue arg names through closer, which sets the outcome's NowReady, and
// records the path it wrote the issue at in handledPaths, keyed by its id: at a store format that
// keeps closed issues apart the close moves the file, and the outcome names it where it now is. An
// issue already Closed, by its index entry, by an earlier argument (handledPaths) or, re-checked
// on the file read inside the edit, by another session since the index was read, is reported
// already_closed and left as it is; so is one another session closed and moved to the closed
// issues' directory since (closedElsewhere). failure is set when arg names no usable issue or its
// file cannot be written; err is set only when the index fails, which stops the command.
func (a *app) closeOne(
	closer *ops.Closer,
	arg string,
	status string,
	reason string,
	closedAt time.Time,
	handledPaths map[string]string,
) (outcome closeData, failure *output.Error, err error) {
	entry, err := a.issueIndex.Resolve(arg)
	if err != nil {
		resolveErr, isArgument := a.resolveFailure(err, issueIDs)
		if !isArgument {
			return closeData{}, nil, resolveErr
		}
		return closeData{}, resolveErr, nil
	}

	outcome = closeData{ID: entry.ID, Path: entry.Path, NowReady: []string{}}
	if path, isHandled := handledPaths[entry.ID]; isHandled {
		outcome.Path = path
		return a.alreadyClosed(outcome)
	}
	if entry.Category.IsClosed() {
		return a.alreadyClosed(outcome)
	}
	if beforeCloseEdit != nil {
		beforeCloseEdit(entry)
	}
	// The index entry may be older than the file: the close re-checks the Issue as read now, and
	// one another session closed since is reported, not closed again.
	closed, err := closer.Close(entry.ID, "", status, reason, closedAt)
	if errors.Is(err, issue.ErrAlreadyClosed) {
		return a.alreadyClosed(outcome)
	}
	if moved, isClosedElsewhere := a.closedElsewhere(outcome, err); isClosedElsewhere {
		return moved, nil, nil
	}
	written, err := a.written(issueIDs, closed.Written, err)
	if err != nil {
		return closeData{}, output.AsError(err), nil
	}
	handledPaths[entry.ID] = written.Path
	outcome.Outcome = outcomeClosed
	outcome.Path = written.Path
	outcome.ETag = written.ETag
	outcome.NowReady = closed.NewlyReady
	return outcome, nil, nil
}

// alreadyClosed reports outcome's issue as already_closed, with the etag of its file as read now.
func (a *app) alreadyClosed(outcome closeData) (closeData, *output.Error, error) {
	reading, err := readNodeFile(a, nodestore.IssueReader(a.store.Config), outcome.Path)
	if err != nil {
		return closeData{}, output.AsError(err), nil
	}
	outcome.Outcome = outcomeAlreadyClosed
	outcome.ETag = reading.ETag
	return outcome, nil, nil
}

// closedElsewhere reports outcome's issue as already_closed at the mirrored path of its file in the
// closed issues' directory, and whether it did, when closeErr, the failure of its close, came from
// another session that closed the issue since the index was read and so moved its file there: the
// store format keeps closed issues apart, the file at outcome.Path is gone, and the file at the
// mirrored path holds the issue in a closed category. In any other case it reports false.
func (a *app) closedElsewhere(outcome closeData, closeErr error) (closeData, bool) {
	if closeErr == nil || !a.store.ClosedRootInUse() {
		return closeData{}, false
	}
	path := a.absoluteIssuePath(outcome.Path)
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return closeData{}, false
	}
	relative, err := filepath.Rel(a.store.IssuesDir(), path)
	if err != nil || !filepath.IsLocal(relative) {
		return closeData{}, false
	}
	mirrored := a.store.Relative(filepath.Join(a.store.IssuesClosedDir(), relative))
	reading, err := readNodeFile(a, nodestore.IssueReader(a.store.Config), mirrored)
	if err != nil {
		return closeData{}, false
	}
	if category, _ := a.store.Config.CategoryOf(reading.Node.Status); !category.IsClosed() {
		return closeData{}, false
	}
	outcome.Outcome = outcomeAlreadyClosed
	outcome.Path = mirrored
	outcome.ETag = reading.ETag
	return outcome, true
}

// requireReason refuses a close or reopen without a reason: a missing --reason is a usage error, a
// blank one invalid.
func requireReason(cmd *cobra.Command, reason string) error {
	if !cmd.Flags().Changed(flagReason) {
		return output.UsageErrorf("%s needs --%s <text>", cmd.Name(), flagReason)
	}
	if strings.TrimSpace(reason) == "" {
		return output.Errorf(output.CodeInvalid, "--%s is empty; say why", flagReason)
	}
	return nil
}
