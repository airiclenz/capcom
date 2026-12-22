package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/board"
	"github.com/airiclenz/capcom/internal/boardlink"
	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/proc"
	"github.com/airiclenz/capcom/internal/websrv"
)

// The stdout lines capcom board open prints for fakeWebInstance.
const (
	fakeBoardAddress = "board: http://127.0.0.1:43210/?t=secret-token"
	fakeBoardJoin    = "join: capcom board join \"http://127.0.0.1:43210/?t=secret-token\""
)

// fakeBoardOutput is capcom board open's whole stdout for fakeWebInstance.
const fakeBoardOutput = fakeBoardAddress + "\n" + fakeBoardJoin + "\n" + fakeWebTunnel + "\n" + keepWaitingLine

// boardLaunch is what one capcom board open saw: the server config, and the join record as it
// stood once Announce returned.
type boardLaunch struct {
	config         websrv.Config
	recordAtReturn boardlink.Record
	isRecordFound  bool
}

// withFakeServeBoard stands a fake in for serveWeb for the rest of the test: it announces
// instance, reads the join record at recordPath, and returns an exit for reason with instance as
// its record; for AlreadyLive it returns without announcing.
func withFakeServeBoard(t *testing.T, recordPath string, instance websrv.Instance, reason websrv.Reason) *boardLaunch {
	t.Helper()
	launch := &boardLaunch{}
	previous := serveWeb
	t.Cleanup(func() { serveWeb = previous })
	serveWeb = func(_ context.Context, config websrv.Config) (websrv.Exit, error) {
		launch.config = config
		if reason != websrv.AlreadyLive {
			config.Announce(instance)
			record, found, err := boardlink.ReadRecord(recordPath)
			if err != nil {
				t.Errorf("ReadRecord at Announce: %v", err)
			}
			launch.recordAtReturn, launch.isRecordFound = record, found
		}
		return websrv.Exit{Reason: reason, Instance: instance}, nil
	}
	return launch
}

// endTestServer makes the process that serves the test boards read as gone for the rest of the
// test: it is the test process itself, which outlives them, where a real board ends with its own.
func endTestServer(t *testing.T) {
	t.Helper()
	t.Cleanup(boardlink.SwapProcessHasEnded(func(proc.Process) bool { return true }))
}

// joinRecordPath is the join record of the worktree at root.
func joinRecordPath(root string) string {
	return filepath.Join(root, ".git", "capcom", "board-join.json")
}

// assertNoJoinRecord fails t when the worktree at root keeps a join record.
func assertNoJoinRecord(t *testing.T, root string) {
	t.Helper()
	if _, err := os.Stat(joinRecordPath(root)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("join record %s: stat error %v, want it gone", joinRecordPath(root), err)
	}
}

func TestBoardOpen_Config_CarriesBearerRecordAnchorAndFlags(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	withAncestry(t, holderChain...)
	anchor := holderChain[1]
	launch := withFakeServeBoard(t, joinRecordPath(root), fakeWebInstance, websrv.Stopped)

	stdout, stderr, exitCode := runCLI(t, root, "board", "open", "--listen", "127.0.0.1:7700", "--idle", "4h")

	if exitCode != ExitOK {
		t.Fatalf("exit = %d, want %d\nstdout: %s\nstderr: %s", exitCode, ExitOK, stdout, stderr)
	}
	config := launch.config
	wantRecord := filepath.Join(root, ".git", "capcom", "board.json")
	if config.RecordPath != wantRecord {
		t.Errorf("RecordPath = %q, want %q", config.RecordPath, wantRecord)
	}
	if config.Auth != websrv.AuthBearer || config.MaxSessions != 0 || config.Listen != "127.0.0.1:7700" {
		t.Errorf("Auth, MaxSessions, Listen = %d, %d, %q, want AuthBearer, 0, 127.0.0.1:7700", config.Auth, config.MaxSessions, config.Listen)
	}
	if config.Idle != 4*time.Hour {
		t.Errorf("Idle = %s, want 4h", config.Idle)
	}
	if !sameProcess(config.Anchor, &anchor) {
		t.Errorf("Anchor = %+v, want %+v", config.Anchor, anchor)
	}
	if len(config.Routes) == 0 {
		t.Error("Routes is empty, want the board's routes")
	}
}

func TestBoardOpen_DefaultIdle_IsTwoHours(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	launch := withFakeServeBoard(t, joinRecordPath(root), fakeWebInstance, websrv.Stopped)

	_, stderr, exitCode := runCLI(t, root, "board", "open")

	if exitCode != ExitOK || launch.config.Idle != 2*time.Hour {
		t.Errorf("exit %d, Idle %s, want 0 and 2h\nstderr: %s", exitCode, launch.config.Idle, stderr)
	}
}

