package cli

import (
	"errors"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/hooks"
	"github.com/airiclenz/capcom/internal/store"
)

// initData is the --json data of capcom init.
type initData struct {
	// Root is the absolute store directory.
	Root string `json:"root"`
	// Created lists the paths init created, or on a dry run would create, relative to the working
	// tree root; empty on a re-run.
	Created []string `json:"created"`
	// ClaudeHooks is what --claude-hooks did to the Claude Code settings: added or present, or on a
	// dry run would-add or present.
	ClaudeHooks string `json:"claude_hooks,omitempty"`
	// CodexHooks is what --codex-hooks did to the Codex hooks file: added or present, or on a dry
	// run would-add or present.
	CodexHooks string `json:"codex_hooks,omitempty"`
	// ApogeeHooks is what --apogee-hooks did to the apogee project config: added or present, or on
	// a dry run would-add or present.
	ApogeeHooks string `json:"apogee_hooks,omitempty"`
	// CopilotHooks is what --copilot-hooks did to the GitHub Copilot hooks file: added or present,
	// or on a dry run would-add or present.
	CopilotHooks string `json:"copilot_hooks,omitempty"`
	// OMPHooks is what --omp-hooks did to the OMP extension: added or present, or on a dry run
	// would-add; absent without the flag.
	OMPHooks string `json:"omp_hooks,omitempty"`
	// PiHooks is what --pi-hooks did to the pi extension: added or present, or on a dry run would-add
	// or present; absent without the flag.
	PiHooks string `json:"pi_hooks,omitempty"`
	// MergeDriver is what --merge-driver did to .gitattributes: added or present, or on a dry run
	// would-add or present.
	MergeDriver string `json:"merge_driver,omitempty"`
	// GitConfig lists the git config commands --merge-driver leaves for the user to run; a dry run
	// leaves it out.
	GitConfig []string `json:"git_config,omitempty"`
	// IsDryRun is true when --dry-run reported what init would do and wrote nothing.
	IsDryRun bool `json:"dry_run,omitempty"`
}

// Flags of init: add the capcom prime hooks to the Claude Code settings or to the Codex hooks, add
// the capcom prime reaction to the apogee project config, add the capcom prime sessionStart hook to
// the GitHub Copilot hooks file, write the OMP or the pi extension running capcom prime, or hand
// issue files to the capcom-log merge driver in .gitattributes.
const (
	flagClaudeHooks  = "claude-hooks"
	flagCodexHooks   = "codex-hooks"
	flagApogeeHooks  = "apogee-hooks"
	flagCopilotHooks = "copilot-hooks"
	flagOMPHooks     = "omp-hooks"
	flagPiHooks      = "pi-hooks"
	flagMergeDriver  = "merge-driver"
)

// Help text of capcom init.
const (
	initLong = "Create the capcom store in the current git working tree: .capcom/ with its issues and " +
		"knowledge directories and config.yaml.\n\n" +
		"An existing store is left as it is.\n\n" +
		"Without --claude-hooks it prints the Claude Code hooks that run capcom prime at session " +
		"start and before compaction, for you to add; --claude-hooks merges those SessionStart and " +
		"PreCompact hooks into .claude/settings.json, and --codex-hooks into .codex/hooks.json.\n\n" +
		"--apogee-hooks adds a reaction running capcom prime on apogee's session-started and " +
		"compaction-finished to .apogee/config.yaml, which apogee asks each user to adopt once; it " +
		"needs apogee v0.28.0 or later.\n\n" +
		"--copilot-hooks adds a sessionStart hook running capcom prime --additional-context to " +
		".github/hooks/capcom.json, which GitHub Copilot CLI, VS Code and the Copilot cloud agent " +
		"read; it needs GitHub Copilot CLI 1.0.22 or later.\n\n" +
		"--omp-hooks writes .omp/extensions/capcom.ts, an extension that runs capcom prime at " +
		"session start and after compaction in OMP (oh-my-pi). OMP loads it only when started in " +
		"the directory that holds .omp/, and without asking. A file already there is kept: init " +
		"fails when it does not run capcom prime.\n\n" +
		"--pi-hooks writes .pi/extensions/capcom.ts, which does the same in pi. pi loads it only when " +
		"started in the directory that holds .pi/, once you trust the project. A file already there " +
		"is kept: init fails when it does not run capcom prime.\n\n" +
		"--merge-driver hands issue files to the capcom-log merge driver in .gitattributes and " +
		"prints the two git config commands that define it.\n\n" +
		"The flags are independent and can be combined.\n\n" +
		"--dry-run writes nothing: it lists the paths init would create and, for each flag given, " +
		"whether init would add its entry or finds it already there; it prints no notes, no hooks " +
		"snippet and no git config commands."
	initExample = "  capcom init                  # create .capcom/ in this git repository\n" +
		"  capcom init --claude-hooks   # ...and run capcom prime from Claude Code's session hooks\n" +
		"  capcom init --codex-hooks    # ...and from Codex's, which needs [features] hooks = true\n" +
		"  capcom init --apogee-hooks   # ...and from apogee's session-started and compaction-finished reaction\n" +
		"  capcom init --copilot-hooks  # ...and from GitHub Copilot's sessionStart hook\n" +
		"  capcom init --omp-hooks      # ...and from an OMP (oh-my-pi) extension\n" +
		"  capcom init --pi-hooks       # ...and from a pi extension\n" +
		"  capcom init --merge-driver   # ...and merge issue Logs by entry (prints two git config lines)\n" +
		"  capcom init --dry-run --claude-hooks  # print what init would do, and write nothing"
)

