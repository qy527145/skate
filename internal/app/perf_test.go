package app

import (
	"testing"
	"time"

	"skate/internal/compiler"
	"skate/internal/node"
	"skate/internal/strategy"
)

// TestNodeChangeDoesNotBlockRPC verifies that cloning or importing a node
// returns immediately and schedules the kernel reload in the background
// instead of waiting for the full compile + reload cycle.
func TestNodeChangeDoesNotBlockRPC(t *testing.T) {
	core, ns := newRuntimeTestCore(t)
	rt := NewRuntimeService(core)
	if _, err := rt.Start(strategy.BuiltinGlobalID, false); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer rt.Stop()

	nodes, _ := ns.ListNodes()
	if len(nodes) == 0 {
		t.Fatal("no nodes")
	}

	start := time.Now()
	if _, err := ns.CloneNode(nodes[0].ID); err != nil {
		t.Fatalf("clone: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("CloneNode blocked for %v", elapsed)
	}
	start = time.Now()
	if _, err := ns.ImportLinks("http://127.0.0.1:1#粘贴节点\n"); err != nil {
		t.Fatalf("import: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("ImportLinks blocked for %v", elapsed)
	}

	// The scheduled reload must eventually add the new nodes to the running
	// kernel's proxy set (debounced, so poll briefly). Two new nodes were
	// added, so the proxy count grows by at least 2.
	baseline := len(nodeProxyCount(t, rt))
	deadline := time.Now().Add(5 * time.Second)
	for {
		proxies := nodeProxyCount(t, rt)
		if len(proxies) >= baseline+2 {
			// Let any reload triggered by the last change settle before the
			// test tears the runtime down, so its background goroutine cannot
			// race with the store closing.
			time.Sleep(400 * time.Millisecond)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("reload did not pick up new nodes: proxies %d -> %d", baseline, len(proxies))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func nodeProxyCount(t *testing.T, rt *RuntimeService) map[string]node.Node {
	t.Helper()
	proxies, err := rt.Proxies()
	if err != nil {
		return nil
	}
	out := map[string]node.Node{}
	for name := range proxies {
		if name == "全部节点" || name == "直连" {
			continue
		}
		out[name] = node.Node{}
	}
	return out
}

// TestReloadSkipsUnchangedGatewayRules verifies the reload path decides
// whether gateway firewall rules need rebuilding from the compiled gateway
// config alone: a node-only recompile leaves them unchanged.
func TestReloadSkipsUnchangedGatewayRules(t *testing.T) {
	mk := func(mut func(*compiler.GatewayInfo)) *compiler.Result {
		g := &compiler.GatewayInfo{
			Interfaces:   []string{"br-lan"},
			ExcludeCIDRs: []string{"192.168.1.0/24", "10.0.0.0/8"},
			TUNName:      "skate0",
			TUNIPv4:      "10.255.255.1/30",
			TUNIPv6:      "fd73::1/126",
			DNSIPv4:      "10.255.255.2",
			DNSIPv6:      "fd73::2",
			RedirectPort: 7891,
		}
		if mut != nil {
			mut(g)
		}
		return &compiler.Result{Gateway: g}
	}
	base := mk(nil)
	// Node-only changes alter Config bytes but not the gateway rule inputs.
	same := mk(nil)
	same.Config = []byte("different kernel config bytes")
	if !gatewayConfigOf(base).Equal(gatewayConfigOf(same)) {
		t.Fatal("node-only recompile should leave gateway config equal")
	}
	if gatewayConfigOf(base).Equal(gatewayConfigOf(mk(func(g *compiler.GatewayInfo) {
		g.Interfaces = []string{"br-lan", "docker0"}
	}))) {
		t.Fatal("interface change must be detected")
	}
	if gatewayConfigOf(base).Equal(gatewayConfigOf(mk(func(g *compiler.GatewayInfo) {
		g.RedirectPort = 7892
	}))) {
		t.Fatal("redirect port change must be detected")
	}
	if gatewayConfigOf(base).Equal(gatewayConfigOf(mk(func(g *compiler.GatewayInfo) {
		g.DNSIPv4 = "10.255.255.3"
	}))) {
		t.Fatal("DNS address change must be detected")
	}
	if gatewayConfigOf(base).Equal(gatewayConfigOf(mk(func(g *compiler.GatewayInfo) {
		g.TUNIPv6 = "fd73::5/126"
	}))) {
		t.Fatal("TUN address change must be detected")
	}
	// macOS style: auto-assigned utun has an empty TUNName, which the reload
	// path treats as "always rebuild".
	mac := mk(func(g *compiler.GatewayInfo) { g.TUNName = "" })
	if gatewayConfigOf(mac).TUNName != "" {
		t.Fatal("expected empty TUNName for macOS plan")
	}
}