func TestBoardOpen_Exit_PrintsAddressThenOneStderrLineAndRemovesTheRecord(t *testing.T) {
	cases := []struct {
		reason     websrv.Reason
		wantStderr string
	}{
		{reason: websrv.Stopped, wantStderr: "board closed: closed\n"},
		{reason: websrv.Idle, wantStderr: "board closed: idle\n"},
		{reason: websrv.AnchorGone, wantStderr: "board closed: anchor gone\n"},
	}
	for _, testCase := range cases {
		t.Run(testCase.wantStderr, func(t *testing.T) {
			root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
			launch := withFakeServeBoard(t, joinRecordPath(root), fakeWebInstance, testCase.reason)

			stdout, stderr, exitCode := runCLI(t, root, "board", "open", "--as", "lead")

			if exitCode != ExitOK || stdout != fakeBoardOutput || stderr != testCase.wantStderr {
				t.Errorf("exit %d, stdout %q, stderr %q, want 0, %q, %q", exitCode, stdout, stderr, fakeBoardOutput, testCase.wantStderr)
			}
			record := launch.recordAtReturn
			if !launch.isRecordFound || record.Address != fakeWebInstance.URL() || record.Name != "lead" {
				t.Errorf("join record at Announce = %+v (found %t), want the board's address and name lead", record, launch.isRecordFound)
			}
			assertNoJoinRecord(t, root)
		})
	}
}

func TestBoardOpen_DefaultName_IsTheWorktreeBaseName(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	launch := withFakeServeBoard(t, joinRecordPath(root), fakeWebInstance, websrv.Stopped)

	stdout, stderr, exitCode := runCLI(t, root, "board", "open", "--json")

	if exitCode != ExitOK {
		t.Fatalf("exit = %d, want 0\nstdout: %s\nstderr: %s", exitCode, stdout, stderr)
	}
	if launch.recordAtReturn.Name != filepath.Base(root) {
		t.Errorf("record name = %q, want %q", launch.recordAtReturn.Name, filepath.Base(root))
	}
}

func TestBoardOpen_Listen_WarnsOfPlainHTTP(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	withFakeServeBoard(t, joinRecordPath(root), fakeWebInstance, websrv.Stopped)

	stdout, stderr, exitCode := runCLI(t, root, "board", "open", "--listen", "127.0.0.1:43210")

	want := "warning: --listen 127.0.0.1:43210: plain HTTP; the token and every message travel in clear\n" + fakeBoardOutput
	if exitCode != ExitOK || stdout != want {
		t.Errorf("exit %d, stdout %q, want 0 and %q\nstderr: %s", exitCode, stdout, want, stderr)
	}
}

// boardInstanceAt is fakeWebInstance listening on address.
func boardInstanceAt(address string) websrv.Instance {
	instance := fakeWebInstance
	instance.Addr = address
	return instance
}

// keepWaitingLine is the last line of capcom board open and join.
const keepWaitingLine = "next, for the agent that ran this: keep listening until the board closes or the user stops you. Run this, and run it again each time it ends (in the background without --timeout, if its end wakes you): capcom board wait --timeout 110s\n"

// anyHostWarning is the warning capcom board open gives for a board that listens on every address.
const anyHostWarning = "the board listens on every address; use this machine's name or address as the host " +
	"from another machine, 127.0.0.1 on this one"

