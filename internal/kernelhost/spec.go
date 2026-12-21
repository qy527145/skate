// Package kernelhost runs a proxy kernel in a separate, optionally elevated
// process so TUN mode can create system interfaces without running the UI as
// root.
package kernelhost

import (
	"encoding/json"
	"os"
	"strings"
)

// HelperFlag is the command-line flag that switches the application binary
// into kernel helper mode.
const HelperFlag = "--skate-kernel-helper"

// PersistentFlag keeps the helper process resident across application exits
// (it idles after the kernel stops and is adopted by the next app launch).
const PersistentFlag = "--skate-helper-persist"

// Spec describes the kernel process to launch.
type Spec struct {
	Kernel         string `json:"kernel"`
	ConfigPath     string `json:"configPath"`
	HomeDir        string `json:"homeDir"`
	ControllerAddr string `json:"controllerAddr"`
	Secret         string `json:"secret"`
	ControlAddr    string `json:"controlAddr"`
	ControlSecret  string `json:"controlSecret"`
	LogPath        string `json:"logPath"`
	ParentPID      int    `json:"parentPid"`
	ParentUID      int    `json:"parentUid"`
	ParentGID      int    `json:"parentGid"`
}

// HelperSpecPath extracts the spec path if this process was started in
// kernel helper mode.
func HelperSpecPath(args []string) (string, bool) {
	if len(args) < 3 {
		return "", false
	}
	if args[1] == HelperFlag {
		return args[2], true
	}
	if strings.HasPrefix(args[1], HelperFlag+"=") {
		if path := strings.TrimPrefix(args[1], HelperFlag+"="); path != "" {
			return path, true
		}
	}
	return "", false
}

func writeSpec(path string, spec Spec) error {
	b, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(b, '\n'), 0o600)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
