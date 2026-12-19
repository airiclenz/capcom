package ui

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/airiclenz/capcom/internal/lock"
	"github.com/airiclenz/capcom/internal/proc"
)

// foreignLogLine is the Log line the tests of a foreign write append with L.
const foreignLogLine = "tried the retry path"

// foreignLockWarning and unreadableLockWarning are what the report of a write that landed starts
// with, under another session's lock and despite a lock record that could not be read.
const (
	foreignLockWarning    = "under another session's lock"
	unreadableLockWarning = "despite an unreadable lock record"
)

// longIDPath is the file of an issue whose id is 40 characters long, and longIDFile its content.
const longIDPath = "issues/authentication-configuration-timeout-fix.md"

var longIDFile = issueFile("title: Long id\nstatus: open\npriority: 1\n", "Long body.\n")

// commonWidths are the terminal widths at which a write's report must be readable.
var commonWidths = []int{80, 120}

// assertReportLeads fails the test unless m's status bar opens with want ahead of the Tree lock
// and still ends with the key hints, the layout button after them aside.
func assertReportLeads(t *testing.T, m model, want string) {
	t.Helper()
	got := statusRow(m)
	if !strings.HasPrefix(got, want) {
		t.Errorf("status bar = %q, want it to start with %q", got, want)
	}
	if !strings.Contains(got, hintsPanes) {
		t.Errorf("status bar = %q, want the hints %q whole", got, hintsPanes)
	}
}

// foreignSessions are the two kinds of session a foreign write is tested in: a terminal session,
// and a web session that writes, fenced in from the editor and the host clipboard.
var foreignSessions = []struct {
	name  string
	fence func(options *Options)
}{
	{name: "terminal", fence: func(*Options) {}},
	{name: "web", fence: func(options *Options) {
		options.IsEditorOff = true
		options.IsHostClipboardOff = true
	}},
}

// acquireAncestorTestLock takes the test store's Tree lock with this test process's parent as the
// holder process, so a CLI write from here would be the holder's own, and fails t unless the
// record says so. It skips t where the ancestry cannot be read.
func acquireAncestorTestLock(t *testing.T, ts *testStore) {
	t.Helper()
	ancestry := proc.Ancestry()
	if len(ancestry) == 0 {
		t.Skip("the process ancestry cannot be read here")
	}
	claim := lock.Claim{Purpose: "refactor the parser", Holder: "bob", Process: &ancestry[0]}
	if _, _, err := lock.ForWorktree(ts.store).Acquire(claim, "", false); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	status, err := lock.ForWorktree(ts.store).Read()
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !status.HeldBy(proc.Ancestry()) {
		t.Fatalf("lock record %+v is not held by this process's ancestry", status.Record)
	}
}

// readTestLockRecord returns the bytes of the test store's lock record.
func readTestLockRecord(t *testing.T, ts *testStore) []byte {
	t.Helper()
	content, err := os.ReadFile(lock.ForWorktree(ts.store).RecordPath())
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	return content
}

func TestForeignWrite_HolderIsAnAncestor_AsksKeepsTheRecordAndWarns(t *testing.T) {
	for _, session := range foreignSessions {
		t.Run(session.name, func(t *testing.T) {
			ts := newTestStore(t, readyFiles)
			acquireAncestorTestLock(t, ts)
			record := readTestLockRecord(t, ts)
			before := readStoreFile(t, ts, alphaPath)
			options := newTestOptions(t, ts)
			session.fence(&options)
			m := startModel(t, options, 120, 30)

			m = submitPrompt(t, m, 'L', foreignLogLine)

			if got := statusRow(m); got != "locked by refactor the parser, write anyway? (y/n)" {
				t.Fatalf("status bar = %q, want the lock question", got)
			}
			if got := readStoreFile(t, ts, alphaPath); !bytes.Equal(got, before) {
				t.Errorf("alpha before the answer:\n%s\nwant it unchanged", got)
			}
			m = press(t, m, runeKey('y'))

			if got := string(readStoreFile(t, ts, alphaPath)); !strings.Contains(got, foreignLogLine) {
				t.Errorf("alpha after y:\n%s\nwant the Log entry %q", got, foreignLogLine)
			}
			if got := readTestLockRecord(t, ts); !bytes.Equal(got, record) {
				t.Errorf("lock record after the write:\n%s\nwant it byte-identical:\n%s", got, record)
			}
			want := "under another session's lock: alpha: log entry added (refactor the parser)"
			if m.writeNotice != want {
				t.Errorf("notice = %q, want %q", m.writeNotice, want)
			}
		})
	}
}

func TestForeignWrite_AnswerNo_WritesNothing(t *testing.T) {
	ts := newTestStore(t, readyFiles)
	acquireTestLock(t, ts)
	before := readStoreFile(t, ts, alphaPath)
	m := newTestModel(t, ts, 120, 30)

	m = press(t, submitPrompt(t, m, 'L', foreignLogLine), runeKey('n'))

	if got := readStoreFile(t, ts, alphaPath); !bytes.Equal(got, before) {
		t.Errorf("alpha after n:\n%s\nwant it unchanged", got)
	}
	if strings.Contains(m.writeNotice, foreignLockWarning) {
		t.Errorf("notice after n = %q, want no foreign-write warning", m.writeNotice)
	}
}

