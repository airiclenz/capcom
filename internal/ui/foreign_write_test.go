package ui

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/lock"
	"github.com/airiclenz/capcom/internal/proc"
)

// foreignLogLine is the Log line the tests of a foreign write append with L.
const foreignLogLine = "tried the retry path"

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
			want := "alpha: log entry added; written under another session's lock (refactor the parser)"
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
	if strings.Contains(m.writeNotice, "written") {
		t.Errorf("notice after n = %q, want no foreign-write warning", m.writeNotice)
	}
}

func TestForeignWrite_FreeLock_AsksNothingAndAddsNoSuffix(t *testing.T) {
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
	want := "alpha: log entry added; written despite an unreadable lock record"
	if m.writeNotice != want {
		t.Errorf("notice = %q, want %q", m.writeNotice, want)
	}
}

func TestForeignWrite_ConflictRerun_KeepsTheSuffix(t *testing.T) {
	locks := []struct {
		name    string
		arrange func(t *testing.T, ts *testStore)
		suffix  string
	}{
		{name: "held", arrange: acquireTestLock,
			suffix: "; written under another session's lock (refactor the parser)"},
		{name: "unreadable", arrange: func(t *testing.T, ts *testStore) {
			writeTestLockRecord(t, ts, []byte("not json"))
		}, suffix: "; written despite an unreadable lock record"},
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
			if want := "claimed alpha" + held.suffix; m.writeNotice != want {
				t.Errorf("notice = %q, want %q", m.writeNotice, want)
			}
		})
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
