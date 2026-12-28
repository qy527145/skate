//go:build !linux

package gateway

import "errors"

// Supported reports whether gateway mode is supported on this platform.
func Supported() bool { return false }

func defaultRouteInterface() (string, error) {
	return "", errors.New("网关模式仅支持 Linux")
}

func detectLANInterfaces() ([]string, error) {
	return nil, errors.New("网关模式仅支持 Linux")
}
