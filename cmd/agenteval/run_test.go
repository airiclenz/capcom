package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// reportTimeColumn is the index of the Time cell among a report row's cells, the one cell that
// differs between two runs of the same script.
const reportTimeColumn = 5

// executeCommand runs the agenteval command tree with args, as main does, and returns the exit
// code main would exit with, and the command's stdout and its error text.
func executeCommand(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	root := newRootCommand()
	var stdout, stderr bytes.Buffer
	root.SetArgs(args)
	root.SetOut(&stdout)
	root.SetErr(&stderr)

	err := root.ExecuteContext(context.Background())

	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	return exitCodeFor(err), stdout.String(), stderr.String() + err.Error()
}

// runNextClaimClose runs `run --only next-claim-close` with the report at out, the test binary
// copied as the real capcom and as the fake agent on script, and flags added before `--`, and
// returns the exit code and the report written.
func runNextClaimClose(t *testing.T, out string, script [][]string, flags ...string) (int, string) {
	t.Helper()
	setHermeticGitEnv(t)
	dir := t.TempDir()
	t.Setenv(fakeScriptVariable, writeScript(t, dir, script))

	args := append([]string{
		"run", "--out", out, "--capcom", copyTestBinary(t, dir, realCapcomName), "--only", "next-claim-close",
	}, flags...)

	exitCode, _, errorText := executeCommand(t, append(args, "--", copyTestBinary(t, dir, fakeAgentName))...)

	if exitCode != 0 {
		t.Fatalf("run exit = %d, want 0: %s", exitCode, errorText)
	}
	report, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read the report: %v", err)
	}
	return exitCode, string(report)
}

// reportRow returns the cells of the report's row for task, without the Time cell.
func reportRow(t *testing.T, report, task string) []string {
	t.Helper()
	for _, line := range strings.Split(report, "\n") {
		if !strings.HasPrefix(line, "| "+task+" |") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for index := range cells {
			cells[index] = strings.TrimSpace(cells[index])
		}
		return slices.Delete(cells, reportTimeColumn, reportTimeColumn+1)
	}
	t.Fatalf("the report has no row for %s:\n%s", task, report)
	return nil
}

func TestRun_ACorrectScriptPassesTheTask(t *testing.T) {
	out := filepath.Join(t.TempDir(), "eval.md")

	_, report := runNextClaimClose(t, out, nextClaimCloseScript)

	if row := reportRow(t, report, "next-claim-close"); row[1] != resultPassed {
		t.Errorf("next-claim-close row = %q, want a pass\n%s", row, report)
	}
}

func TestRun_WritesTheTranscriptAndCallLogBesideTheReport(t *testing.T) {
	dir := t.TempDir()

	runNextClaimClose(t, filepath.Join(dir, "eval.md"), nextClaimCloseScript)

	transcripts := filepath.Join(dir, "eval"+transcriptsDirSuffix)
	transcript, err := os.ReadFile(filepath.Join(transcripts, "next-claim-close"+transcriptExtension))
	if err != nil || !strings.Contains(string(transcript), "fix-login-timeout") {
		t.Errorf("transcript = %q, %v; want the agent's output", transcript, err)
	}
	calls := mustReadCallLog(t, filepath.Join(transcripts, "next-claim-close"+callLogExtension))
	if len(calls) != len(nextClaimCloseScript) {
		t.Errorf("call log has %d calls, want %d: %+v", len(calls), len(nextClaimCloseScript), calls)
	}
}

func TestRun_AnEmptyScriptFailsTheTaskWithAWhy(t *testing.T) {
	out := filepath.Join(t.TempDir(), "eval.md")

	_, report := runNextClaimClose(t, out, nil)

	row := reportRow(t, report, "next-claim-close")
	if row[1] != resultFailed || !strings.Contains(row[len(row)-1], "not closed") {
		t.Errorf("next-claim-close row = %q, want a fail saying the issue is not closed", row)
	}
}

func TestRun_AnAgentPastTheTimeoutFailsTheTask(t *testing.T) {
	out := filepath.Join(t.TempDir(), "eval.md")

	_, report := runNextClaimClose(t, out, nextClaimCloseScript, "--timeout", "1ns")

	row := reportRow(t, report, "next-claim-close")
	if row[1] != resultFailed || !strings.Contains(row[len(row)-1], "timed out") {
		t.Errorf("next-claim-close row = %q, want a fail saying it timed out", row)
	}
}

