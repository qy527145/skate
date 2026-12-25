//go:build windows

package capture

import (
	"context"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// hideConsole starts the child without a console window. certutil, mitmweb
// and friends are console programs; launched from the GUI app without
// CREATE_NO_WINDOW every call flashes a black window on the desktop.
func hideConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}

// setProcAttrs hides the console of the mitmweb child process.
func setProcAttrs(cmd *exec.Cmd) { hideConsole(cmd) }

func command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	hideConsole(cmd)
	return cmd
}

func commandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	hideConsole(cmd)
	return cmd
}
