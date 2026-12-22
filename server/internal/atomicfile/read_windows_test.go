//go:build windows

package atomicfile

import (
	"errors"
	"os"
	"time"
)

// readFile retries the transient open errors Windows returns while another
// goroutine replaces the path. A rename in progress can make the target
// briefly unavailable with a sharing, lock or access-denied error; the retry
// is bounded and does not hide a persistent error or weaken the atomicity
// check. Every successful read still has to return a complete document.
func readFile(path string) ([]byte, error) {
	const attempts = 100
	delay := time.Millisecond
	for attempt := 1; ; attempt++ {
		data, err := os.ReadFile(path)
		if err == nil || attempt == attempts || !retriableRead(err) {
			return data, err
		}
		time.Sleep(delay)
		if delay < 10*time.Millisecond {
			delay *= 2
			if delay > 10*time.Millisecond {
				delay = 10 * time.Millisecond
			}
		}
	}
}

// retriableRead reports the errors Windows returns when opening path during a
// rename: a sharing or lock violation, or access denied.
func retriableRead(err error) bool {
	return errors.Is(err, errorAccessDenied) ||
		errors.Is(err, errorSharingViolation) ||
		errors.Is(err, errorLockViolation)
}
