//go:build linux

package kernelhost

import (
	"errors"
	"os"
	"os/exec"
)

// IsElevated reports whether the current process already has root privileges.
func IsElevated() bool { return os.Geteuid() == 0 }

// StartElevated launches the helper through pkexec when not already root.
func StartElevated(exePath, specPath string) (*Process, error) {
	if IsElevated() {
		return StartDirect(exePath, HelperFlag, specPath)
	}
	pkexec, err := exec.LookPath("pkexec")
	if err != nil {
		return nil, errors.New("TUN 模式需要管理员权限，且未找到 pkexec")
	}
	return startProcess(exec.Command(pkexec, exePath, HelperFlag, specPath))
}