func TestRunTask_ACancelledRunReturnsTheCancellationUnjudged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the agent here is a POSIX shell command")
	}
	setHermeticGitEnv(t)
	task, isFound := findScenario("next-claim-close")
	if !isFound {
		t.Fatal("no scenario next-claim-close")
	}
	tests := []struct {
		name   string
		script string
	}{
		{name: "an agent killed by SIGTERM", script: `touch "$0" && exec sleep 300`},
		{name: "an agent that exits 0 on SIGTERM", script: `trap 'exit 0' TERM; touch "$0"; sleep 300 & wait`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			started := filepath.Join(dir, "started")
			settings := runSettings{
				capcomPath:     copyTestBinary(t, dir, realCapcomName),
				agentArgv:      []string{"sh", "-c", test.script, started},
				timeout:        time.Minute,
				transcriptsDir: t.TempDir(),
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go cancelOnceExists(ctx, started, cancel)

			_, err := runTask(ctx, &bytes.Buffer{}, settings, task)

			if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "start the agent") {
				t.Errorf("runTask error = %v, want %v unjudged", err, context.Canceled)
			}
		})
	}
}

func TestRun_ASecondRunWithTheSameOutCountsTheSame(t *testing.T) {
	out := filepath.Join(t.TempDir(), "eval.md")
	_, first := runNextClaimClose(t, out, nextClaimCloseScript)

	_, second := runNextClaimClose(t, out, nextClaimCloseScript)

	firstRow, secondRow := reportRow(t, first, "next-claim-close"), reportRow(t, second, "next-claim-close")
	if !slices.Equal(firstRow, secondRow) {
		t.Errorf("second run row = %q, want the first's %q", secondRow, firstRow)
	}
}

func TestRunCommand_BadUsageExits2(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "eval.md")
	thresholds := writeThresholds(t, dir, "models:\n  qwen: 1\n")
	missing := filepath.Join(dir, "no-such.yaml")
	tests := []struct {
		name string
		args []string
	}{
		{name: "no agent command", args: []string{"run", "--out", out}},
		{name: "nothing after --", args: []string{"run", "--out", out, "--"}},
		{name: "an argument before --", args: []string{"run", "--out", out, "stray", "--", "agent"}},
		{name: "an unknown --only id", args: []string{"run", "--out", out, "--only", "no-such-task", "--", "agent"}},
		{name: "no --out", args: []string{"run", "--", "agent"}},
		{name: "a zero timeout", args: []string{"run", "--out", out, "--timeout", "0s", "--", "agent"}},
		{name: "--thresholds without --name", args: []string{"run", "--out", out, "--thresholds", thresholds, "--", "agent"}},
		{name: "--name without --thresholds", args: []string{"run", "--out", out, "--name", "qwen", "--", "agent"}},
		{
			name: "a --name the file has no entry for",
			args: []string{"run", "--out", out, "--thresholds", thresholds, "--name", "llama", "--", "agent"},
		},
		{
			name: "a missing --thresholds file",
			args: []string{"run", "--out", out, "--thresholds", missing, "--name", "qwen", "--", "agent"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			exitCode, _, errorText := executeCommand(t, test.args...)

			if exitCode != exitBadUsage {
				t.Errorf("exit = %d, want %d: %s", exitCode, exitBadUsage, errorText)
			}
			if _, err := os.Stat(out); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the report exists after a usage error: %v", err)
			}
		})
	}
}

func TestResolveExecutable_MakesARelativePathAbsolute(t *testing.T) {
	dir := t.TempDir()
	copied := copyTestBinary(t, dir, realCapcomName)
	t.Chdir(dir)

	resolved, err := resolveExecutable("." + string(filepath.Separator) + filepath.Base(copied))

	if err != nil {
		t.Fatalf("resolveExecutable: %v", err)
	}
	resolvedInfo, resolvedErr := os.Stat(resolved)
	copiedInfo, copiedErr := os.Stat(copied)
	if !filepath.IsAbs(resolved) || resolvedErr != nil || copiedErr != nil || !os.SameFile(resolvedInfo, copiedInfo) {
		t.Errorf("resolved = %q, want the absolute path of %s", resolved, copied)
	}
}

func TestRun_AnAgentThatCannotStartFailsTheRun(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "no-such-agent")

	exitCode, _, errorText := executeCommand(t,
		"run", "--out", filepath.Join(dir, "eval.md"), "--capcom", copyTestBinary(t, dir, realCapcomName),
		"--", missing,
	)

	if exitCode != exitRunFailed || !strings.Contains(errorText, "agent command") {
		t.Errorf("exit = %d, error = %q; want %d naming the agent command", exitCode, errorText, exitRunFailed)
	}
}

