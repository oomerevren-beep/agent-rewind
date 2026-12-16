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
