package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/proc"
	"github.com/airiclenz/capcom/internal/ui"
	"github.com/airiclenz/capcom/internal/uiweb"
	"github.com/airiclenz/capcom/internal/websrv"
	"github.com/airiclenz/capcom/internal/websrv/websrvtest"
)

// fakeWebInstance is the server record the fake serveWeb announces or reports as live.
var fakeWebInstance = websrv.Instance{PID: 4242, Started: "4242-start", Addr: "127.0.0.1:43210", Token: "secret-token"}

// fakeWebURL and fakeWebTunnel are the two stdout lines capcom ui --web prints for fakeWebInstance.
const (
	fakeWebURL    = "web ui: http://127.0.0.1:43210/?t=secret-token"
	fakeWebTunnel = "from another machine: ssh -L 43210:127.0.0.1:43210 <this-host>, then open the same URL"
)

// webLaunch is what one capcom ui --web saw: the server config and the routes' options.
type webLaunch struct {
	config  websrv.Config
	options uiweb.Options
}

// withFakeServeWeb stands a fake in for serveWeb for the rest of the test: it announces
// fakeWebInstance and returns exit with fakeWebInstance as its record, or for AlreadyLive returns
// it without announcing. It also wraps webRoutes to record the options. The returned launch is
// filled when capcom ui --web serves.
func withFakeServeWeb(t *testing.T, reason websrv.Reason) *webLaunch {
	t.Helper()
	launch := &webLaunch{}
	previousServe, previousRoutes := serveWeb, webRoutes
	t.Cleanup(func() { serveWeb, webRoutes = previousServe, previousRoutes })
	webRoutes = func(options uiweb.Options) ([]websrv.Route, error) {
		launch.options = options
		return uiweb.Routes(options)
	}
	serveWeb = func(_ context.Context, config websrv.Config) (websrv.Exit, error) {
		launch.config = config
		if reason != websrv.AlreadyLive {
			config.Announce(fakeWebInstance)
		}
		return websrv.Exit{Reason: reason, Instance: fakeWebInstance}, nil
	}
	return launch
}

func TestUIWeb_Config_CarriesFlagsAnchorAndTarget(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	anchor := holderChain[1]
	cases := []struct {
		name            string
		args            []string
		ancestry        []proc.Process
		wantIdle        time.Duration
		wantAnchor      *proc.Process
		wantAllowWrites bool
		wantTab         ui.Tab
		wantID          string
		wantIsTabGiven  bool
	}{
		{name: "defaults", args: []string{"ui", "--web"}, wantIdle: 30 * time.Minute, wantTab: ui.TabReady},
		{name: "idle", args: []string{"ui", "--web", "--idle", "2h"}, wantIdle: 2 * time.Hour, wantTab: ui.TabReady},
		{name: "anchor", args: []string{"ui", "--web"}, ancestry: holderChain, wantIdle: 30 * time.Minute, wantAnchor: &anchor, wantTab: ui.TabReady},
		{name: "allow writes", args: []string{"ui", "--web", "--allow-writes"}, wantIdle: 30 * time.Minute, wantAllowWrites: true, wantTab: ui.TabReady},
		{name: "tab and id", args: []string{"ui", "--web", "issues", "valid-issue"}, wantIdle: 30 * time.Minute, wantTab: ui.TabIssues, wantID: "valid-issue", wantIsTabGiven: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.ancestry != nil {
				withAncestry(t, testCase.ancestry...)
			}
			launch := withFakeServeWeb(t, websrv.Stopped)

			stdout, stderr, exitCode := runCLI(t, root, testCase.args...)

			if exitCode != ExitOK {
				t.Fatalf("exit = %d, want %d\nstdout: %s\nstderr: %s", exitCode, ExitOK, stdout, stderr)
			}
			config := launch.config
			wantRecord := filepath.Join(root, ".git", "capcom", "ui-web.json")
			if config.RecordPath != wantRecord {
				t.Errorf("RecordPath = %q, want %q", config.RecordPath, wantRecord)
			}
			if config.Auth != websrv.AuthCookie || config.MaxSessions != 4 || config.Listen != "" {
				t.Errorf("Auth, MaxSessions, Listen = %d, %d, %q, want AuthCookie, 4, empty", config.Auth, config.MaxSessions, config.Listen)
			}
			if config.Idle != testCase.wantIdle {
				t.Errorf("Idle = %s, want %s", config.Idle, testCase.wantIdle)
			}
			if !sameProcess(config.Anchor, testCase.wantAnchor) {
				t.Errorf("Anchor = %+v, want %+v", config.Anchor, testCase.wantAnchor)
			}
			options := launch.options
			if options.AllowWrites != testCase.wantAllowWrites {
				t.Errorf("AllowWrites = %t, want %t", options.AllowWrites, testCase.wantAllowWrites)
			}
			if options.Tab != testCase.wantTab || options.ID != testCase.wantID || options.IsTabGiven != testCase.wantIsTabGiven {
				t.Errorf("Tab, ID, IsTabGiven = %v, %q, %t, want %v, %q, %t", options.Tab, options.ID, options.IsTabGiven, testCase.wantTab, testCase.wantID, testCase.wantIsTabGiven)
			}
			if options.Dir != root {
				t.Errorf("Dir = %q, want %q", options.Dir, root)
			}
		})
	}
}

