package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/ops"
	"github.com/airiclenz/capcom/internal/reflist"
)

// relatedSelfFormat refuses linking an issue, the format's one argument, to itself.
const relatedSelfFormat = "%s cannot be related to itself"

// The help text of capcom related, related add and related rm.
const (
	relatedLong = "Manage Related links: an undirected tie between two Issues that blocks neither of them.\n\n" +
		"A link is stored in one Issue's file, under the canonical id of the other, and show lists it " +
		"on both.\n\n" +
		"Use a Dependency instead when one Issue has to wait for the other."
	relatedExample = "  capcom related add login-timeout-race session-refresh-bug   # shown on both; blocks neither\n" +
		"  capcom related rm login-timeout-race session-refresh-bug"
	relatedAddLong = "Link the first Issue to the second by writing the second's id into the first's related " +
		"list.\n\n" +
		"Either argument may be an id, an Alias or a unique id prefix.\n\n" +
		"Linking an Issue to itself is refused, and a link already there, on either Issue, is left as " +
		"it is.\n\n" +
		"--if-match writes only when the first Issue's etag still matches.\n\n" +
		"It prints the id, path and etag of the first Issue.\n\n" +
		"In a store below format 2, the link fails, writes nothing and names capcom upgrade --format " +
		"2: whether to raise the store's format for everyone is the user's decision."
	relatedAddExample = "  capcom related add login-timeout-race session-refresh-bug   # shown on both; blocks neither\n" +
		"  capcom related add login-timeout-race session-refresh-bug --if-match <etag>   # etag from show"
	relatedRmLong = "Remove the Related link between two Issues from whichever of them holds it, so the " +
		"arguments may come in either order.\n\n" +
		"An argument that names no Issue removes the first Issue's entry with that text, so a link " +
		"that names no Issue any more can still be removed.\n\n" +
		"--if-match writes only when the etag of the Issue holding the link still matches.\n\n" +
		"It prints the id, path and etag of that Issue, and fails not_found, exit code 3, when the two " +
		"are not linked."
	relatedRmExample = "  capcom related rm login-timeout-race session-refresh-bug\n" +
		"  capcom related rm session-refresh-bug login-timeout-race   # either order removes the same link"
)

// newRelatedCommand groups the commands that add and remove Related links. A link is stored on
// one issue only, under the canonical id of the other; show derives the reverse.
func (a *app) newRelatedCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "related",
		Short:   "Manage related links between issues",
		Long:    relatedLong,
		Example: relatedExample,
	}
	cmd.AddCommand(a.newRelatedAddCommand())
	cmd.AddCommand(a.newRelatedRmCommand())
	return withSubcommandDispatch(cmd)
}

// newRelatedAddCommand links one issue to another by writing the other's id into the first's
// related list. Linking an issue to itself is refused; a link already there, on either issue, is
// left as it is and the first issue's file is written unchanged. A link written in a store below
// format 2 fails, writing nothing, and names capcom upgrade (ADR 0019).
func (a *app) newRelatedAddCommand() *cobra.Command {
	var ifMatch string
	cmd := &cobra.Command{
		Use:               "add <id|alias|prefix> <related-id|alias|prefix>",
		Short:             "Link an issue to a related one",
		Long:              relatedAddLong,
		Example:           relatedAddExample,
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeIssueIDs(2),
		Annotations:       map[string]string{annotationIndex: indexRefresh},
		RunE: runE(func(cmd *cobra.Command, args []string) error {
			written, err := a.ops().AddRelated(args[0], ifMatch, args[1])
			written, err = a.depWritten(written, err, refusalWords{self: relatedSelfFormat})
			if err != nil {
				return err
			}
			return a.emit(cmd, writeResult(written.ID, written.Path, written.ETag))
		}),
	}
	cmd.Flags().StringVar(&ifMatch, flagIfMatch, "", "only write when the first issue's etag is this one (see show)")
	return a.withKV(cmd)
}

// newRelatedRmCommand removes the link between two issues from the issue that holds it: every
// related entry of the first naming the second, or failing that, every entry of the second naming
// the first. An argument that is not exactly an issue's id or Alias removes the entry of the first
// that is its text, before it is matched as a prefix; one naming no issue at all is matched only
// by its text.
func (a *app) newRelatedRmCommand() *cobra.Command {
	var ifMatch string
	cmd := &cobra.Command{
		Use:               "rm <id|alias|prefix> <related-id|alias|prefix>",
		Short:             "Remove the related link between two issues",
		Long:              relatedRmLong,
		Example:           relatedRmExample,
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeIssueIDs(2),
		Annotations:       map[string]string{annotationIndex: indexRefresh},
		RunE: runE(func(cmd *cobra.Command, args []string) error {
			written, err := a.ops().RemoveRelated(args[0], ifMatch, args[1])
			written, err = a.relatedRmWritten(written, err, args[0], args[1])
			if err != nil {
				return err
			}
			return a.emit(cmd, writeResult(written.ID, written.Path, written.ETag))
		}),
	}
	cmd.Flags().StringVar(&ifMatch, flagIfMatch, "", "only write when the etag of the issue holding the link is this one (see show)")
	return a.withKV(cmd)
}

// relatedListHint is the hint of a related rm that drops no link of id: capcom show lists the
// issues id is related to.
func relatedListHint(id string) string {
	return "capcom show " + id
}

// relatedRmWritten types the outcome of ops.RemoveRelated for related rm, whose arguments were
// firstArg and otherArg, as depWritten does. A link neither issue holds is not_found at the first
// issue's file, naming both issues; a removal that drops no entry of the holder's file is not_found
// naming otherArg as given. Both hint at the issues the first one is related to.
func (a *app) relatedRmWritten(
	written nodestore.Written,
	err error,
	firstArg string,
	otherArg string,
) (nodestore.Written, error) {
	var refusal *reflist.Refusal
	if !errors.As(err, &refusal) || refusal.Reason != reflist.ReasonNotFound || refusal.Err != nil {
		return a.depWritten(written, err, refusalWords{})
	}
	var change *ops.ChangeError
	if !errors.As(err, &change) {
		// Neither issue holds the link: written is the first issue and the refusal's holder the other.
		return a.depWritten(written, err, refusalWords{
			notFound:     fmt.Sprintf("%s and %s are not related", written.ID, refusal.Holder),
			notFoundHint: relatedListHint(written.ID),
		})
	}
	// written is the holder, which may be the other issue, so the index names the first one again;
	// it resolved once already, and should it fail now the holder stands in for the wording only.
	firstID := written.ID
	if first, resolveErr := a.issueIndex.Resolve(firstArg); resolveErr == nil {
		firstID = first.ID
	}
	return a.depWritten(written, err, refusalWords{
		notFound:     fmt.Sprintf("%s is not related to %s", firstID, otherArg),
		notFoundHint: relatedListHint(firstID),
	})
}