// codexFeatureNote is what init --codex-hooks prints in text mode: Codex ignores its hooks file
// unless the feature is on.
const codexFeatureNote = "Codex runs hooks only with [features] hooks = true in its config.toml\n"

// apogeeAdoptNote and apogeeVersionNote are what init --apogee-hooks prints in text mode after its
// added or present line: apogee runs a project reaction only once the user adopts it, and an apogee
// before v0.28.0, the release that admits advise on session-started and compaction-finished skips the entry.
const (
	apogeeAdoptNote   = "apogee asks to adopt reaction capcom-prime at the next session start\n"
	apogeeVersionNote = "needs apogee v0.28.0 or later; an older apogee ignores the capcom-prime entry\n"
)

// copilotVersionNote is what init --copilot-hooks prints in text mode after its added or present
// line: GitHub Copilot CLI fires sessionStart once per session from 1.0.22 on.
const copilotVersionNote = "needs GitHub Copilot CLI 1.0.22 or later\n"

// ompStartNote is what init --omp-hooks prints in text mode after its added or present line: OMP
// looks for project extensions only in the directory it starts in.
const ompStartNote = "OMP loads it only when started in the root of the working tree\n"

// piStartNote is what init --pi-hooks prints in text mode after its added or present line: pi looks
// for project extensions only in the directory it starts in, and loads them only in a trusted project.
const piStartNote = "pi loads it only when started in the root of the working tree, once you trust the project\n"

// ClaudeHooks, CodexHooks, ApogeeHooks, CopilotHooks, OMPHooks, PiHooks and MergeDriver values of
// initData: claudeHooksWouldAdd stands in for claudeHooksAdded on a dry run.
const (
	claudeHooksAdded    = string(hooks.Added)
	claudeHooksPresent  = string(hooks.Present)
	claudeHooksWouldAdd = "would-add"
)

