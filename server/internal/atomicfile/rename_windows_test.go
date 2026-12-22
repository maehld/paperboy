//go:build windows

package atomicfile

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestRetriableRename(t *testing.T) {
	for _, errno := range []syscall.Errno{errorAccessDenied, errorSharingViolation, errorLockViolation} {
		if !retriableRename(&os.LinkError{Op: "rename", Old: "a", New: "b", Err: errno}) {
			t.Fatalf("errno %d must be retried", errno)
		}
	}
	for _, err := range []error{os.ErrNotExist, os.ErrPermission, errors.New("other")} {
		if retriableRename(&os.LinkError{Op: "rename", Old: "a", New: "b", Err: err}) {
			t.Fatalf("%v must not be retried", err)
		}
	}
}
