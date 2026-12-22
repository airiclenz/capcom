package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// commandKey is the press of r with Cmd held, such as Cmd+C.
func commandKey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Mod: tea.ModSuper}
}

// quits reports whether m answers msg by ending the program.
func quits(m model, msg tea.Msg) bool {
	_, cmd := m.Update(msg)
	if cmd == nil {
		return false
	}
	_, isQuit := cmd().(tea.QuitMsg)
	return isQuit
}

// containsBoth reports whether row holds both texts.
func containsBoth(row, first, second string) bool {
	return strings.Contains(row, first) && strings.Contains(row, second)
}

// assertNothingCopied fails the test when any route was handed a text.
func assertNothingCopied(t *testing.T, recorder *copyRecorder) {
	t.Helper()
	if calls := len(recorder.osc52) + len(recorder.native) + len(recorder.tmux); calls != 0 {
		t.Errorf("recorded %+v, want no copy", recorder)
	}
}

// newCopyModel returns a started wide model over files on tab with id selected, its copies
// recorded by the recorder it returns.
func newCopyModel(t *testing.T, files map[string]string, tab Tab, id string) (model, *copyRecorder) {
	t.Helper()
	options := newTestOptions(t, newTestStore(t, files))
	options.Tab, options.ID = tab, id
	recorder := &copyRecorder{}
	return recordCopies(startModel(t, options, 120, 30), recorder), recorder
}

// copyTabFiles hold a nested issue, a nested Note and a closed issue.
var copyTabFiles = map[string]string{
	"issues/epic.md":            issueFile("title: Epic\nstatus: open\npriority: 2\n", "The epic.\n"),
	"issues/epic/leaf.md":       issueFile("title: Leaf\nstatus: open\npriority: 1\n", "The leaf.\n"),
	"issues/shipped.md":         closedIssueFile("Shipped"),
	"knowledge/guide.md":        noteFile("title: Guide\n", "The guide.\n"),
	"knowledge/guide/detail.md": noteFile("title: Detail\n", "The detail.\n"),
}

func TestCopyKey_OnEachTab_CopiesTheSelectedIDOverEveryRoute(t *testing.T) {
	cases := []struct {
		tab Tab
		id  string
	}{
		{tab: TabIssues, id: "epic"},
		{tab: TabIssues, id: "leaf"},
		{tab: TabReady, id: "leaf"},
		{tab: TabKnowledge, id: "guide"},
		{tab: TabKnowledge, id: "detail"},
		{tab: TabClosed, id: "shipped"},
	}
	for _, tc := range cases {
		for name, key := range map[string]tea.KeyPressMsg{"ctrl+c": ctrlKey('c'), "cmd+c": commandKey('c')} {
			t.Run(tabNames[tc.tab]+" "+tc.id+" "+name, func(t *testing.T) {
				m, recorder := newCopyModel(t, copyTabFiles, tc.tab, tc.id)

				m = press(t, m, key)

				assertCopied(t, recorder, tc.id)
				if got := statusRow(m); !strings.Contains(got, "copied "+tc.id) {
					t.Errorf("status bar = %q, want it to show copied %s", got, tc.id)
				}
			})
		}
	}
}

func TestCopyKey_NarrowDetailView_CopiesTheShownID(t *testing.T) {
	recorder := &copyRecorder{}
	options := newTestOptions(t, newTestStore(t, copyTabFiles))
	options.Tab, options.ID = TabIssues, "leaf"
	m := recordCopies(startModel(t, options, 60, 20), recorder)
	m = press(t, m, specialKey(tea.KeyEnter))

	press(t, m, ctrlKey('c'))

	assertCopied(t, recorder, "leaf")
}