// sameProcess reports whether got and want are both nil or name the same process.
func sameProcess(got, want *proc.Process) bool {
	if got == nil || want == nil {
		return got == want
	}
	return *got == *want
}

func TestUIWeb_MalformedInvocation_ExitsUsage(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		message string
	}{
		{name: "idle under a minute", args: []string{"ui", "--web", "--idle", "59s"}, message: "--idle must be at least 1m, got 59s"},
		{name: "idle zero", args: []string{"ui", "--web", "--idle", "0"}, message: "--idle must be at least 1m, got 0s"},
		{name: "idle not a duration", args: []string{"ui", "--web", "--idle", "x"}, message: "--idle"},
		{name: "idle without web", args: []string{"ui", "--idle", "5m"}, message: "--idle applies only with --web"},
		{name: "allow writes without web", args: []string{"ui", "--allow-writes"}, message: "--allow-writes applies only with --web"},
	}
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			launch := withFakeServeWeb(t, websrv.Stopped)

			stdout, stderr, exitCode := runCLI(t, root, testCase.args...)

			if exitCode != ExitUsage {
				t.Fatalf("%v: exit = %d, want %d\nstdout: %s\nstderr: %s", testCase.args, exitCode, ExitUsage, stdout, stderr)
			}
			if !strings.Contains(stdout+stderr, testCase.message) {
				t.Errorf("%v: output = %q, want it to contain %q", testCase.args, stdout+stderr, testCase.message)
			}
			if launch.config.RecordPath != "" {
				t.Errorf("%v: serveWeb was called", testCase.args)
			}
		})
	}
}

func TestUIWeb_Exit_PrintsURLThenOneStderrLine(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		reason     websrv.Reason
		wantStderr string
	}{
		{name: "idle default", args: []string{"ui", "--web"}, reason: websrv.Idle, wantStderr: "web ui: stopped: no browser for 30m\n"},
		{name: "idle given", args: []string{"ui", "--web", "--idle", "1h30m"}, reason: websrv.Idle, wantStderr: "web ui: stopped: no browser for 1h30m\n"},
		{name: "anchor gone", args: []string{"ui", "--web"}, reason: websrv.AnchorGone, wantStderr: "web ui: stopped: the process that started it is gone\n"},
		{name: "stopped", args: []string{"ui", "--web"}, reason: websrv.Stopped, wantStderr: "web ui: stopped\n"},
	}
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			withFakeServeWeb(t, testCase.reason)

			stdout, stderr, exitCode := runCLI(t, root, testCase.args...)

			if exitCode != ExitOK {
				t.Fatalf("exit = %d, want %d\nstderr: %s", exitCode, ExitOK, stderr)
			}
			if want := fakeWebURL + "\n" + fakeWebTunnel + "\n"; stdout != want {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}
			if stderr != testCase.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr, testCase.wantStderr)
			}
		})
	}
}

func TestUIWeb_AlreadyLive_PrintsTheLiveURLAndWarnsOfSettings(t *testing.T) {
	warningLine := "warning: a web ui is already running: its settings stand\n"
	cases := []struct {
		name       string
		args       []string
		wantStdout string
	}{
		{name: "no settings", args: []string{"ui", "--web"}, wantStdout: fakeWebURL + "\n" + fakeWebTunnel + "\n"},
		{name: "idle", args: []string{"ui", "--web", "--idle", "1h"}, wantStdout: warningLine + fakeWebURL + "\n" + fakeWebTunnel + "\n"},
		{name: "allow writes", args: []string{"ui", "--web", "--allow-writes"}, wantStdout: warningLine + fakeWebURL + "\n" + fakeWebTunnel + "\n"},
	}
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			withFakeServeWeb(t, websrv.AlreadyLive)

			stdout, stderr, exitCode := runCLI(t, root, testCase.args...)

			if exitCode != ExitOK {
				t.Fatalf("exit = %d, want %d\nstderr: %s", exitCode, ExitOK, stderr)
			}
			if stdout != testCase.wantStdout {
				t.Errorf("stdout = %q, want %q", stdout, testCase.wantStdout)
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
		})
	}
}

func TestUIWeb_JSON_PrintsOneEnvelope(t *testing.T) {
	cases := []struct {
		name       string
		reason     websrv.Reason
		wantReused bool
	}{
		{name: "own server", reason: websrv.Stopped, wantReused: false},
		{name: "already live", reason: websrv.AlreadyLive, wantReused: true},
	}
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			withFakeServeWeb(t, testCase.reason)

			stdout, stderr, exitCode := runCLI(t, root, "ui", "--web", "--json")

			if exitCode != ExitOK {
				t.Fatalf("exit = %d, want %d\nstderr: %s", exitCode, ExitOK, stderr)
			}
			envelope := decodeEnvelope(t, stdout)
			if envelope["kind"] != "ui-web" {
				t.Errorf("kind = %v, want ui-web", envelope["kind"])
			}
			data, isObject := envelope["data"].(map[string]any)
			if !isObject || len(data) != 4 {
				t.Fatalf("data = %v, want four members", envelope["data"])
			}
			if data["url"] != fakeWebInstance.URL() || data["port"] != float64(43210) || data["pid"] != float64(4242) || data["reused"] != testCase.wantReused {
				t.Errorf("data = %v, want url %s, port 43210, pid 4242, reused %t", data, fakeWebInstance.URL(), testCase.wantReused)
			}
		})
	}
}

