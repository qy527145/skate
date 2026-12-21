//go:build !windows

package kernelhost

// MaybeRunService handles the Windows helper service flag. On other
// platforms the flag is not used.
func MaybeRunService(args []string) (bool, error) { return false, nil }

// MaybeInstallService handles the Windows service installer flag.
func MaybeInstallService(args []string) (bool, error) { return false, nil }

// StartServiceHelper is only available on Windows.
func StartServiceHelper(dataDir, exePath, specPath string) (int, error) {
	return 0, ErrServiceUnavailable
}