func TestForeignWrite_FreeLock_AsksNothingAndAddsNoWarning(t *testing.T) {
	for _, session := range foreignSessions {
		t.Run(session.name, func(t *testing.T) {
			ts := newTestStore(t, readyFiles)
			options := newTestOptions(t, ts)
			session.fence(&options)
			m := startModel(t, options, 120, 30)

			m = submitPrompt(t, m, 'L', foreignLogLine)

			if m.prompt.isOpen {
				t.Errorf("prompt %q open, want no question on a free lock", m.prompt.text)
			}
			if want := "alpha: log entry added"; m.writeNotice != want {
				t.Errorf("notice = %q, want %q", m.writeNotice, want)
			}
		})
	}
}

func TestForeignWrite_UnreadableRecord_WarnsOfIt(t *testing.T) {
	ts := newTestStore(t, readyFiles)
	writeTestLockRecord(t, ts, []byte("not json"))
	m := newTestModel(t, ts, 120, 30)

	m = submitPrompt(t, m, 'L', foreignLogLine)
	if !strings.HasPrefix(m.prompt.text, "lock unreadable: ") {
		t.Fatalf("prompt = %q, want the unreadable-record question", m.prompt.text)
	}
	m = press(t, m, runeKey('y'))

	if got := string(readStoreFile(t, ts, alphaPath)); !strings.Contains(got, foreignLogLine) {
		t.Errorf("alpha after y:\n%s\nwant the Log entry %q", got, foreignLogLine)
	}
	want := "despite an unreadable lock record: alpha: log entry added"
	if m.writeNotice != want {
		t.Errorf("notice = %q, want %q", m.writeNotice, want)
	}
}

func TestForeignWrite_ConflictRerun_KeepsTheWarning(t *testing.T) {
	locks := []struct {
		name    string
		arrange func(t *testing.T, ts *testStore)
		want    string
	}{
		{name: "held", arrange: acquireTestLock,
			want: "under another session's lock: claimed alpha (refactor the parser)"},
		{name: "unreadable", arrange: func(t *testing.T, ts *testStore) {
			writeTestLockRecord(t, ts, []byte("not json"))
		}, want: "despite an unreadable lock record: claimed alpha"},
	}
	for _, held := range locks {
		t.Run(held.name, func(t *testing.T) {
			ts := newTestStore(t, readyFiles)
			held.arrange(t, ts)
			m := newTestModel(t, ts, 120, 30)
			editStoreFile(t, ts, alphaPath, "title: Alpha task\n", "title: Alpha task renamed\n")

			m = press(t, press(t, m, runeKey('a')), runeKey('y'))
			if !strings.HasPrefix(m.prompt.text, "changed on disk: ") {
				t.Fatalf("prompt after the lock's y = %q, want the conflict question", m.prompt.text)
			}
			m = press(t, m, runeKey('y'))

			if got := string(readStoreFile(t, ts, alphaPath)); !strings.Contains(got, "status: active") {
				t.Errorf("alpha after the re-run:\n%s\nwant status active", got)
			}
			if m.writeNotice != held.want {
				t.Errorf("notice = %q, want %q", m.writeNotice, held.want)
			}
		})
	}
}

func TestForeignWrite_WarningReadsAtCommonWidths(t *testing.T) {
	locks := []struct {
		name    string
		arrange func(t *testing.T, ts *testStore)
		want    string
	}{
		{name: "held", arrange: acquireTestLock, want: foreignLockWarning},
		{name: "unreadable", arrange: func(t *testing.T, ts *testStore) {
			writeTestLockRecord(t, ts, []byte("not json"))
		}, want: unreadableLockWarning},
	}
	for _, held := range locks {
		for _, width := range commonWidths {
			t.Run(fmt.Sprintf("%s at %d", held.name, width), func(t *testing.T) {
				ts := newTestStore(t, map[string]string{longIDPath: longIDFile})
				held.arrange(t, ts)
				m := newTestModel(t, ts, width, 30)

				m = press(t, press(t, m, runeKey('a')), runeKey('y'))

				if got := string(readStoreFile(t, ts, longIDPath)); !strings.Contains(got, "status: active") {
					t.Fatalf("issue after a and y:\n%s\nwant status active", got)
				}
				assertReportLeads(t, m, held.want)
			})
		}
	}
}

func TestForeignWrite_Report_LeadsUntilTheNextKeyPress(t *testing.T) {
	const wide = 400
	const report = "under another session's lock: claimed alpha (refactor the parser)"
	ts := newTestStore(t, readyFiles)
	acquireTestLock(t, ts)
	m := newTestModel(t, ts, wide, 30)
	m = press(t, press(t, m, runeKey('a')), runeKey('y'))

	m = tick(t, tick(t, m))
	assertReportLeads(t, m, report+statusSeparator+" lock  held by bob")

	m = press(t, m, specialKey(tea.KeyDown))
	got := statusRow(m)
	if !strings.HasPrefix(got, " lock  held by bob") || !strings.Contains(got, report+statusSeparator+hintsPanes) {
		t.Errorf("status bar after a key press = %q, want the lock first and %q last before the hints", got, report)
	}
}

func TestLockCallPattern_MatchesEveryLockCall(t *testing.T) {
	calls := []string{"w.CheckWrites(", "w.TouchHolder(", "w.Touch(", "w.Acquire(", "w.Release("}
	for _, call := range calls {
		if !lockCallPattern.MatchString(call) {
			t.Errorf("lockCallPattern misses %q", call)
		}
	}
	rule := "internal/ui never calls CheckWrites, TouchHolder or Touch"
	if lockCallPattern.MatchString(rule) {
		t.Errorf("lockCallPattern matches the rule's own wording %q", rule)
	}
}
