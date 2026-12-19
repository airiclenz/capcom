package ui

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/airiclenz/capcom/internal/boardlink"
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
