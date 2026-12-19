package uiweb

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/airiclenz/capcom/internal/board"
	"github.com/airiclenz/capcom/internal/boardlink"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/ui"
	"github.com/airiclenz/capcom/internal/websrv"
)

// sessionTimeout bounds every wait on a session: for a frame to be drawn, a file to change and
// the session to end. A wait ends as soon as its condition holds, so only a failing test takes this
// long; a loaded CI runner has needed more than 5 seconds for a first frame.
const sessionTimeout = 30 * time.Second

// shortSizeWait is the first-size wait of the tests that send no size, so they end quickly.
const shortSizeWait = 100 * time.Millisecond

// testVersion is the release version the test sessions' tab bar names.
const testVersion = "1.2.3"

// tabLabels are the labels of the four issue and Note tabs on the tab bar, Board aside.
var tabLabels = []string{"Issues", "Ready", "Knowledge", "Closed"}

// knowledgeTabLine matches the line of a saved worktree state file that names the Knowledge tab.
var knowledgeTabLine = regexp.MustCompile(`(?m)^  tab: "knowledge"$`)

// userConfigEnvironment lists every variable os.UserConfigDir reads on Linux, macOS and Windows.
var userConfigEnvironment = []string{"XDG_CONFIG_HOME", "HOME", "AppData"}

// errFakeClosed is what the fake conn's Write returns once the session is closed.
var errFakeClosed = errors.New("fake websocket session is closed")

// browserMessage is one message the fake browser sends.
type browserMessage struct {
	payload []byte
	isText  bool
}

// fakeConn is a websocket session to a fake browser: what the browser sends arrives on
// fromBrowser, the binary frames sent to it collect in screen, and the first Close wins, as on
// *websrv.Conn.
type fakeConn struct {
	fromBrowser chan browserMessage
	closed      chan struct{}

	mu          sync.Mutex
	screen      bytes.Buffer
	textFrames  int
	isClosed    bool
	closeCode   int
	closeReason string
}

func newFakeConn() *fakeConn {
	return &fakeConn{fromBrowser: make(chan browserMessage), closed: make(chan struct{})}
}

func (c *fakeConn) Read() ([]byte, bool, error) {
	select {
	case <-c.closed:
		return nil, false, io.EOF
	default:
	}
	select {
	case message := <-c.fromBrowser:
		return message.payload, message.isText, nil
	case <-c.closed:
		return nil, false, io.EOF
	}
}

func (c *fakeConn) Write(payload []byte, isText bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.isClosed {
		return errFakeClosed
	}
	if isText {
		c.textFrames++
		return nil
	}
	c.screen.Write(payload)
	return nil
}

func (c *fakeConn) Close(code int, reason string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.isClosed {
		return nil
	}
	c.isClosed, c.closeCode, c.closeReason = true, code, reason
	close(c.closed)
	return nil
}

// screenText returns every binary frame sent so far, joined.
func (c *fakeConn) screenText() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.screen.String()
}

// testSession is runSession in progress on a fake conn.
type testSession struct {
	conn   *fakeConn
	cancel context.CancelFunc
	done   chan struct{}
}

// startSession runs runSession on options over a fresh fake conn with sizeWait as the first-size
// wait. The test's end cancels its ctx and waits for it to return.
func startSession(t *testing.T, options Options, sizeWait time.Duration) *testSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	session := &testSession{conn: newFakeConn(), cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(session.done)
		runSession(ctx, session.conn, options, sizeWait)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-session.done:
		case <-time.After(sessionTimeout):
			t.Errorf("runSession did not return within %v of the test's end", sessionTimeout)
		}
	})
	return session
}

// send sends payload from the browser, as text when isText, failing the test when the session
// takes nothing within sessionTimeout.
func (s *testSession) send(t *testing.T, payload string, isText bool) {
	t.Helper()
	select {
	case s.conn.fromBrowser <- browserMessage{payload: []byte(payload), isText: isText}:
	case <-s.conn.closed:
		t.Fatalf("the session closed before %q was sent", payload)
	case <-time.After(sessionTimeout):
		t.Fatalf("the session took no message within %v", sessionTimeout)
	}
}

