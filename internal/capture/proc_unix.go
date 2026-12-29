//go:build !windows

package capture

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

// setProcAttrs puts mitmweb in its own process group so a forced stop does
// not leave children behind. It also marks open descriptors close-on-exec:
// the embedded kernels open /dev/net/tun with a raw syscall, so without this
// sweep the TUN device would leak into mitmweb and stay busy when the kernel
// reloads with a new TUN inbound (TUNSETIFF: device or resource busy).
func setProcAttrs(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	markInheritedFdsCloseOnExec()
}

// markInheritedFdsCloseOnExec sets FD_CLOEXEC on every open descriptor above
// stderr. It never closes a descriptor (the parent still uses them); it only
// keeps them out of the child. /proc/self/fd is Linux-only, so on other
// systems this is a no-op. Descriptors that disappear mid-scan (or cannot
// carry flags, such as epoll fds on some kernels) are skipped.
func markInheritedFdsCloseOnExec() {
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return
	}
	for _, e := range entries {
		fd, err := strconv.Atoi(e.Name())
		if err != nil || fd <= 2 {
			continue
		}
		_, _ = unix.FcntlInt(uintptr(fd), unix.F_SETFD, unix.FD_CLOEXEC)
	}
}

// command and commandContext run helper binaries without a special process
// setup; Unix desktop sessions do not flash console windows.
func command(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

func commandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}
