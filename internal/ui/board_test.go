package ui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/airiclenz/capcom/internal/board"
	"github.com/airiclenz/capcom/internal/boardlink"
	"github.com/airiclenz/capcom/internal/proc"
	"github.com/airiclenz/capcom/internal/websrv"
)

// boardTestToken is the token of the board address the tests record; no view may show it.
const boardTestToken = "c2VjcmV0LXRva2Vu"

// boardTestAddress is the address of the board the tests record, its token included.
const boardTestAddress = "http://127.0.0.1:4242/?t=" + boardTestToken

// recordBoard writes the test model's join record for name on the board at boardTestAddress,
// as `board join` does, without a network call.
func recordBoard(t *testing.T, m model, name string) {
	t.Helper()
	if err := boardlink.NewSession(m.boardRecordPath).Record(boardTestAddress, name); err != nil {
		t.Fatalf("record the board: %v", err)
	}
}

// strippedView returns the model's view without its ANSI styling.
func strippedView(m model) string {
	return ansi.Strip(m.View().Content)
}

func TestBoardTab_FiveKey_OpensTheBoardTab(t *testing.T) {
	m := newTestModel(t, newTestStore(t, nil), wideWidth, wideHeight)

	m = press(t, m, runeKey('5'))

	if m.tab != TabBoard {
		t.Fatalf("tab after 5 = %v, want board", m.tab)
	}
	if view := strippedView(m); !strings.Contains(view, boardEmptyText) {
		t.Errorf("view = %q, want it to hold %q", view, boardEmptyText)
	}
}

func TestBoardTab_NoJoinRecord_MatchesGolden(t *testing.T) {
	m := newTestModel(t, newTestStore(t, nil), wideWidth, wideHeight)

	m = press(t, m, runeKey('5'))

	golden(t, "board-empty-120x30", m.View())
}

func TestBoardTab_JoinRecord_ShowsTheAddressWithoutTheTokenAndTheName(t *testing.T) {
	m := newTestModel(t, newTestStore(t, nil), wideWidth, wideHeight)
	recordBoard(t, m, "alice")

	m = press(t, m, runeKey('5'))

	view := strippedView(m)
	for _, want := range []string{boardAddressLabel + "127.0.0.1:4242", boardNameLabel + "alice"} {
		if !strings.Contains(view, want) {
			t.Errorf("view = %q, want it to hold %q", view, want)
		}
	}
	for _, unwanted := range []string{"t=", boardTestToken, boardEmptyText} {
		if strings.Contains(view, unwanted) {
			t.Errorf("view = %q, want it without %q", view, unwanted)
		}
	}
}

func TestBoardTab_StoredBoardTab_ReopensOnTheBoardTab(t *testing.T) {
	ts := newTestStore(t, nil)

	m := startWithWorktreeState(t, ts, "ui:\n  tab: \"board\"\n", keepOptions)

	if m.tab != TabBoard {
		t.Fatalf("tab = %v, want board", m.tab)
	}
	if view := strippedView(m); !strings.Contains(view, boardEmptyText) {
		t.Errorf("view = %q, want it to hold %q: the join record is read at start", view, boardEmptyText)
	}
}

func TestBoardTab_WriteFilterSidebarAndLayoutKeys_DoNothing(t *testing.T) {
	keys := []tea.KeyPressMsg{
		specialKey(tea.KeyEnter), specialKey(tea.KeyEscape),
		runeKey('a'), runeKey('s'), runeKey('c'), runeKey('R'), runeKey('L'), runeKey('e'),
		runeKey('/'), runeKey('d'), runeKey('<'), runeKey('>'), runeKey('v'),
		runeKey('h'), runeKey('l'), specialKey(tea.KeyLeft), specialKey(tea.KeyRight),
	}
	ts := newTestStore(t, readyFiles)
	for _, key := range keys {
		t.Run(key.String(), func(t *testing.T) {
			options := newTestOptions(t, ts)
			m := press(t, startModel(t, options, wideWidth, wideHeight), runeKey('5'))
			before := m.View().Content

			m = press(t, m, key)

			if m.tab != TabBoard {
				t.Errorf("tab = %v, want board", m.tab)
			}
			if m.prompt.isOpen || m.textPrompt.isOpen || m.picker.isOpen || m.isFilterOpen || m.deps.isOpen {
				t.Errorf("%s opened a prompt, the picker, the filter line or the dependency view", key)
			}
			if m.layoutChoice != "" || m.sidebarRatio != 0 || m.stackedRatio != 0 {
				t.Errorf("layout = %q, ratios %v and %v, want them as they were", m.layoutChoice, m.sidebarRatio, m.stackedRatio)
			}
			if got := m.View().Content; got != before {
				t.Errorf("view after %s differs:\n%s\nwant\n%s", key, ansi.Strip(got), ansi.Strip(before))
			}
			assertNoStateFile(t, options.UserStatePath)
		})
	}
}

