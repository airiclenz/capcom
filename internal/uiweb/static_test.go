package uiweb

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/websrv"
)

// pinnedContentSecurityPolicy is the page's policy. It sets script-src and connect-src only:
// xterm.js 6.0.0 creates <style> elements and calls insertRule, so a style-src 'self' (or a
// default-src that covers styles) blanks the terminal.
const pinnedContentSecurityPolicy = "script-src 'self'; connect-src 'self'"

// servedRoute is what one static route is expected to answer.
type servedRoute struct {
	path        string
	file        string
	contentType string
	isGzip      bool
}

// expectedRoutes are every static route, with the embedded file each serves.
var expectedRoutes = []servedRoute{
	{"/", "index.html", "text/html; charset=utf-8", false},
	{"/assets/app.js", "app.js", "text/javascript; charset=utf-8", false},
	{"/assets/xterm.js", "assets/xterm.js.gz", "text/javascript; charset=utf-8", true},
	{"/assets/addon-fit.js", "assets/addon-fit.js.gz", "text/javascript; charset=utf-8", true},
	{"/assets/xterm.css", "assets/xterm.css", "text/css; charset=utf-8", false},
	{"/assets/LICENSE.xterm.txt", "assets/LICENSE.xterm.txt", "text/plain; charset=utf-8", false},
	{"/assets/LICENSE.addon-fit.txt", "assets/LICENSE.addon-fit.txt", "text/plain; charset=utf-8", false},
}

// routesByPath returns the static routes keyed by path, failing the test on an error or on a
// route that is not a GET with a handler.
func routesByPath(t *testing.T) map[string]websrv.Route {
	t.Helper()
	routes, err := staticRoutes()
	if err != nil {
		t.Fatalf("staticRoutes: %v", err)
	}
	byPath := make(map[string]websrv.Route, len(routes))
	for _, route := range routes {
		if route.Method != "GET" || route.Handle == nil || route.Session != nil {
			t.Fatalf("route %s: method %q, handler set %t, session set %t; want a GET with a handler",
				route.Path, route.Method, route.Handle != nil, route.Session != nil)
		}
		if _, repeated := byPath[route.Path]; repeated {
			t.Fatalf("route %s appears twice", route.Path)
		}
		byPath[route.Path] = route
	}
	return byPath
}

// readEmbedded returns an embedded file of the package by its name, from either embed.FS.
func readEmbedded(t *testing.T, name string) []byte {
	t.Helper()
	files := pageFiles
	if strings.HasPrefix(name, assetsDirectory+"/") {
		files = assets
	}
	content, err := files.ReadFile(name)
	if err != nil {
		t.Fatalf("read embedded %s: %v", name, err)
	}
	return content
}

func TestStaticRoutes_ServeEveryFile(t *testing.T) {
	byPath := routesByPath(t)
	if len(byPath) != len(expectedRoutes) {
		t.Errorf("staticRoutes returned %d routes; want %d", len(byPath), len(expectedRoutes))
	}

	for _, want := range expectedRoutes {
		t.Run(want.path, func(t *testing.T) {
			route, ok := byPath[want.path]
			if !ok {
				t.Fatalf("no route for %s", want.path)
			}

			response := route.Handle(context.Background(), &websrv.Request{Method: "GET", Path: want.path})

			if response.Status != 200 {
				t.Errorf("status %d; want 200", response.Status)
			}
			if response.ContentType != want.contentType {
				t.Errorf("content type %q; want %q", response.ContentType, want.contentType)
			}
			if response.IsGzip != want.isGzip {
				t.Errorf("IsGzip %t; want %t", response.IsGzip, want.isGzip)
			}
			if !bytes.Equal(response.Body, readEmbedded(t, want.file)) {
				t.Errorf("body is not the bytes of %s", want.file)
			}
		})
	}
}

func TestStaticRoutes_GzipBodiesDecompress(t *testing.T) {
	byPath := routesByPath(t)
	for _, want := range expectedRoutes {
		if !want.isGzip {
			continue
		}
		t.Run(want.path, func(t *testing.T) {
			body := byPath[want.path].Handle(context.Background(), &websrv.Request{Method: "GET", Path: want.path}).Body

			reader, err := gzip.NewReader(bytes.NewReader(body))
			if err != nil {
				t.Fatalf("%s is not gzip: %v", want.path, err)
			}
			decompressed, err := io.ReadAll(reader)

			if err != nil || len(decompressed) == 0 {
				t.Errorf("%s does not decompress to a script: %d bytes, error %v", want.path, len(decompressed), err)
			}
		})
	}
}