// newInitCommand creates the store in the current git working tree, or does nothing when it
// already exists. With --claude-hooks it also merges the hooks running capcom prime into
// .claude/settings.json; without it, text mode prints those hooks for the user to add. With
// --codex-hooks it merges the same hooks into .codex/hooks.json. With --apogee-hooks it adds the
// reaction running capcom prime on session-started and compaction-finished to .apogee/config.yaml.
// With --copilot-hooks it adds the sessionStart hook running capcom prime --additional-context to
// .github/hooks/capcom.json. With --omp-hooks it writes the extension running capcom prime to
// .omp/extensions/capcom.ts, and with --pi-hooks the one for pi to .pi/extensions/capcom.ts. With
// --merge-driver it adds the capcom-log merge driver lines of both issue roots to .gitattributes and
// prints the git config commands that define the driver. The seven flags are independent. With
// --dry-run it writes nothing and reports what init and each flag given would do, without notes,
// snippet or git config commands.
func (a *app) newInitCommand() *cobra.Command {
	isDryRun := false
	isClaudeHooks := false
	isCodexHooks := false
	isApogeeHooks := false
	isCopilotHooks := false
	isOMPHooks := false
	isPiHooks := false
	isMergeDriver := false
	cmd := &cobra.Command{
		Use:     "init",
		Short:   "Create the capcom store (.capcom/) in this git repository",
		Long:    initLong,
		Example: initExample,
		Args:    cobra.NoArgs,
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			initStore := store.Init
			if isDryRun {
				initStore = store.InspectInit
			}
			opened, created, err := initStore(cwd)
			if err != nil {
				return output.StoreFailure(err)
			}
			if created == nil {
				created = []string{}
			}
			data := initData{Root: opened.Root, Created: created, IsDryRun: isDryRun}
			var text, snippet string
			if isDryRun {
				text = dryRunText(created)
			} else {
				text = initText(opened.Root, opened.Config.Agents.File, created)
				snippet = "\n" + claudeHooksSnippet()
			}
			// notes is what text mode prints after a flag's line on a real run; a dry run prints
			// none of them.
			notes := func(texts ...string) string {
				if isDryRun {
					return ""
				}
				return strings.Join(texts, "")
			}
			if isClaudeHooks {
				var line string
				if data.ClaudeHooks, line, err = installHooks(opened.WorktreeRoot, hooks.Claude, isDryRun); err != nil {
					return err
				}
				text += line
				snippet = ""
			}
			if isCodexHooks {
				var line string
				if data.CodexHooks, line, err = installHooks(opened.WorktreeRoot, hooks.Codex, isDryRun); err != nil {
					return err
				}
				text += line + notes(codexFeatureNote)
			}
			if isApogeeHooks {
				var line string
				if data.ApogeeHooks, line, err = installApogeeHooks(opened.WorktreeRoot, isDryRun); err != nil {
					return err
				}
				text += line + notes(apogeeAdoptNote, apogeeVersionNote)
			}
			if isCopilotHooks {
				var line string
				if data.CopilotHooks, line, err = installCopilotHooks(opened.WorktreeRoot, isDryRun); err != nil {
					return err
				}
				text += line + notes(copilotVersionNote)
			}
			if isOMPHooks {
				var line string
				if data.OMPHooks, line, err = installOMPHooks(opened.WorktreeRoot, isDryRun); err != nil {
					return err
				}
				text += line + notes(ompStartNote)
			}
			if isPiHooks {
				var line string
				if data.PiHooks, line, err = installPiHooks(opened.WorktreeRoot, isDryRun); err != nil {
					return err
				}
				text += line + notes(piStartNote)
			}
			if isMergeDriver {
				var line string
				if data.MergeDriver, line, err = installMergeDriver(opened.WorktreeRoot, isDryRun); err != nil {
					return err
				}
				if !isDryRun {
					data.GitConfig = mergeDriverConfig
				}
				text += line + notes(mergeDriverConfigText())
			}
			return a.emit(cmd, output.Result{Kind: "init", Data: data, Text: text + snippet})
		}),
	}
	cmd.Flags().BoolVar(&isClaudeHooks, flagClaudeHooks, false,
		"also add SessionStart and PreCompact hooks running capcom prime to "+hooks.Claude.Path)
	cmd.Flags().BoolVar(&isCodexHooks, flagCodexHooks, false,
		"also add SessionStart and PreCompact hooks running capcom prime to "+codexHooksPath)
	cmd.Flags().BoolVar(&isApogeeHooks, flagApogeeHooks, false,
		"also add a reaction running capcom prime at session start and after compaction to "+hooks.ApogeePath)
	cmd.Flags().BoolVar(&isCopilotHooks, flagCopilotHooks, false,
		"also add a sessionStart hook running "+hooks.CopilotPrimeCommand+" to "+hooks.CopilotPath)
	cmd.Flags().BoolVar(&isOMPHooks, flagOMPHooks, false,
		"also write an OMP extension running capcom prime at session start and after compaction to "+hooks.OMPPath)
	cmd.Flags().BoolVar(&isPiHooks, flagPiHooks, false,
		"also write a pi extension running capcom prime at session start and after compaction to "+hooks.PiPath)
	cmd.Flags().BoolVar(&isMergeDriver, flagMergeDriver, false,
		"also hand issue files to the capcom-log merge driver in "+hooks.GitattributesPath)
	cmd.Flags().BoolVar(&isDryRun, flagDryRun, false,
		"print what init and each flag given would do, and write nothing")
	return cmd
}