func TestCopyKey_DependencyView_CopiesTheIDUnderItsCursor(t *testing.T) {
	cases := []struct {
		name string
		id   string
		keys []tea.Msg
		want string
	}{
		{name: "first row", id: "alpha", want: "base"},
		{name: "second row", id: "alpha", keys: []tea.Msg{runeKey('j')}, want: "shipped"},
		{name: "missing dep", id: "alpha", keys: []tea.Msg{runeKey('j'), runeKey('j')}, want: "ghost"},
		{name: "no rows", id: "lonely", want: "lonely"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, recorder := newCopyModel(t, depFiles, TabIssues, tc.id)
			m = press(t, m, runeKey('d'))
			for _, key := range tc.keys {
				m = press(t, m, key)
			}

			m = press(t, m, ctrlKey('c'))

			assertCopied(t, recorder, tc.want)
			if !m.deps.isOpen {
				t.Error("the dependency view closed, want it kept open")
			}
		})
	}
}

func TestCopyKey_MissingDepWithALineBreak_CopiesOneLine(t *testing.T) {
	files := map[string]string{
		"issues/alpha.md": issueFile("title: Alpha\nstatus: open\npriority: 1\ndeps: [\"gone\\nrm -rf x\"]\n", "Body.\n"),
	}
	m, recorder := newCopyModel(t, files, TabIssues, "alpha")

	m = press(t, m, runeKey('d'))
	press(t, m, ctrlKey('c'))

	assertCopied(t, recorder, "gone rm -rf x")
}

func TestCopyKey_NothingUnderTheCursor_SaysSoAndTheSecondPressQuits(t *testing.T) {
	for _, tab := range []Tab{TabReady, TabIssues, TabKnowledge, TabClosed, TabBoard} {
		t.Run(tabNames[tab], func(t *testing.T) {
			m, recorder := newCopyModel(t, nil, tab, "")

			m = press(t, m, ctrlKey('c'))

			assertNothingCopied(t, recorder)
			if got := statusRow(m); !containsBoth(got, "nothing to copy", quitAgainText) {
				t.Errorf("status bar = %q, want nothing to copy and that ctrl+c again quits", got)
			}
			if !quits(m, ctrlKey('c')) {
				t.Error("the second ctrl+c does not quit")
			}
		})
	}
}

func TestCopyKey_HighlightedText_CopiesItAndKeepsTheHighlight(t *testing.T) {
	for name, key := range map[string]tea.KeyPressMsg{"ctrl+c": ctrlKey('c'), "cmd+c": commandKey('c')} {
		t.Run(name, func(t *testing.T) {
			m := newSelectModel(t, newTestStore(t, selectFiles))
			m = dragSelect(t, m, "first point", 0, "first point", 5)
			recorder := &copyRecorder{}
			m = recordCopies(m, recorder)

			m = press(t, m, key)

			assertCopied(t, recorder, "first")
			if len(shadedLines(t, m)) == 0 {
				t.Error("the highlight is gone, want it kept")
			}
		})
	}
}

func TestCopyKey_HighlightHiddenByAResize_CopiesTheID(t *testing.T) {
	m := newSelectModel(t, newTestStore(t, selectFiles))
	m = dragSelect(t, m, "first point", 0, "first point", 5)
	recorder := &copyRecorder{}
	m = recordCopies(m, recorder)
	m = press(t, m, tea.WindowSizeMsg{Width: 50, Height: 14})
	if !m.isSinglePane() || !m.sel.isActive {
		t.Fatalf("one pane %v, selection kept %v; want both", m.isSinglePane(), m.sel.isActive)
	}

	press(t, m, ctrlKey('c'))

	assertCopied(t, recorder, "alpha")
}

func TestCopyKey_LongestIDOnANarrowRow_StillSaysCtrlCQuits(t *testing.T) {
	id := "abcdefghi-abcdefghi-abcdefghi-abcdefghij"
	options := newTestOptions(t, newTestStore(t, map[string]string{
		"issues/" + id + ".md": issueFile("title: Long\nstatus: open\npriority: 1\n", ""),
	}))
	options.Tab = TabIssues
	m := startModel(t, options, 60, 24)

	m = press(t, m, ctrlKey('c'))

	if got := statusRow(m); !containsBoth(got, "copied abcdefghi", quitAgainText) {
		t.Errorf("status bar = %q, want the notice and %q whole", got, quitAgainText)
	}
}

