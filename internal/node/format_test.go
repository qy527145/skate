package node

import (
	"reflect"
	"strings"
	"testing"
)

func TestFormatLinkRoundTrip(t *testing.T) {
	uuid := "11111111-2222-3333-4444-555555555555"
	cases := []struct {
		name string
		node Node
	}{
		{
			name: "vless reality grpc",
			node: Node{
				Name: "VLESS Reality", Protocol: ProtoVLESS, Server: "a.example.com", Port: 443, UUID: uuid, Flow: "xtls-rprx-vision",
				Transport: Transport{Type: "grpc", ServiceName: "svc"},
				TLS:       TLS{Enabled: true, SNI: "www.example.com", Fingerprint: "chrome", PublicKey: "PUBKEY", ShortID: "abcd", SpiderX: "/"},
			},
		},
		{
			name: "vless ws tls",
			node: Node{
				Name: "VLESS WS", Protocol: ProtoVLESS, Server: "2001:db8::1", Port: 8443, UUID: uuid,
				Transport: Transport{Type: "ws", Host: "cdn.example.com", Path: "/ws?ed=2048"},
				TLS:       TLS{Enabled: true, SNI: "b.example.com", Insecure: true, ALPN: []string{"h2", "http/1.1"}},
			},
		},
		{
			name: "vmess ws tls",
			node: Node{
				Name: "VMess WS", Protocol: ProtoVMess, Server: "vm.example.com", Port: 443, UUID: uuid, AlterID: 0, Security: "auto",
				Transport: Transport{Type: "ws", Host: "vm.example.com", Path: "/p"},
				TLS:       TLS{Enabled: true, SNI: "vm.example.com", Fingerprint: "chrome", ALPN: []string{"h2"}},
			},
		},
		{
			name: "vmess tcp",
			node: Node{
				Name: "VMess TCP", Protocol: ProtoVMess, Server: "vm.example.com", Port: 10086, UUID: uuid,
				Transport: Transport{HeaderType: "http"},
			},
		},
		{
			name: "trojan grpc",
			node: Node{
				Name: "Trojan", Protocol: ProtoTrojan, Server: "t.example.com", Port: 443, Password: "pa:ss@word",
				Transport: Transport{Type: "grpc", ServiceName: "svc"},
				TLS:       TLS{Enabled: true, SNI: "t.example.com", Insecure: true},
			},
		},
		{
			name: "ss plugin",
			node: Node{
				Name: "SS Plugin", Protocol: ProtoSS, Server: "ss.example.com", Port: 8388, Method: "aes-256-gcm", Password: "pa ss+/=",
				Plugin: "obfs-local", PluginOpt: "obfs=http;obfs-host=example.com",
			},
		},
		{
			name: "hysteria2",
			node: Node{
				Name: "HY2", Protocol: ProtoHysteria2, Server: "hy.example.com", Port: 8443, Password: "pass",
				TLS:   TLS{Enabled: true, SNI: "hy.example.com", Insecure: true},
				Extra: map[string]any{"obfs": "salamander", "obfsPassword": "op", "ports": "1000-2000", "upMbps": "10", "downMbps": "50"},
			},
		},
		{
			name: "tuic",
			node: Node{
				Name: "TUIC", Protocol: ProtoTUIC, Server: "tuic.example.com", Port: 443, UUID: uuid, Password: "pw",
				TLS:   TLS{Enabled: true, SNI: "tuic.example.com", ALPN: []string{"h3"}},
				Extra: map[string]any{"congestionControl": "bbr"},
			},
		},
		{
			name: "tuic uuid only",
			node: Node{
				Name: "TUIC UUID", Protocol: ProtoTUIC, Server: "tuic.example.com", Port: 443, UUID: uuid,
				TLS: TLS{Enabled: true},
			},
		},
		{
			name: "anytls",
			node: Node{
				Name: "AnyTLS", Protocol: ProtoAnyTLS, Server: "any.example.com", Port: 443, Password: "pw",
				TLS: TLS{Enabled: true, SNI: "any.example.com"},
			},
		},
		{
			name: "socks auth",
			node: Node{
				Name: "Socks", Protocol: ProtoSocks, Server: "127.0.0.1", Port: 1080, Password: "pass",
				Extra: map[string]any{"username": "user"},
			},
		},
		{
			name: "https",
			node: Node{
				Name: "HTTP", Protocol: ProtoHTTP, Server: "h.example.com", Port: 8443,
				TLS: TLS{Enabled: true},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			link, err := FormatLink(tc.node)
			if err != nil {
				t.Fatalf("format: %v", err)
			}
			if !strings.Contains(link, "://") {
				t.Fatalf("link = %q", link)
			}
			got, err := ParseLink(link)
			if err != nil {
				t.Fatalf("parse %q: %v", link, err)
			}
			want := tc.node
			// Parsers fill protocol-specific defaults that are not part of the
			// stored definition.
			if want.Protocol == ProtoAnyTLS || want.Protocol == ProtoTrojan || want.Protocol == ProtoHTTP {
				want.TLS.Enabled = true
			}
			if want.Protocol == ProtoHysteria2 || want.Protocol == ProtoTUIC {
				want.TLS.Enabled = true
			}
			if want.Security == "" && want.Protocol == ProtoVMess {
				want.Security = "auto"
			}
			if want.Protocol == ProtoSocks {
				want.Extra = map[string]any{"username": "user"}
			}
			compareNodeFields(t, got, want)
		})
	}
}

func compareNodeFields(t *testing.T, got, want Node) {
	t.Helper()
	if got.Name != want.Name || got.Protocol != want.Protocol || got.Server != want.Server || got.Port != want.Port {
		t.Fatalf("identity mismatch:\n got %+v\nwant %+v", got, want)
	}
	if got.UUID != want.UUID || got.Password != want.Password || got.Method != want.Method || got.Flow != want.Flow || got.AlterID != want.AlterID || got.Security != want.Security {
		t.Fatalf("credential mismatch:\n got %+v\nwant %+v", got, want)
	}
	if got.Plugin != want.Plugin || got.PluginOpt != want.PluginOpt {
		t.Fatalf("plugin mismatch: got %q/%q want %q/%q", got.Plugin, got.PluginOpt, want.Plugin, want.PluginOpt)
	}
	if !reflect.DeepEqual(got.Transport, want.Transport) {
		t.Fatalf("transport mismatch:\n got %+v\nwant %+v", got.Transport, want.Transport)
	}
	if !reflect.DeepEqual(got.TLS, want.TLS) {
		t.Fatalf("tls mismatch:\n got %+v\nwant %+v", got.TLS, want.TLS)
	}
	if !reflect.DeepEqual(got.Extra, want.Extra) {
		t.Fatalf("extra mismatch:\n got %#v\nwant %#v", got.Extra, want.Extra)
	}
}

func TestFormatLinkUnsupported(t *testing.T) {
	if _, err := FormatLink(Node{Name: "x", Protocol: ProtoSSR, Server: "a", Port: 1}); err == nil {
		t.Fatal("expected error for unsupported protocol")
	}
}
