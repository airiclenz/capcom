package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/check"
	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/store"
)

// Help text of capcom check.
const (
	checkLong = "Validate the whole store from its files, never the index: the config, every Issue and " +
		"Note file, and the trees they form.\n\n" +
		"Each problem is listed as path:line: message, and any problem fails the command, exit code " +
		"1, after the list. With no problem, check ends with check: no problems and what it " +
		"checked, such as (1 config, 42 issues, 118 Notes); the config is left out when the store has " +
		"no config.yaml.\n\n" +
		"A write made through a capcom command is already validated: one that leaves a problem check " +
		"reports warns with check's own words for it. Run check after a hand edit of a store file, " +
		"after a merge, and before committing hand-edited store files.\n\n" +
		"From store format 7 on closed issues live in .capcom/issues-closed/. Before it checks, check " +
		"moves every issue a hand edit of its status left in the wrong root to the right one, " +
		"rewriting the Note refs that name its file, and prints moved: <id> -> <path> for each.\n\n" +
		"Moves alone exit 0. An id in both roots is a problem check leaves for you to resolve, but " +
		"for one case.\n\n" +
		"When git stops a merge on a close on one branch and an edit on the other, check merges the " +
		"two copies against the common ancestor git's index holds, as the Log merge driver does, " +
		"keeps the result in one root and prints merged: <id> -> <path>.\n\n" +
		"capcom stages nothing: once check reports no conflict, run git add -A on the store " +
		"directory and commit the merge.\n\n" +
		"A Note that capcom know seed added, that is still as it was seeded and that this capcom " +
		"ships a newer text for is no problem: check prints a warning: line for it, naming capcom " +
		"know seed --update, and the exit code stays as it is without it. A Note seeded with a text " +
		"this capcom does not know comes from a newer capcom and gets no warning.\n\n" +
		"An open issue that is not standing and whose body has no Acceptance section, a heading of " +
		"any level named Acceptance, is no problem either: check prints a warning: line for it, " +
		"naming its file and capcom update <id> --body-append, and the exit code stays as it is. " +
		"Closed and standing issues never get one.\n\n" +
		"In the body of an open issue or of a Note, a backticked id-shaped word, such as " +
		"`d2-desktop-frst`, that names no issue, Note or Alias but lies within two edits of one gets " +
		"a warning: line too, naming the file, the line and the closest id; the exit code stays.\n\n" +
		"One inside a fenced code block gets none, and neither does one that differs from the " +
		"closest id in its digits alone, such as adr-0076 beside adr-0016.\n\n" +
		"The --json data is the list of problems as {path, line, code, message} objects; the " +
		"warnings, each merged: and moved: line and the hint among them, are in the envelope's " +
		"warnings member."
	checkExample = "  capcom check          # validate the whole store\n" +
		"  capcom check --json   # the problems as a JSON envelope"
)