func TestRun_AtTheThresholdExits0(t *testing.T) {
	dir := t.TempDir()
	thresholds := writeThresholds(t, dir, "models:\n  qwen: 1\n")

	_, report := runNextClaimClose(
		t, filepath.Join(dir, "eval.md"), nextClaimCloseScript, "--thresholds", thresholds, "--name", "qwen",
	)

	if row := reportRow(t, report, "next-claim-close"); row[1] != resultPassed {
		t.Errorf("next-claim-close row = %q, want a pass", row)
	}
}

func TestRun_BelowTheThresholdExits3AfterWritingTheReport(t *testing.T) {
	setHermeticGitEnv(t)
	dir := t.TempDir()
	t.Setenv(fakeScriptVariable, writeScript(t, dir, nil))
	out := filepath.Join(dir, "eval.md")
	thresholds := writeThresholds(t, dir, "models:\n  qwen: 1\n")

	exitCode, _, errorText := executeCommand(t,
		"run", "--out", out, "--capcom", copyTestBinary(t, dir, realCapcomName), "--only", "next-claim-close",
		"--thresholds", thresholds, "--name", "qwen", "--", copyTestBinary(t, dir, fakeAgentName),
	)

	shortfall := "threshold qwen: 0/1 passed, need 1"
	if exitCode != exitBelowThreshold || strings.Count(errorText, shortfall) != 1 {
		t.Errorf("exit = %d, error = %q; want %d with %q once", exitCode, errorText, exitBelowThreshold, shortfall)
	}
	report, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read the report: %v", err)
	}
	if row := reportRow(t, string(report), "next-claim-close"); row[1] != resultFailed {
		t.Errorf("next-claim-close row = %q, want a fail", row)
	}
}

// writeReportFile writes content to path with mode, the report an earlier run left.
func writeReportFile(t *testing.T, path, content string, mode fs.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// assertOnlyFile fails t unless dir holds exactly one entry, named name.
func assertOnlyFile(t *testing.T, dir, name string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{name}) {
		t.Errorf("directory holds %q, want only %q", names, name)
	}
}

func TestWriteReport_AFailedRenderLeavesTheEarlierReport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "eval.md")
	const earlier = "# the earlier report\n"
	writeReportFile(t, path, earlier, runFileMode)
	renderFailure := errors.New("disk full")
	render := func(w io.Writer) error {
		if _, err := io.WriteString(w, "# a partial rep"); err != nil {
			return err
		}
		return renderFailure
	}

	err := writeReport(path, render)

	if !errors.Is(err, renderFailure) {
		t.Errorf("writeReport() error = %v, want %v", err, renderFailure)
	}
	if err != nil && !strings.Contains(err.Error(), "write "+path+":") {
		t.Errorf("writeReport() error = %q, want it to name %s", err, path)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != earlier {
		t.Errorf("report = %q, want the earlier %q", got, earlier)
	}
	assertOnlyFile(t, dir, "eval.md")
}

func TestWriteReport_AMissingDirectoryNamesTheReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "eval.md")

	err := writeReport(path, func(w io.Writer) error { return renderReport(w, reportRun, nil) })

	if err == nil || !strings.Contains(err.Error(), "write "+path+":") {
		t.Errorf("writeReport() error = %v, want it to name %s", err, path)
	}
}

func TestWriteReport_ANewReportIsTheRenderedReportWithTheRunFileMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "eval.md")
	var want bytes.Buffer
	if err := renderReport(&want, reportRun, nil); err != nil {
		t.Fatal(err)
	}

	err := writeReport(path, func(w io.Writer) error { return renderReport(w, reportRun, nil) })

	if err != nil {
		t.Fatalf("writeReport() error = %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want.Bytes()) {
		t.Errorf("report = %q, want %q", got, want.Bytes())
	}
	assertOnlyFile(t, dir, "eval.md")
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != runFileMode {
		t.Errorf("report mode = %v, want %v", info.Mode().Perm(), fs.FileMode(runFileMode))
	}
}

func TestWriteReport_AnEarlierReportKeepsItsMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "eval.md")
	writeReportFile(t, path, "# the earlier report\n", 0o600)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	err = writeReport(path, func(w io.Writer) error { return renderReport(w, reportRun, nil) })

	if err != nil {
		t.Fatalf("writeReport() error = %v", err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if after.Mode().Perm() != before.Mode().Perm() {
		t.Errorf("report mode = %v, want the earlier %v", after.Mode().Perm(), before.Mode().Perm())
	}
	assertOnlyFile(t, dir, "eval.md")
}