// sendSize sends a size frame of cols by rows.
func (s *testSession) sendSize(t *testing.T, cols, rows int) {
	t.Helper()
	s.send(t, `{"cols":`+strconv.Itoa(cols)+`,"rows":`+strconv.Itoa(rows)+`}`, true)
}

// waitScreen waits until isDrawn holds for everything sent to the browser, failing the test
// after sessionTimeout with what, and returns it.
func (s *testSession) waitScreen(t *testing.T, what string, isDrawn func(screen string) bool) string {
	t.Helper()
	deadline := time.Now().Add(sessionTimeout)
	for {
		screen := s.conn.screenText()
		if isDrawn(screen) {
			return screen
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %s within %v; screen = %q", what, sessionTimeout, screen)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitEnded waits for runSession to return and returns the code and reason the session was
// closed with, failing the test after sessionTimeout.
func (s *testSession) waitEnded(t *testing.T) (int, string) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(sessionTimeout):
		t.Fatalf("runSession did not return within %v", sessionTimeout)
	}
	s.conn.mu.Lock()
	defer s.conn.mu.Unlock()
	if !s.conn.isClosed {
		t.Fatalf("runSession returned without closing the session")
	}
	return s.conn.closeCode, s.conn.closeReason
}

// hasTabLabels reports whether screen holds the four tab labels.
func hasTabLabels(screen string) bool {
	for _, label := range tabLabels {
		if !strings.Contains(screen, label) {
			return false
		}
	}
	return true
}

// fullFrameMarker starts a frame drawn whole: the cursor home and the screen cleared.
const fullFrameMarker = "\x1b[H\x1b[2J"

// lastTabBarRow returns the first row of the last frame in screen drawn whole, up to its line
// break, and false when screen holds no such frame with its first row complete.
func lastTabBarRow(screen string) (string, bool) {
	start := strings.LastIndex(screen, fullFrameMarker)
	if start < 0 {
		return "", false
	}
	row := screen[start+len(fullFrameMarker):]
	end := strings.Index(row, "\r\n")
	if end < 0 {
		return "", false
	}
	return row[:end], true
}

// hasRowOfWidth reports whether screen holds a complete row reaching exactly width columns. A frame
// after a resize may be drawn whole or as the changes to the frame before it; either way the rule
// above the status bar spans the new width.
func hasRowOfWidth(screen string, width int) bool {
	rows := strings.Split(screen, "\r\n")
	return slices.ContainsFunc(rows[:len(rows)-1], func(row string) bool { return rowWidth(row) == width })
}

// cursorPattern matches the CSI sequences that erase or move the cursor within a row: ECH (X),
// CUF (C), CHA (G) and CUP (H), their parameters in the first group, the final byte in the second.
var cursorPattern = regexp.MustCompile(`\x1b\[([0-9;]*)([XCGH])`)

// rowWidth returns how many columns row reaches when drawn from the row's first column: its text
// by display width, an ECH reaching n columns past the cursor, a CUF moving it n columns on, and
// a CHA or CUP setting its column; any other escape sequence takes no room.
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

// issueFile returns an issue file with fields in its frontmatter, then a type and a created
// time, and body after it.
func issueFile(fields, body string) string {
	return "---\n" + fields + "type: task\ncreated: 2026-10-11T09:00:00Z\n---\n" + body
}

// alphaFiles is a store with one open issue, alpha, the Ready tab's first row.
var alphaFiles = map[string]string{
	"issues/alpha.md": issueFile("title: Alpha task\nstatus: open\npriority: 1\n", "Alpha's body.\n"),
}

// newTestStore builds a store in a fresh temp git repository, with git isolated from user and
// system configuration and the user config directory in fresh temp dirs, holding files keyed by
// their path relative to .capcom with forward slashes. Tests using it never run in parallel: it
// sets the process environment.
func newTestStore(t *testing.T, files map[string]string) *store.Store {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	environment := map[string]string{
		"GIT_CEILING_DIRECTORIES": filepath.Dir(root),
		"GIT_CONFIG_GLOBAL":       os.DevNull,
		"GIT_CONFIG_NOSYSTEM":     "1",
	}
	for key, value := range environment {
		t.Setenv(key, value)
	}
	for _, name := range userConfigEnvironment {
		t.Setenv(name, t.TempDir())
	}
	if output, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}
	initialized, _, err := store.Init(root)
	if err != nil {
		t.Fatalf("store.Init: %v", err)
	}
	for name, content := range files {
		writeStoreFile(t, initialized, name, content)
	}
	return initialized
}

