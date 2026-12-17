//go:build !windows

package snapshot

import "os"

func replaceFile(source, destination string) error {
	return os.Rename(source, destination)
}

// removeFile deletes path. POSIX unlink depends on write permission on the
// containing directory, not on the file's own mode, so a read-only (0444)
// regular file is removed directly without chmod. Callers must only pass
// paths already decided for deletion: preserved/ignored paths never reach
// this helper, so they are neither removed nor chmodded.
func removeFile(path string) error {
	return os.Remove(path)
}
