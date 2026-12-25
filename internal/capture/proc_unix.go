//go:build !windows

package capture

import (
	"context"
	"os/exec"
	"syscall"
)

// setProcAttrs puts mitmweb in its own process group so a forced stop does
// not leave children behind.
func setProcAttrs(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// command and commandContext run helper binaries without a special process
// setup; Unix desktop sessions do not flash console windows.
func command(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

func commandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}