// The addresses are the ones a listener reports. A second open has only the live board's record to
// go by and prints the same.
func TestBoardOpen_BoundAddress_PrintsAUsableHostAndTunnel(t *testing.T) {
	const anyHostOutput = "warning: " + anyHostWarning + "\n" +
		"board: http://<this-host>:7700/?t=secret-token\n" +
		"join: capcom board join \"http://<this-host>:7700/?t=secret-token\"\n" +
		"from another machine: ssh -L 7700:127.0.0.1:7700 <this-host>, then join \"http://127.0.0.1:7700/?t=secret-token\"\n"
	cases := []struct {
		name  string
		bound string
		want  string
	}{
		{name: "every IPv6 and IPv4 address", bound: "[::]:7700", want: anyHostOutput},
		{name: "every IPv4 address", bound: "0.0.0.0:7700", want: anyHostOutput},
		{name: "no host", bound: ":7700", want: anyHostOutput},
		{
			name:  "one IPv4 address",
			bound: "192.168.1.5:7700",
			want: "board: http://192.168.1.5:7700/?t=secret-token\n" +
				"join: capcom board join \"http://192.168.1.5:7700/?t=secret-token\"\n" +
				"from another machine: ssh -L 7700:192.168.1.5:7700 <this-host>, then join \"http://127.0.0.1:7700/?t=secret-token\"\n",
		},
		{
			name:  "one IPv6 address",
			bound: "[fd00::5]:7700",
			want: "board: http://[fd00::5]:7700/?t=secret-token\n" +
				"join: capcom board join \"http://[fd00::5]:7700/?t=secret-token\"\n" +
				"from another machine: ssh -L 7700:[fd00::5]:7700 <this-host>, then join \"http://127.0.0.1:7700/?t=secret-token\"\n",
		},
		{
			name:  "another IPv4 loopback address",
			bound: "127.0.0.2:7700",
			want: "board: http://127.0.0.2:7700/?t=secret-token\n" +
				"join: capcom board join \"http://127.0.0.2:7700/?t=secret-token\"\n" +
				"from another machine: ssh -L 7700:127.0.0.2:7700 <this-host>, then join \"http://127.0.0.1:7700/?t=secret-token\"\n",
		},
		{
			name:  "IPv6 loopback",
			bound: "[::1]:7700",
			want: "board: http://[::1]:7700/?t=secret-token\n" +
				"join: capcom board join \"http://[::1]:7700/?t=secret-token\"\n" +
				"from another machine: ssh -L 7700:[::1]:7700 <this-host>, then open the same URL\n",
		},
	}
	for _, testCase := range cases {
		for _, reason := range []websrv.Reason{websrv.Stopped, websrv.AlreadyLive} {
			t.Run(fmt.Sprintf("%s, already live %t", testCase.name, reason == websrv.AlreadyLive), func(t *testing.T) {
				root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
				instance := boardInstanceAt(testCase.bound)
				launch := withFakeServeBoard(t, joinRecordPath(root), instance, reason)

				stdout, stderr, exitCode := runCLI(t, root, "board", "open")

				want := testCase.want + keepWaitingLine
				if exitCode != ExitOK || stdout != want {
					t.Errorf("exit %d, stdout %q, want 0 and %q\nstderr: %s", exitCode, stdout, want, stderr)
				}
				if reason != websrv.AlreadyLive && launch.recordAtReturn.Address != instance.URL() {
					t.Errorf("join record address = %q, want the bound %q", launch.recordAtReturn.Address, instance.URL())
				}
			})
		}
	}
}

