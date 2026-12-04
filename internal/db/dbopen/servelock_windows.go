//go:build windows

package dbopen

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// The locked byte is far past the pid the file holds: a Windows byte-range lock also blocks reads
// of its range, and the second process reads the pid for its message.
const lockOffsetHigh = 1 // 4 GiB

// lockFile takes LockFileEx(exclusive, fail immediately) on one byte; it ends with the handle.
func lockFile(f *os.File) error {
	ol := windows.Overlapped{OffsetHigh: lockOffsetHigh}
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ol)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
		return errLocked
	}
	return err
}

func unlockFile(f *os.File) error {
	ol := windows.Overlapped{OffsetHigh: lockOffsetHigh}
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &ol)
}
