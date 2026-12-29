//go:build !linux && !darwin

package gateway

import "errors"

// Supported reports whether gateway mode is supported on this platform.
func Supported() bool { return false }

// RedirectSupported reports whether the TCP REDIRECT acceleration path is
// available. It is Linux-only.
func RedirectSupported() bool { return false }

func defaultRouteInterface() (string, error) {
	return "", errors.New("网关模式仅支持 Linux 与 macOS")
}

func detectLANInterfaces() ([]string, error) {
	return nil, errors.New("网关模式仅支持 Linux 与 macOS")
}
