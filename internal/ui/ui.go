package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/store"
)

// Tab is one of the UI's top-level views. The zero value is TabReady, the tab capcom ui opens on.
type Tab int

// The tabs of the UI.
const (
	TabReady Tab = iota
	TabIssues
	TabKnowledge
	TabClosed
	TabBoard
)

// tabOrder is the order of the tabs on the tab bar.
var tabOrder = []Tab{TabIssues, TabReady, TabKnowledge, TabClosed, TabBoard}

// tabNames are the names capcom ui takes on its command line, and tabLabels the tab bar labels,
// both indexed by Tab.
var (
	tabNames = [...]string{
		TabReady:     "ready",
		TabIssues:    "issues",
		TabKnowledge: "knowledge",
		TabClosed:    "closed",
		TabBoard:     "board",
	}
	tabLabels = [...]string{
		TabReady:     "Ready",
		TabIssues:    "Issues",
		TabKnowledge: "Knowledge",
		TabClosed:    "Closed",
		TabBoard:     "Board",
	}
)

// String returns the tab's command-line name.
func (t Tab) String() string {
	return tabNames[t]
}

// ParseTab returns the tab a command-line name names: issues, ready, knowledge, closed or board.
// Any other name is an error that lists the valid ones.
func ParseTab(name string) (Tab, error) {
	names := make([]string, 0, len(tabOrder))
	for _, tab := range tabOrder {
		if tab.String() == name {
			return tab, nil
		}
		names = append(names, tab.String())
	}
	return TabReady, fmt.Errorf("unknown tab %q: want %s", name, strings.Join(names, ", "))
}

// Options configure Run. Store and Index are open and stay owned by the caller, who closes the
// index once Run returns; an index Run re-opens on a changed config.yaml it closes itself. ID,
// when set, names the Issue or Note to select in Tab. IsTabGiven is true when the command line
// named Tab; false, no tab was given and the tab the worktree state file stores opens in its
// place, Tab only when it stores none. In and Out are the terminal the program reads keys from
// and draws on. UserConfigPath names the user config file; empty, the default
// `<os.UserConfigDir>/capcom/config.yaml` is used. UserStatePath names the state file the
// sidebar's width is kept in; empty, the default `<os.UserConfigDir>/capcom/state.yaml` is used.
// UIStatePath names the worktree state file the tab and each tab's selection are kept in; empty,
// the default `<git-dir>/capcom/ui-state.yaml` beside the index is used. NoColor, set when the
// NO_COLOR environment variable is non-empty, draws without any colour, whatever the user config
// file says. Version is the release version the tab bar's right end names, as `<path> ·
// v<Version> · capcom`, where path is Store.WorktreeRoot with Home shown as `~`, or as
// `v<Version> · capcom` when the terminal is too narrow for the path; empty, the tab bar draws no
// version label. Home is the home directory the path is shortened by; empty, the user's home
// directory with symlinks resolved is used, and none when it cannot be found. TracePath, the
// value of TraceVariable, names the file the detail reads are traced to; empty, nothing is traced
// and no file is touched.
//
// The rest serve a terminal that is not a TTY, such as a browser's; all zero, Run detects the
// terminal as before. Context, when set, stops the program when it ends, and Run then returns nil;
// with it, Run handles no signals, leaving them to the caller. Width and Height, when both are
// positive, are the terminal's size at the start. Resizes, when set, feeds each later size; Run
// stops reading it when the program ends or the channel is closed. ColorProfile forces the colours
// drawn; zero, the colour profile is detected from Out and the environment. Environment is the
// terminal's environment, as `KEY=value` lines; nil, the process environment is used.
//
// Three more fence a session in, as a web session needs; all false, the session is a terminal
// session as before. IsReadOnly refuses every write on an issue (claim, status, close, reopen,
// log) with readOnlyText and a post to the board with boardReadOnlyText, and the help screen and
// the key hints leave those keys out. IsEditorOff refuses e with
// editorOffText, and the help screen leaves e out. IsHostClipboardOff makes a copy write neither
// the host's native clipboard nor tmux's paste buffer; OSC 52 still goes out to the terminal.
type Options struct {
	Store          *store.Store
	Index          *index.Index
	Tab            Tab
	ID             string
	IsTabGiven     bool
	In             io.Reader
	Out            io.Writer
	UserConfigPath string
	UserStatePath  string
	UIStatePath    string
	NoColor        bool
	Version        string
	Home           string
	TracePath      string
	Context        context.Context
	Width          int
	Height         int
	Resizes        <-chan Size
	ColorProfile   colorprofile.Profile
	Environment    []string

	IsReadOnly         bool
	IsEditorOff        bool
	IsHostClipboardOff bool
}

