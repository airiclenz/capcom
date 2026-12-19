package ui

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// storeSnapshot returns the sha256 of every file under ts's .capcom directory, keyed by its path
// relative to it.
func storeSnapshot(t *testing.T, ts *testStore) map[string][sha256.Size]byte {
	t.Helper()
	snapshot := map[string][sha256.Size]byte{}
	err := filepath.WalkDir(ts.store.Root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(ts.store.Root, path)
		if err != nil {
			return err
		}
		snapshot[filepath.ToSlash(relative)] = sha256.Sum256(content)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", ts.store.Root, err)
	}
	return snapshot
}

// startOptionsModel returns a started 120x30 model over ts on tab, with change applied to its
// options first.
func startOptionsModel(t *testing.T, ts *testStore, tab Tab, change func(*Options)) model {
	t.Helper()
	options := newTestOptions(t, ts)
	options.Tab = tab
	change(&options)
	return startModel(t, options, wideWidth, wideHeight)
}

// readOnly sets Options.IsReadOnly.
func readOnly(options *Options) { options.IsReadOnly = true }

func TestReadOnly_WriteKeys_ShowTheNoticeAndWriteNothing(t *testing.T) {
	cases := []struct {
		name string
		tab  Tab
		keys []tea.KeyPressMsg
	}{
		{name: "claim", tab: TabReady, keys: []tea.KeyPressMsg{runeKey('a')}},
		{name: "status then Enter", tab: TabReady, keys: []tea.KeyPressMsg{runeKey('s'), specialKey(tea.KeyEnter)}},
		{name: "close", tab: TabReady, keys: []tea.KeyPressMsg{runeKey('c')}},
		{name: "reopen on Closed", tab: TabClosed, keys: []tea.KeyPressMsg{runeKey('R')}},
		{name: "log", tab: TabReady, keys: []tea.KeyPressMsg{runeKey('L')}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestStore(t, readyFiles)
			m := startOptionsModel(t, ts, tc.tab, readOnly)
			before := storeSnapshot(t, ts)

			for _, key := range tc.keys {
				m = press(t, m, key)
			}

			if m.writeNotice != readOnlyText {
				t.Errorf("notice = %q, want %q", m.writeNotice, readOnlyText)
			}
			if got := statusRow(m); !strings.Contains(got, readOnlyText) {
				t.Errorf("status bar = %q, want it to hold %q", got, readOnlyText)
			}
			if m.prompt.isOpen || m.textPrompt.isOpen || m.picker.isOpen {
				t.Errorf("prompt %v, text prompt %v, picker %v open; want none",
					m.prompt.isOpen, m.textPrompt.isOpen, m.picker.isOpen)
			}
			if got := storeSnapshot(t, ts); !maps.Equal(got, before) {
				t.Errorf(".capcom changed after %s, want it unchanged", tc.name)
			}
		})
	}
}

func TestReadOnly_MouseSweep_WritesNothing(t *testing.T) {
	ts := newTestStore(t, readyFiles)
	m := startOptionsModel(t, ts, TabReady, readOnly)
	before := storeSnapshot(t, ts)

	for y := range wideHeight {
		for x := 0; x < wideWidth; x += 3 {
			m = press(t, m, click(x, y))
			m = press(t, m, motion(min(x+2, wideWidth-1), y))
			m = press(t, m, release(min(x+2, wideWidth-1), y))
		}
	}

	if got := storeSnapshot(t, ts); !maps.Equal(got, before) {
		t.Error(".capcom changed after the mouse sweep, want it unchanged")
	}
}

func TestReadOnly_Land_RefusesAndWritesNothing(t *testing.T) {
	ts := newTestStore(t, readyFiles)
	m := newTestModel(t, ts, wideWidth, wideHeight)
	write, notice, isReady := m.shownWrite(claimAction())
	if !isReady {
		t.Fatalf("shownWrite() not ready, notice %q; want alpha's claim", notice)
	}
	write.isReadOnly = true
	before := storeSnapshot(t, ts)

	msg := write.land(ts.store, ts.index)

	if !errors.Is(msg.err, errReadOnly) {
		t.Errorf("land() err = %v, want %v", msg.err, errReadOnly)
	}
	if msg.notice != "" || msg.question != "" || msg.conflict != nil {
		t.Errorf("land() = notice %q, question %q, conflict %v; want none", msg.notice, msg.question, msg.conflict)
	}
	if got := storeSnapshot(t, ts); !maps.Equal(got, before) {
		t.Error(".capcom changed after land, want it unchanged")
	}
}

// repaintRow is the help row of ctrl+l and p, and repaintOnlyRow the same row once p, which only
// the Board tab with a board joined, in a session with writes, takes, has left it.
const (
	repaintRow     = "  repaint  ctrl+l   post     p"
	repaintOnlyRow = "  repaint  ctrl+l"
)

