package ui

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/airiclenz/capcom/internal/boardlink"
	"github.com/airiclenz/capcom/internal/termsafe"
	"github.com/airiclenz/capcom/internal/ui/markdown"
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

// The texts of the board's messages: the lead of each row of a message's text, what a TAB in it
// shows as, the layout of the time its header names, the lines of a board that is gone and of one
// that does not answer, and the lead of a read that failed another way.
const (
	boardTextPrefix       = "  | "
	boardTabSpaces        = "    "
	boardTimeLayout       = "15:04"
	boardClosedText       = "board closed"
	boardUnreachableText  = "board not reachable: it has ended or the connection to it is down; trying again"
	boardFetchErrorPrefix = "board: "
)

// boardMinTextWidth is the fewest columns a message's text wraps to, what a terminal 20 columns
// wide leaves it. A narrower pane cuts the rows instead, so a size not known yet never wraps a
// full board to a row per character.
const boardMinTextWidth = 14

// boardLeadLines counts the Board tab's lines above the first message: the address, the name and
// a blank line.
const boardLeadLines = 3

// nonBreakingSpace is the space a row of a message never breaks at.
const nonBreakingSpace = '\u00a0'

// keyPost opens the prompt for a post to the board on the Board tab.
const keyPost = "p"

// The texts and the name of a post to the board: the name every post from the UI is sent under,
// the prompt that asks for its text, the lead of a post the board refused and the notice that
// refuses one in a read-only session, naming how to start one that posts.
const (
	boardPostName          = "user"
	boardPostPrompt        = "post as user: "
	boardPostFailurePrefix = "board post: "
	boardReadOnlyText      = "read-only: restart capcom ui --web with --allow-writes to post to the board"
)

// boardFetchTimeout bounds one read of the board's history, so a board that stops answering
// mid-reply frees the one read in flight for the next tick.
const boardFetchTimeout = 10 * time.Second

// boardSource reads and posts to a board. History reads its history: the messages above the
// sequence number after on the board served at address, from every sender, joining nobody and
// moving no read position. Post posts text as a message from name to the board served at address,
// moving no read position.
type boardSource interface {
	History(ctx context.Context, address string, after uint64) (boardlink.MessagesReply, error)
	Post(ctx context.Context, address, name, text string) (boardlink.PostReply, error)
}

// clientSource is the boardSource the UI runs on: a boardlink.Client at the join record's
// address, never a boardlink.Session, so a board that does not answer leaves the join record in
// place and a read-only session writes nothing under the git directory.
type clientSource struct{}

// History reads the history of the board at address through a boardlink.Client.
func (clientSource) History(ctx context.Context, address string, after uint64) (boardlink.MessagesReply, error) {
	client := boardlink.Client{Address: address}
	return client.History(ctx, after)
}

// Post posts text from name to the board at address through a boardlink.Client of its own, so a
// post run off the update loop shares no state with a read in flight. Its ack of 0 leaves name's
// read position where it was.
func (clientSource) Post(ctx context.Context, address, name, text string) (boardlink.PostReply, error) {
	client := boardlink.Client{Address: address}
	return client.Post(ctx, name, text, 0)
}

// boardTab is the Board tab's state: the last read of this worktree's join record and the first
// row of the pane on screen. isRead reports that a read has applied; isFound that it found a
// record, and err that it failed. address is the board the messages came from, messages the
// board's messages shown, oldest first, rows those messages as the pane draws them, kept by
// rewrapBoard, and after the sequence number of the last of them.
// isFetching reports a read of the history in flight, at most one; isGone that the board is gone,
// which stops the reads until the join record is read again; fetchErr is the error of the last
// read, nil once one succeeds.
type boardTab struct {
	isRead     bool
	isFound    bool
	record     boardlink.Record
	err        error
	offset     int
	address    string
	messages   []boardlink.Message
	rows       boardRows
	after      uint64
	isFetching bool
	isGone     bool
	fetchErr   error
}

// boardRows is the board's messages wrapped to rows, kept between frames because a board holds up
// to 1000 messages of 64 KiB. texts holds the rows and lines, for each row, the number of the
// message line it shows, counting every header and every line of text from 0: that number is the
// same at every width. wrapped counts the messages the rows hold; limit and measure are the columns
// and the width measure their text is wrapped in.
type boardRows struct {
	texts   []string
	lines   []int
	wrapped int
	limit   int
	measure markdown.Measure
}

// boardMsg carries a read of the join record: the record, whether one was found, and the read's
// error.
type boardMsg struct {
	record  boardlink.Record
	isFound bool
	err     error
}