// writeStoreFile writes content to the file at name, relative to s's .capcom directory.
func writeStoreFile(t *testing.T, s *store.Store, name, content string) {
	t.Helper()
	path := filepath.Join(s.Root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile %s: %v", path, err)
	}
}

// storeSnapshot returns every file under s's .capcom directory with its content, keyed by its
// path relative to it.
func storeSnapshot(t *testing.T, s *store.Store) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	err := filepath.WalkDir(s.Root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(s.Root, path)
		if err != nil {
			return err
		}
		snapshot[filepath.ToSlash(relative)] = string(content)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", s.Root, err)
	}
	return snapshot
}

// testOptions returns the Options capcom ui --web would pass for s: every session opens at the
// worktree root, read-only.
func testOptions(s *store.Store) Options {
	return Options{Dir: s.WorktreeRoot, Version: testVersion}
}

// waitFileHolds waits until the file name, relative to s's .capcom directory, holds want, failing
// the test with what it last read after sessionTimeout. A close moves the issue's file before it
// writes the new content there, so the file's presence alone does not say the close is done.
func waitFileHolds(t *testing.T, s *store.Store, name string, want string) {
	t.Helper()
	path := filepath.Join(s.Root, filepath.FromSlash(name))
	deadline := time.Now().Add(sessionTimeout)
	for {
		content, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(content), want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s does not hold %q within %v; read error %v, content:\n%s", path, want, sessionTimeout, err, content)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSession_DrawsResizesAndQuits(t *testing.T) {
	s := newTestStore(t, nil)
	session := startSession(t, testOptions(s), firstSizeWait)

	session.sendSize(t, 100, 30)
	before := session.waitScreen(t, "first frame with the four tab labels", func(screen string) bool {
		row, isComplete := lastTabBarRow(screen)
		return isComplete && hasTabLabels(screen) && rowWidth(row) == 100
	})
	session.sendSize(t, 140, 40)
	session.waitScreen(t, "frame 140 columns wide", func(screen string) bool {
		return hasRowOfWidth(screen[len(before):], 140)
	})
	session.send(t, "q", false)

	if code, reason := session.waitEnded(t); code != closeNormal || reason != "" {
		t.Errorf("close = %d %q after q, want %d with no reason", code, reason, closeNormal)
	}
	session.conn.mu.Lock()
	defer session.conn.mu.Unlock()
	if session.conn.textFrames != 0 {
		t.Errorf("the session sent %d text frames, want none", session.conn.textFrames)
	}
}

func TestSession_NoValidFirstSize_Closes1008WithoutAProgram(t *testing.T) {
	cases := []struct {
		name       string
		first      *browserMessage
		wantReason string
	}{
		{name: "nothing within the wait", wantReason: "no terminal size within 100ms"},
		{name: "a binary frame", first: &browserMessage{payload: []byte("q")}, wantReason: "the first frame is not the terminal size"},
		{name: "not JSON", first: &browserMessage{payload: []byte("hello"), isText: true}, wantReason: `text frame is not {"cols":N,"rows":M}`},
		{name: "rows missing", first: &browserMessage{payload: []byte(`{"cols":100}`), isText: true}, wantReason: "text frame lacks cols or rows"},
		{name: "an unknown field", first: &browserMessage{payload: []byte(`{"cols":100,"rows":30,"x":1}`), isText: true}, wantReason: `text frame is not {"cols":N,"rows":M}`},
		{name: "a second value", first: &browserMessage{payload: []byte(`{"cols":100,"rows":30} {}`), isText: true}, wantReason: `text frame holds more than {"cols":N,"rows":M}`},
		{name: "not an integer", first: &browserMessage{payload: []byte(`{"cols":100.5,"rows":30}`), isText: true}, wantReason: `text frame is not {"cols":N,"rows":M}`},
		{name: "zero columns", first: &browserMessage{payload: []byte(`{"cols":0,"rows":30}`), isText: true}, wantReason: "terminal size 0x30 is outside 1 to 1000"},
		{name: "too many rows", first: &browserMessage{payload: []byte(`{"cols":100,"rows":1001}`), isText: true}, wantReason: "terminal size 100x1001 is outside 1 to 1000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestStore(t, nil)
			session := startSession(t, testOptions(s), shortSizeWait)

			if tc.first != nil {
				session.send(t, string(tc.first.payload), tc.first.isText)
			}

			if code, reason := session.waitEnded(t); code != closePolicyViolation || reason != tc.wantReason {
				t.Errorf("close = %d %q, want %d %q", code, reason, closePolicyViolation, tc.wantReason)
			}
			if screen := session.conn.screenText(); screen != "" {
				t.Errorf("the session drew %q, want no program started", screen)
			}
			if _, err := os.Stat(index.Path(s)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("stat %s: %v; want no index opened", index.Path(s), err)
			}
		})
	}
}

