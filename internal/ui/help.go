package ui

import (
	"fmt"
	"slices"
	"strings"
)

// helpLines are the help screen ? opens over the panes: the full key map.
var helpLines = []string{
	"  Keys",
	"",
	"  move     ↑↓←→  j k h l",
	"  expand   → / l    collapse ← / h",
	"  tabs     Tab  1 Issues  2 Ready  3 Knowledge  4 Closed  5 Board",
	"  open     Enter    back     Esc",
	"  scroll   PgUp PgDn  ctrl+u ctrl+d",
	"  resize   < >      drag the divider, double-click resets",
	"  layout   v        copy     ctrl+c or Cmd+C the id, drag the text",
	"  filter   /        deps     d",
	"  status   s        claim    a",
	"  close    c        reopen   R",
	"  log      L        editor   e",
	"  help     ?        quit     q, or ctrl+c twice",
	"  repaint  ctrl+l   post     p",
	"",
	"  The scroll keys move the detail pane from anywhere; in the narrow",
	"  detail view the arrows and j k scroll it too.",
	"  Prompts take Enter to submit and Esc to cancel.",
	"  ? or Esc closes this help. Many Mac terminals keep Cmd+C: see the manual.",
}

// The help screen's entry names a session without writes or without the editor leaves out.
var (
	// readOnlyHelpNames are the entries of the writes on an issue, which a read-only session
	// refuses.
	readOnlyHelpNames = []string{"status", "claim", "close", "reopen", "log"}
	// editorHelpNames is the entry of e, which a session with the editor off refuses.
	editorHelpNames = []string{"editor"}
	// boardHelpNames is the entry of p, which only a view that can post to a board takes (canPost).
	boardHelpNames = []string{"post"}
)

// helpColumnWidth is the width every name and key of a key row but its last is padded to, and
// helpIndent leads every row, as helpLines lays them out.
const (
	helpColumnWidth = 9
	helpIndent      = "  "
)

// helpRows returns the help screen this session shows: helpLines as it is on the Board tab with
// a board joined, in a session with writes and the editor on. Anywhere else each key row naming an
// entry the view refuses loses that entry, the rest of the row laid out again as helpLines lays it
// out, and a row left with no entry is dropped: p's wherever it cannot post (canPost), the writes
// on an issue in a read-only session, and e with the editor off.
func (m model) helpRows() []string {
	var hidden []string
	if m.isReadOnly {
		hidden = append(hidden, readOnlyHelpNames...)
	}
	if !m.canPost() {
		hidden = append(hidden, boardHelpNames...)
	}
	if m.isEditorOff {
		hidden = append(hidden, editorHelpNames...)
	}
	if len(hidden) == 0 {
		return helpLines
	}
	rows := make([]string, 0, len(helpLines))
	for _, line := range helpLines {
		row, isKept := withoutHelpEntries(line, hidden)
		if isKept {
			rows = append(rows, row)
		}
	}
	return rows
}

// withoutHelpEntries returns line without the entries hidden names, and false when none is left.
// Only a key row of one or two name-and-key entries can lose one; any other line, and a key row
// naming no hidden entry, comes back as it is.
func withoutHelpEntries(line string, hidden []string) (string, bool) {
	fields := strings.Fields(line)
	if len(fields) != 2 && len(fields) != 4 {
		return line, true
	}
	var kept []string
	for entry := 0; entry < len(fields); entry += 2 {
		if !slices.Contains(hidden, fields[entry]) {
			kept = append(kept, fields[entry], fields[entry+1])
		}
	}
	switch len(kept) {
	case len(fields):
		return line, true
	case 0:
		return "", false
	}
	var row strings.Builder
	row.WriteString(helpIndent)
	for i, field := range kept {
		if i == len(kept)-1 {
			row.WriteString(field)
			break
		}
		fmt.Fprintf(&row, "%-*s", helpColumnWidth, field)
	}
	return row.String(), true
}
