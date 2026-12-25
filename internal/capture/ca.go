package capture

import (
	"crypto/sha1"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// CAStatus describes whether mitmproxy's CA certificate exists and is trusted.
type CAStatus struct {
	Supported  bool   `json:"supported"`
	CertPath   string `json:"certPath,omitempty"`
	CertExists bool   `json:"certExists"`
	Trusted    bool   `json:"trusted"`
	Error      string `json:"error,omitempty"`
}

// CACertPath returns the mitmproxy CA certificate path for the current user.
func CACertPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	base := filepath.Join(home, ".mitmproxy")
	for _, name := range []string{"mitmproxy-ca-cert.cer", "mitmproxy-ca-cert.pem", "mitmproxy-ca-cert.crt"} {
		p := filepath.Join(base, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return filepath.Join(base, "mitmproxy-ca-cert.cer")
}

// certThumbprint computes the uppercase SHA-1 thumbprint of a PEM/DER cert.
func certThumbprint(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	der := raw
	if block, _ := pem.Decode(raw); block != nil {
		der = block.Bytes
	}
	if _, err := x509.ParseCertificate(der); err != nil {
		return "", err
	}
	sum := sha1.Sum(der)
	return strings.ToUpper(hex.EncodeToString(sum[:])), nil
}

// caCacheTTL bounds how often the trust store is queried. The capture panel
// polls Status every few seconds; on Windows each query spawns certutil, so
// the answer is reused until the certificate file changes or the TTL passes.
const caCacheTTL = 30 * time.Second

var caCache struct {
	mu    sync.Mutex
	key   string
	state CAStatus
	until time.Time
}

func invalidateCACache() {
	caCache.mu.Lock()
	caCache.key = ""
	caCache.mu.Unlock()
}

// CAState checks whether the mitmproxy CA certificate exists and is trusted.
func CAState() CAStatus {
	path := CACertPath()
	st := CAStatus{Supported: caSupported(), CertPath: path}
	if path == "" {
		return st
	}
	info, err := os.Stat(path)
	if err != nil {
		return st
	}
	st.CertExists = true
	key := fmt.Sprintf("%s|%d|%d", path, info.ModTime().UnixNano(), info.Size())
	now := time.Now()
	caCache.mu.Lock()
	if caCache.key == key && now.Before(caCache.until) {
		cached := caCache.state
		caCache.mu.Unlock()
		return cached
	}
	caCache.mu.Unlock()
	thumb, err := certThumbprint(path)
	if err != nil {
		st.Error = "无法解析 mitmproxy CA 证书：" + err.Error()
		return st
	}
	st.Trusted = platformTrusted(path, thumb)
	caCache.mu.Lock()
	caCache.key = key
	caCache.state = st
	caCache.until = time.Now().Add(caCacheTTL)
	caCache.mu.Unlock()
	return st
}

// InstallCA marks the mitmproxy CA certificate as a trusted root for the
// current user. It requires the certificate to exist (run mitmweb once).
func InstallCA() error {
	if !caSupported() {
		return fmt.Errorf("当前平台暂不支持自动安装证书")
	}
	path := CACertPath()
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("未找到 mitmproxy CA 证书（%s），请先启动一次 mitmweb 生成证书", path)
	}
	thumb, err := certThumbprint(path)
	if err != nil {
		return err
	}
	if err := platformInstallCA(path, thumb); err != nil {
		return err
	}
	invalidateCACache()
	return nil
}

// UninstallCA removes the mitmproxy CA certificate from the user trust store.
func UninstallCA() error {
	if !caSupported() {
		return fmt.Errorf("当前平台暂不支持自动移除证书")
	}
	path := CACertPath()
	thumb := ""
	if _, err := os.Stat(path); err == nil {
		thumb, _ = certThumbprint(path)
	}
	if err := platformUninstallCA(path, thumb); err != nil {
		return err
	}
	invalidateCACache()
	return nil
}
