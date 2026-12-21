package kernelhost

import "errors"

// ServiceFlag switches the application binary into the Windows privileged
// kernel helper service mode (started by the Service Control Manager).
const ServiceFlag = "--skate-kernel-service"

// InstallServiceFlag runs the one-time elevated installer for the Windows
// kernel helper service.
const InstallServiceFlag = "--skate-install-service"

// ErrElevationCanceled is returned when the user dismisses the UAC prompt.
var ErrElevationCanceled = errors.New("已取消管理员授权，无法启用 TUN 模式")

// ErrServiceUnavailable is returned on platforms without the Windows helper
// service; callers fall back to the plain elevated helper launch.
var ErrServiceUnavailable = errors.New("内核辅助服务不可用")
