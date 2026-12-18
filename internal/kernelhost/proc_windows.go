//go:build windows

package kernelhost

// CurrentUIDGID is not used on Windows.
func CurrentUIDGID() (int, int) { return -1, -1 }

func processAlive(pid int) bool { return true }

func chownTree(root string, uid, gid int) {}
