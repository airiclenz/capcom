package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/airiclenz/capcom/internal/boardlink"
	"github.com/airiclenz/capcom/internal/termsafe"
	"github.com/airiclenz/capcom/internal/websrv"
)

// The Board tab's texts: the empty state, shown while this worktree has no join record, the labels
// of the joined board's address and name, and the lead of a join record that cannot be read.
const (
	boardEmptyText    = "no board: capcom board open, or capcom board join <address>"
	boardAddressLabel = "board  "
	boardNameLabel    = "name   "
	boardErrorPrefix  = "board record: "
)

// boardTab is the Board tab's state: the last read of this worktree's join record and the first
// row of the pane on screen. isRead reports that a read has applied; isFound that it found a
// record, and err that it failed.
type boardTab struct {
	isRead  bool
	isFound bool
	record  boardlink.Record
	err     error
	offset  int
}

// boardMsg carries a read of the join record: the record, whether one was found, and the read's
// error.
type boardMsg struct {
	record  boardlink.Record
	isFound bool
	err     error
}

// loadBoard returns a command that reads the join record at path and reports it as a boardMsg.
// It reads the local file only and makes no network call.
func loadBoard(path string) tea.Cmd {
	return func() tea.Msg {
		record, isFound, err := boardlink.ReadRecord(path)
		return boardMsg{record: record, isFound: isFound, err: err}
	}
}

// applyBoard takes a read of the join record, keeping the pane's first row within its lines.
func (m model) applyBoard(msg boardMsg) model {
	m.board.isRead = true
	m.board.isFound = msg.isFound
	m.board.record = msg.record
	m.board.err = msg.err
	return m.scrollBoard(0)
}

// showBoard returns the command that reads the join record afresh, so the tab shows a board
// joined or left since it was last read.
func (m model) showBoard() (model, tea.Cmd) {
	return m, loadBoard(m.boardRecordPath)
}

// boardLines returns the Board tab's lines: none before the join record's first read, the read's
// error when it failed, the empty state when this worktree has no join record, and otherwise the
// board's host and port, never its token, and the name the worktree joined under. Every text from
// the record is escaped, so a control byte shows as visible \xHH text.
func (m model) boardLines() []string {
	switch {
	case !m.board.isRead:
		return nil
	case m.board.err != nil:
		return []string{boardErrorPrefix + termsafe.Escape(m.board.err.Error())}
	case !m.board.isFound:
		return []string{boardEmptyText}
	}
	// The address holds the token, so only its host and port are shown; an address that does not
	// parse is described by the error, which never names the token.
	address, _, err := websrv.ParseAddress(m.board.record.Address)
	if err != nil {
		address = err.Error()
	}
	return []string{
		boardAddressLabel + termsafe.Escape(address),
		boardNameLabel + termsafe.Escape(m.board.record.Name),
	}
}

// boardBody returns the Board tab's height rows: its lines from the pane's first row on, across
// the screen, then the scrollbar.
func (m model) boardBody(height int) []string {
	return m.scrolledPaneRows(m.boardLines(), m.board.offset, height, m.boardWidth())
}

// boardWidth returns the columns of the Board tab's text: the screen's width less the scrollbar.
func (m model) boardWidth() int {
	return max(m.width-scrollbarColumns, 0)
}

// boardKey applies a key on the Board tab, after handleKey has taken the keys that act from
// anywhere: ? opens the help screen, Tab opens the next tab, the page keys scroll the pane a page
// or half a page and the arrows and j k a row. Every other key, Enter, the writes on an issue, e,
// the filter, the dependency view, the divider and layout keys and the sidebar's included, does
// nothing there.
func (m model) boardKey(key string) (model, tea.Cmd) {
	page := m.bodyHeight()
	switch key {
	case keyHelp:
		m.isHelpOpen = true
	case keyNextTab:
		return m.openTab(nextTab(m.tab))
	case keyPageUp:
		return m.scrollBoard(-page), nil
	case keyPageDown:
		return m.scrollBoard(page), nil
	case keyHalfUp:
		return m.scrollBoard(-halfPage(page)), nil
	case keyHalfDown:
		return m.scrollBoard(halfPage(page)), nil
	case keyUp, keyUpVim:
		return m.scrollBoard(-1), nil
	case keyDown, keyDownVim:
		return m.scrollBoard(1), nil
	}
	return m, nil
}

// wheelBoard scrolls the Board tab's pane detailWheelRows rows for a wheel notch.
func (m model) wheelBoard(msg tea.MouseWheelMsg) model {
	switch msg.Button {
	case tea.MouseWheelUp:
		return m.scrollBoard(-detailWheelRows)
	case tea.MouseWheelDown:
		return m.scrollBoard(detailWheelRows)
	}
	return m
}

// scrollBoard moves the Board tab's pane by rows, down when positive, keeping its last line no
// higher than the bottom of the pane and its first line no lower than the top.
func (m model) scrollBoard(rows int) model {
	lastOffset := max(len(m.boardLines())-m.bodyHeight(), 0)
	m.board.offset = min(max(m.board.offset+rows, 0), lastOffset)
	return m
}