// boardHistoryMsg carries one read of the history of the board at address: the reply and the
// read's error.
type boardHistoryMsg struct {
	address string
	reply   boardlink.MessagesReply
	err     error
}

// boardPostedMsg carries the end of a post to the board at address: the post's error, nil when
// the board took it.
type boardPostedMsg struct {
	address string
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

// readHistory returns a command that reads the history above after of the board at address
// through source, bounded by ctx and boardFetchTimeout, and reports it as a boardHistoryMsg.
func readHistory(ctx context.Context, source boardSource, address string, after uint64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, boardFetchTimeout)
		defer cancel()
		reply, err := source.History(ctx, address, after)
		return boardHistoryMsg{address: address, reply: reply, err: err}
	}
}

// postBoard returns a command that posts text as boardPostName to the board at address through
// source, bounded by ctx and boardFetchTimeout, and reports it as a boardPostedMsg.
func postBoard(ctx context.Context, source boardSource, address, text string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, boardFetchTimeout)
		defer cancel()
		_, err := source.Post(ctx, address, boardPostName, text)
		return boardPostedMsg{address: address, err: err}
	}
}

// canPost reports whether p opens the post prompt: on the Board tab of a session that may post,
// while the join record names a board.
func (m model) canPost() bool {
	return m.tab == TabBoard && !m.isReadOnly && m.board.address != ""
}

// openBoardPrompt opens the prompt p asks for a post's text with, over the board the join record
// names. A read-only session is refused with boardReadOnlyText and opens no prompt, and with no
// board to post to p does nothing.
func (m model) openBoardPrompt() model {
	if m.isReadOnly {
		m = m.withReport(boardReadOnlyText)
		return m
	}
	if m.board.address == "" {
		return m
	}
	m.textPrompt = textPrompt{
		isOpen:  true,
		address: m.board.address,
		line:    newLineInput(boardPostPrompt, "", m.width, m.theme.input),
	}
	return m
}

// applyBoardPosted takes the end of a post: a refusal or a failure shows its error in the status
// bar, and a post the board took clears it and reads the board's new messages, the post among
// them, unless a read is in flight already, when the next tick reads them.
func (m model) applyBoardPosted(msg boardPostedMsg) (model, tea.Cmd) {
	if msg.err != nil {
		m = m.withReport(boardPostFailurePrefix + msg.err.Error())
		return m, nil
	}
	m = m.withReport("")
	return m.fetchBoard()
}

// applyBoard takes a read of the join record, keeping the pane's first row within its lines, and
// starts a read of the board's history. A record that names another board, or none, drops the
// messages shown; a read of the record also clears a gone board and a failed read, so opening the
// tab again tries the board once more.
func (m model) applyBoard(msg boardMsg) (model, tea.Cmd) {
	m.board.isRead = true
	m.board.isFound = msg.isFound
	m.board.record = msg.record
	m.board.err = msg.err
	if address := m.boardAddress(); address != m.board.address {
		m.board.address = address
		m.board.messages = nil
		m.board.rows = boardRows{}
		m.board.after = 0
	}
	m.board.isGone = false
	m.board.fetchErr = nil
	return m.scrollBoard(0).fetchBoard()
}

// boardAddress returns the address of the board the join record names, "" when there is none.
func (m model) boardAddress() string {
	if !m.board.isFound || m.board.err != nil {
		return ""
	}
	return m.board.record.Address
}

// fetchBoard starts a read of the board's messages above the last one shown, unless the Board
// tab is not shown, no join record names a board, the board is gone or a read is in flight.
func (m model) fetchBoard() (model, tea.Cmd) {
	if m.tab != TabBoard || m.board.address == "" || m.board.isGone || m.board.isFetching {
		return m, nil
	}
	m.board.isFetching = true
	return m, readHistory(m.boardCtx, m.boardSource, m.board.address, m.board.after)
}

// applyBoardHistory takes one read of the board's history. A read of a board the join record no
// longer names is dropped and the named one is read; a gone board, one that does not answer and
// whose recorded server has ended included, shows boardClosedText and is read no more; any other
// failure shows its error until a read succeeds. New messages are added
// after the ones shown, and a reply that left messages out reads the rest at once. A pane that
// showed its last line, or no message yet, follows the newest one.
func (m model) applyBoardHistory(msg boardHistoryMsg) (model, tea.Cmd) {
	m.board.isFetching = false
	if msg.address != m.board.address {
		return m.fetchBoard()
	}
	isAtBottom := m.isBoardAtBottom()
	isFirstBatch := len(m.board.messages) == 0
	switch {
	case errors.Is(msg.err, boardlink.ErrGone), errors.Is(msg.err, boardlink.ErrUnreachable) && m.board.record.Server.HasEnded():
		m.board.isGone = true
		return m.followBoard(isAtBottom), nil
	case msg.err != nil:
		m.board.fetchErr = msg.err
		return m.followBoard(isAtBottom), nil
	}
	m.board.fetchErr = nil
	for _, message := range msg.reply.Messages {
		if message.Seq > m.board.after {
			m.board.messages = append(m.board.messages, message)
			m.board.after = message.Seq
		}
	}
	m = m.rewrapBoard(isAtBottom || (isFirstBatch && len(m.board.messages) > 0))
	if msg.reply.Unread > 0 {
		return m.fetchBoard()
	}
	return m, nil
}

