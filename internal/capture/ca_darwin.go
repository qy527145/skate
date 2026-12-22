//go:build darwin

package capture

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func caSupported() bool { return true }

func loginKeychain() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Keychains", "login.keychain-db")
}

func platformTrusted(certPath, thumbprint string) bool {
	// verify-cert evaluates the certificate against system and user trust
	// settings, which reflects what TLS clients actually see.
	if err := exec.Command("security", "verify-cert", "-c", certPath).Run(); err == nil {
		return true
	}
	return false
}

func platformInstallCA(certPath, thumbprint string) error {
	keychain := loginKeychain()
	if keychain == "" {
		return fmt.Errorf("无法定位登录钥匙串")
	}
	args := []string{"add-trusted-cert", "-r", "trustRoot", "-k", keychain, certPath}
	out, err := exec.Command("security", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("安装证书失败：%s", strings.TrimSpace(string(out)))
	}
	return nil
}

func platformUninstallCA(certPath, thumbprint string) error {
	keychain := loginKeychain()
	if keychain == "" {
		return fmt.Errorf("无法定位登录钥匙串")
	}
	if thumbprint == "" {
		thumbprint = strings.TrimPrefix(thumbprint, "")
	}
	var args []string
	if thumbprint != "" {
		args = []string{"delete-certificate", "-Z", thumbprint, keychain}
	} else {
		args = []string{"delete-certificate", "-c", "mitmproxy", keychain}
	}
	out, err := exec.Command("security", args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(msg, "could not be found") || strings.Contains(msg, "specified item could not be found") {
			return nil
		}
		// Fall back to deleting by common name when the exact hash is absent.
		out2, err2 := exec.Command("security", "delete-certificate", "-c", "mitmproxy", keychain).CombinedOutput()
		if err2 == nil {
			return nil
		}
		if msg == "" {
			msg = strings.TrimSpace(string(out2))
		}
		return fmt.Errorf("移除证书失败：%s", msg)
	}
	return nil
}
