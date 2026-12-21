//go:build !darwin && !linux && !windows

package kernelhost

import "errors"

// IsElevated reports whether the current process already has root privileges.
func IsElevated() bool { return false }

// StartElevated is not available on this platform.
func StartElevated(exePath, specPath string) (*Process, error) {
	return nil, errors.New("当前平台暂不支持自动提权启动 TUN，请以管理员身份运行应用")
}