// followBoard moves the Board tab's pane to its last line when isFollowing is set, and otherwise
// keeps its first row within its lines.
func (m model) followBoard(isFollowing bool) model {
	if isFollowing {
		m.board.offset = m.lastBoardOffset()
		return m
	}
	return m.scrollBoard(0)
}

// isBoardAtBottom reports whether the Board tab's pane shows its last line.
func (m model) isBoardAtBottom() bool {
	return m.board.offset >= m.lastBoardOffset()
}

// rewrapBoard brings the messages' rows up to the messages, the pane's width and the painter's
// measure, and must run after each change of one of them. With isFollowing set the pane then shows
// its last line; otherwise the message line on its top row stays there, as far as the pane's last
// line allows. A caller that follows a pane at its bottom reads isBoardAtBottom before the change.
func (m model) rewrapBoard(isFollowing bool) model {
	shown := m.board.rows
	limit := max(m.boardWidth()-len(boardTextPrefix), boardMinTextWidth)
	m.board.rows = shown.wrap(m.board.messages, limit, m.markdownTheme.Measure)
	if !isFollowing && !m.board.rows.isWrappedAs(shown) {
		top := m.board.offset - boardLeadLines
		switch {
		case top >= len(shown.lines):
			// The top row is below the messages, so it keeps its distance to their last row.
			m.board.offset += len(m.board.rows.texts) - len(shown.texts)
		case top >= 0:
			m.board.offset = boardLeadLines + m.board.rows.firstRowOf(shown.lines[top])
		}
	}
	return m.followBoard(isFollowing)
}

// isWrappedAs reports whether r and other are wrapped to the same columns in the same measure.
func (r boardRows) isWrappedAs(other boardRows) bool {
	return r.limit == other.limit && r.measure == other.measure
}

// wrap returns the rows of messages, their text wrapped to limit columns of measure behind
// boardTextPrefix. It keeps the rows r holds and adds those of the messages after them, unless
// limit or measure changed, when it wraps every message anew. messages must begin with the ones r
// was built from.
func (r boardRows) wrap(messages []boardlink.Message, limit int, measure markdown.Measure) boardRows {
	if wanted := (boardRows{limit: limit, measure: measure}); !r.isWrappedAs(wanted) {
		r = wanted
	}
	for _, message := range messages[r.wrapped:] {
		r = r.withMessage(message)
	}
	r.wrapped = len(messages)
	return r
}

// withMessage adds a message's rows: the header `#<seq> <from> <hh:mm>` in local time, always one
// row, then each line of its text wrapped behind boardTextPrefix, with the sender and the text
// escaped and a TAB in the text shown as boardTabSpaces.
func (r boardRows) withMessage(message boardlink.Message) boardRows {
	r = r.withLine("#" + strconv.FormatUint(message.Seq, 10) + " " + termsafe.Escape(message.From) + " " +
		message.At.Local().Format(boardTimeLayout))
	for _, line := range strings.Split(message.Text, "\n") {
		line = strings.ReplaceAll(termsafe.Escape(line), "\t", boardTabSpaces)
		rows := wrapWords(r.measure, line, r.limit)
		for i := range rows {
			rows[i] = boardTextPrefix + rows[i]
		}
		r = r.withLine(rows...)
	}
	return r
}

// withLine adds rows as the rows of the next message line.
func (r boardRows) withLine(rows ...string) boardRows {
	line := 0
	if len(r.lines) > 0 {
		line = r.lines[len(r.lines)-1] + 1
	}
	for _, row := range rows {
		r.texts = append(r.texts, row)
		r.lines = append(r.lines, line)
	}
	return r
}

// firstRowOf returns the first row of the message line numbered line.
func (r boardRows) firstRowOf(line int) int {
	row, _ := slices.BinarySearch(r.lines, line)
	return row
}

