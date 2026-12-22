package capture

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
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

func TestPickFreePortSkipsOccupied(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	occupied := ln.Addr().(*net.TCPAddr).Port
	got := PickFreePort(occupied)
	if got == 0 || got == occupied || PortListening(got) {
		t.Fatalf("PickFreePort(%d) = %d, want a free port", occupied, got)
	}
	skip := PickFreePort(got, got)
	if skip == got || PortInUse(skip) {
		t.Fatalf("PickFreePort with skip = %d, want other free port", skip)
	}
}

func TestStartReassignsOccupiedPorts(t *testing.T) {
	// Occupy the requested capture port.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	occupied := ln.Addr().(*net.TCPAddr).Port

	m := NewManager()
	// Use a fake mitmweb that only records its arguments and exits; Start
	// still returns after picking free ports.
	script := filepath.Join(t.TempDir(), "mitmweb")
	body := "#!/bin/sh\necho arg \"$@\"\nexit 0\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	reentry := occupied + 1
	if err := m.Start(script, occupied, reentry); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// The fake exits immediately; check the ports chosen by Start before the
	// process is reaped.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		p, w := m.port, m.webPort
		m.mu.Unlock()
		if p != occupied && p > 0 && w > 0 && w != occupied && w != reentry && w != p {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	m.mu.Lock()
	p, w := m.port, m.webPort
	m.mu.Unlock()
	if p == occupied || p <= 0 {
		t.Fatalf("effective port = %d, want reassigned from %d", p, occupied)
	}
	if w == occupied || w == reentry || w == p {
		t.Fatalf("web port = %d, must not collide with capture %d / reentry %d", w, p, reentry)
	}
	_ = m.Stop()
}