// installHooks merges the capcom prime hooks into target's settings file, or on a dry run
// (isDryRun) only inspects it, and returns the initData value and the text line saying what it did
// (installOutcome). A settings file hooks refuses is invalid at its path and line.
func installHooks(worktreeRoot string, target hooks.Target, isDryRun bool) (status string, line string, err error) {
	install := hooks.Install
	if isDryRun {
		install = hooks.Inspect
	}
	installed, err := install(worktreeRoot, target)
	return installOutcome(installed, err, isDryRun,
		"the "+primeCommand+" hooks to "+target.Path, target.Path+" already runs "+primeCommand)
}

// installApogeeHooks adds the capcom prime reaction to the apogee project config, or on a dry run
// (isDryRun) only inspects it, and returns the initData value and the text line saying what it did
// (installOutcome). A config hooks refuses is invalid at its path and, where one is to blame, its
// line.
func installApogeeHooks(worktreeRoot string, isDryRun bool) (status string, line string, err error) {
	install := hooks.InstallApogee
	if isDryRun {
		install = hooks.InspectApogee
	}
	installed, err := install(worktreeRoot)
	return installOutcome(installed, err, isDryRun,
		"the "+primeCommand+" reaction to "+hooks.ApogeePath, hooks.ApogeePath+" already runs "+primeCommand)
}

// installCopilotHooks adds the capcom prime sessionStart hook to the GitHub Copilot hooks file, or
// on a dry run (isDryRun) only inspects it, and returns the initData value and the text line saying
// what it did (installOutcome). A hooks file hooks refuses is invalid at its path (hooksFailure).
func installCopilotHooks(worktreeRoot string, isDryRun bool) (status string, line string, err error) {
	install := hooks.InstallCopilot
	if isDryRun {
		install = hooks.InspectCopilot
	}
	installed, err := install(worktreeRoot)
	return installOutcome(installed, err, isDryRun,
		"the "+primeCommand+" hook to "+hooks.CopilotPath, hooks.CopilotPath+" already runs "+hooks.CopilotPrimeCommand)
}

// installOMPHooks writes the OMP extension running capcom prime, or on a dry run (isDryRun) only
// inspects it, and returns the initData value and the text line saying what it did
// (installOutcome). A file hooks refuses is invalid at its path (hooksFailure).
func installOMPHooks(worktreeRoot string, isDryRun bool) (status string, line string, err error) {
	install := hooks.InstallOMP
	if isDryRun {
		install = hooks.InspectOMP
	}
	installed, err := install(worktreeRoot)
	return installOutcome(installed, err, isDryRun,
		"the "+primeCommand+" extension to "+hooks.OMPPath, hooks.OMPPath+" already runs "+primeCommand)
}

// installPiHooks writes the pi extension running capcom prime, or on a dry run (isDryRun) only
// inspects it, and returns the initData value and the text line saying what it did
// (installOutcome). A file hooks refuses is invalid at its path (hooksFailure).
func installPiHooks(worktreeRoot string, isDryRun bool) (status string, line string, err error) {
	install := hooks.InstallPi
	if isDryRun {
		install = hooks.InspectPi
	}
	installed, err := install(worktreeRoot)
	return installOutcome(installed, err, isDryRun,
		"the "+primeCommand+" extension to "+hooks.PiPath, hooks.PiPath+" already runs "+primeCommand)
}

