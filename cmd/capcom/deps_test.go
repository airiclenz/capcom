package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// module starts the import path of every capcom package.
const module = "github.com/airiclenz/capcom"

func TestBinary_DoesNotLinkNetHTTP(t *testing.T) {
	deps := listDeps(t, module+"/cmd/capcom")

	if offenders := dependenciesUnder(deps, "net/http"); len(offenders) > 0 {
		t.Errorf("./cmd/capcom links %s; the binary stays free of net/http", strings.Join(offenders, ", "))
	}
}

func TestWebsrv_DoesNotDependOnUI(t *testing.T) {
	deps := listDeps(t, module+"/internal/websrv")

	for _, forbidden := range []string{module + "/internal/ui", module + "/internal/uiweb"} {
		if offenders := dependenciesUnder(deps, forbidden); len(offenders) > 0 {
			t.Errorf("./internal/websrv depends on %s; the web layer knows nothing of the UI", strings.Join(offenders, ", "))
		}
	}
}

// listDeps returns the import paths go list -deps reports for pkg, built as a release build is
// (CGO_ENABLED=0), and skips the test when no go tool is on PATH.
func listDeps(t *testing.T, pkg string) []string {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("no go tool on PATH: %v", err)
	}
	list := exec.Command(goTool, "list", "-deps", pkg)
	list.Env = append(os.Environ(), "CGO_ENABLED=0")
	output, err := list.Output()
	if err != nil {
		var stderr []byte
		if exitErr := (*exec.ExitError)(nil); errors.As(err, &exitErr) {
			stderr = exitErr.Stderr
		}
		t.Fatalf("go list -deps %s: %v\n%s", pkg, err, stderr)
	}
	deps := strings.Fields(string(output))
	if len(deps) == 0 {
		t.Fatalf("go list -deps %s listed nothing; the guard would check nothing", pkg)
	}
	return deps
}

// dependenciesUnder returns the paths of deps that are root or sit below it.
func dependenciesUnder(deps []string, root string) []string {
	var under []string
	for _, dep := range deps {
		if dep == root || strings.HasPrefix(dep, root+"/") {
			under = append(under, dep)
		}
	}
	return under
}
