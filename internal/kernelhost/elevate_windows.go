//go:build windows

package kernelhost

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// IsElevated reports whether the current process token is elevated (UAC).
func IsElevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskNoAsync        = 0x00000100
	swHide                = 0
)

// shellExecuteInfo mirrors SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	cbSize         uint32
	fMask          uint32
	hwnd           uintptr
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       uintptr
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      uintptr
	dwHotKey       uint32
	hIconOrMonitor uintptr
	hProcess       windows.Handle
}

var (
	shell32DLL      = windows.NewLazySystemDLL("shell32.dll")
	shellExecuteExW = shell32DLL.NewProc("ShellExecuteExW")
)

// shellExecuteRunAs starts exePath with the "runas" verb (UAC elevation) and
// returns a handle to the elevated process when SEE_MASK_NOCLOSEPROCESS
// yields one.
func shellExecuteRunAs(exePath, params string) (windows.Handle, int, error) {
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return 0, 0, err
	}
	file, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return 0, 0, err
	}
	paramsPtr, err := windows.UTF16PtrFromString(params)
	if err != nil {
		return 0, 0, err
	}
	sei := shellExecuteInfo{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfo{})),
		fMask:        seeMaskNoCloseProcess | seeMaskNoAsync,
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: paramsPtr,
		nShow:        swHide,
	}
	r1, _, callErr := shellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r1 == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return 0, 0, callErr
		}
		return 0, 0, errors.New("ShellExecuteEx 调用失败")
	}
	if sei.hProcess == 0 {
		return 0, 0, errors.New("提权进程未返回句柄")
	}
	pid := 0
	if p, err := windows.GetProcessId(sei.hProcess); err == nil {
		pid = int(p)
	}
	return sei.hProcess, pid, nil
}

// shellExecuteRunAsWait starts an elevated process and waits for it to exit.
func shellExecuteRunAsWait(exePath, params string) (uint32, error) {
	h, _, err := shellExecuteRunAs(exePath, params)
	if err != nil {
		return 0, err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if _, err := windows.WaitForSingleObject(h, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return 0, err
	}
	return code, nil
}

// StartElevated launches the kernel helper as administrator. When the app
// itself is not elevated this raises a single UAC prompt via ShellExecuteEx;
// the helper is started with PersistentFlag so later starts can adopt it.
func StartElevated(exePath, specPath string) (*Process, error) {
	if IsElevated() {
		return startProcess(hiddenCommand(exePath, HelperFlag, specPath, PersistentFlag))
	}
	params := windows.ComposeCommandLine([]string{HelperFlag, specPath, PersistentFlag})
	h, pid, err := shellExecuteRunAs(exePath, params)
	if err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return nil, ErrElevationCanceled
		}
		return nil, fmt.Errorf("请求管理员权限失败：%w", err)
	}
	wait := func() error {
		defer func() { _ = windows.CloseHandle(h) }()
		if _, err := windows.WaitForSingleObject(h, windows.INFINITE); err != nil {
			return err
		}
		var code uint32
		if err := windows.GetExitCodeProcess(h, &code); err != nil {
			return err
		}
		if code != 0 {
			return fmt.Errorf("内核辅助进程退出码 %d", code)
		}
		return nil
	}
	kill := func() { _ = windows.TerminateProcess(h, 1) }
	return newManagedProcess(pid, kill, wait), nil
}
