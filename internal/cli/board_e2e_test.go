package cli

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/boardlink"
	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/websrv"
)

// e2eBound is how long any step of the end-to-end tests may block on another goroutine, a
// server or a poll before it fails the test.
const e2eBound = 10 * time.Second

// e2eWait is the --timeout every capcom board wait in the end-to-end tests runs with: past
// e2eBound, so a wait that never wakes fails the test rather than timing out quietly.
const e2eWait = "20s"

// e2eQuietIdle is the quiet timeout the quiet-board test serves its board with.
const e2eQuietIdle = 200 * time.Millisecond

// boardAddressPattern matches the address line capcom board open prints.
var boardAddressPattern = regexp.MustCompile(`(?m)^board: (\S+)$`)

// lockedBuffer is a bytes.Buffer one goroutine writes while another reads it.
type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

// openedBoard is a capcom board open running on its own goroutine: its output so far, and its
// exit code once done is closed.
type openedBoard struct {
	stdout, stderr *lockedBuffer
	done           chan struct{}
	exitCode       int
}

// hostedRecordPath is the server record of the board the worktree at root hosts.
func hostedRecordPath(root string) string {
	return filepath.Join(root, ".git", "capcom", "board.json")
}

// startBoardOpen runs capcom board open with args in root on its own goroutine, through Run
// itself: runCLI must never run on a second goroutine. The working directory is left at root.
func startBoardOpen(t *testing.T, root string, args ...string) *openedBoard {
	t.Helper()
	t.Chdir(root)
	setHermeticGitEnv(t)
	opened := &openedBoard{stdout: &lockedBuffer{}, stderr: &lockedBuffer{}, done: make(chan struct{})}
	go func() {
		defer close(opened.done)
		opened.exitCode = Run(append([]string{"board", "open"}, args...), strings.NewReader(""), opened.stdout, opened.stderr)
	}()
	return opened
}

// awaitExit fails t unless the board open exits 0 within e2eBound.
func (o *openedBoard) awaitExit(t *testing.T) {
	t.Helper()
	select {
	case <-o.done:
		if o.exitCode != ExitOK {
			t.Fatalf("capcom board open exit = %d, want 0\nstderr: %s", o.exitCode, o.stderr.String())
		}
	case <-time.After(e2eBound):
		t.Fatalf("capcom board open did not return within %s", e2eBound)
	}
}