func TestUIWeb_RealServe_ServesSessionsAndOneServerPerWorktree(t *testing.T) {
	root := newIssueStore(t, map[string]string{"valid-issue.md": validIssue})
	for _, name := range userConfigEnvironment {
		t.Setenv(name, t.TempDir())
	}
	recordPath := filepath.Join(root, ".git", "capcom", "ui-web.json")
	stale := `{"pid":` + strconv.Itoa(os.Getpid()) + `,"started":"not-this-process","addr":"127.0.0.1:1","token":"stale"}`
	if err := os.MkdirAll(filepath.Dir(recordPath), 0o755); err != nil {
		t.Fatalf("MkdirAll %s: %v", filepath.Dir(recordPath), err)
	}
	if err := os.WriteFile(recordPath, []byte(stale), 0o600); err != nil {
		t.Fatalf("WriteFile %s: %v", recordPath, err)
	}
	announced, stopServe := withRealServeWeb(t)
	t.Chdir(root)
	setHermeticGitEnv(t)

	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- Run([]string{"ui", "--web"}, strings.NewReader(""), &stdout, &stderr) }()
	var instance websrv.Instance
	select {
	case instance = <-announced:
	case exitCode := <-done:
		t.Fatalf("capcom ui --web exited %d before announcing\nstderr: %s", exitCode, stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatal("capcom ui --web did not announce within 10s")
	}

	if instance.Token == "stale" {
		t.Errorf("the stale record was kept: %+v", instance)
	}
	assertTabLabels(t, instance.URL())
	secondOut, secondErr, secondExit := runCLI(t, "", "ui", "--web")
	if secondExit != ExitOK || !strings.HasPrefix(secondOut, "web ui: "+instance.URL()+"\n") {
		t.Errorf("second launch: exit %d, stdout %q, want exit 0 and the live URL\nstderr: %s", secondExit, secondOut, secondErr)
	}

	stopServe()
	select {
	case exitCode := <-done:
		if exitCode != ExitOK || stderr.String() != "web ui: stopped\n" {
			t.Errorf("exit %d, stderr %q, want 0 and \"web ui: stopped\\n\"", exitCode, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("capcom ui --web did not stop within 10s")
	}
	if !strings.HasPrefix(stdout.String(), "web ui: "+instance.URL()+"\n") {
		t.Errorf("stdout = %q, want it to start with the URL line", stdout.String())
	}
}

// withRealServeWeb wraps serveWeb for the rest of the test so the real websrv.Serve runs under a
// ctx the returned stop ends, and returns a channel that receives each server's announced record.
func withRealServeWeb(t *testing.T) (<-chan websrv.Instance, context.CancelFunc) {
	t.Helper()
	testCtx, stopAll := context.WithCancel(context.Background())
	announced := make(chan websrv.Instance, 1)
	previous := serveWeb
	t.Cleanup(func() {
		stopAll()
		serveWeb = previous
	})
	serveWeb = func(parent context.Context, config websrv.Config) (websrv.Exit, error) {
		ctx, stop := context.WithCancel(parent)
		defer stop()
		defer context.AfterFunc(testCtx, stop)()
		announce := config.Announce
		config.Announce = func(instance websrv.Instance) {
			announce(instance)
			announced <- instance
		}
		return websrv.Serve(ctx, config)
	}
	return announced, stopAll
}

// assertTabLabels opens a browser session at tokenURL, sends a terminal size and fails t unless
// the screen it draws holds the four tab labels within 10 seconds.
func assertTabLabels(t *testing.T, tokenURL string) {
	t.Helper()
	client, err := websrvtest.Dial(tokenURL, "/ws")
	if err != nil {
		t.Fatalf("Dial %s: %v", tokenURL, err)
	}
	defer func() {
		if err := client.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()
	if err := client.Write([]byte(`{"cols":100,"rows":30}`), true); err != nil {
		t.Fatalf("Write size: %v", err)
	}
	var screen strings.Builder
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		payload, isText, err := client.Read()
		if err != nil {
			t.Fatalf("Read: %v\nscreen so far: %q", err, screen.String())
		}
		if !isText {
			screen.Write(payload)
		}
		if hasAll(screen.String(), "Issues", "Ready", "Knowledge", "Closed") {
			return
		}
	}
	t.Fatalf("no four tab labels within 10s; screen: %q", screen.String())
}

// hasAll reports whether text holds every one of words.
func hasAll(text string, words ...string) bool {
	for _, word := range words {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}
