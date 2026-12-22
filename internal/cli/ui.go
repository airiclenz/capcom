package cli

import (
	"os"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom"
	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/ui"
	"github.com/airiclenz/capcom/internal/uiweb"
)

// uiMaxArgs is the most arguments capcom ui takes: a tab, then an id.
const uiMaxArgs = 2

// noColorVariable names the environment variable that, set to anything non-empty, turns the
// terminal UI's colours off (https://no-color.org).
const noColorVariable = "NO_COLOR"

// traceVariable names the environment variable that, set to a path, makes the terminal UI append
// a trace of its detail reads to that file.
const traceVariable = ui.TraceVariable

// The help text of capcom ui.
const (
	uiLong = "Open the terminal UI over this store: the Ready, Issues, Knowledge, Closed and Board " +
		"tabs.\n\n" +
		"The Board tab shows the board this worktree joined or hosts, from " +
		"<git-dir>/capcom/board-join.json: its address without the token and the name it joined " +
		"under, or how to open or join one when there is none.\n\n" +
		"With no argument it reopens on the tab and the selection of each tab it last had in this " +
		"worktree, kept in <git-dir>/capcom/ui-state.yaml, and on the Ready tab the first time.\n\n" +
		"A tab name opens that tab, and an id after it selects that Issue or Note there; the " +
		"arguments win over what was kept. The board tab takes no id.\n\n" +
		"It needs a terminal: when stdin or stdout is not one, it fails.\n\n" +
		"With " + traceVariable + " set to a path, it appends to that file one line per " +
		"detail-pane read event (requested, applied, stale, rendered, slow-read notice), per wait " +
		"over 100ms for the store, " +
		"and per change of the detail pane it draws, each a UTC time, an event and key=value " +
		"fields; a path it cannot open fails it before the screen opens.\n\n" +
		"ctrl+c copies the id of the selected Issue or Note, or the highlighted text of the detail " +
		"pane; pressed again while the status bar says so, it quits, as q does at once. Cmd+C copies " +
		"too where the terminal passes it on; many Mac terminals keep it for themselves, and the " +
		"manual's terminal UI page says how to pass it on in VS Code.\n\n" +
		"With --" + flagWeb + " it serves the UI to a browser instead, in the foreground, and needs no " +
		"terminal. It listens on 127.0.0.1 on a free port and prints two lines: the URL to open, " +
		"which carries the server's token, and the ssh -L form that reaches it from another machine.\n\n" +
		"Its record, the token included, is <git-dir>/capcom/ui-web.json (mode 0600), one live server " +
		"per worktree: while one runs, capcom ui --web prints its URL and exits 0, and warns that its " +
		"settings stand when given --" + flagIdle + " or --" + flagAllowWrites + ".\n\n" +
		"A tab and an id open every new browser session there. At most 4 browser sessions run at " +
		"once, each read-only unless --" + flagAllowWrites + " is given, which lets them write to issues " +
		"and post to the board as user; none runs $EDITOR or writes " +
		"the host clipboard. " + traceVariable + " applies to the terminal UI only.\n\n" +
		"It stops after --" + flagIdle + " (30m by default, at least 1m) with no browser connected or " +
		"loading, when the process that started it is gone, and on an interrupt, each time exiting 0 " +
		"with one line on stderr saying why.\n\n" +
		"--json applies only with --" + flagWeb + ": it prints one envelope once the server is up, kind " +
		webUIKind + ", its data the url, port, pid and reused, true when the server was already running."
	uiExample = "  capcom ui                           # the last tab and selection in this worktree\n" +
		"  capcom ui issues                    # the Issues tab\n" +
		"  capcom ui issues login-timeout-race # the Issues tab with that Issue selected\n" +
		"  capcom ui knowledge store-layout    # the Knowledge tab with that Note selected\n" +
		"  capcom ui closed login-timeout-race # the Closed tab with that closed Issue selected\n" +
		"  capcom ui board                     # the Board tab\n" +
		"  capcom ui --web                     # serve it to a browser, read-only\n" +
		"  capcom ui --web issues --allow-writes # every browser session on the Issues tab, writes allowed"
)