// Size is a terminal's size in columns and rows.
type Size struct {
	Width  int
	Height int
}

// Run runs the terminal UI until the user quits, with q or a second ctrl+c. It first loads the user config
// file, creating it when it is missing; a file it cannot use is reported in the status bar and the
// UI runs on the default config. It then loads the state file, never creating it, and starts the
// sidebar on the width stored there; every width change a key makes is saved to it. A state file
// it cannot load or save is reported in the status bar and the UI runs on. It also loads the
// worktree state file, ui-state.yaml, never creating it: with no tab given it opens on the tab
// stored there, and each tab selects the id stored for it unless the command line named one
// there. A stored tab or id that no longer applies falls back to Ready or the first row without
// a word; a worktree state file it cannot load is reported in the status bar and the UI runs on.
// A tab change is saved to that file at once and a selection change a second after the last one;
// quitting writes a change still waiting, and a tab the command line named that is not the stored
// one. The first save that fails this session is reported in
// the status bar, later ones are not, and the UI runs on.
//
// With options.TracePath set, Run appends to that file, created with mode 0600 when missing, one
// line per detail read event, per wait on the session's mutex past traceWaitThreshold and per
// change of the detail pane drawn. A path it cannot open fails Run before the screen opens, with
// `CAPCOM_UI_TRACE: <path>: <error>`.
func Run(options Options) error {
	trace, err := openTracer(options.TracePath)
	if err != nil {
		return err
	}
	initial := newModel(options)
	initial.tracer = trace
	initial.session.tracer = trace
	program := tea.NewProgram(initial, programOptions(options)...)
	stopResizes := forwardResizes(program, options.Resizes)
	final, err := program.Run()
	initial.cancelBoard()
	stopResizes()
	if isStoppedByContext(options.Context, err) {
		err = nil
	}
	if err != nil {
		err = fmt.Errorf("run the terminal UI: %w", err)
	}
	if finalModel, isModel := final.(model); isModel {
		// The status bar is gone, and a file that only remembers where the UI was must not fail
		// capcom ui's exit, so a failed last save goes unreported, as later failures do in a session.
		_ = finalModel.flushWorktreeState()
	}
	if closeErr := initial.session.close(); closeErr != nil {
		err = errors.Join(err, fmt.Errorf("close the re-opened index: %w", closeErr))
	}
	if closeErr := trace.close(); closeErr != nil {
		err = errors.Join(err, fmt.Errorf("write the trace: %w", closeErr))
	}
	return err
}

// programOptions returns the program options options asks for: its terminal, and only those of
// Context, the size, ColorProfile and Environment that are set.
func programOptions(options Options) []tea.ProgramOption {
	programOptions := []tea.ProgramOption{
		tea.WithInput(options.In),
		tea.WithOutput(options.Out),
	}
	if options.Context != nil {
		programOptions = append(programOptions,
			tea.WithContext(options.Context),
			tea.WithoutSignalHandler(),
		)
	}
	if options.Width > 0 && options.Height > 0 {
		programOptions = append(programOptions, tea.WithWindowSize(options.Width, options.Height))
	}
	if options.ColorProfile != colorprofile.Unknown {
		programOptions = append(programOptions, tea.WithColorProfile(options.ColorProfile))
	}
	if options.Environment != nil {
		programOptions = append(programOptions, tea.WithEnvironment(options.Environment))
	}
	return programOptions
}

// forwardResizes hands program each size received on resizes as a tea.WindowSizeMsg, until the
// returned stop is called or resizes is closed. Stop returns once the forwarding has ended; call it
// after the program has ended, so a size still being handed over is dropped and never blocks. A nil
// resizes forwards nothing.
func forwardResizes(program *tea.Program, resizes <-chan Size) (stop func()) {
	if resizes == nil {
		return func() {}
	}
	done := make(chan struct{})
	var forwarding sync.WaitGroup
	forwarding.Add(1)
	go func() {
		defer forwarding.Done()
		for {
			select {
			case <-done:
				return
			case size, isOpen := <-resizes:
				if !isOpen {
					return
				}
				// Send returns at once when the program has ended.
				program.Send(tea.WindowSizeMsg{Width: size.Width, Height: size.Height})
			}
		}
	}()
	return func() {
		close(done)
		forwarding.Wait()
	}
}

// isStoppedByContext reports whether err is the program's own report that ctx ended it, and not a
// failure that came with the end.
func isStoppedByContext(ctx context.Context, err error) bool {
	return ctx != nil && ctx.Err() != nil &&
		errors.Is(err, tea.ErrProgramKilled) && errors.Is(err, ctx.Err())
}