func TestSession_MalformedLaterTextFrame_Closes1008AndStopsTheProgram(t *testing.T) {
	s := newTestStore(t, nil)
	session := startSession(t, testOptions(s), firstSizeWait)
	session.sendSize(t, 100, 30)
	session.waitScreen(t, "first frame", hasTabLabels)

	session.send(t, `{"cols":100,"rows":0}`, true)

	if code, reason := session.waitEnded(t); code != closePolicyViolation || reason != "terminal size 100x0 is outside 1 to 1000" {
		t.Errorf("close = %d %q, want %d naming the size", code, reason, closePolicyViolation)
	}
}

func TestSession_CloseKey_WritesOnlyWithAllowWrites(t *testing.T) {
	const closedAlphaPath = "issues-closed/alpha.md"

	t.Run("read-only by default", func(t *testing.T) {
		s := newTestStore(t, alphaFiles)
		before := storeSnapshot(t, s)
		session := startSession(t, testOptions(s), firstSizeWait)
		session.sendSize(t, 100, 30)
		session.waitScreen(t, "Alpha on the Ready tab", func(screen string) bool { return strings.Contains(screen, "Alpha task") })

		session.send(t, "c", false)
		session.waitScreen(t, "the read-only notice", func(screen string) bool { return strings.Contains(screen, "read-only") })
		session.send(t, "fixed\r", false)
		session.send(t, "q", false)
		session.waitEnded(t)

		after := storeSnapshot(t, s)
		if len(after) != len(before) {
			t.Errorf(".capcom holds %d files after c, want the %d before", len(after), len(before))
		}
		for name, content := range before {
			if after[name] != content {
				t.Errorf("%s changed in a read-only session", name)
			}
		}
	})

	t.Run("AllowWrites closes the issue", func(t *testing.T) {
		s := newTestStore(t, alphaFiles)
		options := testOptions(s)
		options.AllowWrites = true
		session := startSession(t, options, firstSizeWait)
		session.sendSize(t, 100, 30)
		session.waitScreen(t, "Alpha on the Ready tab", func(screen string) bool { return strings.Contains(screen, "Alpha task") })

		session.send(t, "c", false)
		session.send(t, "fixed\r", false)

		waitFileHolds(t, s, closedAlphaPath, "status: done")
	})
}

func TestSession_IssueBodyEscapes_NeverReachTheBrowser(t *testing.T) {
	const clearScreen = "MARKA\x1b[2JMARKB"
	const clipboardWrite = "MARKC\x1b]52;c;ZmFrZQ==\x07MARKD"
	s := newTestStore(t, map[string]string{
		"issues/alpha.md": issueFile("title: Alpha task\nstatus: open\npriority: 1\n", "Body "+clearScreen+" and "+clipboardWrite+".\n"),
	})
	session := startSession(t, testOptions(s), firstSizeWait)

	session.sendSize(t, 100, 30)
	screen := session.waitScreen(t, "alpha's body", func(screen string) bool {
		return strings.Contains(screen, "MARKA") && strings.Contains(screen, "MARKC")
	})

	for _, marked := range []string{clearScreen, clipboardWrite} {
		if strings.Contains(screen, marked) {
			t.Errorf("a frame holds %q from the issue body", marked)
		}
	}
}