// wrapWords returns line as rows of at most limit columns of measure, at least one row. It breaks
// at white space, which it drops there, and breaks a word only when the word alone is wider than
// limit. It does not use Measure.Wrap, which also breaks at every hyphen, so a flag such as --json
// would part from its dashes, and which, like Measure.Hardwrap, can return a row wider than limit.
func wrapWords(measure markdown.Measure, line string, limit int) []string {
	if measure.Width(line) <= limit {
		return []string{line}
	}
	var rows []string
	row, rowWidth := "", 0
	for rest := line; rest != ""; {
		gap, gapWidth := cutRun(measure, rest, true)
		word, wordWidth := cutRun(measure, rest[len(gap):], false)
		rest = rest[len(gap)+len(word):]
		if word == "" {
			break
		}
		if rowWidth+gapWidth+wordWidth <= limit {
			row += gap + word
			rowWidth += gapWidth + wordWidth
			continue
		}
		if row != "" {
			rows = append(rows, row)
		}
		pieces := breakWord(measure, word, limit)
		last := len(pieces) - 1
		rows = append(rows, pieces[:last]...)
		row, rowWidth = pieces[last], measure.Width(pieces[last])
	}
	return append(rows, row)
}

// cutRun returns the graphemes text starts with that are all white space, or with isGap unset all
// something else, and their width in measure. It goes by grapheme, as the measure does, so a
// space that carries a combining character counts as part of a word.
func cutRun(measure markdown.Measure, text string, isGap bool) (string, int) {
	end, width := 0, 0
	for end < len(text) {
		grapheme, columns := ansi.FirstGraphemeCluster(text[end:], measure.Method())
		if isWhiteSpace(grapheme) != isGap {
			break
		}
		end += len(grapheme)
		width += columns
	}
	return text[:end], width
}

// isWhiteSpace reports whether a row of a message may break at grapheme: it is white space only,
// and no non-breaking space.
func isWhiteSpace(grapheme string) bool {
	return !strings.ContainsFunc(grapheme, func(character rune) bool {
		return !unicode.IsSpace(character) || character == nonBreakingSpace
	})
}

// breakWord cuts word into pieces of at most limit columns of measure, between graphemes; a
// grapheme wider than limit is a piece of its own. word must not be empty.
func breakWord(measure markdown.Measure, word string, limit int) []string {
	var pieces []string
	start, end, width := 0, 0, 0
	for end < len(word) {
		grapheme, columns := ansi.FirstGraphemeCluster(word[end:], measure.Method())
		if width+columns > limit && end > start {
			pieces = append(pieces, word[start:end])
			start, width = end, 0
		}
		end += len(grapheme)
		width += columns
	}
	return append(pieces, word[start:])
}

// showBoard returns the command that reads the join record afresh, so the tab shows a board
// joined or left since it was last read.
func (m model) showBoard() (model, tea.Cmd) {
	return m, loadBoard(m.boardRecordPath)
}

// boardLines returns the Board tab's lines: none before the join record's first read, the read's
// error when it failed, the empty state when this worktree has no join record, and otherwise the
// board's host and port, never its token, and the name the worktree joined under, then the
// board's message rows, newest at the bottom, and boardClosedText for a gone board,
// boardUnreachableText for one that does not answer or the error of a read that failed otherwise. Every text from the record or the board is escaped, so a control byte shows
// as visible \xHH text.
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
	lines := []string{
		boardAddressLabel + termsafe.Escape(address),
		boardNameLabel + termsafe.Escape(m.board.record.Name),
	}
	if len(m.board.messages) > 0 {
		lines = append(lines, "")
	}
	lines = append(lines, m.board.rows.texts...)
	switch {
	case m.board.isGone:
		lines = append(lines, "", boardClosedText)
	case errors.Is(m.board.fetchErr, boardlink.ErrUnreachable):
		lines = append(lines, "", boardUnreachableText)
	case m.board.fetchErr != nil:
		lines = append(lines, "", boardFetchErrorPrefix+termsafe.Escape(m.board.fetchErr.Error()))
	}
	return lines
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
// anywhere: ? opens the help screen, Tab opens the next tab, p opens the prompt for a post
// (openBoardPrompt), the page keys scroll the pane a page or half a page and the arrows and j k a
// row. Every other key, Enter, the writes on an issue, e, the filter, the dependency view, the
// divider and layout keys and the sidebar's included, does nothing there.
func (m model) boardKey(key string) (model, tea.Cmd) {
	page := m.bodyHeight()
	switch key {
	case keyHelp:
		m.isHelpOpen = true
	case keyPost:
		return m.openBoardPrompt(), nil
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
	m.board.offset = min(max(m.board.offset+rows, 0), m.lastBoardOffset())
	return m
}

// lastBoardOffset returns the Board tab's pane's first row when its last line sits at the bottom.
func (m model) lastBoardOffset() int {
	return max(len(m.boardLines())-m.bodyHeight(), 0)
}