// newCheckCommand validates the whole store, reading the files and never the index, and lists
// every problem as `path:line: message`. Any problem exits 1 after the list; the --json data is the
// list itself, as {path, line, code, message} objects. Each outdated seeded Note, and each open,
// non-standing issue without an Acceptance section, is a warning, not a problem: it is in the
// result's Warnings, with or without problems, and changes no exit code; so is each backticked
// near miss of an item id in an open issue or Note body.
// Before the check, each issue a merge left in both roots of the issue tree is merged back into
// one file, and each issue in the wrong root moves to the right one (app.checkStore): a
// checkMergedLine for each merge, a checkMovedLine for each move and, after any merge, the
// checkMergedHint go ahead of the problems in text and among the warnings in --json, and change no
// exit code either. With no problem, text mode ends with the checkVerdictLine.
func (a *app) newCheckCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "check",
		Short:   "Validate every config, issue and Note file of the store",
		Long:    checkLong,
		Example: checkExample,
		Args:    cobra.NoArgs,
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			checked, err := a.checkStore(cwd)
			if err != nil {
				return err
			}
			data := append([]check.Problem{}, checked.problems...)
			var text strings.Builder
			healLines := make([]string, 0, len(checked.merges)+len(checked.moves))
			for _, merged := range checked.merges {
				healLines = append(healLines, fmt.Sprintf(checkMergedLine, merged.ID, merged.Path))
			}
			for _, moved := range checked.moves {
				healLines = append(healLines, fmt.Sprintf(checkMovedLine, moved.ID, moved.Path))
			}
			hint := ""
			if len(checked.merges) > 0 {
				hint = fmt.Sprintf(checkMergedHint, a.store.Relative(a.store.Root))
			}
			warnings := checked.warnings
			if a.isJSON {
				if hint != "" {
					healLines = append(healLines, hint)
				}
				warnings = append(healLines, warnings...)
			} else {
				for _, line := range healLines {
					text.WriteString(line + "\n")
				}
				if hint != "" {
					text.WriteString("hint: " + hint + "\n")
				}
			}
			for _, problem := range checked.problems {
				text.WriteString(problem.String() + "\n")
			}
			if !a.isJSON && len(checked.problems) == 0 {
				text.WriteString(checkVerdictLine(checked) + "\n")
			}
			result := output.Result{Kind: "check", Data: data, Text: text.String(), Warnings: warnings}
			if err := a.emit(cmd, result); err != nil {
				return err
			}
			if len(checked.problems) == 0 {
				return nil
			}
			// The problems are the result, so the failure only sets the exit code: --json keeps
			// kind check without an error member, and text mode writes nothing to stderr.
			return output.Rendered(output.Errorf(output.CodeInvalid, "%d problems found", len(checked.problems)))
		}),
	}
}

// checkMovedLine is the line check prints for each issue it moved to the root it belongs in: the
// id, then its file after the move. Text mode prints it ahead of the problems, and --json as one of
// the envelope's warnings. capcom upgrade prints it too, in text mode only, for each closed issue a
// raise across store format 7 moved.
const checkMovedLine = "moved: %s -> %s"

// checkMergedLine is the line check prints for each issue a merge left in both roots that it merged
// back into one file (check.Rejoin): the id, then the file that holds the result, before any move.
const checkMergedLine = "merged: %s -> %s"

// checkMergedHint follows the checkMergedLines once, naming the store directory: check leaves the
// merge's index as it is, so the user stages the result.
const checkMergedHint = "capcom stages nothing: once check reports no conflict, run git add -A %s and commit the merge"

// checkVerdictLine is the line text mode ends a check without problems with: what it checked,
// the config when the store has config.yaml, then the issue and Note files, each noun singular
// at 1, as in "check: no problems (1 config, 42 issues, 118 Notes)".
func checkVerdictLine(found checked) string {
	var parts []string
	if found.hasConfig {
		parts = append(parts, "1 config")
	}
	parts = append(parts,
		countNoun(found.issueFiles, "issue", "issues"),
		countNoun(found.noteFiles, "Note", "Notes"))
	return "check: no problems (" + strings.Join(parts, ", ") + ")"
}

// countNoun returns count followed by singular when count is 1 and by plural otherwise.
func countNoun(count int, singular string, plural string) string {
	if count == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", count, plural)
}

// checked is what check found in a store: the issues it merged back into one file (check.Rejoin)
// and those it moved (check.Heal), both first, then the problems and the warnings: those of its
// outdated seeded Notes, then those of its open issues without an Acceptance section, then those of
// the backticked near misses of an item id in its bodies. Last come what it checked: whether the
// store has config.yaml, and how many issue and Note files it read.
type checked struct {
	merges     []check.Rejoined
	moves      []nodestore.Written
	problems   []check.Problem
	warnings   []string
	hasConfig  bool
	issueFiles int
	noteFiles  int
}

