package check

import "testing"

// SetReadRegularFile replaces the read check reads every issue and Note file with until t ends, so a
// test can change the tree mid-load. It swaps a package variable: a test that calls it never runs in
// parallel.
func SetReadRegularFile(t *testing.T, read func(path string) ([]byte, error)) {
	t.Helper()
	saved := readRegularFile
	readRegularFile = read
	t.Cleanup(func() { readRegularFile = saved })
}
