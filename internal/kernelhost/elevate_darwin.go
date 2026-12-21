//go:build darwin

package kernelhost

import (
	"os"
	"os/exec"
	"strings"
)

// IsElevated reports whether the current process already has root privileges.
func IsElevated() bool { return os.Geteuid() == 0 }

// StartElevated launches the helper as root. On macOS this uses osascript's
// built-in administrator prompt, which keeps the password out of our process.
func StartElevated(exePath, specPath string) (*Process, error) {
	if IsElevated() {
		return StartDirect(exePath, HelperFlag, specPath, PersistentFlag)
	}
	// Do not let do shell script capture the helper's kernel stdout, which
	// would accumulate in osascript and could grow without bound.
	shellCmd := shQuote(exePath) + " " + shQuote(HelperFlag) + " " + shQuote(specPath) + " " + PersistentFlag + " >/dev/null 2>&1"
	// do shell script blocks for the lifetime of the helper, so raise
	// AppleScript's default timeout; otherwise the kernel is killed after a
	// few minutes of normal use.
	script := "with timeout of 604800 seconds\n" +
		"do shell script " + appleScriptQuote(shellCmd) + " with administrator privileges\n" +
		"end timeout"
	return startProcess(exec.Command("/usr/bin/osascript", "-e", script))
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func appleScriptQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return `"` + s + `"`
}
