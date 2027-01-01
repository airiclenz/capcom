package websrv

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/proc"
)

// recordPath returns a record path in a fresh directory.
func recordPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "ui-web.json")
}

// assertNoRecord fails the test when a record exists at path.
func assertNoRecord(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("record at %s: Stat error = %v, want it gone", path, err)
	}
	if locks, err := filepath.Glob(path + ".*"); err != nil || len(locks) != 0 {
		t.Errorf("server locks left beside %s: %v, %v", path, locks, err)
	}
}

// writeInstance writes instance as the record at path.
func writeInstance(t *testing.T, path string, instance Instance) {
	t.Helper()
	content, err := json.Marshal(instance)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

// liveInstance is the record of a live server: otherProcess, which the test process table holds.
var liveInstance = Instance{PID: otherProcess.PID, Started: otherProcess.Started, Addr: "127.0.0.1:40000", Token: "live-token"}

func TestServe_InvalidConfig_ErrorNamesField(t *testing.T) {
	valid := Config{RecordPath: "/tmp/r.json", Auth: AuthCookie, Idle: time.Minute}
	handle := func(context.Context, *Request) Response { return Response{Status: 200} }
	cases := []struct {
		name      string
		change    func(*Config)
		wantField string
	}{
		{"no record path", func(c *Config) { c.RecordPath = "" }, "Config.RecordPath"},
		{"listen without a port", func(c *Config) { c.Listen = "127.0.0.1" }, "Config.Listen"},
		{"no auth", func(c *Config) { c.Auth = 0 }, "Config.Auth"},
		{"unknown auth", func(c *Config) { c.Auth = 7 }, "Config.Auth"},
		{"no idle", func(c *Config) { c.Idle = 0 }, "Config.Idle"},
		{"negative idle", func(c *Config) { c.Idle = -time.Second }, "Config.Idle"},
		{"anchor without a PID", func(c *Config) { c.Anchor = &proc.Process{} }, "Config.Anchor.PID"},
		{"route method", func(c *Config) { c.Routes = []Route{{Method: "PUT", Path: "/", Handle: handle}} }, "Config.Routes[0].Method"},
		{"route path", func(c *Config) { c.Routes = []Route{{Method: methodGet, Path: "page", Handle: handle}} }, "Config.Routes[0].Path"},
		{"negative max body", func(c *Config) { c.Routes = []Route{{Method: methodPost, Path: "/", MaxBody: -1, Handle: handle}} }, "Config.Routes[0].MaxBody"},
		{"max body on a GET", func(c *Config) { c.Routes = []Route{{Method: methodGet, Path: "/", MaxBody: 1, Handle: handle}} }, "Config.Routes[0].MaxBody"},
		{"no handler", func(c *Config) { c.Routes = []Route{{Method: methodGet, Path: "/"}} }, "Config.Routes[0].Handle"},
		{"repeated route", func(c *Config) {
			c.Routes = []Route{{Method: methodGet, Path: "/", Handle: handle}, {Method: methodGet, Path: "/", Handle: handle}}
		}, "Config.Routes[1]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := valid
			tc.change(&config)
			d := newTestDeps(newPipeListener(), newFakeClock())
			isListenCalled := false
			d.listen = func(string, string) (net.Listener, error) {
				isListenCalled = true
				return nil, errors.New("listen must not be called")
			}

			_, err := serve(context.Background(), config, d)

			if err == nil || !strings.Contains(err.Error(), tc.wantField) {
				t.Errorf("error = %v, want one naming %s", err, tc.wantField)
			}
			if isListenCalled {
				t.Error("listen was called for an invalid config")
			}
		})
	}
}

