package lock

import (
	"os"
	"testing"
	"time"
)

// readerHoldTime is how long a test's reader keeps a token file open: past the first removal and
// well inside the retries' backoff of nodefile.RemoveFile.
const readerHoldTime = 30 * time.Millisecond

func TestRelease_ReaderHoldsTokenFile_DeletesItOnceTheReaderCloses(t *testing.T) {
	t.Parallel()
	locks, _ := openTest(t)
	acquired := mustAcquire(t, locks, MainWorktreeKey)
	path := locks.tokenPath(MainWorktreeKey, testClaim.Purpose)
	reader, err := os.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	closed := make(chan error, 1)
	go func() {
		time.Sleep(readerHoldTime)
		closed <- reader.Close()
	}()

	_, err = locks.Release(MainWorktreeKey, acquired.Token)

	if closeErr := <-closed; closeErr != nil {
		t.Fatalf("closing the reader: %v", closeErr)
	}
	if err != nil {
		t.Fatalf("Release = %v, want success once the reader closes", err)
	}
	assertExists(t, path, false)
}