// installOutcome turns what an installer, or on a dry run (isDryRun) its inspect variant, reported
// into the initData value and the text line: "added <addition>" or "would add <addition>" when the
// entry is or would be added, presentLine when it is already there. An installer's failure goes
// through hooksFailure.
func installOutcome(installed hooks.Status, err error, isDryRun bool, addition, presentLine string) (status string, line string, failure error) {
	switch {
	case err != nil:
		return "", "", hooksFailure(err)
	case installed != hooks.Added:
		return claudeHooksPresent, presentLine + "\n", nil
	case isDryRun:
		return claudeHooksWouldAdd, "would add " + addition + "\n", nil
	default:
		return claudeHooksAdded, "added " + addition + "\n", nil
	}
}

// hooksFailure types a failure of an internal/hooks editor: a *hooks.Error is invalid at its path
// and line, anything else goes through output.AsError.
func hooksFailure(err error) error {
	var failure *hooks.Error
	if errors.As(err, &failure) {
		return &output.Error{
			Code:    output.CodeInvalid,
			Path:    failure.Path,
			Line:    failure.Line,
			Message: failure.Message,
		}
	}
	return output.AsError(err)
}

// mergeDriverConfig are the git config commands that define the capcom-log merge driver. capcom
// never writes .git/config, so init --merge-driver prints them for the user to run.
var mergeDriverConfig = []string{
	`git config merge.capcom-log.name "capcom Log merge"`,
	`git config merge.capcom-log.driver "capcom merge-driver %O %A %B %P %S %X %Y"`,
}

// installMergeDriver adds the capcom-log merge driver lines of both issue roots, .capcom/issues/
// and .capcom/issues-closed/, to .gitattributes in the working tree at worktreeRoot, each it lacks
// (hooks.InstallMergeAttribute), or on a dry run (isDryRun) only inspects it
// (hooks.InspectMergeAttribute), and returns the initData value and the text line saying what it
// did (installOutcome). A .gitattributes that cannot be read or replaced is invalid at its path.
func installMergeDriver(worktreeRoot string, isDryRun bool) (status string, line string, err error) {
	install := hooks.InstallMergeAttribute
	if isDryRun {
		install = hooks.InspectMergeAttribute
	}
	installed, err := install(worktreeRoot)
	return installOutcome(installed, err, isDryRun,
		"the capcom-log merge driver to "+hooks.GitattributesPath,
		hooks.GitattributesPath+" already sets the capcom-log merge driver")
}

// mergeDriverConfigText is what init --merge-driver prints in text mode: git runs the driver only
// once the repository's config defines it.
func mergeDriverConfigText() string {
	return "git uses the capcom-log merge driver only once it is configured; run:\n  " +
		strings.Join(mergeDriverConfig, "\n  ") + "\n"
}

// agentsHint is the line init prints after creating a store: init writes no agent guide, so it
// names the command that does and blockFile, the block file it writes (agents.file).
func agentsHint(blockFile string) string {
	return "run capcom agents to write the capcom block into " + blockFile + "\n"
}

// initText reports the store init found at root, or created with the paths in created, followed,
// for a store it created, by agentsHint for blockFile.
func initText(root, blockFile string, created []string) string {
	if len(created) == 0 {
		return "capcom store already initialized at " + root + "\n"
	}
	var text strings.Builder
	text.WriteString("initialized capcom store at " + root + "\n")
	for _, path := range created {
		text.WriteString("created " + path + "\n")
	}
	text.WriteString(agentsHint(blockFile))
	return text.String()
}

// dryRunText is what init --dry-run prints before its per-flag lines: dryRunLine, then a would
// create line for each path in created.
func dryRunText(created []string) string {
	var text strings.Builder
	text.WriteString(dryRunLine + "\n")
	for _, path := range created {
		text.WriteString("would create " + path + "\n")
	}
	return text.String()
}

// codexHooksPath is the Codex hooks file init --codex-hooks merges into, relative to the working
// tree root.
var codexHooksPath = hooks.Codex.Path

// primeCommand is the command the Claude Code and Codex hooks and the apogee reaction run.
const primeCommand = hooks.PrimeCommand

// claudeHooksSnippet is what plain init prints: the settings that make Claude Code run capcom
// prime, for the user to add by hand or through init --claude-hooks.
func claudeHooksSnippet() string {
	return "To brief Claude Code at every session start and before compaction, add to " +
		hooks.Claude.Path + " (or run capcom init --" + flagClaudeHooks + "):\n" + string(hooks.Snippet(hooks.Claude))
}
