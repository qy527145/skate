package mihomo

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestEmbeddedRuntimeStartDelayReloadStop(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello from origin")
	}))
	defer origin.Close()

	ctrlPort := freePort(t)
	mixedPort := freePort(t)
	secret := "test-secret"
	cfg := fmt.Sprintf(`mixed-port: %d
allow-lan: false
mode: rule
log-level: warning
external-controller: 127.0.0.1:%d
secret: %s
rules:
  - MATCH,DIRECT
`, mixedPort, ctrlPort, secret)

	rt, err := New(Options{
		HomeDir:        t.TempDir(),
		ControllerAddr: fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		Secret:         secret,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Start([]byte(cfg)); err != nil {
		t.Fatalf("start: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rt.WaitReady(ctx); err != nil {
		t.Fatalf("not ready: %v", err)
	}
	ver, err := rt.Version(ctx)
	if err != nil || ver == "" {
		t.Fatalf("version = %q, %v", ver, err)
	}
	t.Logf("mihomo version: %s", ver)

	// Traffic through the mixed port.
	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", mixedPort))
	client := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL), DisableKeepAlives: true},
		Timeout:   5 * time.Second,
	}
	resp, err := client.Get(origin.URL)
	if err != nil {
		t.Fatalf("through proxy: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "hello from origin" {
		t.Fatalf("body = %q", body)
	}

	// Delay API against DIRECT.
	delay, err := rt.Delay(ctx, "DIRECT", origin.URL, 3*time.Second)
	if err != nil {
		t.Fatalf("delay: %v", err)
	}
	if delay <= 0 {
		t.Fatalf("delay = %d", delay)
	}

	// Reload with a rule that rejects the origin; the origin must become unreachable.
	rejectCfg := strings.Replace(cfg, "  - MATCH,DIRECT", "  - IP-CIDR,127.0.0.1/32,REJECT\n  - MATCH,DIRECT", 1)
	if err := rt.Reload([]byte(rejectCfg)); err != nil {
		t.Fatalf("reload: %v", err)
	}
	resp, err = client.Get(origin.URL)
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("expected rejected request to return 502 from the proxy, got %s", resp.Status)
		}
	}

	// Invalid reload must keep the existing config running.
	if err := rt.Reload([]byte("mixed-port: [broken")); err == nil {
		t.Fatal("expected invalid config to fail")
	}
	if !rt.Running() {
		t.Fatal("runtime should still be running after failed reload")
	}
	if err := rt.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if rt.Running() {
		t.Fatal("runtime should be stopped")
	}
	// After stop the mixed port must not accept connections.
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", mixedPort), 200*time.Millisecond)
	if err == nil {
		c.Close()
		t.Fatal("mixed port still listening after stop")
	}
}