func TestBoardTab_Clicks_ChangeNothing(t *testing.T) {
	ts := newTestStore(t, readyFiles)
	options := newTestOptions(t, ts)
	m := press(t, startModel(t, options, wideWidth, wideHeight), runeKey('5'))
	m.sidebarRatio = 0.4
	before := m.View().Content
	clicks := []tea.MouseClickMsg{
		click(0, bodyTop),
		click(wideWidth/2, bodyTop+3),
		// Where the split layout's divider and the layout button sit on the other tabs; the
		// divider twice, as a double-click there would reset the sidebar's width.
		click(m.dividerColumn(), bodyTop+1),
		click(m.dividerColumn(), bodyTop+1),
		click(wideWidth-1, wideHeight-1),
	}

	for _, msg := range clicks {
		m = press(t, m, msg)
	}

	if m.tab != TabBoard || m.drag.isActive {
		t.Errorf("tab = %v, drag active %t, want board and no drag", m.tab, m.drag.isActive)
	}
	if m.layoutChoice != "" || m.sidebarRatio != 0.4 {
		t.Errorf("layout = %q, sidebar ratio %v, want \"\" and 0.4", m.layoutChoice, m.sidebarRatio)
	}
	if got := m.View().Content; got != before {
		t.Errorf("view after the clicks differs:\n%s\nwant\n%s", ansi.Strip(got), ansi.Strip(before))
	}
	assertNoStateFile(t, options.UserStatePath)
}

func TestBoardTab_ScrollKeysAndWheel_ScrollThePane(t *testing.T) {
	// Five rows leave the body one row, so the record's two lines scroll.
	m := newTestModel(t, newTestStore(t, nil), wideWidth, frameRows+1)
	recordBoard(t, m, "alice")
	m = press(t, m, runeKey('5'))

	steps := []struct {
		name       string
		msg        tea.Msg
		wantOffset int
	}{
		{"j", runeKey('j'), 1},
		{"j at the end", runeKey('j'), 1},
		{"k", runeKey('k'), 0},
		{"pgdown", specialKey(tea.KeyPgDown), 1},
		{"pgup", specialKey(tea.KeyPgUp), 0},
		{"wheel down", wheel(tea.MouseWheelDown, 0, bodyTop), 1},
		{"wheel up", wheel(tea.MouseWheelUp, 0, bodyTop), 0},
	}
	for _, step := range steps {
		m = press(t, m, step.msg)
		if m.board.offset != step.wantOffset {
			t.Fatalf("offset after %s = %d, want %d", step.name, m.board.offset, step.wantOffset)
		}
	}
}

// assertNoStateFile fails the test when the state file at path exists: no layout or divider
// ratio was saved.
func assertNoStateFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("state file %s: err = %v, want it never written", path, err)
	}
}

// stubBoard stands in for a board: each read of its history is counted with the after it asked
// for, and answers with err when it is set, otherwise with the next of replies, then with no
// messages once they have run out. Each post is kept in posts, as its sender and text, and
// answers with postErr.
type stubBoard struct {
	calls   int
	afters  []uint64
	replies []boardlink.MessagesReply
	err     error
	posts   []boardlink.Message
	postErr error
}

// Post keeps the post and answers it with postErr.
func (s *stubBoard) Post(_ context.Context, _, name, text string) (boardlink.PostReply, error) {
	s.posts = append(s.posts, boardlink.Message{From: name, Text: text})
	return boardlink.PostReply{}, s.postErr
}

// History counts the read and answers it.
func (s *stubBoard) History(_ context.Context, _ string, after uint64) (boardlink.MessagesReply, error) {
	s.calls++
	s.afters = append(s.afters, after)
	if s.err != nil {
		return boardlink.MessagesReply{}, s.err
	}
	if len(s.replies) == 0 {
		return boardlink.MessagesReply{}, nil
	}
	reply := s.replies[0]
	s.replies = s.replies[1:]
	return reply, nil
}

// blockingBoard stands in for a board that never answers: a read of its history ends only with
// its context.
type blockingBoard struct{}

// History waits for ctx to end and returns its error.
func (blockingBoard) History(ctx context.Context, _ string, _ uint64) (boardlink.MessagesReply, error) {
	<-ctx.Done()
	return boardlink.MessagesReply{}, ctx.Err()
}

// Post waits for ctx to end and returns its error.
func (blockingBoard) Post(ctx context.Context, _, _, _ string) (boardlink.PostReply, error) {
	<-ctx.Done()
	return boardlink.PostReply{}, ctx.Err()
}

// boardMessage returns the board message seq from sender with text, sent at hour:minute today in
// local time.
func boardMessage(seq uint64, sender string, hour, minute int, text string) boardlink.Message {
	return boardlink.Message{Seq: seq, From: sender, At: time.Date(2026, 12, 19, hour, minute, 0, 0, time.Local), Text: text}
}

