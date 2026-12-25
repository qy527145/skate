package singbox

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"

	"skate/internal/core/clashapi"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

func testConfig(mixedPort, ctrlPort int, secret string) []byte {
	cfg := map[string]any{
		"log": map[string]any{"level": "info"},
		"inbounds": []any{
			map[string]any{
				"type":        "mixed",
				"tag":         MixedInboundTag,
				"listen":      "127.0.0.1",
				"listen_port": mixedPort,
			},
		},
		"outbounds": []any{
			map[string]any{"type": "direct", "tag": "direct-out"},
		},
		"route": map[string]any{
			"final": "direct-out",
		},
		"experimental": map[string]any{
			"clash_api": map[string]any{
				"external_controller": fmt.Sprintf("127.0.0.1:%d", ctrlPort),
				"secret":              secret,
			},
		},
	}
	b, _ := json.Marshal(cfg)
	return b
}

func skipWithoutClashAPI(t *testing.T) {
	t.Helper()
	if !ClashAPIEnabled {
		t.Skip("sing-box Clash API requires -tags with_clash_api")
	}
}

func TestRuntimeStartStopAndController(t *testing.T) {
	skipWithoutClashAPI(t)
	mixedPort := freePort(t)
	ctrlPort := freePort(t)
	rt, err := New(Options{
		HomeDir:        t.TempDir(),
		ControllerAddr: fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		Secret:         "s3cr3t",
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(mixedPort, ctrlPort, "s3cr3t")
	if err := rt.Start(cfg); err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := rt.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	ver, err := rt.Client.Version(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ver == "" {
		t.Fatal("empty version")
	}
	proxies, err := rt.Proxies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := proxies["direct-out"]; !ok {
		t.Fatalf("missing direct-out in %v", proxies)
	}
	// Traffic stream should produce at least the initial sample.
	tctx, tcancel := context.WithCancel(ctx)
	defer tcancel()
	stream, err := rt.Traffic(tctx)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-stream:
	case <-time.After(4 * time.Second):
		t.Fatal("no traffic sample")
	}
	// Mixed inbound must accept connections through the local proxy.
	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", mixedPort))
	srv := &http.Server{Addr: "127.0.0.1:0", Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	defer srv.Close()
	client := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
		Timeout:   5 * time.Second,
	}
	resp, err := client.Get("http://" + ln.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if err := rt.Stop(); err != nil {
		t.Fatal(err)
	}
	if rt.Running() {
		t.Fatal("still running after Stop")
	}
}

func TestReloadKeepsOldConfigOnParseError(t *testing.T) {
	skipWithoutClashAPI(t)
	mixedPort := freePort(t)
	ctrlPort := freePort(t)
	rt, err := New(Options{
		HomeDir:        t.TempDir(),
		ControllerAddr: fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		Secret:         "sec",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Start(testConfig(mixedPort, ctrlPort, "sec")); err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rt.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rt.Reload([]byte(`{"inbounds":[{"type":"nope"}]}`)); err == nil {
		t.Fatal("expected parse error")
	}
	if !rt.Running() {
		t.Fatal("runtime stopped after failed reload")
	}
	if _, err := rt.Client.Version(ctx); err != nil {
		t.Fatalf("controller unreachable after failed reload: %v", err)
	}
	// Successful reload with a changed config.
	cfg2 := testConfig(freePort(t), ctrlPort, "sec")
	if err := rt.Reload(cfg2); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Client.Version(ctx); err != nil {
		t.Fatalf("controller unreachable after reload: %v", err)
	}
	_ = clashapi.DefaultTestURL
}

func TestOptionalQUICOutboundAvailable(t *testing.T) {
	skipWithoutClashAPI(t)
	cfg := []byte(`{"outbounds":[{"type":"hysteria2","tag":"hy2","server":"example.com","server_port":443,"password":"secret","tls":{"enabled":true,"server_name":"example.com"}}]}`)
	opts, err := ParseOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := include.Context(context.Background())
	inst, err := box.New(box.Options{Context: ctx, Options: opts})
	if err != nil {
		t.Fatalf("optional outbound unavailable (missing build tag?): %v", err)
	}
	_ = inst.Close()
}

// TestConnectionsNormalizesChains verifies sing-box chains are reordered to
// match mihomo: the final outbound comes first and the UI can read chains[0].
func TestConnectionsNormalizesChains(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"uploadTotal": 1,
			"downloadTotal": 2,
			"connections": [
				{"id": "c1", "chains": ["代理组", "节点 A"], "metadata": {"network": "tcp"}},
				{"id": "c2", "chains": ["Direct"], "metadata": {"network": "tcp"}}
			]
		}`)
	}))
	defer srv.Close()
	rt := &Runtime{Client: clashapi.New(srv.Listener.Addr().String(), "")}
	snap, err := rt.Connections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := snap.Connections[0].Chains; len(got) != 2 || got[0] != "节点 A" || got[1] != "代理组" {
		t.Fatalf("chains = %v, want node first", got)
	}
	if got := snap.Connections[1].Chains; len(got) != 1 || got[0] != "Direct" {
		t.Fatalf("single-hop chains = %v, want unchanged", got)
	}
}
