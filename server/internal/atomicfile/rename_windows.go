//go:build windows

package atomicfile

import (
	"errors"
	"os"
	"syscall"
	"time"
)

const (
	renameAttempts = 50

	errorAccessDenied     syscall.Errno = 5
	errorSharingViolation syscall.Errno = 32
	errorLockViolation    syscall.Errno = 33
)

// rename replaces oldpath with newpath. Windows rejects the rename while
// another process has newpath open; a reader closes the file quickly, so a
// short bounded backoff turns that collision into a successful write.
func rename(oldpath, newpath string) error {
	delay := time.Millisecond
	for attempt := 1; ; attempt++ {
		err := os.Rename(oldpath, newpath)
		if err == nil || attempt == renameAttempts || !retriableRename(err) {
			return err
		}
		time.Sleep(delay)
		if delay < 20*time.Millisecond {
			delay *= 2
			if delay > 20*time.Millisecond {
				delay = 20 * time.Millisecond
			}
		}
	}
}

// retriableRename reports the errors Windows returns when the target file is
// open during a replace: a sharing or lock violation, or access denied.
func retriableRename(err error) bool {
	return errors.Is(err, errorAccessDenied) ||
		errors.Is(err, errorSharingViolation) ||
		errors.Is(err, errorLockViolation)
}