// boardModel returns a test model sized width by height with a join record for alice and source
// as its board, still on the Ready tab.
func boardModel(t *testing.T, source boardSource, width, height int) model {
	t.Helper()
	m := newTestModel(t, newTestStore(t, nil), width, height)
	recordBoard(t, m, "alice")
	m.boardSource = source
	return m
}

func TestBoardTab_OtherTabShown_ReadsNoHistory(t *testing.T) {
	source := &stubBoard{}
	m := boardModel(t, source, wideWidth, wideHeight)

	for range 3 {
		m = press(t, m, tickMsg{})
	}
	if source.calls != 0 {
		t.Fatalf("history reads on Ready = %d, want 0", source.calls)
	}
	m = press(t, m, runeKey('5'))
	if source.calls != 1 {
		t.Fatalf("history reads after 5 = %d, want 1", source.calls)
	}
	m = press(t, m, tickMsg{})
	if source.calls != 2 {
		t.Fatalf("history reads after a tick on Board = %d, want 2", source.calls)
	}
	m = press(t, m, runeKey('2'))
	m = press(t, m, tickMsg{})
	if m.tab != TabReady || source.calls != 2 {
		t.Errorf("tab %v, history reads after a tick back on Ready = %d, want ready and 2", m.tab, source.calls)
	}
}

func TestBoardTab_NoJoinRecord_ReadsNoHistory(t *testing.T) {
	source := &stubBoard{}
	m := newTestModel(t, newTestStore(t, nil), wideWidth, wideHeight)
	m.boardSource = source

	m = press(t, press(t, m, runeKey('5')), tickMsg{})

	if source.calls != 0 {
		t.Errorf("history reads without a join record = %d, want 0", source.calls)
	}
}

func TestBoardTab_ReadInFlight_TickStartsNoOther(t *testing.T) {
	source := &stubBoard{}
	m := press(t, boardModel(t, source, wideWidth, wideHeight), runeKey('5'))

	first, firstCmd := m.update(tickMsg{})
	second, secondCmd := first.update(tickMsg{})
	second = drive(t, second, secondCmd)
	if source.calls != 1 {
		t.Fatalf("history reads with one in flight = %d, want 1", source.calls)
	}
	second = drive(t, second, firstCmd)

	if source.calls != 2 || second.board.isFetching {
		t.Errorf("history reads = %d, in flight %t, want 2 and none", source.calls, second.board.isFetching)
	}
}

func TestBoardTab_Messages_MatchGolden(t *testing.T) {
	source := &stubBoard{replies: []boardlink.MessagesReply{{Messages: []boardlink.Message{
		boardMessage(1, "alice", 14, 3, "hello\nsecond line"),
		boardMessage(2, "bob\x1b[31m", 14, 5, "\x1b]0;pwned\x07 hi"),
	}}}}
	m := boardModel(t, source, wideWidth, wideHeight)

	m = press(t, m, runeKey('5'))

	view := strippedView(m)
	for _, want := range []string{"#1 alice 14:03", "  | hello", "  | second line", `#2 bob\x1b[31m 14:05`, `  | \x1b]0;pwned\x07 hi`} {
		if !strings.Contains(view, want) {
			t.Errorf("view = %q, want it to hold %q", view, want)
		}
	}
	if content := m.View().Content; strings.Contains(content, "\x1b]0;") || strings.Contains(content, "\x07") {
		t.Errorf("view holds a raw escape sequence from a message: %q", content)
	}
	golden(t, "board-messages-120x30", m.View())
}

func TestBoardTab_Tick_AddsTheNewMessagesAfterTheShownOnes(t *testing.T) {
	source := &stubBoard{replies: []boardlink.MessagesReply{
		{Messages: []boardlink.Message{boardMessage(1, "alice", 9, 0, "first")}},
		{Messages: []boardlink.Message{boardMessage(2, "bob", 9, 1, "second")}},
	}}
	m := press(t, boardModel(t, source, wideWidth, wideHeight), runeKey('5'))

	m = press(t, m, tickMsg{})

	if want := []uint64{0, 1}; !slices.Equal(source.afters, want) {
		t.Errorf("reads asked after %v, want %v", source.afters, want)
	}
	view := strippedView(m)
	first, second := strings.Index(view, "  | first"), strings.Index(view, "  | second")
	if first < 0 || second < first {
		t.Errorf("view = %q, want first then second", view)
	}
}