func TestServe_Announce_RecordOfThisServer(t *testing.T) {
	path := recordPath(t)
	listener := newPipeListener()
	d := newTestDeps(listener, newFakeClock())
	var listenAddress string
	d.listen = func(_ string, address string) (net.Listener, error) {
		listenAddress = address
		return listener, nil
	}
	announced := make(chan Instance, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan serveResult, 1)
	config := Config{RecordPath: path, Auth: AuthCookie, Idle: time.Minute, Announce: func(i Instance) { announced <- i }}

	go func() {
		exit, err := serve(ctx, config, d)
		done <- serveResult{exit, err}
	}()
	instance := <-announced
	onDisk, isLive, err := live(path, processTable(selfProcess))
	cancel()
	result := <-done

	if !isServerLockName(path, instance.Lock) {
		t.Errorf("announced lock %q, want the name of a lock file beside %s", instance.Lock, path)
	}
	want := Instance{PID: selfProcess.PID, Started: selfProcess.Started, Addr: testHost, Token: testToken, Lock: instance.Lock}
	if instance != want || listenAddress != defaultListen {
		t.Errorf("announced %+v after listening on %q, want %+v on %q", instance, listenAddress, want, defaultListen)
	}
	if err != nil || !isLive || onDisk != want {
		t.Errorf("record while serving = %+v, live %v, error %v; want %+v", onDisk, isLive, err, want)
	}
	if result.err != nil || result.exit != (Exit{Reason: Stopped, Instance: want}) {
		t.Errorf("serve = %+v, %v; want Stopped with the instance", result.exit, result.err)
	}
	assertNoRecord(t, path)
}

func TestServe_LiveRecord_AlreadyLiveWithoutAnnounceOrBind(t *testing.T) {
	path := recordPath(t)
	writeInstance(t, path, liveInstance)
	d := newTestDeps(newPipeListener(), newFakeClock())
	isListenCalled := false
	d.listen = func(string, string) (net.Listener, error) {
		isListenCalled = true
		return nil, errors.New("listen must not be called")
	}
	isAnnounced := false
	config := Config{RecordPath: path, Auth: AuthCookie, Idle: time.Minute, Announce: func(Instance) { isAnnounced = true }}

	exit, err := serve(context.Background(), config, d)

	if err != nil || exit != (Exit{Reason: AlreadyLive, Instance: liveInstance}) {
		t.Errorf("serve = %+v, %v; want AlreadyLive with the live instance", exit, err)
	}
	if isAnnounced || isListenCalled {
		t.Errorf("announced %v, listened %v; want neither", isAnnounced, isListenCalled)
	}
}

func TestServe_RecordClaimedWhileBinding_AlreadyLiveAndListenerClosed(t *testing.T) {
	path := recordPath(t)
	listener := newPipeListener()
	d := newTestDeps(listener, newFakeClock())
	d.listen = func(string, string) (net.Listener, error) {
		writeInstance(t, path, liveInstance) // another server claims the path meanwhile
		return listener, nil
	}
	isAnnounced := false
	config := Config{RecordPath: path, Auth: AuthCookie, Idle: time.Minute, Announce: func(Instance) { isAnnounced = true }}

	exit, err := serve(context.Background(), config, d)

	if err != nil || exit != (Exit{Reason: AlreadyLive, Instance: liveInstance}) {
		t.Errorf("serve = %+v, %v; want AlreadyLive with the live instance", exit, err)
	}
	if isAnnounced || !listener.isClosed() {
		t.Errorf("announced %v, listener closed %v; want not announced and closed", isAnnounced, listener.isClosed())
	}
}

// From inside a sandbox with its own process table the lookup finds no server, live or not.
func TestServe_SecondServerInAnotherProcessTable_AlreadyLive(t *testing.T) {
	first := startServer(t, Config{Auth: AuthBearer})
	d := newTestDeps(newPipeListener(), newFakeClock())
	d.lookup = processTable()

	exit, err := serve(context.Background(), Config{RecordPath: first.config.RecordPath, Auth: AuthBearer, Idle: time.Minute}, d)

	if err != nil || exit != (Exit{Reason: AlreadyLive, Instance: first.instance}) {
		t.Errorf("serve = %+v, %v; want AlreadyLive with the first server", exit, err)
	}
}

func TestServe_RecordDeletedByHand_SecondServerStarts(t *testing.T) {
	first := startServer(t, Config{Auth: AuthBearer})
	if err := os.Remove(first.config.RecordPath); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	second := startServer(t, Config{RecordPath: first.config.RecordPath, Auth: AuthBearer})

	if second.instance.Lock == first.instance.Lock {
		t.Errorf("both servers hold %q, want a lock file each", first.instance.Lock)
	}
}

