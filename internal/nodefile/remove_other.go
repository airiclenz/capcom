//go:build !windows

package nodefile

import "os"

// RemoveFile removes the file at path with os.Remove: off Windows a reader holding path open never
// blocks the removal. The error is os.Remove's, which names path and wraps fs.ErrNotExist for a
// file already gone.
func RemoveFile(path string) error {
	return os.Remove(path)
}