func TestBoardTab_ReplyThatLeftMessagesOut_ReadsTheRestAtOnce(t *testing.T) {
	source := &stubBoard{replies: []boardlink.MessagesReply{
		{Messages: []boardlink.Message{boardMessage(1, "alice", 9, 0, "first")}, Unread: 1},
		{Messages: []boardlink.Message{boardMessage(2, "bob", 9, 1, "second")}},
	}}

	m := press(t, boardModel(t, source, wideWidth, wideHeight), runeKey('5'))

	if want := []uint64{0, 1}; !slices.Equal(source.afters, want) {
		t.Errorf("reads asked after %v, want %v", source.afters, want)
	}
	if view := strippedView(m); !strings.Contains(view, "  | second") {
		t.Errorf("view = %q, want it to hold the second message", view)
	}
}

func TestBoardTab_ManyMessages_FollowTheNewestUnlessScrolledUp(t *testing.T) {
	var messages []boardlink.Message
	for seq := uint64(1); seq <= 40; seq++ {
		messages = append(messages, boardMessage(seq, "alice", 9, 0, fmt.Sprintf("message %d", seq)))
	}
	source := &stubBoard{replies: []boardlink.MessagesReply{
		{Messages: messages},
		{Messages: []boardlink.Message{boardMessage(41, "bob", 9, 1, "message 41")}},
		{Messages: []boardlink.Message{boardMessage(42, "bob", 9, 2, "message 42")}},
	}}
	m := press(t, boardModel(t, source, wideWidth, wideHeight), runeKey('5'))

	view := strippedView(m)
	if !strings.Contains(view, "  | message 40") || strings.Contains(view, "#1 alice 09:00") {
		t.Fatalf("view = %q, want the newest message at the bottom", view)
	}
	m = press(t, m, tickMsg{})
	if view := strippedView(m); !strings.Contains(view, "  | message 41") {
		t.Fatalf("view = %q, want it to follow message 41", view)
	}
	m = press(t, m, runeKey('k'))
	offset := m.board.offset
	m = press(t, m, tickMsg{})
	if m.board.offset != offset {
		t.Errorf("offset after a new message = %d, want %d: a pane scrolled up stays put", m.board.offset, offset)
	}
}

// shownBoard returns a test model sized width by height on the Board tab, showing one message
// from bob per text.
func shownBoard(t *testing.T, width, height int, texts ...string) model {
	t.Helper()
	var messages []boardlink.Message
	for i, text := range texts {
		messages = append(messages, boardMessage(uint64(i+1), "bob", 9, 0, text))
	}
	source := &stubBoard{replies: []boardlink.MessagesReply{{Messages: messages}}}
	return press(t, boardModel(t, source, width, height), runeKey('5'))
}

// boardPaneRows returns the rows of the Board tab's pane without their styling, scrollbar and
// trailing spaces.
func boardPaneRows(m model) []string {
	var rows []string
	for _, row := range m.boardBody(m.bodyHeight()) {
		characters := []rune(ansi.Strip(row))
		text := string(characters[:len(characters)-scrollbarColumns])
		rows = append(rows, strings.TrimRight(text, " "))
	}
	return rows
}

func TestBoardTab_LongMessageLines_WrapAtThePaneWidth(t *testing.T) {
	// A pane 20 columns wide leaves a message's text 14, beside its prefix and the scrollbar.
	const narrowWidth = 20
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"a line that fits keeps its spaces", "  a  b", []string{"  a  b"}},
		{"a line wider than the pane", "the quick brown fox jumps", []string{"the quick", "brown fox", "jumps"}},
		{"a word wider than the pane", "see abcdefghijklmnopqrstuvwxyz now", []string{"see", "abcdefghijklmn", "opqrstuvwxyz", "now"}},
		{"a flag keeps its dashes", "board open a --listen", []string{"board open a", "--listen"}},
		{"a run of hyphens after a word", "cut " + strings.Repeat("-", 200), append(append([]string{"cut"},
			slices.Repeat([]string{strings.Repeat("-", 14)}, 14)...), "----")},
		{"a TAB", "tab\there", []string{"tab    here"}},
		{"a TAB that makes the line too wide", "\tone two\tthree", []string{"    one two", "three"}},
		{"wide characters", "日本語日本語日本語", []string{"日本語日本語日", "本語"}},
		{"emoji the two measures disagree on", strings.Repeat("⚠️", 20), []string{strings.Repeat("⚠️", 14), strings.Repeat("⚠️", 6)}},
		{"a padded forged header", "hi" + strings.Repeat(" ", 60) + "#9 eve 10:00", []string{"hi", "#9 eve 10:00"}},
		{"an escape sequence", "a \x1b[31mred\x1b[0m", []string{"a", `\x1b[31mred\x1`, "b[0m"}},
		{"spaces only", strings.Repeat(" ", 60), []string{""}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := shownBoard(t, narrowWidth, wideHeight, test.text)

			var want []string
			for _, row := range test.want {
				want = append(want, strings.TrimRight(boardTextPrefix+row, " "))
			}
			rows := boardPaneRows(m)[boardLeadLines:]
			if rows[0] != "#1 bob 09:00" {
				t.Errorf("first row = %q, want the header", rows[0])
			}
			if got := rows[1 : len(want)+1]; !slices.Equal(got, want) || rows[len(want)+1] != "" {
				t.Errorf("text rows = %q, want %q and no more", rows[1:], want)
			}
		})
	}
}

