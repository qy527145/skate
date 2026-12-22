//go:build !darwin && !windows

package capture

import "fmt"

func caSupported() bool { return false }

func platformTrusted(certPath, thumbprint string) bool { return false }

func platformInstallCA(certPath, thumbprint string) error {
	return fmt.Errorf("当前平台暂不支持自动安装证书")
}

func platformUninstallCA(certPath, thumbprint string) error {
	return fmt.Errorf("当前平台暂不支持自动移除证书")
}