func TestServe_StaleRecord_SweptAndClaimed(t *testing.T) {
	path := recordPath(t)
	writeInstance(t, path, Instance{PID: 9999, Started: "gone", Addr: "127.0.0.1:1", Token: "stale"})

	s := startServer(t, Config{RecordPath: path, Auth: AuthCookie})

	onDisk, isLive, err := live(path, processTable(selfProcess))
	if err != nil || !isLive || onDisk != s.instance {
		t.Errorf("record = %+v, live %v, error %v; want the new server's", onDisk, isLive, err)
	}
}

func TestServe_OwnProcessMissing_ErrorAndNoRecord(t *testing.T) {
	path := recordPath(t)
	listener := newPipeListener()
	d := newTestDeps(listener, newFakeClock())
	d.lookup = processTable(otherProcess)
	config := Config{RecordPath: path, Auth: AuthCookie, Idle: time.Minute}

	_, err := serve(context.Background(), config, d)

	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("error = %v, want one naming %s", err, path)
	}
	assertNoRecord(t, path)
}

func TestServe_ListenFails_ErrorNamesAddressAndNoRecord(t *testing.T) {
	path := recordPath(t)
	d := newTestDeps(newPipeListener(), newFakeClock())
	d.listen = func(string, string) (net.Listener, error) { return nil, errors.New("address in use") }
	config := Config{RecordPath: path, Listen: "127.0.0.1:7000", Auth: AuthBearer, Idle: time.Minute}

	_, err := serve(context.Background(), config, d)

	if err == nil || !strings.Contains(err.Error(), "127.0.0.1:7000") {
		t.Errorf("error = %v, want one naming 127.0.0.1:7000", err)
	}
	assertNoRecord(t, path)
}

func TestServe_HandlerCancelsCtx_ResponseDeliveredAndRecordGone(t *testing.T) {
	var s *testServer
	s = startServer(t, Config{Auth: AuthBearer, Routes: []Route{
		{Method: methodPost, Path: "/close", Handle: func(ctx context.Context, _ *Request) Response {
			s.cancel()
			<-ctx.Done()
			return Response{Status: 200, Body: []byte("closing")}
		}},
	}})

	got := s.send(request(methodPost, "/close", testHost, "Authorization: Bearer "+testToken))
	result := s.wait()

	if got.status != 200 || got.body != "closing" {
		t.Errorf("reply = %d %q, want 200 \"closing\"", got.status, got.body)
	}
	if result.err != nil || result.exit.Reason != Stopped {
		t.Errorf("serve = %+v, %v; want Stopped", result.exit, result.err)
	}
	assertNoRecord(t, s.config.RecordPath)
}

func TestServe_StopDuringRequestRead_EndsWithoutDrainTimeout(t *testing.T) {
	s := startServer(t, Config{Auth: AuthCookie})
	client := s.listener.dial(t)
	defer client.Close()
	partial := make(chan error, 1)
	go func() {
		_, err := io.WriteString(client, "GET / HTTP/1.1\r\n")
		partial <- err
	}()
	if err := <-partial; err != nil {
		t.Fatalf("writing the partial request: %v", err)
	}

	result := s.stop()

	if result.err != nil || result.exit.Reason != Stopped {
		t.Errorf("serve = %+v, %v; want Stopped", result.exit, result.err)
	}
	assertNoRecord(t, s.config.RecordPath)
}

func TestServe_HandlerIgnoresStop_DrainTimeoutEndsServe(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	s := startServer(t, Config{Auth: AuthBearer, Routes: []Route{
		{Method: methodGet, Path: "/hang", Handle: func(context.Context, *Request) Response {
			close(entered)
			<-release
			return Response{Status: 200}
		}},
	}})
	replied := make(chan testResponse, 1)
	go func() { replied <- s.send(request(methodGet, "/hang", testHost, "Authorization: Bearer "+testToken)) }()
	<-entered

	s.cancel()
	s.clock.fire(t, drainTimeout)
	result := s.wait()

	if result.err != nil || result.exit.Reason != Stopped {
		t.Errorf("serve = %+v, %v; want Stopped", result.exit, result.err)
	}
	assertNoRecord(t, s.config.RecordPath)
	if got := <-replied; got.status != 0 {
		t.Errorf("reply status = %d, want the connection closed without one", got.status)
	}
}
