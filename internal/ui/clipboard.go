package ui

import (
	"cmp"
	"fmt"
	"os"
	"runtime"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/airiclenz/capcom/internal/clipboard"
)

// flashDuration is how long the status bar shows a flash, such as the copy notice, before its
// flashClearMsg clears it.
const flashDuration = 2 * time.Second

// copiedFormat is the copy notice: the count of runes copied and its noun, char or chars.
const copiedFormat = "copied %d %s"

// The notices of a copy by key.
const (
	// copiedIDFormat is the notice of a copied id.
	copiedIDFormat = "copied %s"
	// nothingToCopyText is the notice of a copy key pressed with no id under the cursor.
	nothingToCopyText = "nothing to copy"
	// quitAgainText stands in for the key hints while another ctrl+c quits.
	quitAgainText = "ctrl+c again quits"
)

// The copy notice's nouns, for one rune and for any other count.
const (
	copiedNounOne   = "char"
	copiedNounOther = "chars"
)

// flashClearMsg clears the status bar's flash once flashDuration has passed. gen is the flash
// that scheduled it, model.flashGen then: a clear for a flash a later one has since replaced
// changes nothing.
type flashClearMsg struct{ gen int }

// tickFunc schedules a message after a duration: tea.Tick's shape, which tests replace so no real
// clock runs.
type tickFunc func(time.Duration, func(time.Time) tea.Msg) tea.Cmd

// clipboardWriter returns the clipboard.Writer the copy writes through: this process's OS and
// environment, with the working tree at worktreeRoot as the fence no clipboard or tmux program may
// resolve inside.
func clipboardWriter(worktreeRoot string) clipboard.Writer {
	return clipboard.Writer{GOOS: runtime.GOOS, Getenv: os.Getenv, Root: worktreeRoot}
}

// interruptKey applies ctrl+c outside the prompts, the status picker and the help screen: it copies
// as copyUnderCursor does and arms the quit, and pressed again while armed it quits. The quit is
// armed for as long as the notice shows, unless a message disarmsQuit names comes first.
func (m model) interruptKey() (model, tea.Cmd) {
	if m.isQuitArmed {
		return m, tea.Quit
	}
	next, cmd := m.copyUnderCursor()
	next.isQuitArmed = true
	return next, cmd
}

// disarmsQuit reports whether msg makes the next ctrl+c copy again instead of quitting: any other
// key, a click and the wheel, each of which can move the cursor to another id to copy.
func disarmsQuit(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return msg.String() != keyInterrupt
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		return true
	}
	return false
}

// copyUnderCursor copies what the user stands on: the text the detail selection highlights on
// screen, which stays highlighted, or with none the id cursorID names, with the notice `copied <id>`. With
// neither it copies nothing and says so. Its notice goes ahead of the Tree lock: cut off behind a
// long lock text on a narrow row, it would invite the second ctrl+c that quits.
func (m model) copyUnderCursor() (model, tea.Cmd) {
	var cmd tea.Cmd
	isDetailShown := !m.isSinglePane() || m.isDetailOpen
	if text := m.selectedText(); isDetailShown && text != "" {
		m, cmd = m.copyText(text)
	} else if id := m.cursorID(); id != "" {
		m, cmd = m.copyWithNotice(id, fmt.Sprintf(copiedIDFormat, id))
	} else {
		m, cmd = m.showFlash(nothingToCopyText)
	}
	m.isFlashLeading = true
	return m, cmd
}

// cursorID returns the id under the cursor, "" when there is none: the dependency view's selected
// row while the view is open and lists any, a dep that names no issue included, otherwise the open
// tab's sidebar selection. It is on one line with no control byte (oneLine), as the row shows it,
// so a malformed dep cannot carry a second line into a shell it is pasted in.
func (m model) cursorID() string {
	if rows := m.deps.rows(); m.deps.isOpen {
		if selected := m.deps.cursor.highlight(len(rows)); selected >= 0 {
			return oneLine(cmp.Or(rows[selected].id, rows[selected].missing))
		}
	}
	id, _ := m.sidebarSelection()
	return oneLine(id)
}

// showFlash shows text as the status bar's flash, in its place behind the Tree lock and with no
// quit armed, and returns the tick that clears it after flashDuration.
func (m model) showFlash(text string) (model, tea.Cmd) {
	m = m.withFlash(text)
	m.flashGen++
	gen := m.flashGen
	return m, m.flashTick(flashDuration, func(time.Time) tea.Msg { return flashClearMsg{gen: gen} })
}

// copyText copies text as copyWithNotice does, with the notice `copied N chars`, N the runes of
// text.
func (m model) copyText(text string) (model, tea.Cmd) {
	count := utf8.RuneCountInString(text)
	noun := copiedNounOther
	if count == 1 {
		noun = copiedNounOne
	}
	return m.copyWithNotice(text, fmt.Sprintf(copiedFormat, count, noun))
}

// copyWithNotice copies text over every route at once: OSC 52 through setClipboard, the native
// clipboard through writeNative and, inside tmux, tmux's paste buffer through writeTmux. It shows
// notice as the status bar's flash and returns the commands of the three writes with the tick that
// clears the flash after flashDuration.
//
// OSC 52 stays the primary route: it reaches the far end of an ssh session, where no local program
// can. The native and tmux writes are best-effort fallbacks for a terminal that drops the escape
// and for tmux, which drops it on its default set-clipboard external. Any of the three may land
// where the others did not, so the notice shows whatever the fallbacks return.
//
// With the host clipboard off, as in a web session whose host is not the user's machine, the copy
// goes out over OSC 52 alone: the native and tmux writes are left out.
func (m model) copyWithNotice(text, notice string) (model, tea.Cmd) {
	m, clearFlash := m.showFlash(notice)
	if m.isHostClipboardOff {
		return m, tea.Batch(m.setClipboard(text), clearFlash)
	}
	return m, tea.Batch(
		m.setClipboard(text),
		bestEffortWrite(m.writeNative, text),
		bestEffortWrite(m.writeTmux, text),
		clearFlash,
	)
}

// bestEffortWrite returns the command that hands text to write off the Update goroutine and
// reports nothing. The error is dropped on purpose: the write runs beside OSC 52, never instead of
// it, so a host with no clipboard program or outside tmux keeps the OSC 52 copy without a report
// of a failure for a copy that may well have landed. write is read when the copy builds its
// commands, not when the command runs, so the command never reaches a seam swapped since.
func bestEffortWrite(write func(string) error, text string) tea.Cmd {
	return func() tea.Msg {
		_ = write(text)
		return nil
	}
}

// applyFlashClear clears the status bar's flash when msg is the clear of the flash it shows; the
// clear of a flash since replaced changes nothing.
func (m model) applyFlashClear(msg flashClearMsg) model {
	if msg.gen == m.flashGen {
		return m.withFlash("")
	}
	return m
}

// withFlash makes text the flash, "" for none, and drops what held for the one before it: its
// place ahead of the Tree lock and the armed quit.
func (m model) withFlash(text string) model {
	m.flash = text
	m.isFlashLeading = false
	m.isQuitArmed = false
	return m
}
