//go:build windows

package capture

import (
	"fmt"
	"os/exec"
	"strings"
)

func caSupported() bool { return true }

func platformTrusted(certPath, thumbprint string) bool {
	if thumbprint == "" {
		return false
	}
	return exec.Command("certutil", "-user", "-verifystore", "Root", thumbprint).Run() == nil
}

func platformInstallCA(certPath, thumbprint string) error {
	out, err := exec.Command("certutil", "-user", "-addstore", "Root", certPath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("安装证书失败：%s", strings.TrimSpace(string(out)))
	}
	return nil
}

func platformUninstallCA(certPath, thumbprint string) error {
	if thumbprint == "" {
		return fmt.Errorf("找不到 mitmproxy 证书，无法移除")
	}
	out, err := exec.Command("certutil", "-user", "-delstore", "Root", thumbprint).CombinedOutput()
	if err != nil {
		return fmt.Errorf("移除证书失败：%s", strings.TrimSpace(string(out)))
	}
	return nil
}
