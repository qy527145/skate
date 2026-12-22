//go:build !darwin && !windows

package capture

import "os/exec"

func openURL(url string) error {
	return exec.Command("xdg-open", url).Start()
}