func TestBoardTab_LongSender_KeepsTheHeaderOnOneRow(t *testing.T) {
	message := boardMessage(1, strings.Repeat("n", 64), 9, 0, "hi")
	source := &stubBoard{replies: []boardlink.MessagesReply{{Messages: []boardlink.Message{message}}}}

	m := press(t, boardModel(t, source, 20, wideHeight), runeKey('5'))

	want := []string{"#1 nnnnnnnnnnnnnn…", "  | hi"}
	if got := boardPaneRows(m)[boardLeadLines:][:2]; !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
}

// longBoardTexts returns the texts of count messages, each one line that wraps on a pane 60
// columns wide and narrower, its words naming the message.
func longBoardTexts(count int) []string {
	var texts []string
	for i := range count {
		texts = append(texts, strings.TrimSpace(strings.Repeat(fmt.Sprintf("word%d ", i+1), 15)))
	}
	return texts
}

func TestBoardTab_ResizeAtTheBottom_StaysThere(t *testing.T) {
	sizes := []tea.WindowSizeMsg{
		{Width: 30, Height: 12},
		{Width: wideWidth, Height: wideHeight},
		{Width: 60, Height: 8},
		{Width: 60, Height: wideHeight},
	}
	m := shownBoard(t, 60, 12, append(longBoardTexts(20), "the end")...)

	for _, size := range sizes {
		m = send(t, m, size)

		rows := boardPaneRows(m)
		if got := rows[len(rows)-1]; got != "  | the end" {
			t.Errorf("last row at %dx%d = %q, want the newest message", size.Width, size.Height, got)
		}
	}
}

func TestBoardTab_ResizeWhileScrolledUp_KeepsTheTopMessageLine(t *testing.T) {
	sizes := []tea.WindowSizeMsg{
		{Width: 30, Height: 12},
		{Width: wideWidth, Height: 12},
		{Width: 24, Height: 16},
		{Width: 60, Height: 10},
	}
	m := shownBoard(t, 60, 12, longBoardTexts(20)...)
	for !strings.HasPrefix(boardPaneRows(m)[0], "  | word10 ") {
		if m.board.offset == 0 {
			t.Fatal("no row of message 10 reached the top")
		}
		m = press(t, m, runeKey('k'))
	}

	for _, size := range sizes {
		m = send(t, m, size)

		if got := boardPaneRows(m)[0]; !strings.HasPrefix(got, "  | word10 ") {
			t.Errorf("top row at %dx%d = %q, want message 10's text", size.Width, size.Height, got)
		}
	}
}

func TestBoardTab_HeightChangeWhileScrolledUp_KeepsTheTopRow(t *testing.T) {
	m := shownBoard(t, 30, 12, longBoardTexts(20)...)
	for range 30 {
		m = press(t, m, runeKey('k'))
	}
	offset := m.board.offset

	m = send(t, m, tea.WindowSizeMsg{Width: 30, Height: 20})

	if m.board.offset != offset {
		t.Errorf("offset = %d, want %d", m.board.offset, offset)
	}
}

func TestBoardTab_ModeReport_RewrapsAndKeepsTheView(t *testing.T) {
	// The warning sign with a variation selector is one column until the terminal reports mode
	// 2027, then two, so 25 of them and their spaces fit a row of a 60 column pane only before it.
	texts := slices.Repeat([]string{strings.TrimSpace(strings.Repeat("⚠️ ", 25))}, 20)
	texts[9] = "ten " + texts[9]
	report := tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet}

	t.Run("at the bottom", func(t *testing.T) {
		m := shownBoard(t, 60, 12, append(texts, "the end")...)
		before := len(m.boardLines())

		m = send(t, m, report)

		if after := len(m.boardLines()); after <= before {
			t.Fatalf("lines after the report = %d, want more than %d", after, before)
		}
		rows := boardPaneRows(m)
		if got := rows[len(rows)-1]; got != "  | the end" {
			t.Errorf("last row = %q, want the newest message", got)
		}
	})

	t.Run("scrolled up", func(t *testing.T) {
		m := shownBoard(t, 60, 12, texts...)
		for m.board.offset > 0 && !strings.HasPrefix(boardPaneRows(m)[0], "  | ten ") {
			m = press(t, m, runeKey('k'))
		}

		m = send(t, m, report)

		if got := boardPaneRows(m)[0]; !strings.HasPrefix(got, "  | ten ") {
			t.Errorf("top row = %q, want message 10's text", got)
		}
	})
}