// awaitLiveBoard polls, within e2eBound, until the board open hosting in root is live in its
// server record and has printed its join line, so its join record is written too; it returns the
// bound address, for which a board that listens on every address prints <this-host> as the host. A
// board still running when the test ends is closed in cleanup.
func awaitLiveBoard(t *testing.T, root string, opened *openedBoard) string {
	t.Helper()
	deadline := time.Now().Add(e2eBound)
	for {
		instance, isLive, err := websrv.Live(hostedRecordPath(root))
		if err != nil {
			t.Fatalf("Live: %v", err)
		}
		if isLive && hasPrintedJoinLine(t, opened.stdout.String(), instance) {
			address := instance.URL()
			t.Cleanup(func() { closeIfRunning(t, address, opened) })
			return address
		}
		select {
		case <-opened.done:
			t.Fatalf("capcom board open exited %d before it was live\nstderr: %s", opened.exitCode, opened.stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("capcom board open was not live within %s\nstdout: %s", e2eBound, opened.stdout.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// hasPrintedJoinLine reports whether stdout holds the join line of the board at instance, with the
// bound host or with <this-host> in its place.
func hasPrintedJoinLine(t *testing.T, stdout string, instance websrv.Instance) bool {
	t.Helper()
	_, port, err := net.SplitHostPort(instance.Addr)
	if err != nil {
		t.Fatalf("SplitHostPort: %v", err)
	}
	placeholder := instance
	placeholder.Addr = "<this-host>:" + port
	return strings.Contains(stdout, "join: capcom board join \""+instance.URL()+"\"\n") ||
		strings.Contains(stdout, "join: capcom board join \""+placeholder.URL()+"\"\n")
}

// closeIfRunning closes the board at address and waits for its open to return, unless the open
// has returned already.
func closeIfRunning(t *testing.T, address string, opened *openedBoard) {
	t.Helper()
	select {
	case <-opened.done:
		return
	default:
	}
	ctx, cancel := context.WithTimeout(context.Background(), e2eBound)
	defer cancel()
	// A board already gone answers with an error; the wait below is what matters.
	_ = (&boardlink.Client{Address: address}).Close(ctx)
	select {
	case <-opened.done:
	case <-time.After(e2eBound):
		t.Errorf("capcom board open did not return within %s of the cleanup close", e2eBound)
	}
}

// runBoard runs capcom board with args in root and fails t unless it exits 0; it returns stdout.
func runBoard(t *testing.T, root string, args ...string) string {
	t.Helper()
	stdout, stderr, exitCode := runCLI(t, root, append([]string{"board"}, args...)...)
	if exitCode != ExitOK {
		t.Fatalf("capcom board %v in %s: exit %d, want 0\nstderr: %s", args, root, exitCode, stderr)
	}
	return stdout
}

// assertMessages fails t unless stdout holds exactly the headers of want, in order, each from the
// sender named and in the form of headerPattern, every one carrying its text after the prefix.
func assertMessages(t *testing.T, stdout string, want ...boardlink.Message) {
	t.Helper()
	var headers []string
	for _, line := range strings.Split(strings.TrimSuffix(stdout, "\n"), "\n") {
		if strings.HasPrefix(line, "#") {
			headers = append(headers, line)
		}
	}
	if len(headers) != len(want) {
		t.Fatalf("stdout = %q, want %d messages", stdout, len(want))
	}
	for index, message := range want {
		match := headerPattern.FindStringSubmatch(headers[index])
		if match == nil || match[2] != message.From {
			t.Errorf("header %q, want #%d from %s in the form of every message", headers[index], message.Seq, message.From)
			continue
		}
		if match[1] != strconv.FormatUint(message.Seq, 10) {
			t.Errorf("header %q, want sequence number %d", headers[index], message.Seq)
		}
		if !strings.Contains(stdout, headers[index]+"\n"+boardTextPrefix+message.Text+"\n") {
			t.Errorf("stdout = %q, want %q under its header", stdout, message.Text)
		}
	}
}

// wrongTokenAddress is address with the last character of its token changed, still base64url.
func wrongTokenAddress(t *testing.T, address string) string {
	t.Helper()
	last := address[len(address)-1]
	replacement := byte('A')
	if last == 'A' {
		replacement = 'B'
	}
	wrong := address[:len(address)-1] + string(replacement)
	if _, _, err := websrv.ParseAddress(wrong); err != nil {
		t.Fatalf("the changed address does not parse: %v", err)
	}
	return wrong
}

// boardLines are the lines of prime's stdout that name a board.
func boardLines(stdout string) []string {
	var lines []string
	for _, line := range strings.Split(stdout, "\n") {
		if strings.HasPrefix(line, "board:") {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestBoard_EndToEnd_TwoRepositories(t *testing.T) {
	host := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	peer := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	opened := startBoardOpen(t, host, "--as", "lead")
	address := awaitLiveBoard(t, host, opened)
	if !strings.Contains(opened.stdout.String(), "board: "+address+"\n") {
		t.Errorf("open stdout = %q, want the address line of %s", opened.stdout.String(), address)
	}

	// The peer repository knows the board only by the address string.
	if stdout := runBoard(t, peer, "join", address, "--as", "peer"); stdout != "joined: peer\nparticipants: lead, peer\n"+keepWaitingLine {
		t.Errorf("join stdout = %q, want the name and both participants", stdout)
	}

	// A post from each side is printed by the other's wait.
	if stdout := runBoard(t, host, "post", "hello from lead"); stdout != "posted: #1\n" {
		t.Errorf("host post stdout = %q, want posted: #1", stdout)
	}
	assertMessages(t, runBoard(t, peer, "wait", "--timeout", e2eWait), boardlink.Message{Seq: 1, From: "lead", Text: "hello from lead"})
	if stdout := runBoard(t, peer, "post", "hello from peer"); stdout != "posted: #2\n" {
		t.Errorf("peer post stdout = %q, want posted: #2", stdout)
	}
	assertMessages(t, runBoard(t, host, "wait", "--timeout", e2eWait), boardlink.Message{Seq: 2, From: "peer", Text: "hello from peer"})

	// A wait that blocks first is woken by a post from another goroutine, sent once the wait has
	// dialled the board.
	dialled := make(chan struct{}, 1)
	restoreDial := websrv.SwapDial(func(ctx context.Context, network, hostPort string) (net.Conn, error) {
		select {
		case dialled <- struct{}{}:
		default:
		}
		return (&net.Dialer{}).DialContext(ctx, network, hostPort)
	})
	posted := make(chan error, 1)
	go func() {
		select {
		case <-dialled:
		case <-time.After(e2eBound):
		}
		time.Sleep(100 * time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), e2eBound)
		defer cancel()
		_, err := (&boardlink.Client{Address: address}).Post(ctx, "lead", "wake up", 0)
		posted <- err
	}()
	woken := runBoard(t, peer, "wait", "--timeout", e2eWait)
	select {
	case err := <-posted:
		if err != nil {
			t.Errorf("Client.Post: %v", err)
		}
	case <-time.After(e2eBound):
		t.Fatalf("the waking post did not return within %s", e2eBound)
	}
	restoreDial()
	assertMessages(t, woken, boardlink.Message{Seq: 3, From: "lead", Text: "wake up"})

	// The user posts from the host's repository; both sides read it like any other message.
	if stdout := runBoard(t, host, "post", "--as", "user", "from the user"); stdout != "posted: #4\n" {
		t.Errorf("user post stdout = %q, want posted: #4", stdout)
	}
	fromUser := boardlink.Message{Seq: 4, From: "user", Text: "from the user"}
	assertMessages(t, runBoard(t, host, "read"), fromUser)
	assertMessages(t, runBoard(t, peer, "read"), fromUser)

	// Restart: joining again under the same name resumes, names the one message waiting, and read
	// prints only that new message.
	runBoard(t, host, "post", "after the restart")
	if stdout := runBoard(t, peer, "join", address, "--as", "peer"); stdout != "joined: peer\nparticipants: lead, peer, user\nunread: 1\n"+keepWaitingLine {
		t.Errorf("second join stdout = %q, want the name, all three participants and unread: 1", stdout)
	}
	assertMessages(t, runBoard(t, peer, "read"), boardlink.Message{Seq: 5, From: "lead", Text: "after the restart"})

	// A second open in the host's repository prints the live board and exits 0.
	if stdout := runBoard(t, host, "open"); !strings.Contains(stdout, "board: "+address+"\n") {
		t.Errorf("second open stdout = %q, want the live address", stdout)
	}

	// A wrong token is sent, and refused with 401 and no error.
	ctx, cancel := context.WithTimeout(context.Background(), e2eBound)
	defer cancel()
	response, err := websrv.Call(ctx, wrongTokenAddress(t, address), websrv.Request{Method: http.MethodGet, Path: "/messages"})
	if err != nil || response.Status != http.StatusUnauthorized {
		t.Errorf("Call with a wrong token: status %d, error %v, want 401 and nil", response.Status, err)
	}

	if stdout, _, _ := runCLI(t, peer, "prime"); len(boardLines(stdout)) != 1 || !strings.HasPrefix(boardLines(stdout)[0], "board: joined as peer, ") {
		t.Errorf("peer prime board lines = %q, want the joined board", boardLines(stdout))
	}

	// Closed: the open returns, and the peer's next post finds the board gone.
	runBoard(t, host, "close")
	opened.awaitExit(t)
	if stderr := opened.stderr.String(); stderr != "board closed: closed\n" {
		t.Errorf("open stderr = %q, want the closed line", stderr)
	}
	if _, err := os.Stat(hostedRecordPath(host)); !os.IsNotExist(err) {
		t.Errorf("board.json stat error = %v, want it gone", err)
	}
	assertNoJoinRecord(t, host)
	endTestServer(t)
	if _, stderr, exitCode := runCLI(t, peer, "board", "post", "anyone there?"); exitCode != output.ExitNotFound {
		t.Errorf("post after close: exit %d, want %d\nstderr: %s", exitCode, output.ExitNotFound, stderr)
	}
	assertNoJoinRecord(t, peer)
	if stdout, _, _ := runCLI(t, peer, "prime"); len(boardLines(stdout)) != 0 {
		t.Errorf("peer prime board lines after close = %q, want none", boardLines(stdout))
	}
}

// A real server on every address: what open prints joins once <this-host> is replaced, the ssh -L
// target is one the board answers at, and a second open prints the same.
func TestBoard_EndToEnd_ListenOnEveryAddress(t *testing.T) {
	host := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	peer := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	opened := startBoardOpen(t, host, "--as", "lead", "--listen", "0.0.0.0:0")
	bound := awaitLiveBoard(t, host, opened)

	for name, stdout := range map[string]string{"first": opened.stdout.String(), "second": runBoard(t, host, "open")} {
		match := boardAddressPattern.FindStringSubmatch(stdout)
		if match == nil || !strings.HasPrefix(match[1], "http://<this-host>:") {
			t.Fatalf("%s open stdout = %q, want an address line with <this-host> as its host", name, stdout)
		}
		address := strings.Replace(match[1], "<this-host>", "127.0.0.1", 1)
		hostPort, _, err := websrv.ParseAddress(address)
		if err != nil {
			t.Fatalf("%s open: ParseAddress: %v", name, err)
		}
		_, port, err := net.SplitHostPort(hostPort)
		if err != nil {
			t.Fatalf("%s open: SplitHostPort: %v", name, err)
		}
		if want := "ssh -L " + port + ":127.0.0.1:" + port + " <this-host>, then join \"" + address + "\"\n" + keepWaitingLine; !strings.HasSuffix(stdout, want) {
			t.Errorf("%s open stdout = %q, want it to end with %q", name, stdout, want)
		}
		if joined := runBoard(t, peer, "join", address, "--as", "peer"); joined != "joined: peer\nparticipants: lead, peer\n"+keepWaitingLine {
			t.Errorf("join with the address of the %s open: stdout = %q, want the name and both participants", name, joined)
		}
	}

	record, found, err := boardlink.ReadRecord(joinRecordPath(host))
	if err != nil || !found || record.Address != bound {
		t.Errorf("host join record = %+v (found %t, err %v), want the bound address %s", record, found, err, bound)
	}
	runBoard(t, host, "close")
	opened.awaitExit(t)
}

// newStoreAt makes a git repository at root, its parent directories included, and runs capcom
// init in it; root is under outsideGitDir, so two stores may share a base name.
func newStoreAt(t *testing.T, root string) string {
	t.Helper()
	setHermeticGitEnv(t)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if output, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}
	if _, stderr, exitCode := runCLI(t, root, "init"); exitCode != ExitOK {
		t.Fatalf("init exit = %d\nstderr: %s", exitCode, stderr)
	}
	return root
}

func TestBoard_EndToEnd_NameClash(t *testing.T) {
	parent := outsideGitDir(t)
	first := newStoreAt(t, filepath.Join(parent, "a", "proj"))
	second := newStoreAt(t, filepath.Join(parent, "b", "proj"))
	opened := startBoardOpen(t, first)
	address := awaitLiveBoard(t, first, opened)

	// The second repository defaults to the same name and is refused, with a hint naming --as.
	_, stderr, exitCode := runCLI(t, second, "board", "join", address)
	if exitCode != ExitError || !strings.Contains(stderr, "hint: join under another name") || !strings.Contains(stderr, "--as <name>") {
		t.Errorf("clashing join: exit %d, want %d with the --as hint\nstderr: %s", exitCode, ExitError, stderr)
	}
	jsonOut, jsonErr, _ := runCLI(t, second, "board", "join", address, "--json")
	if wantCode := `"code":"` + string(output.CodeConflict) + `"`; !strings.Contains(jsonOut+jsonErr, wantCode) {
		t.Errorf("clashing join --json = %q %q, want %s", jsonOut, jsonErr, wantCode)
	}
	assertNoJoinRecord(t, second)
	runBoard(t, second, "join", address, "--as", "other")

	// Joining again from the first worktree resumes silently and keeps its read position.
	runBoard(t, second, "post", "one")
	assertMessages(t, runBoard(t, first, "read"), boardlink.Message{Seq: 1, From: "other", Text: "one"})
	stdout, stderr, exitCode := runCLI(t, first, "board", "join", address)
	if exitCode != ExitOK || stderr != "" || stdout != "joined: proj\nparticipants: proj, other\n"+keepWaitingLine {
		t.Errorf("rejoin: exit %d stdout %q stderr %q, want 0, the name and both participants, no stderr", exitCode, stdout, stderr)
	}
	runBoard(t, second, "post", "two")
	assertMessages(t, runBoard(t, first, "read"), boardlink.Message{Seq: 2, From: "other", Text: "two"})

	// After leave, a join from the same worktree resumes the name silently.
	runBoard(t, first, "leave")
	stdout, stderr, exitCode = runCLI(t, first, "board", "join", address)
	if exitCode != ExitOK || stderr != "" || !strings.HasPrefix(stdout, "joined: proj\nparticipants: proj, other\n") {
		t.Errorf("join after leave: exit %d stdout %q stderr %q, want 0, the name and both participants, no stderr", exitCode, stdout, stderr)
	}
}

func TestBoard_EndToEnd_QuietBoardRefusesPosts(t *testing.T) {
	host := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	peer := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	previous := serveWeb
	t.Cleanup(func() { serveWeb = previous })
	serveWeb = func(ctx context.Context, config websrv.Config) (websrv.Exit, error) {
		config.Idle = e2eQuietIdle
		return websrv.Serve(ctx, config)
	}

	opened := startBoardOpen(t, host, "--as", "lead")
	opened.awaitExit(t)

	match := boardAddressPattern.FindStringSubmatch(opened.stdout.String())
	if match == nil {
		t.Fatalf("open stdout = %q, want the address line", opened.stdout.String())
	}
	if stderr := opened.stderr.String(); stderr != "board closed: idle\n" {
		t.Errorf("open stderr = %q, want the idle line", stderr)
	}
	if err := boardlink.NewSession(joinRecordPath(peer)).Record(match[1], "peer"); err != nil {
		t.Fatalf("Record: %v", err)
	}
	endTestServer(t)

	_, stderr, exitCode := runCLI(t, peer, "board", "post", "anyone there?")

	if exitCode != output.ExitNotFound {
		t.Errorf("post to the quiet board: exit %d, want %d\nstderr: %s", exitCode, output.ExitNotFound, stderr)
	}
	assertNoJoinRecord(t, peer)
}
