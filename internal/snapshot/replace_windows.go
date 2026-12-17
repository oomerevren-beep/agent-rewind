//go:build windows

package snapshot

import (
	"os"

	"golang.org/x/sys/windows"
)

func replaceFile(source, destination string) error {
	if _, err := os.Lstat(destination); err == nil {
		// Windows treats the read-only attribute as a replacement blocker.
		// The restore journal lets the caller recover the original contents
		// and mode if the replacement subsequently fails.
		if err := os.Chmod(destination, 0o666); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	src, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(src, dst, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

// removeFile deletes path, clearing the read-only attribute first when the
// path is a regular file without the write bit. Windows refuses to delete a
// read-only file, so an extra 0444 file or an orphaned .rewind-restore-*
// temp could otherwise survive every restore and recovery attempt. Symlinks
// are unlinked without chmod — the link itself is
// removed and its target is never touched — and directories are left to the
// plain os.Remove call sites. Callers must only pass paths already decided
// for deletion: preserved/ignored paths never reach this helper, so they are
// neither removed nor chmodded.
func removeFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode().IsRegular() && info.Mode().Perm()&0o200 == 0 {
		if err := os.Chmod(path, 0o666); err != nil {
			return err
		}
	}
	return os.Remove(path)
}
