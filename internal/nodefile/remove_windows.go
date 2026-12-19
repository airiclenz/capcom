//go:build windows

package nodefile

import (
	"os"
	"time"
)

// RemoveFile removes the file at path with os.Remove. Windows refuses to remove a file another
// process holds open, so such a failure is retried after each wait in heldOpenBackoff; the last
// failure is returned. The error is os.Remove's, which names path and wraps fs.ErrNotExist for a
// file already gone.
func RemoveFile(path string) error {
	err := os.Remove(path)
	for _, wait := range heldOpenBackoff {
		if !isHeldOpen(err) {
			break
		}
		time.Sleep(wait)
		err = os.Remove(path)
	}
	return err
}