func TestBoardTab_KeycapsAfterAModeReport_AreAllShown(t *testing.T) {
	// A keycap is a digit with two combining characters, two columns wide once mode 2027 is on.
	m := shownBoard(t, 20, wideHeight, strings.Repeat("1️⃣", 10))

	m = send(t, m, tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet})

	want := []string{"  | " + strings.Repeat("1️⃣", 7), "  | " + strings.Repeat("1️⃣", 3)}
	if got := boardPaneRows(m)[boardLeadLines+1:][:2]; !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
}

func TestBoardTab_NothingChanged_ReusesTheWrappedRows(t *testing.T) {
	m := shownBoard(t, 60, 12, longBoardTexts(20)...)
	first := &m.board.rows.texts[0]

	m = press(t, m, tickMsg{})
	m = send(t, m, tea.WindowSizeMsg{Width: 60, Height: 20})
	m = send(t, m, tea.ModeReportMsg{Mode: ansi.ModeSynchronizedOutput, Value: ansi.ModeSet})

	if &m.board.rows.texts[0] != first {
		t.Error("the rows were wrapped again, want the same ones")
	}
	m = send(t, m, tea.WindowSizeMsg{Width: 50, Height: 20})
	if &m.board.rows.texts[0] == first {
		t.Error("the rows are the old ones after a width change, want them wrapped again")
	}
}

func TestBoardTab_GoneBoard_ShowsBoardClosedAndKeepsTheJoinRecord(t *testing.T) {
	source := &stubBoard{err: fmt.Errorf("boardlink: %w", boardlink.ErrGone)}
	m := press(t, boardModel(t, source, wideWidth, wideHeight), runeKey('5'))

	m = press(t, m, tickMsg{})

	if view := strippedView(m); !strings.Contains(view, boardClosedText) {
		t.Errorf("view = %q, want it to hold %q", view, boardClosedText)
	}
	if source.calls != 1 {
		t.Errorf("history reads = %d, want 1: a gone board is read no more", source.calls)
	}
	if _, err := os.Stat(m.boardRecordPath); err != nil {
		t.Errorf("join record: %v, want it left in place", err)
	}
}

func TestBoardTab_BoardNotAnswering_SaysSoAndReadsOnUntilItDoes(t *testing.T) {
	source := &stubBoard{err: fmt.Errorf("boardlink: %w", boardlink.ErrUnreachable)}
	m := press(t, boardModel(t, source, wideWidth, wideHeight), runeKey('5'))

	if view := strippedView(m); !strings.Contains(view, boardUnreachableText) || strings.Contains(view, boardClosedText) {
		t.Fatalf("view = %q, want it to hold %q and not %q", view, boardUnreachableText, boardClosedText)
	}
	source.err = nil
	m = press(t, m, tickMsg{})

	if source.calls != 2 {
		t.Errorf("history reads = %d, want 2: a board that does not answer is tried again", source.calls)
	}
	if view := strippedView(m); strings.Contains(view, boardUnreachableText) {
		t.Errorf("view = %q, want the line gone once the board answers", view)
	}
}

func TestBoardTab_FailedRead_ShowsItsErrorUntilAReadSucceeds(t *testing.T) {
	source := &stubBoard{err: errors.New("board at 127.0.0.1:4242 refused")}
	m := press(t, boardModel(t, source, wideWidth, wideHeight), runeKey('5'))

	want := boardFetchErrorPrefix + "board at 127.0.0.1:4242 refused"
	if view := strippedView(m); !strings.Contains(view, want) {
		t.Fatalf("view = %q, want it to hold %q", view, want)
	}
	source.err = nil
	m = press(t, m, tickMsg{})

	if source.calls != 2 {
		t.Errorf("history reads = %d, want 2: a failed read is tried again on the next tick", source.calls)
	}
	if view := strippedView(m); strings.Contains(view, want) {
		t.Errorf("view = %q, want the error gone after a read succeeded", view)
	}
}

func TestBoardTab_CancelledBoardContext_EndsARead(t *testing.T) {
	m := boardModel(t, blockingBoard{}, wideWidth, wideHeight)
	m.cancelBoard()

	m = press(t, m, runeKey('5'))

	if want := boardFetchErrorPrefix + context.Canceled.Error(); !strings.Contains(strippedView(m), want) {
		t.Errorf("view = %q, want it to hold %q", strippedView(m), want)
	}
}