// withoutPostEntry returns rows with p's entry left out of the repaint row.
func withoutPostEntry(rows []string) []string {
	rows = slices.Clone(rows)
	rows[slices.Index(rows, repaintRow)] = repaintOnlyRow
	return rows
}

func TestHelpRows_NoOptions_IsTheFullKeyMap(t *testing.T) {
	m := newTestModel(t, newTestStore(t, nil), wideWidth, wideHeight)

	if got, want := m.helpRows(), withoutPostEntry(helpLines); !slices.Equal(got, want) {
		t.Errorf("helpRows() on Ready = %q, want helpLines without post", got)
	}
	m = press(t, m, runeKey('5'))
	if got, want := m.helpRows(), withoutPostEntry(helpLines); !slices.Equal(got, want) {
		t.Errorf("helpRows() on Board with no join record = %q, want helpLines without post", got)
	}
	recordBoard(t, m, "alice")
	m.boardSource = &stubBoard{}
	m = press(t, press(t, m, runeKey('1')), runeKey('5'))
	if got := m.helpRows(); !slices.Equal(got, helpLines) {
		t.Errorf("helpRows() on Board with a join record = %q, want helpLines", got)
	}
}

func TestHelpRows_ReadOnlyOrEditorOff_LeavesTheRefusedEntriesOut(t *testing.T) {
	cases := []struct {
		name     string
		change   func(*Options)
		wantRows []string
	}{
		{
			name:     "read-only",
			change:   readOnly,
			wantRows: []string{"  editor   e"},
		},
		{
			name:     "editor off",
			change:   func(options *Options) { options.IsEditorOff = true },
			wantRows: []string{"  status   s        claim    a", "  close    c        reopen   R", "  log      L"},
		},
		{
			name:     "both",
			change:   func(options *Options) { options.IsReadOnly, options.IsEditorOff = true, true },
			wantRows: nil,
		},
	}
	// before and after bound the three help rows of the writes and the editor.
	before := slices.Index(helpLines, "  status   s        claim    a")
	after := slices.Index(helpLines, "  log      L        editor   e") + 1
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := startOptionsModel(t, newTestStore(t, nil), TabReady, tc.change)
			want := withoutPostEntry(slices.Concat(helpLines[:before], tc.wantRows, helpLines[after:]))

			m = press(t, m, runeKey('?'))

			if got := m.helpRows(); !slices.Equal(got, want) {
				t.Errorf("helpRows() =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
			if got := strings.Join(m.body(), "\n"); strings.Contains(got, "claim") != (tc.name == "editor off") {
				t.Errorf("help screen =\n%s\nwant claim shown only with writes on", got)
			}
		})
	}
}

func TestEditorOff_E_RunsNothingAndShowsTheNotice(t *testing.T) {
	ts := newTestStore(t, readyFiles)
	t.Setenv(visualVariable, fakeEditorCommand)
	t.Setenv(editorVariable, "")
	m := startOptionsModel(t, ts, TabReady, func(options *Options) { options.IsEditorOff = true })
	var runs [][]string
	m.execFn = func(argv []string, done tea.ExecCallback) tea.Cmd {
		runs = append(runs, argv)
		return nil
	}
	before := storeSnapshot(t, ts)

	m = press(t, m, runeKey('e'))

	if runs != nil {
		t.Errorf("editor commands run = %q, want none", runs)
	}
	if got := statusRow(m); !strings.Contains(got, editorOffText) {
		t.Errorf("status bar = %q, want it to hold %q", got, editorOffText)
	}
	if got := storeSnapshot(t, ts); !maps.Equal(got, before) {
		t.Error(".capcom changed after e, want it unchanged")
	}
}

func TestHostClipboardOff_Copy_SendsOSC52Only(t *testing.T) {
	recorder := &copyRecorder{}
	ts := newTestStore(t, selectFiles)
	m := startOptionsModel(t, ts, TabReady, func(options *Options) {
		options.NoColor = true
		options.IsHostClipboardOff = true
	})
	m = recordCopies(m, recorder)

	m = dragSelect(t, m, "first point", 0, "first point", 5)

	if want := []string{"first"}; !slices.Equal(recorder.osc52, want) {
		t.Errorf("OSC 52 copies = %q, want %q", recorder.osc52, want)
	}
	if recorder.native != nil || recorder.tmux != nil {
		t.Errorf("native copies %q, tmux copies %q; want none", recorder.native, recorder.tmux)
	}
	if got := statusRow(m); !strings.Contains(got, "copied 5 chars") {
		t.Errorf("status bar = %q, want it to show copied 5 chars", got)
	}
}