// startBoard serves a board on a loopback port, as capcom board open does, until the test ends,
// and returns a client of it.
func startBoard(t *testing.T) *boardlink.Client {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	announced := make(chan websrv.Instance, 1)
	served := make(chan struct{})
	config := websrv.Config{
		RecordPath: filepath.Join(t.TempDir(), "board.json"),
		Auth:       websrv.AuthBearer,
		Idle:       time.Minute,
		Routes:     boardlink.Routes(board.New(board.DefaultLimits, board.SystemClock), time.Minute, stop),
		Announce:   func(instance websrv.Instance) { announced <- instance },
	}
	go func() {
		defer close(served)
		if _, err := websrv.Serve(ctx, config); err != nil {
			t.Errorf("Serve: %v", err)
		}
	}()
	t.Cleanup(func() {
		stop()
		<-served
	})
	select {
	case instance := <-announced:
		return &boardlink.Client{Address: instance.URL()}
	case <-time.After(sessionTimeout):
		t.Fatalf("the test board did not announce within %v", sessionTimeout)
		return nil
	}
}

// boardOptions returns the Options of a session over s that opens on the Board tab, with a join
// record for alice on the board client serves, as capcom board join leaves one.
func boardOptions(t *testing.T, s *store.Store, client *boardlink.Client) Options {
	t.Helper()
	if err := boardlink.NewSession(boardlink.JoinRecordPath(index.Dir(s))).Record(client.Address, "alice"); err != nil {
		t.Fatalf("record the board: %v", err)
	}
	options := testOptions(s)
	options.Tab = ui.TabBoard
	options.IsTabGiven = true
	return options
}

// boardHistory returns every message on the board client serves.
func boardHistory(t *testing.T, client *boardlink.Client) []boardlink.Message {
	t.Helper()
	reply, err := client.History(context.Background(), 0)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	return reply.Messages
}

// hasStripped reports whether screen, its ANSI sequences stripped, holds text.
func hasStripped(text string) func(screen string) bool {
	return func(screen string) bool { return strings.Contains(ansi.Strip(screen), text) }
}

func TestSession_PostKey_PostsOnlyWithAllowWrites(t *testing.T) {
	t.Run("read-only by default", func(t *testing.T) {
		client := startBoard(t)
		session := startSession(t, boardOptions(t, newTestStore(t, nil), client), firstSizeWait)
		session.sendSize(t, 200, 30)
		session.waitScreen(t, "the Board tab", hasStripped("name   alice"))

		session.send(t, "p", false)
		session.waitScreen(t, "the read-only notice", hasStripped("with --allow-writes to post to the board"))
		session.send(t, "hello\r", false)
		session.send(t, "q", false)
		session.waitEnded(t)

		if messages := boardHistory(t, client); len(messages) != 0 {
			t.Errorf("board messages after p in a read-only session = %v, want none", messages)
		}
	})

	t.Run("AllowWrites posts as user", func(t *testing.T) {
		client := startBoard(t)
		options := boardOptions(t, newTestStore(t, nil), client)
		options.AllowWrites = true
		session := startSession(t, options, firstSizeWait)
		session.sendSize(t, 200, 30)
		session.waitScreen(t, "the Board tab", hasStripped("name   alice"))

		session.send(t, "p", false)
		session.waitScreen(t, "the post prompt", hasStripped("post as user:"))
		session.send(t, "hello web\r", false)
		session.waitScreen(t, "the post on the Board tab", hasStripped("| hello web"))

		messages := boardHistory(t, client)
		if len(messages) != 1 || messages[0].From != "user" || messages[0].Text != "hello web" {
			t.Errorf("board messages = %v, want one from user saying hello web", messages)
		}
	})
}

func TestSession_BoardMessageEscapes_NeverReachTheBrowser(t *testing.T) {
	const clearScreen = "MARKA\x1b[2JMARKB"
	const titleWrite = "MARKC\x1b]0;pwned\x07MARKD"
	client := startBoard(t)
	if _, err := client.Post(context.Background(), "peer", clearScreen+" and "+titleWrite, 0); err != nil {
		t.Fatalf("Post: %v", err)
	}
	session := startSession(t, boardOptions(t, newTestStore(t, nil), client), firstSizeWait)

	session.sendSize(t, 100, 30)
	screen := session.waitScreen(t, "the board message", func(screen string) bool {
		return strings.Contains(screen, "MARKA") && strings.Contains(screen, "MARKC")
	})

	for _, marked := range []string{clearScreen, titleWrite} {
		if strings.Contains(screen, marked) {
			t.Errorf("a frame holds %q from the board message", marked)
		}
	}
}

