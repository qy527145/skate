//go:build !windows

package capture

import (
	"os/exec"
	"syscall"
)

// setProcAttrs puts mitmweb in its own process group so a forced stop does
// not leave children behind.
func setProcAttrs(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
