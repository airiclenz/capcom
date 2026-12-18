package websrv

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// capcomModule starts every import path of capcom's own packages.
const capcomModule = "github.com/airiclenz/capcom/"

// forbiddenStandardPackage is the one standard-library tree websrv never imports, so the capcom
// binary stays free of it.
const forbiddenStandardPackage = "net/http"

// allowedCapcomImports are the only capcom packages websrv may import.
var allowedCapcomImports = map[string]bool{
	capcomModule + "internal/proc":     true,
	capcomModule + "internal/nodefile": true,
}

// layeredDirectories are the directories, relative to this package, whose non-test files keep
// the layering rule: websrv itself and its test peer.
var layeredDirectories = []string{".", "websrvtest"}

// layeringViolation says how importPath breaks websrv's layering rule (only internal/proc,
// internal/nodefile and the standard library without net/http), or returns "" when it keeps it.
func layeringViolation(importPath string) string {
	if strings.HasPrefix(importPath, capcomModule) {
		if allowedCapcomImports[importPath] {
			return ""
		}
		return "imports " + importPath + "; of capcom's packages websrv imports only internal/proc and internal/nodefile"
	}
	firstElement, _, _ := strings.Cut(importPath, "/")
	if strings.Contains(firstElement, ".") {
		return "imports " + importPath + ", a module outside the standard library"
	}
	if importPath == forbiddenStandardPackage || strings.HasPrefix(importPath, forbiddenStandardPackage+"/") {
		return "imports " + importPath + "; websrv never imports net/http, so the binary stays free of it"
	}
	return ""
}

func TestLayeringViolation_TellsAllowedFromForbidden(t *testing.T) {
	for _, tc := range []struct {
		importPath  string
		isViolation bool
	}{
		{"fmt", false},
		{"net", false},
		{"net/url", false},
		{"crypto/sha1", false},
		{capcomModule + "internal/proc", false},
		{capcomModule + "internal/nodefile", false},
		{"net/http", true},
		{"net/http/httptest", true},
		{capcomModule + "internal/ui", true},
		{capcomModule + "internal/uiweb", true},
		{capcomModule + "internal/websrv/websrvtest", true},
		{"golang.org/x/net/websocket", true},
	} {
		t.Run(tc.importPath, func(t *testing.T) {
			violation := layeringViolation(tc.importPath)

			if isViolation := violation != ""; isViolation != tc.isViolation {
				t.Fatalf("layeringViolation(%q) = %q; want a violation: %v", tc.importPath, violation, tc.isViolation)
			}
		})
	}
}

func TestImports_NonTestFiles_KeepTheLayeringRule(t *testing.T) {
	for _, directory := range layeredDirectories {
		t.Run(directory, func(t *testing.T) {
			paths := nonTestGoFiles(t, directory)
			fileSet := token.NewFileSet()

			for _, path := range paths {
				assertFileLayered(t, fileSet, path)
			}
		})
	}
}

// nonTestGoFiles returns the Go files of directory that are not test files, and fails the test
// when there are none, so a moved directory cannot leave the guard checking nothing.
func nonTestGoFiles(t *testing.T, directory string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(directory, "*.go"))
	if err != nil {
		t.Fatalf("listing %s: %v", directory, err)
	}
	var nonTest []string
	for _, path := range paths {
		if !strings.HasSuffix(path, "_test.go") {
			nonTest = append(nonTest, path)
		}
	}
	if len(nonTest) == 0 {
		t.Fatalf("%s holds no non-test Go file; the guard would check nothing", directory)
	}
	return nonTest
}

// assertFileLayered fails the test once for each import of the file at path that breaks the
// layering rule, naming the file and line.
func assertFileLayered(t *testing.T, fileSet *token.FileSet, path string) {
	t.Helper()
	file, err := parser.ParseFile(fileSet, path, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parsing %s: %v", path, err)
	}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatalf("%s: import %s: %v", fileSet.Position(spec.Pos()), spec.Path.Value, err)
		}
		if violation := layeringViolation(importPath); violation != "" {
			t.Errorf("%s: %s", fileSet.Position(spec.Pos()), violation)
		}
	}
}
