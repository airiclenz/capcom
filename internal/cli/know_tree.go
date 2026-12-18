package cli

import (
	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/outline"
)

// Flags of capcom know tree.
const (
	flagBackground = "background"
)

// backgroundFlagUsage is the help of the --background flag of know tree.
const backgroundFlagUsage = "include Notes labelled background and everything below them"

// Help text of capcom know tree.
const (
	knowTreeLong = "Print the outline of the Knowledge tree, or of the subtree of the Note named: one line per " +
		"Note with its id and title, indented two spaces per level.\n\n" +
		"--depth limits the levels printed below the top, or below the named Note, and a \"... <n> " +
		"more\" line marks each Note whose children it cut.\n\n" +
		"Retired subtrees are left out unless --retired is given, and Background subtrees, labelled " +
		"background, unless --background is given.\n\n" +
		"A Note named as the start is printed even when retired or background.\n\n" +
		"With no Note to show it prints one line on stderr, leaves stdout empty and exits 0: \"" +
		noNotesMessage + "\" when the store holds none, otherwise \"" + notesLeftOutMessage +
		"\"; --json carries an empty list."
	knowTreeExample = "  capcom know tree                          # the whole Knowledge tree\n" +
		"  capcom know tree --depth 2                # the top level and its direct children\n" +
		"  capcom know tree release-steps            # one branch\n" +
		"  capcom know tree --retired --background   # retired and background Notes included"
)

// The lines know tree prints on stderr when it has no Note to show.
const (
	noNotesMessage      = "no Notes in this store"
	notesLeftOutMessage = "no Notes to show; --retired and --background include the ones left out"
)

// outlineData is one line of know tree in --json: a Note, its indentation depth in the outline and
// how many of its direct children --depth cut (more, left out when none).
type outlineData struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Parent string `json:"parent,omitempty"`
	Depth  int    `json:"depth"`
	More   int    `json:"more,omitempty"`
}

// newKnowTreeCommand prints the outline of the Knowledge tree, or of the subtree of one Note: one
// line per Note, `id  title`, indented two spaces per level, and a `... <n> more (--depth <d>)`
// line under each Note whose children --depth cut. Retired subtrees are left out unless --retired
// is given, and background subtrees unless --background is given; neither is counted as cut. A
// Note named as the start is printed even when retired or background.
func (a *app) newKnowTreeCommand() *cobra.Command {
	depth := unlimitedDepth
	isRetiredIncluded := false
	isBackgroundIncluded := false
	cmd := &cobra.Command{
		Use:               "tree [id|alias|prefix]",
		Short:             "Print the outline of Note ids and titles",
		Long:              knowTreeLong,
		Example:           knowTreeExample,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeNoteIDs(1),
		Annotations:       map[string]string{annotationIndex: indexRefresh},
		RunE: runE(func(cmd *cobra.Command, args []string) error {
			if depth < unlimitedDepth {
				return output.UsageErrorf("--%s must be %d (every level) or more", flagDepth, unlimitedDepth)
			}
			lines, err := a.outline(args, depth, isRetiredIncluded, isBackgroundIncluded)
			if err != nil {
				return err
			}
			data := make([]outlineData, 0, len(lines))
			rows := make([]outlineRow, 0, len(lines))
			for _, line := range lines {
				data = append(data, outlineData{
					line.entry.ID, line.entry.Title, line.entry.ParentID, line.depth, line.more,
				})
				rows = append(rows, line.outlineRow)
			}
			result := output.Result{Kind: "know-tree", Data: data, Text: renderOutline(rows)}
			if len(lines) == 0 {
				notice, err := a.emptyOutlineNotice()
				if err != nil {
					return err
				}
				result.Notice = notice
			}
			return a.emit(cmd, result)
		}),
	}
	cmd.Flags().IntVar(&depth, flagDepth, unlimitedDepth,
		"levels below the top (or below the named Note) to print; 0 prints every level")
	cmd.Flags().BoolVar(&isRetiredIncluded, flagRetired, false, retiredFlagUsage)
	cmd.Flags().BoolVar(&isBackgroundIncluded, flagBackground, false, backgroundFlagUsage)
	return cmd
}

// emptyOutlineNotice returns the line know tree prints on stderr when it has no Note to show: that
// the store holds no Note at all, or that the Notes it holds were all left out.
func (a *app) emptyOutlineNotice() (string, error) {
	notes, err := a.issueIndex.Notes(true)
	if err != nil {
		return "", err
	}
	if len(notes) == 0 {
		return noNotesMessage, nil
	}
	return notesLeftOutMessage, nil
}

// outlineLine is one Note of an outline and its row: `id  title` at its indentation depth, with
// the count of direct children maxDepth cut.
type outlineLine struct {
	entry index.NoteEntry
	outlineRow
}

// noteOutlineLine returns the outline line of a Note at an indentation depth, cutting nothing.
func noteOutlineLine(entry index.NoteEntry, depth int) outlineLine {
	return outlineLine{entry, outlineRow{depth: depth, text: entry.ID + "  " + flatten(entry.Title)}}
}

// outline lists the Notes know tree prints: the whole tree, or the Note args names followed by its
// subtree, each Note followed by its children in id order, at most maxDepth levels below the
// start (unlimitedDepth for all). A Note on the last level counts the direct children it cut.
// Unless isRetiredIncluded, retired subtrees are left out below the start, and unless
// isBackgroundIncluded, so are background subtrees; neither is ever counted. The named start
// itself always resolves.
func (a *app) outline(
	args []string,
	maxDepth int,
	isRetiredIncluded bool,
	isBackgroundIncluded bool,
) ([]outlineLine, error) {
	notes, err := a.issueIndex.Notes(isRetiredIncluded)
	if err != nil {
		return nil, err
	}
	var start *index.NoteEntry
	if len(args) > 0 {
		resolved, err := a.resolveNote(args[0])
		if err != nil {
			return nil, err
		}
		start = &resolved
	}
	rows := outline.Notes(notes, isBackgroundIncluded).Rows(start, maxDepth)
	lines := make([]outlineLine, 0, len(rows))
	for _, row := range rows {
		line := noteOutlineLine(row.Entry, row.Depth)
		line.more, line.moreDepth = row.More, row.MoreDepth
		lines = append(lines, line)
	}
	return lines, nil
}