func TestBoardTab_LoopbackBoard_ShowsItsMessagesThenBoardClosed(t *testing.T) {
	instance, exits := startLoopbackBoard(t)
	client := boardlink.Client{Address: instance.URL()}
	if _, err := client.Post(context.Background(), "peer", "hello board", 0); err != nil {
		t.Fatalf("Post: %v", err)
	}
	m := newTestModel(t, newTestStore(t, nil), wideWidth, wideHeight)
	if err := boardlink.NewSession(m.boardRecordPath).Record(instance.URL(), "alice"); err != nil {
		t.Fatalf("record the board: %v", err)
	}
	m.boardSource = clientSource{}

	m = press(t, m, runeKey('5'))

	view := strippedView(m)
	for _, want := range []string{"#1 peer ", "  | hello board"} {
		if !strings.Contains(view, want) {
			t.Errorf("view = %q, want it to hold %q", view, want)
		}
	}
	if strings.Contains(view, instance.Token) {
		t.Errorf("view = %q, want it without the token", view)
	}
	if err := client.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-exits
	// The board ran in this process, which outlives it; a real board ends with its own.
	t.Cleanup(boardlink.SwapProcessHasEnded(func(proc.Process) bool { return true }))
	m = press(t, m, tickMsg{})
	if view := strippedView(m); !strings.Contains(view, boardClosedText) {
		t.Errorf("view after the board closed = %q, want it to hold %q", view, boardClosedText)
	}
	if _, err := os.Stat(m.boardRecordPath); err != nil {
		t.Errorf("join record: %v, want it left in place", err)
	}
}

// startLoopbackBoard serves a board on a loopback port, as capcom board open does, until the test
// ends or the board closes, and returns its instance and the channel its exit arrives on.
func startLoopbackBoard(t *testing.T) (websrv.Instance, <-chan websrv.Exit) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	announced := make(chan websrv.Instance, 1)
	exits := make(chan websrv.Exit, 1)
	config := websrv.Config{
		RecordPath: filepath.Join(t.TempDir(), "board.json"),
		Auth:       websrv.AuthBearer,
		Idle:       time.Minute,
		Routes:     boardlink.Routes(board.New(board.DefaultLimits, board.SystemClock), time.Minute, stop),
		Announce:   func(instance websrv.Instance) { announced <- instance },
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		exit, err := websrv.Serve(ctx, config)
		if err != nil {
			t.Errorf("Serve: %v", err)
		}
		exits <- exit
	}()
	// Serve still reads its record while it stops, which fails on Windows once the temp dir goes.
	t.Cleanup(func() {
		stop()
		select {
		case <-served:
		case <-time.After(10 * time.Second):
			t.Error("the test board did not stop within 10s")
		}
	})
	select {
	case instance := <-announced:
		return instance, exits
	case <-time.After(10 * time.Second):
		t.Fatal("the test board did not announce within 10s")
		return websrv.Instance{}, nil
	}
}

// postModel returns a test model on the Board tab with a join record for alice and source as its
// board, its first read of the history done, with change applied to its options first.
func postModel(t *testing.T, source *stubBoard, width, height int, change func(*Options)) model {
	t.Helper()
	m := startOptionsModel(t, newTestStore(t, nil), TabReady, change)
	m = press(t, m, tea.WindowSizeMsg{Width: width, Height: height})
	recordBoard(t, m, "alice")
	m.boardSource = source
	return press(t, m, runeKey('5'))
}

// noChange leaves a test model's options as they are.
func noChange(*Options) {}

func TestBoardTab_P_PostsTheTextAsUserAndReadsTheBoard(t *testing.T) {
	source := &stubBoard{}
	m := postModel(t, source, wideWidth, wideHeight, noChange)
	readsBefore := source.calls

	m = press(t, m, runeKey('p'))
	if !m.textPrompt.isOpen || !strings.HasPrefix(statusRow(m), boardPostPrompt) {
		t.Fatalf("status bar after p = %q, want the prompt %q", statusRow(m), boardPostPrompt)
	}
	m = typeKeys(t, m, "hello board")
	m = press(t, m, specialKey(tea.KeyEnter))

	want := []boardlink.Message{{From: boardPostName, Text: "hello board"}}
	if !slices.Equal(source.posts, want) {
		t.Errorf("posts = %v, want %v", source.posts, want)
	}
	if m.textPrompt.isOpen {
		t.Error("prompt still open after Enter")
	}
	if source.calls != readsBefore+1 {
		t.Errorf("history reads after the post = %d, want %d", source.calls, readsBefore+1)
	}
}

func TestBoardTab_BlankPost_PostsNothing(t *testing.T) {
	source := &stubBoard{}
	m := postModel(t, source, wideWidth, wideHeight, noChange)

	m = press(t, m, runeKey('p'))
	m = typeKeys(t, m, "   ")
	m = press(t, m, specialKey(tea.KeyEnter))

	if len(source.posts) != 0 {
		t.Errorf("posts = %v, want none", source.posts)
	}
	if m.textPrompt.isOpen || m.writeNotice != "" {
		t.Errorf("prompt open %v, notice %q; want it closed with no notice", m.textPrompt.isOpen, m.writeNotice)
	}
}