func TestSession_LiveRefresh_DrawsAnIssueAddedOnDisk(t *testing.T) {
	s := newTestStore(t, alphaFiles)
	session := startSession(t, testOptions(s), firstSizeWait)
	session.sendSize(t, 100, 30)
	session.waitScreen(t, "Alpha on the Ready tab", func(screen string) bool { return strings.Contains(screen, "Alpha task") })

	writeStoreFile(t, s, "issues/omega.md", issueFile("title: Omega arrives\nstatus: open\npriority: 0\n", ""))

	session.waitScreen(t, "the issue added on disk", func(screen string) bool { return strings.Contains(screen, "omega") })
}

func TestSession_TwoAtOnce_RunApart(t *testing.T) {
	s := newTestStore(t, alphaFiles)
	first := startSession(t, testOptions(s), firstSizeWait)
	second := startSession(t, testOptions(s), firstSizeWait)
	first.sendSize(t, 100, 30)
	second.sendSize(t, 120, 40)
	first.waitScreen(t, "the first session's frame", hasTabLabels)
	second.waitScreen(t, "the second session's frame", hasTabLabels)

	first.send(t, "q", false)
	if code, _ := first.waitEnded(t); code != closeNormal {
		t.Errorf("first session closed with %d, want %d", code, closeNormal)
	}
	before := second.conn.screenText()
	second.send(t, "\t", false)
	second.waitScreen(t, "the second session's redraw after tab", func(screen string) bool { return len(screen) > len(before) })

	// The state file is read as text: only internal/ui may import internal/userconfig (ADR 0011).
	statePath := filepath.Join(index.Dir(s), "ui-state.yaml")
	deadline := time.Now().Add(sessionTimeout)
	for {
		content, err := os.ReadFile(statePath)
		if err == nil && knowledgeTabLine.Match(content) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s holds %q (err %v) within %v of tab, want the knowledge tab", statePath, content, err, sessionTimeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
	second.send(t, "q", false)
	if code, _ := second.waitEnded(t); code != closeNormal {
		t.Errorf("second session closed with %d, want %d", code, closeNormal)
	}
}

// bareLineFeed matches a line feed that no carriage return comes right before.
var bareLineFeed = regexp.MustCompile(`(^|[^\r])\n`)

func TestFrameWriter_TurnsEachLineFeedIntoCarriageReturnLineFeed(t *testing.T) {
	conn := newFakeConn()
	const written = "one\ntwo\r\nthree\n"

	n, err := frameWriter{conn: conn}.Write([]byte(written))

	if err != nil || n != len(written) {
		t.Errorf("Write = %d, %v, want %d, nil", n, err, len(written))
	}
	if got, want := conn.screenText(), "one\r\ntwo\r\r\nthree\r\n"; got != want {
		t.Errorf("frame = %q, want %q", got, want)
	}
}

// The program draws as if a tty's driver turned each line feed into a carriage return and a line
// feed; a bare line feed reaching xterm.js starts the next row where the row above ended.
func TestSession_EveryLineFeedReachesTheBrowserAfterACarriageReturn(t *testing.T) {
	files := map[string]string{}
	for _, name := range []string{"alpha", "bravo", "charlie", "delta", "echo"} {
		files["issues/"+name+".md"] = issueFile("title: "+name+" task\nstatus: open\npriority: 2\n", "The body of "+name+".\nA second line.\n")
	}
	s := newTestStore(t, files)
	session := startSession(t, testOptions(s), firstSizeWait)

	session.sendSize(t, 100, 30)
	first := session.waitScreen(t, "first frame with every issue", func(screen string) bool {
		return hasTabLabels(screen) && strings.Contains(screen, "echo")
	})
	session.send(t, "j", false)
	// 88 columns by 24 rows shows one pane at a time.
	session.sendSize(t, 88, 24)
	screen := session.waitScreen(t, "frame 88 columns wide", func(screen string) bool {
		return hasRowOfWidth(screen[len(first):], 88)
	})

	if location := bareLineFeed.FindStringIndex(screen); location != nil {
		start := max(location[0]-40, 0)
		t.Errorf("a bare line feed reaches the browser: %q", screen[start:location[1]])
	}
}
