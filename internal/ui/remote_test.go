package ui

import (
	"bytes"
	"context"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

// remoteTimeout bounds every wait on a remote terminal: for a frame to be drawn and for Run to
// return. A wait ends as soon as its condition holds, so only a failing test takes this long; a
// loaded CI runner has needed more than 5 seconds for a first frame.
const remoteTimeout = 30 * time.Second

// remoteEnvironment is the environment a remote terminal hands Run, so nothing of the test
// process's own terminal decides what is drawn.
var remoteEnvironment = []string{"TERM=xterm-256color"}

// syncOutput is a remote terminal's screen: the bytes Run writes, safe to read while it writes.
type syncOutput struct {
	mu      sync.Mutex
	written bytes.Buffer
}

func (o *syncOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.written.Write(p)
}

// String returns everything written so far.
func (o *syncOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.written.String()
}

// remoteTerminal is a Run in progress on a terminal that is not a TTY: keys go in over keys, and
// what is drawn collects in out.
type remoteTerminal struct {
	keys   *io.PipeWriter
	out    *syncOutput
	cancel context.CancelFunc
	done   chan error
}

// startRemote starts Run on options over an io.Pipe for keys and a syncOutput for the screen, at
// 100 by 30 in TrueColor unless options sets a size or profile, under a Context the returned
// terminal's cancel ends. The test's end cancels it, closes the keys and waits for Run.
func startRemote(t *testing.T, options Options) *remoteTerminal {
	t.Helper()
	keysIn, keys := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	terminal := &remoteTerminal{keys: keys, out: &syncOutput{}, cancel: cancel, done: make(chan error, 1)}
	options.In, options.Out, options.Context = keysIn, terminal.out, ctx
	if options.Width == 0 {
		options.Width, options.Height = 100, 30
	}
	if options.ColorProfile == colorprofile.Unknown {
		options.ColorProfile = colorprofile.TrueColor
	}
	options.Environment = remoteEnvironment
	go func() { terminal.done <- Run(options) }()
	t.Cleanup(func() {
		cancel()
		_ = keys.Close()
		select {
		case <-terminal.done:
		case <-time.After(remoteTimeout):
			t.Errorf("Run did not return within %v of the test's end", remoteTimeout)
		}
	})
	return terminal
}

// waitDrawn waits until isDrawn holds for the screen's output, failing the test after
// remoteTimeout with what, and returns that output.
func (r *remoteTerminal) waitDrawn(t *testing.T, what string, isDrawn func(output string) bool) string {
	t.Helper()
	deadline := time.Now().Add(remoteTimeout)
	for {
		output := r.out.String()
		if isDrawn(output) {
			return output
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %s within %v; output = %q", what, remoteTimeout, output)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitReturned waits for Run to return and returns its error, failing the test after
// remoteTimeout.
func (r *remoteTerminal) waitReturned(t *testing.T) error {
	t.Helper()
	select {
	case err := <-r.done:
		r.done <- err // The cleanup waits for it too.
		return err
	case <-time.After(remoteTimeout):
		t.Fatalf("Run did not return within %v", remoteTimeout)
		return nil
	}
}

// hasTabLabels reports whether output holds the four tab labels.
func hasTabLabels(output string) bool {
	for _, label := range tabLabels {
		if !strings.Contains(output, label) {
			return false
		}
	}
	return true
}

// sgrPattern matches one SGR sequence, its parameters in the first group.
var sgrPattern = regexp.MustCompile(`\x1b\[([0-9;:]*)m`)

// hasSGRColour reports whether output sets a colour in any SGR sequence: a foreground,
// background or underline colour of any depth.
func hasSGRColour(output string) bool {
	for _, match := range sgrPattern.FindAllStringSubmatch(output, -1) {
		for _, parameter := range strings.FieldsFunc(match[1], func(r rune) bool { return r == ';' || r == ':' }) {
			code, err := strconv.Atoi(parameter)
			if err != nil {
				continue
			}
			switch {
			case code >= 30 && code <= 38, code >= 40 && code <= 48, code == 58,
				code >= 90 && code <= 97, code >= 100 && code <= 107:
				return true
			}
		}
	}
	return false
}

// fullFrameMarker starts a frame drawn whole: the cursor home and the screen cleared.
const fullFrameMarker = "\x1b[H\x1b[2J"

// lastTabBarRow returns the first row of the last frame drawn whole in output, up to its line
// break, and false when output holds no such frame with its first row complete.
func lastTabBarRow(output string) (string, bool) {
	start := strings.LastIndex(output, fullFrameMarker)
	if start < 0 {
		return "", false
	}
	row := output[start+len(fullFrameMarker):]
	end := strings.Index(row, "\r\n")
	if end < 0 {
		return "", false
	}
	return row[:end], true
}

// cursorPattern matches the CSI sequences that erase or move the cursor within a row: ECH (X), CUF
// (C), CHA (G) and CUP (H), their parameters in the first group, the final byte in the second.
var cursorPattern = regexp.MustCompile(`\x1b\[([0-9;]*)([XCGH])`)

// rowWidth returns how many columns row reaches when drawn from the row's first column: its text
// measured by display width, with an ECH reaching n columns past the cursor, a CUF moving it n
// columns on, and a CHA or CUP setting its column; any other escape sequence takes no room.
// Measuring the text alone would miss the blank runs bubbletea draws as ECH followed by a move.
func rowWidth(row string) int {
	column, reach := 0, 0
	for row != "" {
		location := cursorPattern.FindStringSubmatchIndex(row)
		text := row
		if location != nil {
			text = row[:location[0]]
		}
		column += ansi.StringWidth(text)
		reach = max(reach, column)
		if location == nil {
			break
		}
		parameters := strings.Split(row[location[2]:location[3]], ";")
		n, err := strconv.Atoi(parameters[len(parameters)-1])
		if err != nil || n < 1 {
			n = 1
		}
		switch row[location[4]:location[5]] {
		case "X":
			reach = max(reach, column+n)
		case "C":
			column += n
		case "G", "H":
			column = n - 1
		}
		reach = max(reach, column)
		row = row[location[1]:]
	}
	return reach
}

// hasRowOfWidth reports whether output holds a complete row reaching exactly width columns. A frame
// after a resize may be drawn whole or as the changes to the frame before it; either way the rule
// above the status bar spans the new width. A row starts after its last carriage return, and ends
// at a line feed with or without one before it.
func hasRowOfWidth(output string, width int) bool {
	rows := strings.Split(output, "\n")
	return slices.ContainsFunc(rows[:len(rows)-1], func(row string) bool {
		row = strings.TrimSuffix(row, "\r")
		return rowWidth(row[strings.LastIndex(row, "\r")+1:]) == width
	})
}

func TestRun_RemoteTerminal_DrawsInTheGivenColourProfile(t *testing.T) {
	cases := []struct {
		name       string
		profile    colorprofile.Profile
		wantColour bool
	}{
		{"true colour draws 24-bit colours", colorprofile.TrueColor, true},
		{"no colour profile draws no colour", colorprofile.ASCII, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestStore(t, nil)
			options := newTestOptions(t, ts)
			options.Width, options.Height, options.ColorProfile = 100, 30, tc.profile
			terminal := startRemote(t, options)

			output := terminal.waitDrawn(t, "status bar", func(output string) bool {
				return hasTabLabels(output) && strings.Contains(output, "q quit")
			})

			if gotColour := hasSGRColour(output); gotColour != tc.wantColour {
				t.Errorf("SGR colour drawn = %v, want %v; output = %q", gotColour, tc.wantColour, output)
			}
			if tc.wantColour && !strings.Contains(output, "38;2;") {
				t.Errorf("output holds no 24-bit foreground (38;2;): %q", output)
			}
			if row, isComplete := lastTabBarRow(output); !isComplete || rowWidth(row) != 100 {
				t.Errorf("tab-bar row = %q (width %d), want it 100 columns wide", row, rowWidth(row))
			}
		})
	}
}

func TestRun_RemoteTerminal_ResizeRedrawsAtTheNewSize(t *testing.T) {
	ts := newTestStore(t, nil)
	options := newTestOptions(t, ts)
	resizes := make(chan Size)
	options.Resizes = resizes
	terminal := startRemote(t, options)
	before := terminal.waitDrawn(t, "first frame", func(output string) bool {
		_, isComplete := lastTabBarRow(output)
		return isComplete && hasTabLabels(output)
	})

	select {
	case resizes <- Size{Width: 140, Height: 40}:
	case <-time.After(remoteTimeout):
		t.Fatalf("the resize was not taken within %v", remoteTimeout)
	}

	versionLabel := versionLabelPrefix + testVersion + versionLabelSuffix
	terminal.waitDrawn(t, "frame 140 columns wide with the version label", func(output string) bool {
		drawn := output[len(before):]
		return hasRowOfWidth(drawn, 140) && strings.Contains(ansi.Strip(drawn), versionLabel)
	})
}

func TestRun_RemoteTerminal_CancelledContextReturnsNil(t *testing.T) {
	ts := newTestStore(t, nil)
	terminal := startRemote(t, newTestOptions(t, ts))
	terminal.waitDrawn(t, "first frame", hasTabLabels)

	terminal.cancel()

	if err := terminal.waitReturned(t); err != nil {
		t.Errorf("Run after the context was cancelled = %v, want nil", err)
	}
}

func TestRun_RemoteTerminal_QuitKeyReturnsNil(t *testing.T) {
	ts := newTestStore(t, nil)
	terminal := startRemote(t, newTestOptions(t, ts))
	terminal.waitDrawn(t, "first frame", hasTabLabels)

	if _, err := terminal.keys.Write([]byte("q")); err != nil {
		t.Fatalf("write q: %v", err)
	}

	if err := terminal.waitReturned(t); err != nil {
		t.Errorf("Run after q = %v, want nil", err)
	}
}

func TestRun_RemoteTerminal_TwoAtOnceBothDrawAndBothStop(t *testing.T) {
	first := startRemote(t, newTestOptions(t, newTestStore(t, nil)))
	second := startRemote(t, newTestOptions(t, newTestStore(t, nil)))
	first.waitDrawn(t, "first terminal's frame", hasTabLabels)
	second.waitDrawn(t, "second terminal's frame", hasTabLabels)

	first.cancel()
	if _, err := second.keys.Write([]byte("q")); err != nil {
		t.Fatalf("write q to the second terminal: %v", err)
	}

	if err := first.waitReturned(t); err != nil {
		t.Errorf("first Run = %v, want nil", err)
	}
	if err := second.waitReturned(t); err != nil {
		t.Errorf("second Run = %v, want nil", err)
	}
}
