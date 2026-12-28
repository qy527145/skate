package compiler

import (
	"encoding/json"
	"slices"
	"testing"

	"skate/internal/strategy"
)

func TestCompileGatewayMihomo(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	opts := baseOpts()
	opts.TUN = true
	opts.Gateway = &GatewayConfig{
		Interfaces:   []string{"br-lan"},
		ExcludeCIDRs: []string{"192.168.1.0/24", "224.0.0.0/4"},
	}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Gateway == nil {
		t.Fatal("result Gateway is nil")
	}
	if res.Gateway.TUNName != "skate0" || res.Gateway.DNSIPv4 != "198.18.0.2" {
		t.Fatalf("gateway info = %+v", res.Gateway)
	}
	pc := parseYAML(t, res.Config)
	if pc.Tun["device"] != "skate0" {
		t.Fatalf("tun device = %v", pc.Tun["device"])
	}
	if !slices.Contains(anyStrings(pc.Tun["include-interface"]), "br-lan") {
		t.Fatalf("include-interface = %#v", pc.Tun["include-interface"])
	}
	if !slices.Contains(anyStrings(pc.Tun["route-exclude-address"]), "192.168.1.0/24") {
		t.Fatalf("route-exclude-address = %#v", pc.Tun["route-exclude-address"])
	}
}

func anyStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestCompileGatewaySingBox(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	opts := baseOpts()
	opts.Kernel = KernelSingBox
	opts.TUN = true
	opts.Gateway = &GatewayConfig{
		Interfaces:   []string{"br-lan", "eth1"},
		ExcludeCIDRs: []string{"192.168.50.0/24"},
	}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Gateway == nil || res.Gateway.DNSIPv4 != "172.19.0.2" || res.Gateway.TUNName != "skate0" {
		t.Fatalf("gateway info = %+v", res.Gateway)
	}
	var cfg map[string]any
	if err := json.Unmarshal(res.Config, &cfg); err != nil {
		t.Fatal(err)
	}
	inbounds, _ := cfg["inbounds"].([]any)
	var tun map[string]any
	for _, raw := range inbounds {
		ib, _ := raw.(map[string]any)
		if ib["type"] == "tun" {
			tun = ib
		}
	}
	if tun == nil {
		t.Fatal("tun inbound missing")
	}
	if tun["interface_name"] != "skate0" {
		t.Fatalf("interface_name = %v", tun["interface_name"])
	}
	if !slices.Contains(anyStrings(tun["include_interface"]), "br-lan") || !slices.Contains(anyStrings(tun["include_interface"]), "eth1") {
		t.Fatalf("include_interface = %#v", tun["include_interface"])
	}
	if !slices.Contains(anyStrings(tun["route_exclude_address"]), "192.168.50.0/24") {
		t.Fatalf("route_exclude_address = %#v", tun["route_exclude_address"])
	}
}

func TestGatewayValidation(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	opts := baseOpts()
	opts.Gateway = &GatewayConfig{Interfaces: []string{"br-lan"}}
	if _, err := CompileStrategy(st, testNodes(), opts); err == nil {
		t.Fatal("expected error when gateway is enabled without TUN")
	}

	opts.TUN = true
	opts.Gateway = &GatewayConfig{}
	if _, err := CompileStrategy(st, testNodes(), opts); err == nil {
		t.Fatal("expected error without interfaces")
	}

	opts.Kernel = KernelSingBox
	opts.Gateway = &GatewayConfig{Interfaces: []string{"br-lan"}, ExcludeCIDRs: []string{"172.16.0.0/12"}}
	if _, err := CompileStrategy(st, testNodes(), opts); err == nil {
		t.Fatal("expected error when excluded CIDR contains the gateway DNS address")
	}
}
