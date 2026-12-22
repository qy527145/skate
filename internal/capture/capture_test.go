package capture

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCAStateAndThumbprint(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".mitmproxy")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	st := CAState()
	if st.CertExists {
		t.Fatalf("cert should not exist yet: %+v", st)
	}
	// Generate a self-signed cert in mitmproxy's location.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "mitmproxy"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(dir, "mitmproxy-ca-cert.cer")
	pemData := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(certPath, pemData, 0o600); err != nil {
		t.Fatal(err)
	}
	st = CAState()
	if !st.CertExists || st.CertPath != certPath {
		t.Fatalf("state = %+v", st)
	}
	thumb, err := certThumbprint(certPath)
	if err != nil || len(thumb) != 40 {
		t.Fatalf("thumb=%q err=%v", thumb, err)
	}
}

func TestFindMitmwebExplicit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	if got := FindMitmweb("/nonexistent/mitmweb"); got != "" {
		t.Fatalf("FindMitmweb(nonexistent) = %q", got)
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "mitmweb")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho mitmweb 11.0.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FindMitmweb(fake); got != fake {
		t.Fatalf("FindMitmweb(fake) = %q", got)
	}
}

func TestStatusNoProcess(t *testing.T) {
	m := NewManager()
	st := m.Status("/bin/echo", 1, 2)
	if st.Running || st.PID != 0 || st.Port != 1 || st.ReentryPort != 2 {
		t.Fatalf("status = %+v", st)
	}
	if !strings.HasPrefix(st.WebURL, "http://127.0.0.1:") {
		t.Fatalf("web url = %q", st.WebURL)
	}
}