// checkStore opens the store of the git working tree containing cwd, merges back each issue a
// merge left in both roots (app.rejoinSplitIssues), moves each issue a hand edit or a merge left in
// the wrong root to the root it belongs in (app.healIssueRoots), and then checks it, returning the
// merges, the moves, its problems, its warnings, whether it has config.yaml and how many issue and
// Note files it checked. The warnings are those of its outdated seeded Notes
// (check.SeedWarnings), then those of its open, non-standing issues without an Acceptance section,
// which check.RunWithWarnings decides from the issues it reads for the problems, then those of the
// backticked near misses of an item id in its open issue and Note bodies (check.MentionWarnings).
// It keeps the store on the app. A config.yaml that cannot be used is the one problem reported,
// not a failure, and such a store is neither healed nor gives a warning; a failed move is typed as
// app.healIssueRoots types it, and any other open, merge or check failure is returned as the store
// failure it is.
func (a *app) checkStore(cwd string) (checked, error) {
	opened, err := store.Open(cwd)
	if err != nil {
		if problems := check.ConfigProblems(err); problems != nil {
			return checked{problems: problems}, nil
		}
		return checked{}, output.StoreFailure(err)
	}
	a.store = opened
	merges, err := a.rejoinSplitIssues()
	if err != nil {
		return checked{}, err
	}
	moves, err := a.healIssueRoots()
	if err != nil {
		return checked{}, err
	}
	result, err := check.RunWithWarnings(opened)
	if err != nil {
		return checked{}, output.StoreFailure(err)
	}
	set, err := a.seedSet()
	if err != nil {
		return checked{}, output.StoreFailure(err)
	}
	warnings, err := check.SeedWarnings(opened, set)
	if err != nil {
		return checked{}, output.StoreFailure(err)
	}
	mentionWarnings, err := check.MentionWarnings(opened)
	if err != nil {
		return checked{}, output.StoreFailure(err)
	}
	warnings = append(warnings, result.Warnings...)
	warnings = append(warnings, mentionWarnings...)
	// Open has read config.yaml when it is there, so a failed stat means there is none.
	_, statErr := os.Stat(opened.ConfigPath())
	return checked{
		merges:     merges,
		moves:      moves,
		problems:   result.Problems,
		warnings:   warnings,
		hasConfig:  statErr == nil,
		issueFiles: result.IssueFiles,
		noteFiles:  result.NoteFiles,
	}, nil
}

// rejoinSplitIssues merges back each issue a merge left in both roots of the app's store's issue
// tree (check.Rejoin) and returns the merges made, ordered by id. It notes each as a write of its
// issue, so emit warns of another session's Tree lock. A failure is the store failure it is.
func (a *app) rejoinSplitIssues() ([]check.Rejoined, error) {
	merges, err := check.Rejoin(a.store)
	for _, merged := range merges {
		a.noteWrite(merged.ID)
	}
	if err != nil {
		return merges, output.StoreFailure(err)
	}
	return merges, nil
}

// healIssueRoots moves each issue of the app's store whose file lies in the wrong root of the
// issue tree to the root it belongs in (check.Heal) and returns the moves made, ordered by id. It
// notes each move as a write of its issue, so emit warns of another session's Tree lock, and warns
// of the Notes' frontmatter comments a move dropped, the Notes it could not check and the emptied
// directories it could not remove (app.warnEffects). A failed move is typed as any issue write's failure,
// and any other failure is the store failure it is.
func (a *app) healIssueRoots() ([]nodestore.Written, error) {
	moves, err := check.Heal(a.store)
	for _, moved := range moves {
		a.noteWrite(moved.ID)
		a.warnEffects(moved.ID, moved.Effects)
	}
	if err == nil {
		return moves, nil
	}
	var file *nodestore.FileError
	var conflict *nodestore.ConflictError
	if errors.As(err, &file) || errors.As(err, &conflict) {
		return moves, a.kindFailure(err, issueIDs)
	}
	return moves, output.StoreFailure(err)
}
