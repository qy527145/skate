//go:build !windows

package kernelhost

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// CurrentUIDGID returns the ids that files created by the helper should be
// handed back to.
func CurrentUIDGID() (int, int) { return os.Getuid(), os.Getgid() }

func processAlive(pid int) bool {
	if pid <= 1 {
		return true
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func chownTree(root string, uid, gid int) {
	if root == "" || uid < 0 {
		return
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		_ = os.Lchown(path, uid, gid)
		return nil
	})
}

// reexecIdleProcess replaces the helper with an idle copy of itself, keeping
// its elevated credentials, PID and parent process.
func reexecIdleProcess() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	env := append(os.Environ(), helperIdleEnv+"=1")
	return syscall.Exec(exe, os.Args, env)
}

// hiddenCommand runs a helper binary; Unix sessions have no console window
// to hide.
func hiddenCommand(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}
