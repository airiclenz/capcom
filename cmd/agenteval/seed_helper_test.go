package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRunSeedHelper_ReturnsTheBuildsExitOrOne(t *testing.T) {
	missingBuild := filepath.Join(t.TempDir(), executableName("missing-capcom"))
	tests := []struct {
		name       string
		args       []string
		isUnixOnly bool
		wantCode   int
		wantStdout string
		// wantStderr is text stderr must contain; empty, stderr must be empty.
		wantStderr string
	}{
		{
			name:       "only the helper argument",
			args:       []string{seedHelperArg},
			wantCode:   exitRunFailed,
			wantStderr: "no capcom build named",
		},
		{
			name:       "a build that does not exist",
			args:       []string{seedHelperArg, missingBuild},
			wantCode:   exitRunFailed,
			wantStderr: missingBuild,
		},
		{
			name:     "a build that exits 5",
			args:     append([]string{seedHelperArg}, shellArgv("exit 5")...),
			wantCode: 5,
		},
		{
			name:       "a build killed by a signal",
			args:       []string{seedHelperArg, "sh", "-c", "kill -9 $$"},
			isUnixOnly: true,
			wantCode:   exitRunFailed,
			wantStderr: "agenteval seed helper: sh: ",
		},
		{
			name:       "a build that succeeds",
			args:       append([]string{seedHelperArg}, shellArgv("echo seeded")...),
			wantCode:   0,
			wantStdout: "seeded",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.isUnixOnly && runtime.GOOS == "windows" {
				t.Skip("no Unix signals on Windows")
			}
			var stdout, stderr bytes.Buffer

			code := runSeedHelper(test.args, strings.NewReader(""), &stdout, &stderr)

			if code != test.wantCode {
				t.Errorf("exit code = %d, want %d (stderr %q)", code, test.wantCode, stderr.String())
			}
			if got := strings.TrimSpace(stdout.String()); got != test.wantStdout {
				t.Errorf("stdout = %q, want %q", got, test.wantStdout)
			}
			if test.wantStderr == "" && stderr.Len() > 0 {
				t.Errorf("stderr = %q, want it empty", stderr.String())
			}
			if test.wantStderr != "" && !strings.Contains(stderr.String(), test.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), test.wantStderr)
			}
		})
	}
}

func TestInstallShim_CopiesThisExecutableRunnable(t *testing.T) {
	path := filepath.Join(t.TempDir(), executableName(shimName))
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("find the test executable: %v", err)
	}
	source, err := os.Stat(executable)
	if err != nil {
		t.Fatalf("stat the test executable: %v", err)
	}

	err = installShim(path)

	if err != nil {
		t.Fatalf("installShim(%s): %v", path, err)
	}
	shim, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat the shim: %v", err)
	}
	if shim.Size() != source.Size() {
		t.Errorf("shim size = %d, want %d, the size of %s", shim.Size(), source.Size(), executable)
	}
	if runtime.GOOS != "windows" && shim.Mode()&0o111 == 0 {
		t.Errorf("shim mode = %v, want an executable bit set", shim.Mode())
	}
}