func TestBoardOpen_JSON_KeepsTheBoundAddressAndWarnsOfItsHost(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	instance := boardInstanceAt("[::]:7700")
	withFakeServeBoard(t, joinRecordPath(root), instance, websrv.Stopped)

	stdout, stderr, exitCode := runCLI(t, root, "board", "open", "--listen", "0.0.0.0:7700", "--json")

	if exitCode != ExitOK {
		t.Fatalf("exit = %d, want 0\nstdout: %s\nstderr: %s", exitCode, stdout, stderr)
	}
	var envelope struct {
		Data     boardData `json:"data"`
		Warnings []string  `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("decode %q: %v", stdout, err)
	}
	if envelope.Data.Address != instance.URL() {
		t.Errorf("address = %q, want the bound %q", envelope.Data.Address, instance.URL())
	}
	wantWarnings := []string{"--listen 0.0.0.0:7700: plain HTTP; the token and every message travel in clear", anyHostWarning}
	if !slices.Equal(envelope.Warnings, wantWarnings) {
		t.Errorf("warnings = %q, want %q", envelope.Warnings, wantWarnings)
	}
}

func TestBoardOpen_MalformedInvocation_ExitsUsage(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	cases := []struct {
		args     []string
		wantText string
	}{
		{args: []string{"board", "open", "--idle", "30s"}, wantText: "--idle must be at least 1m, got 30s"},
		{args: []string{"board", "open", "--listen", "7700"}, wantText: "--listen"},
		{args: []string{"board", "open", "--as", "bad name"}, wantText: "--as"},
		{args: []string{"board", "open", "extra"}, wantText: "unknown command"},
	}
	for _, testCase := range cases {
		t.Run(strings.Join(testCase.args, " "), func(t *testing.T) {
			launch := withFakeServeBoard(t, joinRecordPath(root), fakeWebInstance, websrv.Stopped)

			_, stderr, exitCode := runCLI(t, root, testCase.args...)

			if exitCode != output.ExitUsage || !strings.Contains(stderr, testCase.wantText) {
				t.Errorf("exit %d, stderr %q, want %d and %q", exitCode, stderr, output.ExitUsage, testCase.wantText)
			}
			if launch.config.RecordPath != "" {
				t.Error("serveWeb was called")
			}
		})
	}
}

func TestBoardOpen_AlreadyLive_PrintsTheLiveAddressAndWritesNoRecord(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	withFakeServeBoard(t, joinRecordPath(root), fakeWebInstance, websrv.AlreadyLive)

	stdout, stderr, exitCode := runCLI(t, root, "board", "open")

	if exitCode != ExitOK || stdout != fakeBoardOutput || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q, want 0, %q and no stderr", exitCode, stdout, stderr, fakeBoardOutput)
	}
	assertNoJoinRecord(t, root)
}

// A second open applies none of its settings, so it says so.
func TestBoardOpen_AlreadyLiveGivenASetting_WarnsThatTheSettingsStand(t *testing.T) {
	const want = "warning: a board is already running: its settings stand\n" + fakeBoardOutput
	for _, args := range [][]string{{"--as", "lead"}, {"--idle", "5h"}, {"--listen", "0.0.0.0:7700"}} {
		t.Run(args[0], func(t *testing.T) {
			root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
			withFakeServeBoard(t, joinRecordPath(root), fakeWebInstance, websrv.AlreadyLive)

			stdout, stderr, exitCode := runCLI(t, root, append([]string{"board", "open"}, args...)...)

			if exitCode != ExitOK || stdout != want {
				t.Errorf("exit %d, stdout %q, want 0 and %q\nstderr: %s", exitCode, stdout, want, stderr)
			}
		})
	}
}

func TestBoardOpen_JSON_PrintsOneEnvelopeAndTheExitLineOnStderr(t *testing.T) {
	cases := []struct {
		reason     websrv.Reason
		wantState  string
		wantStderr string
	}{
		{reason: websrv.Stopped, wantState: "hosting", wantStderr: "board closed: closed\n"},
		{reason: websrv.AlreadyLive, wantState: "live", wantStderr: ""},
	}
	for _, testCase := range cases {
		t.Run(testCase.wantState, func(t *testing.T) {
			root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
			withFakeServeBoard(t, joinRecordPath(root), fakeWebInstance, testCase.reason)

			stdout, stderr, exitCode := runCLI(t, root, "board", "open", "--as", "lead", "--json")

			if exitCode != ExitOK || stderr != testCase.wantStderr {
				t.Fatalf("exit %d, stderr %q, want 0 and %q", exitCode, stderr, testCase.wantStderr)
			}
			var envelope struct {
				Kind string    `json:"kind"`
				Data boardData `json:"data"`
			}
			decoder := json.NewDecoder(strings.NewReader(stdout))
			if err := decoder.Decode(&envelope); err != nil {
				t.Fatalf("decode %q: %v", stdout, err)
			}
			if decoder.More() {
				t.Errorf("stdout = %q, want one envelope", stdout)
			}
			want := boardData{State: testCase.wantState, Address: fakeWebInstance.URL(), PID: fakeWebInstance.PID}
			if testCase.reason != websrv.AlreadyLive {
				want.Name = "lead"
			}
			if envelope.Kind != kindBoard || envelope.Data != want {
				t.Errorf("envelope = %s %+v, want board %+v", envelope.Kind, envelope.Data, want)
			}
		})
	}
}

func TestBoard_Group_PrintsHelpAndSuggestsASubcommand(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})

	stdout, stderr, exitCode := runCLI(t, root, "board")
	if exitCode != ExitOK || !strings.Contains(stdout, "Available Commands:") || !strings.Contains(stdout, "open") {
		t.Errorf("capcom board: exit %d, stdout %q, want 0 and the group's help\nstderr: %s", exitCode, stdout, stderr)
	}

	_, stderr, exitCode = runCLI(t, root, "board", "opne")
	if exitCode != output.ExitUsage || !strings.Contains(stderr, "board open") {
		t.Errorf("capcom board opne: exit %d, stderr %q, want %d and a suggestion of board open", exitCode, stderr, output.ExitUsage)
	}
}

func TestBoardOpen_RealServe_CancelledCtxExitsStoppedAndRemovesTheRecord(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	announced, stopServe := withRealServeWeb(t)
	t.Chdir(root)
	setHermeticGitEnv(t)

	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- Run([]string{"board", "open", "--as", "lead", "--json"}, strings.NewReader(""), &stdout, &stderr)
	}()
	var instance websrv.Instance
	select {
	case instance = <-announced:
	case exitCode := <-done:
		t.Fatalf("capcom board open exited %d before announcing\nstderr: %s", exitCode, stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatal("capcom board open did not announce within 10s")
	}
	record, found, err := boardlink.ReadRecord(joinRecordPath(root))
	if err != nil || !found || record.Address != instance.URL() || record.Name != "lead" {
		t.Errorf("join record = %+v (found %t, err %v), want the board's address and name lead", record, found, err)
	}

	stopServe()
	select {
	case exitCode := <-done:
		if exitCode != ExitOK || stderr.String() != "board closed: closed\n" {
			t.Errorf("exit %d, stderr %q, want 0 and \"board closed: closed\\n\"", exitCode, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("capcom board open did not stop within 10s")
	}
	if lines := strings.Count(stdout.String(), "\n"); lines != 1 || !strings.Contains(stdout.String(), `"kind":"board"`) {
		t.Errorf("stdout = %q, want one board envelope", stdout.String())
	}
	assertNoJoinRecord(t, root)
}

// startTestBoard serves a board with the real websrv.Serve on 127.0.0.1:0 in a goroutine and returns
// its record and a channel that receives Serve's exit. Cleanup stops the board and waits for Serve to
// return: Serve still reads its record then, which fails on Windows while the temp dir is removed.
func startTestBoard(t *testing.T) (websrv.Instance, <-chan websrv.Exit) {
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

func TestBoardClose_ClosesTheBoardThenFailsNotFound(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	instance, exits := startTestBoard(t)
	if err := boardlink.NewSession(joinRecordPath(root)).Record(instance.URL(), "peer"); err != nil {
		t.Fatalf("Record: %v", err)
	}

	stdout, stderr, exitCode := runCLI(t, root, "board", "close")

	if want := "board closed: " + instance.Addr + "\n"; exitCode != ExitOK || stdout != want {
		t.Errorf("exit %d, stdout %q, want 0 and %q\nstderr: %s", exitCode, stdout, want, stderr)
	}
	select {
	case exit := <-exits:
		if exit.Reason != websrv.Stopped {
			t.Errorf("Serve reason = %d, want Stopped", exit.Reason)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return within 10s of close")
	}
	assertNoJoinRecord(t, root)

	_, stderr, exitCode = runCLI(t, root, "board", "close")

	if exitCode != output.ExitNotFound || !strings.Contains(stderr, "capcom board join <address>") {
		t.Errorf("second close: exit %d, stderr %q, want %d and the join hint", exitCode, stderr, output.ExitNotFound)
	}
	if strings.Contains(stderr, instance.Token) {
		t.Errorf("stderr %q names the token", stderr)
	}
}

func TestBoardClose_GoneBoard_FailsNotFoundAndRemovesTheRecord(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	instance, _ := startTestBoard(t)
	if err := boardlink.NewSession(joinRecordPath(root)).Record(instance.URL(), "peer"); err != nil {
		t.Fatalf("Record: %v", err)
	}
	if _, _, exitCode := runCLI(t, root, "board", "close"); exitCode != ExitOK {
		t.Fatalf("first close exit = %d, want 0", exitCode)
	}
	if err := boardlink.NewSession(joinRecordPath(root)).Record(instance.URL(), "peer"); err != nil {
		t.Fatalf("Record: %v", err)
	}
	endTestServer(t)

	_, stderr, exitCode := runCLI(t, root, "board", "close", "--json")

	if exitCode != output.ExitNotFound {
		t.Errorf("exit = %d, want %d\nstderr: %s", exitCode, output.ExitNotFound, stderr)
	}
	assertNoJoinRecord(t, root)
}

func TestBoardFailure_TypesEachBoardError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want output.Code
	}{
		{name: "not joined", err: boardlink.ErrNotJoined, want: output.CodeNotFound},
		{name: "gone", err: boardlink.ErrGone, want: output.CodeNotFound},
		{name: "unreachable", err: boardlink.ErrUnreachable, want: output.CodeNotFound},
		{name: "token", err: boardlink.ErrToken, want: output.CodeInvalid},
		{name: "full", err: &boardlink.RefusalError{Code: boardlink.CodeFull}, want: output.CodeConflict},
		{name: "participants", err: &boardlink.RefusalError{Code: boardlink.CodeParticipants}, want: output.CodeConflict},
		{name: "name taken", err: &boardlink.RefusalError{Code: boardlink.CodeNameTaken}, want: output.CodeConflict},
		{name: "too large", err: &boardlink.RefusalError{Code: boardlink.CodeTooLarge}, want: output.CodeInvalid},
		{name: "invalid", err: &boardlink.RefusalError{Code: boardlink.CodeInvalid}, want: output.CodeInvalid},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := output.AsError(boardFailure(testCase.err))

			if got.Code != testCase.want {
				t.Errorf("code = %s, want %s", got.Code, testCase.want)
			}
		})
	}
}
