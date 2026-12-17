package mihomo

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"skate/internal/node"
)

func testNode(id string, proto string, port int) node.Node {
	n := node.Node{
		ID:       id,
		Name:     id,
		Protocol: proto,
		Server:   "127.0.0.1",
		Port:     port,
		Enabled:  true,
		TLS:      node.TLS{Enabled: true, SNI: "sni.example.com", Insecure: true, Fingerprint: "chrome", ALPN: []string{"h2", "http/1.1"}},
	}
	switch proto {
	case node.ProtoVLESS:
		n.UUID = "11111111-2222-3333-4444-555555555555"
		n.Flow = "xtls-rprx-vision"
		n.Transport = node.Transport{Type: "ws", Path: "/ray", Host: "cdn.example.com"}
	case node.ProtoVMess:
		n.UUID = "11111111-2222-3333-4444-555555555555"
		n.AlterID = 1
		n.Security = "auto"
		n.Transport = node.Transport{Type: "grpc", ServiceName: "svc"}
	case node.ProtoTrojan:
		n.Password = "pw"
		n.Transport = node.Transport{Type: "h2", Host: "h2.example.com", Path: "/h2"}
	case node.ProtoSS:
		n.Method = "aes-256-gcm"
		n.Password = "pw"
	case node.ProtoHysteria2:
		n.Password = "pw"
		n.Extra = map[string]any{"obfs": "salamander", "obfsPassword": "op", "upMbps": "50", "downMbps": "100"}
	case node.ProtoTUIC:
		n.UUID = "11111111-2222-3333-4444-555555555555"
		n.Password = "pw"
		n.Extra = map[string]any{"congestionControl": "bbr"}
	case node.ProtoAnyTLS:
		n.Password = "pw"
	case node.ProtoSocks:
		n.Extra = map[string]any{"username": "u"}
		n.Password = "p"
	case node.ProtoHTTP:
		n.Extra = map[string]any{"username": "u"}
		n.Password = "p"
	}
	return n
}