func TestCopyKey_PressWithoutADrag_CopiesTheID(t *testing.T) {
	recorder := &copyRecorder{}
	m := recordCopies(newSelectModel(t, newTestStore(t, selectFiles)), recorder)
	x, y := textCell(t, m, "first point", 0)
	m = press(t, m, click(x, y))

	press(t, m, ctrlKey('c'))

	assertCopied(t, recorder, "alpha")
}

func TestCopyKey_SecondCtrlCWhileTheNoticeShows_Quits(t *testing.T) {
	m, _ := newCopyModel(t, copyTabFiles, TabIssues, "leaf")

	if quits(m, ctrlKey('c')) {
		t.Fatal("the first ctrl+c quits, want it to copy")
	}
	m = press(t, m, ctrlKey('c'))

	if got := statusRow(m); !containsBoth(got, "copied leaf", quitAgainText) {
		t.Errorf("status bar = %q, want it to say ctrl+c again quits", got)
	}
	if !quits(m, ctrlKey('c')) {
		t.Error("the second ctrl+c does not quit")
	}
}

func TestCopyKey_SomethingBetweenTwoCtrlC_TheSecondCopiesAgain(t *testing.T) {
	cases := []struct {
		name    string
		between func(m model, recorder *copyRecorder) tea.Msg
	}{
		{name: "the notice's clear", between: func(_ model, recorder *copyRecorder) tea.Msg { return recorder.clears[0] }},
		{name: "a move", between: func(model, *copyRecorder) tea.Msg { return runeKey('j') }},
		{name: "a key that does nothing", between: func(model, *copyRecorder) tea.Msg { return runeKey('x') }},
		{name: "cmd+c", between: func(model, *copyRecorder) tea.Msg { return commandKey('c') }},
		{name: "a tab key", between: func(model, *copyRecorder) tea.Msg { return runeKey('3') }},
		{name: "a click", between: func(model, *copyRecorder) tea.Msg { return click(3, bodyTop) }},
		{name: "the wheel", between: func(model, *copyRecorder) tea.Msg { return wheel(tea.MouseWheelDown, 3, bodyTop) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, recorder := newCopyModel(t, copyTabFiles, TabIssues, "epic")
			m = press(t, m, ctrlKey('c'))

			m = press(t, m, tc.between(m, recorder))

			if got := statusRow(m); strings.Contains(got, quitAgainText) {
				t.Errorf("status bar = %q, want it no longer to say ctrl+c again quits", got)
			}
			copies := len(recorder.osc52)
			if quits(m, ctrlKey('c')) {
				t.Error("the ctrl+c after it quits, want it to copy")
			}
			if len(recorder.osc52) != copies+1 {
				t.Errorf("OSC 52 copies = %q, want one more", recorder.osc52)
			}
		})
	}
}

func TestCopyKey_CtrlCAfterADragsNotice_CopiesInsteadOfQuitting(t *testing.T) {
	m := newSelectModel(t, newTestStore(t, selectFiles))
	m = dragSelect(t, m, "first point", 0, "first point", 5)

	if quits(m, ctrlKey('c')) {
		t.Error("ctrl+c right after a drag quits, want it to copy")
	}
}

func TestCopyKey_CommandCTwice_NeverQuits(t *testing.T) {
	m, recorder := newCopyModel(t, copyTabFiles, TabIssues, "leaf")

	m = press(t, m, commandKey('c'))
	if got := statusRow(m); strings.Contains(got, quitAgainText) {
		t.Errorf("status bar = %q, want no word of quitting", got)
	}
	if quits(m, commandKey('c')) {
		t.Error("the second Cmd+C quits")
	}
	if want := []string{"leaf", "leaf"}; !slices.Equal(recorder.osc52, want) {
		t.Errorf("OSC 52 copies = %q, want %q", recorder.osc52, want)
	}
}