// newUICommand runs the terminal UI on the store and index prepare opened, or with --web serves it
// to a browser (runWebUI). The arguments, the web flags and --json are checked in the Args
// validator, so a malformed invocation fails before the index is refreshed.
func (a *app) newUICommand() *cobra.Command {
	var web webFlags
	cmd := &cobra.Command{
		Use:     "ui [issues|ready|knowledge|closed|board] [id]",
		Short:   "Open the terminal UI",
		Long:    uiLong,
		Example: uiExample,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := web.validate(cmd); err != nil {
				return err
			}
			if a.isJSON && !web.isWeb {
				return output.UsageErrorf("%s does not support --%s without --%s", cmd.CommandPath(), flagJSON, flagWeb)
			}
			_, _, _, err := uiTarget(args)
			return err
		},
		Annotations:       map[string]string{annotationIndex: indexRefresh},
		ValidArgsFunction: completeUITarget,
		RunE: runE(func(cmd *cobra.Command, args []string) error {
			tab, id, isTabGiven, err := uiTarget(args)
			if err != nil {
				return err
			}
			if web.isWeb {
				return a.runWebUI(cmd, uiweb.Options{
					Tab:        tab,
					ID:         id,
					IsTabGiven: isTabGiven,
					NoColor:    os.Getenv(noColorVariable) != "",
					Version:    capcom.Version(),
				}, &web)
			}
			in, out, err := a.terminal(cmd)
			if err != nil {
				return err
			}
			return ui.Run(ui.Options{
				Store:      a.store,
				Index:      a.issueIndex,
				Tab:        tab,
				ID:         id,
				IsTabGiven: isTabGiven,
				In:         in,
				Out:        out,
				NoColor:    os.Getenv(noColorVariable) != "",
				Version:    capcom.Version(),
				TracePath:  os.Getenv(traceVariable),
			})
		}),
	}
	web.register(cmd)
	return cmd
}

// uiTarget reads the tab and the id to select from capcom ui's arguments, and whether a tab was
// given: none yields Ready with no tab given, so the tab capcom ui stored for this worktree may
// apply, and an id is taken only after a tab name other than board, whose tab selects nothing.
// Anything else is a usage error.
func uiTarget(args []string) (ui.Tab, string, bool, error) {
	if len(args) > uiMaxArgs {
		return ui.TabReady, "", false, output.UsageErrorf("accepts at most %d args (a tab, then an id), received %d", uiMaxArgs, len(args))
	}
	if len(args) == 0 {
		return ui.TabReady, "", false, nil
	}
	tab, err := ui.ParseTab(args[0])
	if err != nil {
		return ui.TabReady, "", false, output.UsageErrorf("%s", err.Error())
	}
	var id string
	if len(args) == uiMaxArgs {
		if tab == ui.TabBoard {
			return ui.TabReady, "", false, output.UsageErrorf("the board tab takes no id, received %q", args[1])
		}
		id = args[1]
	}
	return tab, id, true, nil
}

// terminal returns the command's stdin and stdout when both are terminals, and otherwise fails
// naming the stream that is not. It checks the streams the command was given, never the
// process's own, so a test's buffers are refused like a pipe.
func (a *app) terminal(cmd *cobra.Command) (*os.File, *os.File, error) {
	in, isInFile := cmd.InOrStdin().(*os.File)
	if !isInFile || !term.IsTerminal(in.Fd()) {
		return nil, nil, output.Errorf(output.CodeInvalid, "capcom ui needs a terminal: stdin is not a terminal")
	}
	out, isOutFile := a.stdout.(*os.File)
	if !isOutFile || !term.IsTerminal(out.Fd()) {
		return nil, nil, output.Errorf(output.CodeInvalid, "capcom ui needs a terminal: stdout is not a terminal")
	}
	return in, out, nil
}
