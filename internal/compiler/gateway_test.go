package compiler

import (
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"testing"

	"skate/internal/strategy"
)

func expectedGatewayTUNName() string {
	if runtime.GOOS == "darwin" {
		return ""
	}
	return DefaultGatewayTUNName
}

func TestCompileGatewayMihomo(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	opts := baseOpts()
	opts.TUN = true
	opts.Gateway = &GatewayConfig{
		Interfaces:        []string{"br-lan", "docker0"},
		ExcludeInterfaces: []string{"eth0"},
		ExcludeCIDRs:      []string{"192.168.1.0/24", "224.0.0.0/4"},
	}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Gateway == nil {
		t.Fatal("result Gateway is nil")
	}
	if res.Gateway.TUNName != expectedGatewayTUNName() || res.Gateway.DNSIPv4 != "198.18.0.2" {
		t.Fatalf("gateway info = %+v", res.Gateway)
	}
	pc := parseYAML(t, res.Config)
	if expectedGatewayTUNName() == "" {
		if _, ok := pc.Tun["device"]; ok {
			t.Fatalf("device should be omitted on macOS: %v", pc.Tun["device"])
		}
	} else if pc.Tun["device"] != expectedGatewayTUNName() {
		t.Fatalf("tun device = %v", pc.Tun["device"])
	}
	if _, ok := pc.Tun["include-interface"]; ok {
		t.Fatalf("include-interface should not be set: %#v", pc.Tun["include-interface"])
	}
	if !slices.Contains(anyStrings(pc.Tun["exclude-interface"]), "eth0") {
		t.Fatalf("exclude-interface = %#v", pc.Tun["exclude-interface"])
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
		Interfaces:        []string{"br-lan", "eth1", "docker0"},
		ExcludeInterfaces: []string{"eth0"},
		ExcludeCIDRs:      []string{"192.168.50.0/24"},
	}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Gateway == nil || res.Gateway.DNSIPv4 != "172.19.0.2" || res.Gateway.TUNName != expectedGatewayTUNName() {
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
	if expectedGatewayTUNName() == "" {
		if _, ok := tun["interface_name"]; ok {
			t.Fatalf("interface_name should be omitted on macOS: %v", tun["interface_name"])
		}
	} else if tun["interface_name"] != expectedGatewayTUNName() {
		t.Fatalf("interface_name = %v", tun["interface_name"])
	}
	if _, ok := tun["include_interface"]; ok {
		t.Fatalf("include_interface should not be set: %#v", tun["include_interface"])
	}
	if !slices.Contains(anyStrings(tun["exclude_interface"]), "eth0") {
		t.Fatalf("exclude_interface = %#v", tun["exclude_interface"])
	}
	if !slices.Contains(anyStrings(tun["route_exclude_address"]), "192.168.50.0/24") {
		t.Fatalf("route_exclude_address = %#v", tun["route_exclude_address"])
	}
}

func TestCompileGatewayAllocatedPlanBothKernels(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	for _, kernel := range []string{KernelMihomo, KernelSingBox} {
		opts := baseOpts()
		opts.Kernel = kernel
		if kernel == KernelSingBox {
			opts.RuleSetDir = t.TempDir()
			opts.GeoDir = t.TempDir()
		}
		opts.TUN = true
		opts.Gateway = &GatewayConfig{
			Interfaces:        []string{"br-lan"},
			ExcludeInterfaces: []string{"eth0"},
			ExcludeCIDRs:      []string{"192.168.31.0/24"},
		}
		opts.GatewayPlan = &GatewayPlan{
			TUNIPv4:  "10.255.255.1/30",
			TUNIPv6:  "fd73:6b61:7465:0::1/126",
			FakeIPv4: "100.64.0.0/16",
			FakeIPv6: "fd73:6b61:7465:8000::/96",
		}
		res, err := CompileStrategy(st, testNodes(), opts)
		if err != nil {
			t.Fatalf("%s: %v", kernel, err)
		}
		if res.Gateway == nil {
			t.Fatalf("%s: Gateway nil", kernel)
		}
		if kernel == KernelSingBox && res.TUNIPv6 != "fd73:6b61:7465:0::1/126" {
			t.Fatalf("sing-box: TUNIPv6 = %q", res.TUNIPv6)
		}
		if res.FakeIPv6 != "fd73:6b61:7465:8000::/96" {
			t.Fatalf("%s: FakeIPv6 = %q", kernel, res.FakeIPv6)
		}
		if kernel == KernelMihomo {
			if res.FakeIPv4 != "100.64.0.0/16" {
				t.Fatalf("mihomo FakeIPv4 = %q", res.FakeIPv4)
			}
			if res.Gateway.DNSIPv4 != "100.64.0.2" || res.Gateway.DNSIPv6 != "fd73:6b61:7465:8000::2" {
				t.Fatalf("mihomo DNS addrs = %s %s", res.Gateway.DNSIPv4, res.Gateway.DNSIPv6)
			}
			if !strings.Contains(string(res.Config), "ipv6: true") || !strings.Contains(string(res.Config), "fake-ip-range: 100.64.0.1/16") || !strings.Contains(string(res.Config), "fake-ip-range6: fd73:6b61:7465:8000::1/96") {
				t.Fatalf("mihomo ipv6/fake-ip config missing:\n%s", res.Config)
			}
		} else {
			if res.Gateway.DNSIPv4 != "10.255.255.2" || res.Gateway.DNSIPv6 != "fd73:6b61:7465::2" {
				t.Fatalf("sing-box DNS addrs = %s %s", res.Gateway.DNSIPv4, res.Gateway.DNSIPv6)
			}
			var cfg map[string]any
			if err := json.Unmarshal(res.Config, &cfg); err != nil {
				t.Fatal(err)
			}
			inbounds := cfg["inbounds"].([]any)
			var tun map[string]any
			for _, raw := range inbounds {
				ib := raw.(map[string]any)
				if ib["type"] == "tun" {
					tun = ib
				}
			}
			addrs := tun["address"].([]any)
			if len(addrs) != 2 || addrs[0] != "10.255.255.1/30" || addrs[1] != "fd73:6b61:7465:0::1/126" {
				t.Fatalf("sing-box tun addresses = %#v", tun["address"])
			}
			dns := cfg["dns"].(map[string]any)
			var fake map[string]any
			for _, raw := range dns["servers"].([]any) {
				srv := raw.(map[string]any)
				if srv["type"] == "fakeip" {
					fake = srv
				}
			}
			if fake == nil || fake["inet4_range"] != "100.64.0.0/16" || fake["inet6_range"] != "fd73:6b61:7465:8000::/96" {
				t.Fatalf("sing-box fakeip server = %#v", fake)
			}
		}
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