func TestPage_ReferencesOnlyServedPaths(t *testing.T) {
	page := string(readEmbedded(t, pageFile))
	byPath := routesByPath(t)

	references := regexp.MustCompile(`\b(?:src|href)\s*=\s*"([^"]*)"`).FindAllStringSubmatch(page, -1)

	if len(references) == 0 {
		t.Fatal("index.html has no src or href")
	}
	for _, reference := range references {
		target := reference[1]
		if strings.Contains(target, "//") || strings.Contains(target, ":") {
			t.Errorf("index.html names another host or scheme: %q", target)
		}
		if _, ok := byPath[target]; !ok {
			t.Errorf("index.html references %q, which is not a served path", target)
		}
	}
}

func TestPage_HoldsNoInlineScript(t *testing.T) {
	page := string(readEmbedded(t, pageFile))

	scripts := regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`).FindAllStringSubmatch(page, -1)
	handlers := regexp.MustCompile(`(?i)<[^>]*\son[a-z]+\s*=`).FindAllString(page, -1)
	javascriptURLs := regexp.MustCompile(`(?i)javascript:`).FindAllString(page, -1)

	if len(scripts) == 0 {
		t.Fatal("index.html has no script element")
	}
	for _, script := range scripts {
		if !strings.Contains(script[1], "src=") || strings.TrimSpace(script[2]) != "" {
			t.Errorf("index.html holds an inline script: %q", script[0])
		}
	}
	if count := strings.Count(strings.ToLower(page), "<script"); count != len(scripts) {
		t.Errorf("index.html has %d <script tags but %d closed script elements", count, len(scripts))
	}
	if len(handlers) > 0 {
		t.Errorf("index.html holds inline event handlers: %q", handlers)
	}
	if len(javascriptURLs) > 0 {
		t.Errorf("index.html holds javascript: URLs: %q", javascriptURLs)
	}
}

func TestPage_ContentSecurityPolicyPinned(t *testing.T) {
	page := string(readEmbedded(t, pageFile))

	policies := regexp.MustCompile(
		`<meta\s+http-equiv="Content-Security-Policy"\s+content="([^"]*)"\s*>`,
	).FindAllStringSubmatch(page, -1)

	if len(policies) != 1 {
		t.Fatalf("index.html has %d Content-Security-Policy meta tags; want 1", len(policies))
	}
	policy := policies[0][1]
	if policy != pinnedContentSecurityPolicy {
		t.Errorf("Content-Security-Policy is %q; want %q", policy, pinnedContentSecurityPolicy)
	}
	for _, directive := range []string{"default-src", "style-src"} {
		if strings.Contains(policy, directive) {
			t.Errorf("Content-Security-Policy sets %s, which blanks xterm.js's styles", directive)
		}
	}
}

func TestPageScript_HoldsEndTextsResizeFrameAndClipboardHandler(t *testing.T) {
	script := string(readEmbedded(t, pageScriptFile))

	for _, want := range []string{
		`"too many browser sessions: at most 4 at once; close another tab and reload"`,
		`"session ended; reload to open a new one"`,
		`"the web UI stopped or the connection was lost; run capcom ui --web again or reload"`,
		`= 1013;`,
		`= 1000;`,
		`JSON.stringify({ cols: terminal.cols, rows: terminal.rows })`,
		`socket.binaryType = "arraybuffer";`,
		`"/ws"`,
		`window.addEventListener("resize", fitAndSendSize);`,
		`const oscClipboard = 52;`,
		`terminal.parser.registerOscHandler(oscClipboard, function (payload) {`,
		`navigator.clipboard.writeText(text).catch(`,
		`encoded === "?"`,
		`const commandCKey = "\x1b[99;9u";`,
		`terminal.attachCustomKeyEventHandler(function (event) {`,
		`event.type !== "keydown" || !isCommandC(event) || terminal.hasSelection()`,
		`if (!event.repeat) {`,
		`sendBytes(encoder.encode(commandCKey));`,
		`macOptionClickForcesSelection: true,`,
		`altClickMovesCursor: false,`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("app.js does not hold %s", want)
		}
	}
}
