package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/hooks"
	"github.com/airiclenz/capcom/internal/nodestore"
)

// kindUpgrade is the --json kind of capcom upgrade.
const kindUpgrade = "upgrade"

// flagFormat names the store format capcom upgrade raises the store to.
const flagFormat = "format"

// upgradeData is the --json data of capcom upgrade: the format the store declared before and after
// the run, whether the run changed config.yaml, and what each format it added brings, [] when it
// changed nothing. Moved lists the ids of the closed issues a raise across store format 7 moved to
// the closed issues root, [] when none, and Gitattributes tells whether it added the closed root's
// merge driver line to .gitattributes.
type upgradeData struct {
	From          int               `json:"from"`
	To            int               `json:"to"`
	Changed       bool              `json:"changed"`
	Adds          []upgradeAddition `json:"adds"`
	Moved         []string          `json:"moved"`
	Gitattributes bool              `json:"gitattributes"`
}

// upgradeAddition is one format an upgrade added and what that format brings.
type upgradeAddition struct {
	Format int    `json:"format"`
	Adds   string `json:"adds"`
}

// closedRootMigration is what a raise across store format 7 did beyond config.yaml: the issues it
// moved to the closed issues root, whether it added the closed root's merge driver line to
// .gitattributes, and the warning of a .gitattributes it could not extend.
type closedRootMigration struct {
	moves                   []nodestore.Written
	isGitattributesExtended bool
	warnings                []string
}

// Lines capcom upgrade prints for what a raise across store format 7 did beyond checkMovedLine
// for each issue it moved: one for the merge driver line it added, and a .gitattributes it cannot
// read or replace gives upgradeGitattributesWarning, the failure first.
const (
	upgradeGitattributesLine    = "added %s to %s\n"
	upgradeGitattributesWarning = "%v; if it hands issue files to the capcom-log merge driver, add this line to it: %s"
)

// Help text of capcom upgrade.
const (
	upgradeLong = "Raise the store format that .capcom/config.yaml declares to --format, by default the " +
		"newest this capcom reads, creating config.yaml when there is none. It lists what each added " +
		"format brings.\n\n" +
		"Raising a store to format 7 moves every closed issue to .capcom/issues-closed/, at the path " +
		"it had under .capcom/issues/, rewriting the Note refs that name its file, and prints moved: " +
		"<id> -> <path> for each.\n\n" +
		"When .gitattributes hands .capcom/issues/ to the capcom-log merge driver, it adds the same " +
		"line for .capcom/issues-closed/; a .gitattributes it cannot read or write is a warning, never " +
		"a failure.\n\n" +
		"capcom releases that read only an older format can no longer read the store afterwards: raise it " +
		"once everyone sharing the repository runs a capcom that reads the new format.\n\n" +
		"A store already at that format or above is left as it is; capcom never lowers a store format."
	upgradeExample = "  capcom upgrade              # raise the store to the newest format this capcom reads\n" +
		"  capcom upgrade --format 5   # raise it to format 5 and no further\n" +
		"  capcom upgrade --json       # {from, to, changed, adds, moved, gitattributes} in a JSON envelope"
)

// newUpgradeCommand raises config.yaml's declared format to --format, config.FormatVersion by
// default, through store.Store.RaiseFormat, which creates a missing config.yaml (ADR 0019). A
// --format outside 1 to config.FormatVersion is a usage error. A store already at that format or
// above is left untouched and the run exits 0. A raise across store format 7 then migrates the
// store to the closed issues root (app.migrateClosedRoot). Only a run that changed config.yaml is
// noted as a write of no Issue for the Tree lock warning (app.noteWrite).
func (a *app) newUpgradeCommand() *cobra.Command {
	target := config.FormatVersion
	cmd := &cobra.Command{
		Use:         "upgrade [--format <n>]",
		Short:       "Raise the store format on request",
		Long:        upgradeLong,
		Example:     upgradeExample,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annotationIndex: storeOnly},
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			if target < config.MissingFormat || target > config.FormatVersion {
				return output.UsageErrorf("--%s %d: must be from %d to %d",
					flagFormat, target, config.MissingFormat, config.FormatVersion)
			}
			from := a.store.Config.Format
			wasClosedRootInUse := a.store.ClosedRootInUse()
			isChanged, err := a.store.RaiseFormat(target)
			if err != nil {
				return output.StoreFailure(err)
			}
			if !isChanged {
				return a.emit(cmd, upgradeResult(from, target, isChanged, closedRootMigration{}))
			}
			a.noteWrite()
			// RaiseFormat leaves the loaded config as it was; the migration reads the raised format.
			a.store.Config.Format = target
			var migration closedRootMigration
			if !wasClosedRootInUse && a.store.ClosedRootInUse() {
				if migration, err = a.migrateClosedRoot(); err != nil {
					return err
				}
			}
			return a.emit(cmd, upgradeResult(from, target, isChanged, migration))
		}),
	}
	cmd.Flags().IntVar(&target, flagFormat, config.FormatVersion,
		"the store format to raise the store to")
	return cmd
}

// migrateClosedRoot moves every closed issue of the app's store, just raised across store format
// 7, to the closed issues root (app.healIssueRoots), and then adds the closed root's merge driver
// line to .gitattributes when the file hands the open root to the driver
// (hooks.ExtendMergeAttribute). A failed move fails it as app.healIssueRoots types it; a
// .gitattributes that cannot be read or replaced is only a warning, with the line left unadded.
func (a *app) migrateClosedRoot() (closedRootMigration, error) {
	moves, err := a.healIssueRoots()
	if err != nil {
		return closedRootMigration{}, err
	}
	migration := closedRootMigration{moves: moves}
	isExtended, err := hooks.ExtendMergeAttribute(a.store.WorktreeRoot)
	if err != nil {
		warning := fmt.Sprintf(upgradeGitattributesWarning, err, hooks.ClosedMergeDriverAttribute)
		migration.warnings = append(migration.warnings, warning)
	}
	migration.isGitattributesExtended = isExtended
	return migration, nil
}

// upgradeResult renders an upgrade of a store at format from towards format target: the formats
// it added, one line each, what migration did, and the releases that can no longer read the
// store, always the last line; or when it changed nothing, the format the store is already at.
func upgradeResult(from, target int, isChanged bool, migration closedRootMigration) output.Result {
	data := upgradeData{From: from, To: from, Changed: isChanged, Adds: []upgradeAddition{}, Moved: []string{}}
	if !isChanged {
		text := fmt.Sprintf("store is already at format %d\n", from)
		return output.Result{Kind: kindUpgrade, Data: data, Text: text}
	}

	data.To = target
	data.Gitattributes = migration.isGitattributesExtended
	var text strings.Builder
	fmt.Fprintf(&text, "store format %d → %d\n", from, target)
	for _, addition := range config.FormatAdditions(from, target) {
		data.Adds = append(data.Adds, upgradeAddition{Format: addition.Format, Adds: addition.Adds})
		fmt.Fprintf(&text, "  %d: %s\n", addition.Format, addition.Adds)
	}
	for _, moved := range migration.moves {
		data.Moved = append(data.Moved, moved.ID)
		fmt.Fprintf(&text, checkMovedLine+"\n", moved.ID, moved.Path)
	}
	if migration.isGitattributesExtended {
		fmt.Fprintf(&text, upgradeGitattributesLine, hooks.ClosedMergeDriverAttribute, hooks.GitattributesPath)
	}
	fmt.Fprintf(&text, "capcom releases that read at most format %d can no longer read this store\n", target-1)
	return output.Result{Kind: kindUpgrade, Data: data, Text: text.String(), Warnings: migration.warnings}
}