func TestCompileProducesExpectedKernelConfig(t *testing.T) {
	protos := []string{node.ProtoVLESS, node.ProtoVMess, node.ProtoTrojan, node.ProtoSS, node.ProtoHysteria2, node.ProtoTUIC, node.ProtoAnyTLS, node.ProtoSocks, node.ProtoHTTP}
	nodes := make([]node.Node, 0, len(protos)+3)
	for i, p := range protos {
		nodes = append(nodes, testNode(p, p, 1000+i))
	}
	dup := testNode("dup1", node.ProtoVLESS, 2001)
	dup.Name = "DIRECT"
	dup2 := testNode("dup2", node.ProtoVLESS, 2002)
	dup2.Name = "DIRECT"
	dup3 := testNode("dup3", node.ProtoVLESS, 2003)
	dup3.Name = "代理"
	nodes = append(nodes, dup, dup2, dup3)

	plan, err := Compile(nodes, CompileOptions{
		Mode:       StrategyRule,
		MixedPort:  7890,
		ProbePort:  7891,
		Controller: "127.0.0.1:9090",
		Secret:     "s3cret",
		TestURL:    "http://test.local/204",
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Mode != StrategyRule || plan.MixedPort != 7890 || plan.ProbePort != 7891 {
		t.Fatalf("plan: %+v", plan)
	}
	if got := plan.KernelNames["vless"]; got != "vless" {
		t.Fatalf("vless name = %q", got)
	}
	for _, id := range []string{"dup1", "dup2", "dup3"} {
		name := plan.KernelNames[id]
		if name == "" || strings.EqualFold(name, "DIRECT") || name == GroupProxy {
			t.Fatalf("%s allocated reserved name %q", id, name)
		}
	}
	if len(plan.KernelNames) != len(nodes) {
		t.Fatalf("kernel names = %d, want %d", len(plan.KernelNames), len(nodes))
	}
	// All allocated names must be unique.
	seen := map[string]bool{}
	for id, n := range plan.KernelNames {
		if seen[n] {
			t.Fatalf("duplicate kernel name %q (%s)", n, id)
		}
		seen[n] = true
	}

	var raw map[string]any
	if err := yaml.Unmarshal(plan.Config, &raw); err != nil {
		t.Fatalf("yaml: %v", err)
	}
	if raw["allow-lan"] != false || raw["external-controller"] != "127.0.0.1:9090" || raw["secret"] != "s3cret" {
		t.Fatalf("top-level: %v", raw)
	}
	proxies := raw["proxies"].([]any)
	if len(proxies) != len(nodes) {
		t.Fatalf("proxies = %d", len(proxies))
	}
	byName := map[string]map[string]any{}
	for _, p := range proxies {
		pm := p.(map[string]any)
		byName[pm["name"].(string)] = pm
	}
	check := func(id string, want map[string]any) {
		t.Helper()
		pm := byName[plan.KernelNames[id]]
		if pm == nil {
			t.Fatalf("missing proxy for %s", id)
		}
		for k, v := range want {
			got := pm[k]
			switch wv := v.(type) {
			case map[string]any:
				gm, ok := got.(map[string]any)
				if !ok {
					t.Fatalf("%s: %s = %#v, want map %v", id, k, got, v)
				}
				for kk, vv := range wv {
					if fmt.Sprint(gm[kk]) != fmt.Sprint(vv) {
						t.Fatalf("%s: %s.%s = %#v, want %#v", id, k, kk, gm[kk], vv)
					}
				}
			default:
				if fmt.Sprint(got) != fmt.Sprint(v) {
					t.Fatalf("%s: %s = %#v, want %#v", id, k, got, v)
				}
			}
		}
	}
	check("vless", map[string]any{"type": "vless", "uuid": "11111111-2222-3333-4444-555555555555", "flow": "xtls-rprx-vision", "tls": true, "servername": "sni.example.com", "skip-cert-verify": true, "client-fingerprint": "chrome", "network": "ws", "ws-opts": map[string]any{"path": "/ray", "headers": map[string]string{"Host": "cdn.example.com"}}})
	check("vmess", map[string]any{"type": "vmess", "alterId": 1, "cipher": "auto", "network": "grpc", "grpc-opts": map[string]any{"grpc-service-name": "svc"}})
	check("trojan", map[string]any{"type": "trojan", "password": "pw", "sni": "sni.example.com", "network": "h2", "h2-opts": map[string]any{"path": "/h2"}})
	check("ss", map[string]any{"type": "ss", "cipher": "aes-256-gcm", "password": "pw"})
	check("hysteria2", map[string]any{"type": "hysteria2", "password": "pw", "obfs": "salamander", "obfs-password": "op", "up": "50", "down": "100"})
	check("tuic", map[string]any{"type": "tuic", "uuid": "11111111-2222-3333-4444-555555555555", "congestion-controller": "bbr", "sni": "sni.example.com"})
	check("anytls", map[string]any{"type": "anytls", "password": "pw", "sni": "sni.example.com"})
	check("socks", map[string]any{"type": "socks5", "username": "u", "password": "p"})
	check("http", map[string]any{"type": "http", "username": "u", "password": "p", "tls": true, "sni": "sni.example.com"})

	groups := raw["proxy-groups"].([]any)
	if len(groups) != 4 {
		t.Fatalf("groups = %d, want 4 (proxy, auto, fallback, probe)", len(groups))
	}
	groupByName := map[string]map[string]any{}
	for _, g := range groups {
		gm := g.(map[string]any)
		groupByName[gm["name"].(string)] = gm
	}
	for _, name := range []string{GroupProxy, GroupAuto, GroupFallback, ProbeGroupName} {
		g := groupByName[name]
		if g == nil {
			t.Fatalf("missing group %q", name)
		}
		if len(g["proxies"].([]any)) != len(nodes) {
			t.Fatalf("group %q members = %d", name, len(g["proxies"].([]any)))
		}
	}
	if groupByName[GroupAuto]["type"] != "url-test" || groupByName[GroupAuto]["url"] != "http://test.local/204" {
		t.Fatalf("auto group: %v", groupByName[GroupAuto])
	}
	if groupByName[GroupFallback]["type"] != "fallback" {
		t.Fatalf("fallback group: %v", groupByName[GroupFallback])
	}
	if groupByName[ProbeGroupName]["hidden"] != true {
		t.Fatalf("probe group should be hidden")
	}

	rules := raw["rules"].([]any)
	if rules[len(rules)-1] != "MATCH,"+GroupAuto {
		t.Fatalf("last rule = %v", rules[len(rules)-1])
	}
	listeners := raw["listeners"].([]any)
	if len(listeners) != 1 {
		t.Fatalf("listeners = %v", listeners)
	}
	l := listeners[0].(map[string]any)
	if l["name"] != ProbeListenerName || l["type"] != "mixed" || l["listen"] != "127.0.0.1" || l["proxy"] != ProbeGroupName || fmt.Sprint(l["port"]) != "7891" {
		t.Fatalf("probe listener: %v", l)
	}
	if raw["mixed-port"] != 7890 || raw["bind-address"] != "127.0.0.1" {
		t.Fatalf("mixed port config: %v", raw)
	}
}

func TestCompileModesAndErrors(t *testing.T) {
	n := testNode("a", node.ProtoVLESS, 443)
	cases := []struct {
		mode      StrategyMode
		wantGroup []string
		wantRules int
	}{
		{StrategyRule, []string{GroupProxy, GroupAuto, GroupFallback}, 7},
		{StrategyGlobal, []string{GroupAll}, 1},
		{StrategyDirect, nil, 1},
	}
	for _, tc := range cases {
		plan, err := Compile([]node.Node{n}, CompileOptions{Mode: tc.mode, MixedPort: 7890, ProbePort: 7891, Controller: "127.0.0.1:9090"})
		if err != nil {
			t.Fatalf("%s: %v", tc.mode, err)
		}
		if fmt.Sprint(plan.Groups) != fmt.Sprint(tc.wantGroup) {
			t.Fatalf("%s groups = %v, want %v", tc.mode, plan.Groups, tc.wantGroup)
		}
		var raw map[string]any
		_ = yaml.Unmarshal(plan.Config, &raw)
		if got := len(raw["rules"].([]any)); got != tc.wantRules {
			t.Fatalf("%s rules = %d, want %d: %v", tc.mode, got, tc.wantRules, raw["rules"])
		}
	}

	if _, err := Compile(nil, CompileOptions{MixedPort: 7890, ProbePort: 7891, Controller: "127.0.0.1:9090"}); err == nil {
		t.Fatal("expected error for no nodes")
	}
	if _, err := Compile([]node.Node{n}, CompileOptions{MixedPort: 7890, ProbePort: 7890, Controller: "127.0.0.1:9090"}); err == nil {
		t.Fatal("expected error for identical ports")
	}
	if _, err := Compile([]node.Node{{ID: "bad", Name: "bad", Protocol: node.ProtoVLESS, Server: "x", Port: 0}}, CompileOptions{MixedPort: 7890, ProbePort: 7891, Controller: "127.0.0.1:9090"}); err == nil {
		t.Fatal("expected error for invalid node")
	}
}

func TestCompileProbeOnly(t *testing.T) {
	plan, err := Compile([]node.Node{testNode("a", node.ProtoVLESS, 443)}, CompileOptions{
		ProbeOnly: true, ProbePort: 7891, Controller: "127.0.0.1:9090",
	})
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	_ = yaml.Unmarshal(plan.Config, &raw)
	if _, ok := raw["mixed-port"]; ok {
		t.Fatalf("probe-only config should not open the mixed port: %v", raw["mixed-port"])
	}
	if groups := raw["proxy-groups"].([]any); len(groups) != 1 || groups[0].(map[string]any)["name"] != ProbeGroupName {
		t.Fatalf("probe-only groups: %v", groups)
	}
}

func TestCompileSSPlugins(t *testing.T) {
	n := testNode("ss", node.ProtoSS, 8388)
	n.Plugin = "obfs-local"
	n.PluginOpt = "obfs=http;obfs-host=bing.com"
	m, err := proxyConfig(n, "ss")
	if err != nil {
		t.Fatal(err)
	}
	if m["plugin"] != "obfs" {
		t.Fatalf("plugin = %v", m["plugin"])
	}
	opts := m["plugin-opts"].(map[string]any)
	if opts["mode"] != "http" || opts["host"] != "bing.com" {
		t.Fatalf("plugin opts = %v", opts)
	}

	n.Plugin = "v2ray-plugin"
	n.PluginOpt = "mode=websocket;tls;host=cdn.example.com;path=/ws"
	m, _ = proxyConfig(n, "ss")
	opts = m["plugin-opts"].(map[string]any)
	if opts["mode"] != "websocket" || opts["tls"] != true || opts["host"] != "cdn.example.com" || opts["path"] != "/ws" {
		t.Fatalf("v2ray plugin opts = %v", opts)
	}
}

// fakeHTTPProxy is a minimal HTTP CONNECT proxy that answers the tunneled
// request itself, tagging each response with its label so tests can see
// which node handled the traffic.
func fakeHTTPProxy(t *testing.T, label string) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serveFakeProxyConn(c, label)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func serveFakeProxyConn(c net.Conn, label string) {
	defer c.Close()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	if req.Method != http.MethodConnect {
		io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
	inner, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	if inner.Method == http.MethodHead {
		io.WriteString(c, "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n")
		return
	}
	body := "via " + label
	fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
}

func proxyThrough(t *testing.T, localProxyPort int, target string) string {
	t.Helper()
	pu, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", localProxyPort))
	client := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(pu), DisableKeepAlives: true},
		Timeout:   5 * time.Second,
	}
	resp, err := client.Get(target)
	if err != nil {
		t.Fatalf("request via proxy %d: %v", localProxyPort, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Logf("proxy %d target %s status %s body %q", localProxyPort, target, resp.Status, string(b))
	}
	return string(b)
}

func TestEmbeddedProbeListenerUsesHiddenGroup(t *testing.T) {
	nodes := []node.Node{
		{ID: "a", Name: "节点 A", Protocol: node.ProtoHTTP, Server: "127.0.0.1", Port: fakeHTTPProxy(t, "A"), Enabled: true},
		{ID: "b", Name: "节点 B", Protocol: node.ProtoHTTP, Server: "127.0.0.1", Port: fakeHTTPProxy(t, "B"), Enabled: true},
	}
	ctrlPort := freePort(t)
	probePort := freePort(t)
	plan, err := Compile(nodes, CompileOptions{
		ProbeOnly:  true,
		ProbePort:  probePort,
		Controller: fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		Secret:     "secret",
		TestURL:    "http://test.local/204",
	})
	if err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{HomeDir: t.TempDir(), ControllerAddr: plan.Controller, Secret: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	if err := rt.Start(plan.Config); err != nil {
		t.Fatalf("start: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rt.WaitReady(ctx); err != nil {
		t.Fatalf("ready: %v", err)
	}

	if got := proxyThrough(t, probePort, "http://target.invalid/"); got != "via A" {
		t.Fatalf("default probe selection = %q, want via A", got)
	}
	if err := rt.Select(ctx, ProbeGroupName, plan.KernelNames["b"]); err != nil {
		t.Fatalf("select b: %v", err)
	}
	if got := proxyThrough(t, probePort, "http://target.invalid/"); got != "via B" {
		t.Fatalf("after select b = %q, want via B", got)
	}
	now, err := rt.GroupNow(ctx, ProbeGroupName)
	if err != nil || now != plan.KernelNames["b"] {
		t.Fatalf("group now = %q, %v", now, err)
	}
	delay, err := rt.Delay(ctx, plan.KernelNames["a"], "http://test.local/204", 3*time.Second)
	if err != nil || delay <= 0 {
		t.Fatalf("delay = %d, %v", delay, err)
	}
	proxies, err := rt.Proxies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := proxies[ProbeGroupName]; !ok {
		t.Fatalf("probe group not in /proxies")
	}
	if _, ok := proxies[plan.KernelNames["a"]]; !ok {
		t.Fatalf("node not in /proxies")
	}

	// No stray config.yaml in the working directory.
	if _, err := os.Stat("config.yaml"); err == nil {
		t.Fatal("runtime must not create config.yaml in the process working directory")
	}
}

func TestEmbeddedRuntimeWithCompiledConfig(t *testing.T) {
	nodes := []node.Node{
		{ID: "a", Name: "节点 A", Protocol: node.ProtoHTTP, Server: "127.0.0.1", Port: fakeHTTPProxy(t, "A"), Enabled: true},
	}
	ctrlPort := freePort(t)
	mixedPort := freePort(t)
	probePort := freePort(t)
	plan, err := Compile(nodes, CompileOptions{
		Mode:       StrategyGlobal,
		MixedPort:  mixedPort,
		ProbePort:  probePort,
		Controller: fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		Secret:     "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{HomeDir: t.TempDir(), ControllerAddr: plan.Controller, Secret: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	if err := rt.Start(plan.Config); err != nil {
		t.Fatalf("start: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rt.WaitReady(ctx); err != nil {
		t.Fatalf("ready: %v", err)
	}
	if got := proxyThrough(t, mixedPort, "http://target.invalid/"); got != "via A" {
		t.Fatalf("through mixed port = %q", got)
	}
	proxies, err := rt.Proxies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g, ok := proxies[GroupAll]
	if !ok || g.Now != plan.KernelNames["a"] {
		t.Fatalf("group %q = %+v", GroupAll, g)
	}
}
