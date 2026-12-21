//go:build windows

package kernelhost

import (
	"errors"

	"golang.org/x/sys/windows"
)

// CurrentUIDGID is not used on Windows.
func CurrentUIDGID() (int, int) { return -1, -1 }

// processAlive reports whether a process with the given pid still exists.
func processAlive(pid int) bool {
	if pid <= 1 {
		return true
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		// Access denied still means the process exists (typically an elevated
		// process of another session); anything else means it is gone.
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(h)
	event, err := windows.WaitForSingleObject(h, 0)
	if err != nil {
		return true
	}
	return event == uint32(windows.WAIT_TIMEOUT)
}

func chownTree(root string, uid, gid int) {}

// reexecIdleProcess is unavailable on Windows: the helper keeps serving in
// the same process after stopping the kernel.
func reexecIdleProcess() error { return errReexecUnsupported }
