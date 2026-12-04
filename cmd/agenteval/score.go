package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/airiclenz/capcom/internal/cli/output"
)

// taskScore is what one task's call log adds up to: how many capcom calls the agent made, how
// many of them failed, and how many of those failures repeated an earlier one.
type taskScore struct {
	Calls            int
	Failed           int
	RepeatedFailures int
}

// add returns the sum of s and other, the way a report's totals row adds its tasks up.
func (s taskScore) add(other taskScore) taskScore {
	return taskScore{
		Calls:            s.Calls + other.Calls,
		Failed:           s.Failed + other.Failed,
		RepeatedFailures: s.RepeatedFailures + other.RepeatedFailures,
	}
}

// readCallLog returns the calls of the call log at path, in the order the shim appended them.
// A log that does not exist holds no calls, since the shim only creates it on the first call;
// blank lines are skipped. A line that is not a call fails the read with an error naming the
// file and the line.
func readCallLog(path string) ([]shimCall, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var calls []shimCall
	reader := bufio.NewReader(file)
	for lineNumber := 1; ; lineNumber++ {
		// ReadBytes, not a Scanner: a call with a huge --body writes a line past the
		// Scanner's 64 KiB token limit, and the log must still be scored.
		line, readErr := reader.ReadBytes('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return nil, fmt.Errorf("%s: %w", path, readErr)
		}
		line = bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
		if len(bytes.TrimSpace(line)) > 0 {
			var call shimCall
			if err := json.Unmarshal(line, &call); err != nil {
				return nil, fmt.Errorf("%s:%d: not a call log line: %w", path, lineNumber, err)
			}
			calls = append(calls, call)
		}
		if readErr != nil {
			return calls, nil
		}
	}
}

// score adds up one task's calls. Every call with a non-zero exit code is failed, except an
// informational exit (see isInformationalExit); a failed call is also a repeated failure when an
// earlier failed call of the same task had the same arguments and the same exit code, which is an
// agent retrying what it was already told does not work.
func score(calls []shimCall) taskScore {
	result := taskScore{Calls: len(calls)}
	seenFailures := map[string]bool{}
	for _, call := range calls {
		if call.Exit == 0 || isInformationalExit(call) {
			continue
		}
		result.Failed++
		key := failureKey(call)
		if seenFailures[key] {
			result.RepeatedFailures++
		}
		seenFailures[key] = true
	}
	return result
}

// failureKey identifies a failed call by its exit code and arguments. The arguments are quoted,
// so two different argument lists never share a key.
func failureKey(call shimCall) string {
	return fmt.Sprintf("%d %q", call.Exit, call.Args)
}

// isInformationalExit reports whether call's non-zero exit answers a question rather than reports
// a failure: `capcom lock check` exiting ExitNotFound (another session holds the lock) and
// `capcom next` exiting ExitNothingReady (no Issue is Ready). Every other command keeps its exit
// codes as failures, so `lock release`, `lock touch` or `start` exiting ExitNotFound still fails.
func isInformationalExit(call shimCall) bool {
	words := commandWords(call)
	switch {
	case len(words) >= 2 && words[0] == "lock" && words[1] == "check":
		return call.Exit == output.ExitNotFound
	case len(words) >= 1 && words[0] == "next":
		return call.Exit == output.ExitNothingReady
	}
	return false
}

// commandWords returns the arguments of call that are not flags, in order, so the command words
// lead it even when a global flag comes before them.
func commandWords(call shimCall) []string {
	var words []string
	for _, arg := range call.Args {
		if !strings.HasPrefix(arg, "-") {
			words = append(words, arg)
		}
	}
	return words
}