func TestBoardTab_EscOnPost_PostsNothing(t *testing.T) {
	source := &stubBoard{}
	m := postModel(t, source, wideWidth, wideHeight, noChange)

	m = press(t, m, runeKey('p'))
	m = typeKeys(t, m, "hello")
	m = press(t, m, specialKey(tea.KeyEscape))

	if len(source.posts) != 0 || m.textPrompt.isOpen {
		t.Errorf("posts = %v, prompt open %v; want none and closed", source.posts, m.textPrompt.isOpen)
	}
}

func TestBoardTab_RefusedPost_ShowsTheRefusalInTheStatusBar(t *testing.T) {
	refusal := &boardlink.RefusalError{HostPort: "127.0.0.1:4242", Code: "bad_request", Message: "text too long"}
	source := &stubBoard{postErr: refusal}
	m := postModel(t, source, 200, wideHeight, noChange)

	m = press(t, m, runeKey('p'))
	m = typeKeys(t, m, "hello")
	m = press(t, m, specialKey(tea.KeyEnter))

	want := boardPostFailurePrefix + refusal.Error()
	if m.writeNotice != want {
		t.Errorf("notice = %q, want %q", m.writeNotice, want)
	}
	if !strings.Contains(statusRow(m), want) {
		t.Errorf("status bar = %q, want it to hold %q", statusRow(m), want)
	}
}

func TestBoardTab_RefusedPost_ReadsAtCommonWidthsUnderAForeignLock(t *testing.T) {
	refusal := &boardlink.RefusalError{HostPort: "127.0.0.1:4242", Code: "full", Message: "board full: the board holds 1000 messages"}
	for _, width := range commonWidths {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			arrange := func(options *Options) { acquireTestLock(t, &testStore{store: options.Store}) }
			m := postModel(t, &stubBoard{postErr: refusal}, width, 30, arrange)

			m = press(t, m, runeKey('p'))
			m = typeKeys(t, m, "hello")
			m = press(t, m, specialKey(tea.KeyEnter))

			room := width - ansi.StringWidth(statusSeparator+hintsBoard)
			assertReportLeads(t, m, fit(boardPostFailurePrefix+refusal.Error(), room))
		})
	}
}

func TestBoardTab_NoJoinRecord_POpensNoPrompt(t *testing.T) {
	m := newTestModel(t, newTestStore(t, nil), wideWidth, wideHeight)
	m = press(t, m, runeKey('5'))

	m = press(t, m, runeKey('p'))

	if m.textPrompt.isOpen {
		t.Error("p opened the post prompt with no board to post to")
	}
}

func TestBoardTab_ReadOnly_PRefusesWithTheNoticeAndPostsNothing(t *testing.T) {
	source := &stubBoard{}
	m := postModel(t, source, 200, wideHeight, readOnly)

	m = press(t, m, runeKey('p'))
	m = typeKeys(t, m, "hello")
	m = press(t, m, specialKey(tea.KeyEnter))

	if m.textPrompt.isOpen {
		t.Error("p opened the post prompt in a read-only session")
	}
	if m.writeNotice != boardReadOnlyText {
		t.Errorf("notice = %q, want %q", m.writeNotice, boardReadOnlyText)
	}
	if len(source.posts) != 0 {
		t.Errorf("posts = %v, want none", source.posts)
	}
	if strings.Contains(statusRow(m), "p post") {
		t.Errorf("status bar = %q, want no p hint in a read-only session", statusRow(m))
	}
	m = press(t, m, runeKey('?'))
	if rows := strings.Join(m.helpRows(), "\n"); strings.Contains(rows, "post") {
		t.Errorf("help =\n%s\nwant no post entry in a read-only session", rows)
	}
}

func TestBoardTab_KeyHints_NameP_OnlyWithAJoinRecord(t *testing.T) {
	m := newTestModel(t, newTestStore(t, nil), wideWidth, wideHeight)
	m = press(t, m, runeKey('5'))
	if got := statusRow(m); strings.Contains(got, "p post") || !strings.HasSuffix(got, hintsPanes) {
		t.Errorf("status bar with no join record = %q, want it to end with %q", got, hintsPanes)
	}

	recordBoard(t, m, "alice")
	m.boardSource = &stubBoard{}
	m = press(t, press(t, m, runeKey('1')), runeKey('5'))

	if got := statusRow(m); !strings.HasSuffix(got, hintsBoard) {
		t.Errorf("status bar with a join record = %q, want it to end with %q", got, hintsBoard)
	}
}

func TestBoardTab_KeyHints_NameP_OnlyOnTheBoardTab(t *testing.T) {
	m := postModel(t, &stubBoard{}, wideWidth, wideHeight, noChange)

	if !strings.HasSuffix(statusRow(m), hintsBoard) {
		t.Errorf("status bar on Board = %q, want it to end with %q", statusRow(m), hintsBoard)
	}
	m = press(t, m, runeKey('1'))
	if strings.Contains(statusRow(m), "p post") {
		t.Errorf("status bar on Issues = %q, want no p hint", statusRow(m))
	}
}
