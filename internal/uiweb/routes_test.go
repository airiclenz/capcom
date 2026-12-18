package uiweb

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/websrv"
	"github.com/airiclenz/capcom/internal/websrv/websrvtest"
)

func TestRoutes_StaticRoutesAndOneSessionRoute(t *testing.T) {
	routes, err := Routes(Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatalf("Routes: %v", err)
	}

	static := map[string]bool{}
	sessions := 0
	for _, route := range routes {
		if route.Session == nil {
			static[route.Path] = true
			continue
		}
		sessions++
		if route.Method != "GET" || route.Path != "/ws" || route.Handle != nil {
			t.Errorf("session route = %s %s, handler set %t; want GET /ws with no handler", route.Method, route.Path, route.Handle != nil)
		}
	}
	if sessions != 1 {
		t.Errorf("Routes returned %d session routes, want 1", sessions)
	}
	for _, want := range expectedRoutes {
		if !static[want.path] {
			t.Errorf("Routes has no static route %s", want.path)
		}
	}
	if len(static) != len(expectedRoutes) {
		t.Errorf("Routes returned %d static routes, want %d", len(static), len(expectedRoutes))
	}
}

func TestRecordPath_IsUIWebJSONInTheGitDirectory(t *testing.T) {
	s := newTestStore(t, nil)

	want := filepath.Join(s.GitDir, "capcom", "ui-web.json")
	if got := RecordPath(s); got != want {
		t.Errorf("RecordPath = %q, want %q", got, want)
	}
}

func TestRoutes_ServedSession_DrawsAndQuitsWith1000(t *testing.T) {
	s := newTestStore(t, nil)
	routes, err := Routes(testOptions(s))
	if err != nil {
		t.Fatalf("Routes: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	announced := make(chan websrv.Instance, 1)
	served := make(chan error, 1)
	go func() {
		_, err := websrv.Serve(ctx, websrv.Config{
			RecordPath:  RecordPath(s),
			Auth:        websrv.AuthCookie,
			Idle:        time.Minute,
			MaxSessions: 4,
			Routes:      routes,
			Announce:    func(instance websrv.Instance) { announced <- instance },
		})
		served <- err
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-served:
			if err != nil {
				t.Errorf("Serve: %v", err)
			}
		case <-time.After(sessionTimeout):
			t.Errorf("Serve did not return within %v of the test's end", sessionTimeout)
		}
	})
	var instance websrv.Instance
	select {
	case instance = <-announced:
	case err := <-served:
		t.Fatalf("Serve ended before announcing: %v", err)
	case <-time.After(sessionTimeout):
		t.Fatalf("Serve did not announce within %v", sessionTimeout)
	}

	client, err := websrvtest.Dial(instance.URL(), "/ws")
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	if err := client.Write([]byte(`{"cols":100,"rows":30}`), true); err != nil {
		t.Fatalf("send the size: %v", err)
	}
	var screen strings.Builder
	for !hasTabLabels(screen.String()) {
		payload, _, err := client.Read()
		if err != nil {
			t.Fatalf("read before the four tab labels: %v; screen = %q", err, screen.String())
		}
		screen.Write(payload)
	}
	if err := client.Write([]byte("q"), false); err != nil {
		t.Fatalf("send q: %v", err)
	}
	for {
		_, _, err := client.Read()
		if err == nil {
			continue
		}
		var closed *websrvtest.CloseError
		if !errors.As(err, &closed) || closed.Code != closeNormal {
			t.Fatalf("read after q: %v; want a close with %d", err, closeNormal)
		}
		break
	}
}