func TestCopyKey_LongLockTextOnANarrowRow_TheNoticeLeadsUntilItClears(t *testing.T) {
	const held = " lock  held by devbox: refactor the parser and its tests (heartbeat 1m ago)"
	for name, tc := range map[string]struct {
		key       tea.KeyPressMsg
		want      string
		wantHints string
	}{
		"ctrl+c": {key: ctrlKey('c'), want: "copied leaf", wantHints: quitAgainText},
		"cmd+c":  {key: commandKey('c'), want: "copied leaf", wantHints: hintsPanes},
	} {
		t.Run(name, func(t *testing.T) {
			recorder := &copyRecorder{}
			options := newTestOptions(t, newTestStore(t, copyTabFiles))
			options.Tab, options.ID = TabIssues, "leaf"
			m := recordCopies(startModel(t, options, 80, 24), recorder)
			m = send(t, m, lockMsg{text: held, badge: lockBadgeHeld})

			m = press(t, m, tc.key)

			if got := statusRow(m); !strings.HasPrefix(got, tc.want+statusSeparator+" lock  held") {
				t.Errorf("status bar = %q, want it to start with %q, then the lock", got, tc.want)
			}
			if got := statusRow(m); !strings.Contains(got, tc.wantHints) {
				t.Errorf("status bar = %q, want it to show %q whole", got, tc.wantHints)
			}

			m = press(t, m, recorder.clears[0])

			if got := statusRow(m); !strings.HasPrefix(got, " lock  held") {
				t.Errorf("status bar = %q, want the lock first again", got)
			}
		})
	}
}

func TestCopyKey_PromptsPickerAndHelpOpen_CtrlCQuitsAtOnceAndCommandCCopiesNothing(t *testing.T) {
	cases := []struct {
		name string
		open func(t *testing.T, m model) model
	}{
		{name: "text prompt", open: func(t *testing.T, m model) model { return press(t, m, runeKey('c')) }},
		{name: "status picker", open: func(t *testing.T, m model) model { return press(t, m, runeKey('s')) }},
		{name: "help", open: func(t *testing.T, m model) model { return press(t, m, runeKey('?')) }},
		{name: "confirmation", open: func(_ *testing.T, m model) model {
			m.prompt = newConfirmPrompt("write anyway? (y/n)", nil)
			return m
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, recorder := newCopyModel(t, copyTabFiles, TabIssues, "leaf")
			m = tc.open(t, m)
			if !m.textPrompt.isOpen && !m.picker.isOpen && !m.isHelpOpen && !m.prompt.isOpen {
				t.Fatal("nothing opened")
			}

			if !quits(m, ctrlKey('c')) {
				t.Error("ctrl+c does not quit")
			}
			press(t, m, commandKey('c'))
			assertNothingCopied(t, recorder)
		})
	}
}

func TestCopyKey_FilterLineOpen_CopiesNothingAndDoesNotQuit(t *testing.T) {
	m, recorder := newCopyModel(t, copyTabFiles, TabIssues, "leaf")
	m = press(t, m, runeKey('/'))

	if quits(m, ctrlKey('c')) {
		t.Error("ctrl+c quits from the filter line")
	}
	m = press(t, m, ctrlKey('c'))

	assertNothingCopied(t, recorder)
	if !m.isFilterOpen || m.filterLine.value() != "" {
		t.Errorf("filter line open %v holding %q, want it open and empty", m.isFilterOpen, m.filterLine.value())
	}
}

func TestCopyKey_HostClipboardOff_CopiesOverOSC52Alone(t *testing.T) {
	m, recorder := newCopyModel(t, copyTabFiles, TabIssues, "leaf")
	m.isHostClipboardOff = true

	press(t, m, commandKey('c'))

	if !slices.Equal(recorder.osc52, []string{"leaf"}) || len(recorder.native)+len(recorder.tmux) != 0 {
		t.Errorf("recorded %+v, want leaf over OSC 52 alone", recorder)
	}
}
