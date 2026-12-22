//go:build windows

package capture

import "os/exec"

func setProcAttrs(cmd *exec.Cmd) {}
