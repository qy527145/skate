package node

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestParseLinksVariants(t *testing.T) {
	cases := []struct {
		name string
		link string
		want func(*testing.T, Node)
	}{
		{
			name: "vless reality ws",
			link: "vless://11111111-2222-3333-4444-555555555555@example.com:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.example.com&fp=chrome&pbk=PUBKEY&sid=abcd&type=ws&host=cdn.example.com&path=%2Fws#HK%2001",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Protocol != ProtoVLESS || n.Server != "example.com" || n.Port != 443 || n.UUID != "11111111-2222-3333-4444-555555555555" {
					t.Fatalf("unexpected node: %+v", n)
				}
				if n.Name != "HK 01" || n.Flow != "xtls-rprx-vision" {
					t.Fatalf("name/flow: %+v", n)
				}
				if !n.TLS.Enabled || n.TLS.SNI != "www.example.com" || n.TLS.PublicKey != "PUBKEY" || n.TLS.ShortID != "abcd" || n.TLS.Fingerprint != "chrome" {
					t.Fatalf("tls: %+v", n.TLS)
				}
				if n.Transport.Type != "ws" || n.Transport.Host != "cdn.example.com" || n.Transport.Path != "/ws" {
					t.Fatalf("transport: %+v", n.Transport)
				}
			},
		},
		{
			name: "vless grpc tls",
			link: "vless://11111111-2222-3333-4444-555555555555@example.org:8443?security=tls&sni=example.org&type=grpc&serviceName=svc&alpn=h2,http/1.1#gRPC",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Transport.Type != "grpc" || n.Transport.ServiceName != "svc" {
					t.Fatalf("transport: %+v", n.Transport)
				}
				if !n.TLS.Enabled || len(n.TLS.ALPN) != 2 || n.TLS.ALPN[0] != "h2" {
					t.Fatalf("tls: %+v", n.TLS)
				}
			},
		},
		{
			name: "trojan basic",
			link: "trojan://secret-pw@example.com:443?sni=example.com&allowInsecure=1#Trojan%20Node",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Protocol != ProtoTrojan || n.Password != "secret-pw" || !n.TLS.Enabled || !n.TLS.Insecure {
					t.Fatalf("node: %+v", n)
				}
				if n.Name != "Trojan Node" {
					t.Fatalf("name: %q", n.Name)
				}
			},
		},
		{
			name: "vmess base64 json",
			link: "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"VM 01","add":"vm.example.com","port":"443","id":"11111111-2222-3333-4444-555555555555","aid":"0","scy":"auto","net":"ws","type":"none","host":"vm.example.com","path":"/p","tls":"tls","sni":"vm.example.com","alpn":"h2","fp":"chrome"}`)),
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Protocol != ProtoVMess || n.Name != "VM 01" || n.Server != "vm.example.com" || n.Port != 443 {
					t.Fatalf("node: %+v", n)
				}
				if n.UUID != "11111111-2222-3333-4444-555555555555" || n.Security != "auto" {
					t.Fatalf("creds: %+v", n)
				}
				if n.Transport.Type != "ws" || n.Transport.Path != "/p" || !n.TLS.Enabled || n.TLS.SNI != "vm.example.com" {
					t.Fatalf("transport/tls: %+v %+v", n.Transport, n.TLS)
				}
			},
		},
		{
			name: "vmess url form",
			link: "vmess://11111111-2222-3333-4444-555555555555@vm.example.com:10086?encryption=auto&security=tls&type=tcp#vm-url",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Protocol != ProtoVMess || n.Port != 10086 || !n.TLS.Enabled {
					t.Fatalf("node: %+v", n)
				}
			},
		},
		{
			name: "ss sip002",
			link: "ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:pa ss")) + "@ss.example.com:8388#SS-1",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Protocol != ProtoSS || n.Method != "aes-256-gcm" || n.Password != "pa ss" || n.Port != 8388 || n.Name != "SS-1" {
					t.Fatalf("node: %+v", n)
				}
			},
		},
		{
			name: "ss legacy",
			link: "ss://" + base64.StdEncoding.EncodeToString([]byte("chacha20-ietf-poly1305:pw@legacy.example.com:443")) + "#legacy",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Protocol != ProtoSS || n.Server != "legacy.example.com" || n.Port != 443 || n.Method != "chacha20-ietf-poly1305" {
					t.Fatalf("node: %+v", n)
				}
			},
		},
		{
			name: "hysteria2",
			link: "hy2://pass@hy.example.com:8443?sni=hy.example.com&insecure=1&obfs=salamander&obfs-password=op#HY2",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Protocol != ProtoHysteria2 || n.Password != "pass" || !n.TLS.Insecure || n.Extra["obfs"] != "salamander" {
					t.Fatalf("node: %+v", n)
				}
			},
		},
		{
			name: "hysteria2 default port",
			link: "hysteria2://pass@hy.example.com#HY2-default",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Port != 443 {
					t.Fatalf("port = %d", n.Port)
				}
			},
		},
		{
			name: "tuic",
			link: "tuic://11111111-2222-3333-4444-555555555555:pw@tuic.example.com:443?congestion_control=bbr&alpn=h3#TUIC",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Protocol != ProtoTUIC || n.UUID != "11111111-2222-3333-4444-555555555555" || n.Password != "pw" || n.Extra["congestionControl"] != "bbr" {
					t.Fatalf("node: %+v", n)
				}
			},
		},
		{
			name: "anytls",
			link: "anytls://pw@any.example.com:443?sni=any.example.com#AnyTLS",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Protocol != ProtoAnyTLS || n.Password != "pw" || !n.TLS.Enabled {
					t.Fatalf("node: %+v", n)
				}
			},
		},
		{
			name: "socks with auth",
			link: "socks5://user:pass@127.0.0.1:1080#local",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Protocol != ProtoSocks || n.Extra["username"] != "user" || n.Password != "pass" {
					t.Fatalf("node: %+v", n)
				}
			},
		},
		{
			name: "ipv6 host",
			link: "vless://11111111-2222-3333-4444-555555555555@[2001:db8::1]:443?security=tls&sni=v6.example.com#v6",
			want: func(t *testing.T, n Node) {
				t.Helper()
				if n.Server != "2001:db8::1" || n.Port != 443 {
					t.Fatalf("server/port: %q %d", n.Server, n.Port)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n, err := ParseLink(tc.link)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if err := n.Validate(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			tc.want(t, n)
		})
	}
}

func TestParseLinksReportsBadLines(t *testing.T) {
	text := strings.Join([]string{
		"vless://11111111-2222-3333-4444-555555555555@a.example.com:443?security=tls#A",
		"not-a-link",
		"ss://@@invalid",
		"trojan://pw@b.example.com:443#B",
	}, "\n")
	res := ParseLinks(text)
	if len(res.Nodes) != 2 {
		t.Fatalf("nodes = %d, want 2", len(res.Nodes))
	}
	if len(res.Errors) != 2 {
		t.Fatalf("errors = %d, want 2: %+v", len(res.Errors), res.Errors)
	}
	if res.Errors[0].Reason == "" || res.Errors[1].Reason == "" {
		t.Fatalf("missing reasons: %+v", res.Errors)
	}
}

func TestFingerprintStable(t *testing.T) {
	a, err := ParseLink("vless://11111111-2222-3333-4444-555555555555@Example.COM:443?security=tls#one")
	if err != nil {
		t.Fatal(err)
	}
	b := a
	b.Name = "renamed"
	b.Server = "example.com"
	if a.ComputeFingerprint() != b.ComputeFingerprint() {
		t.Fatal("fingerprint should not depend on name or host case")
	}
	c := b
	c.Port = 8443
	if a.ComputeFingerprint() == c.ComputeFingerprint() {
		t.Fatal("fingerprint should include port")
	}
}

func TestParseClash(t *testing.T) {
	yml := `
proxies:
  - name: "HK WS"
    type: vless
    server: hk.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    network: ws
    tls: true
    servername: www.example.com
    ws-opts:
      path: /ray
      headers:
        Host: cdn.example.com
  - name: "SS Node"
    type: ss
    server: ss.example.com
    port: 8388
    cipher: aes-256-gcm
    password: pw
  - name: "Broken"
    type: vless
    server: broken.example.com
`
	res, err := ParseClash(yml)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Nodes) != 2 || len(res.Errors) != 1 {
		t.Fatalf("nodes=%d errors=%d: %+v", len(res.Nodes), len(res.Errors), res.Errors)
	}
	n := res.Nodes[0]
	if n.Protocol != ProtoVLESS || n.Transport.Type != "ws" || n.Transport.Path != "/ray" || n.Transport.Host != "cdn.example.com" || n.TLS.SNI != "www.example.com" {
		t.Fatalf("node: %+v", n)
	}
}

func TestParseSingBox(t *testing.T) {
	cfg := map[string]any{
		"outbounds": []any{
			map[string]any{"type": "selector", "tag": "proxy", "outbounds": []any{"a"}},
			map[string]any{
				"type": "vless", "tag": "A", "server": "a.example.com", "server_port": 443,
				"uuid":      "11111111-2222-3333-4444-555555555555",
				"tls":       map[string]any{"enabled": true, "server_name": "a.example.com", "reality": map[string]any{"enabled": true, "public_key": "pk", "short_id": "12"}},
				"transport": map[string]any{"type": "ws", "path": "/w", "headers": map[string]any{"Host": "h.example.com"}},
			},
			map[string]any{"type": "trojan", "tag": "B", "server": "b.example.com", "server_port": 443, "password": "pw"},
		},
	}
	raw, _ := json.Marshal(cfg)
	res, err := ParseSingBox(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Nodes) != 2 {
		t.Fatalf("nodes = %d: %+v", len(res.Nodes), res.Errors)
	}
	if res.Nodes[0].Transport.Type != "ws" || res.Nodes[0].TLS.PublicKey != "pk" {
		t.Fatalf("node: %+v", res.Nodes[0])
	}
	if res.Nodes[1].Protocol != ProtoTrojan || !res.Nodes[1].TLS.Enabled {
		t.Fatalf("node: %+v", res.Nodes[1])
	}
}

func TestParseInvalidFormats(t *testing.T) {
	if _, err := ParseClash("not: [yaml"); err == nil {
		t.Fatal("expected yaml error")
	}
	if _, err := ParseClash("proxies: nope"); err == nil {
		t.Fatal("expected proxies type error")
	}
	if _, err := ParseSingBox("{bad"); err == nil {
		t.Fatal("expected json error")
	}
	if _, err := ParseSingBox(`{"outbounds":{}}`); err == nil {
		t.Fatal("expected outbounds type error")
	}
}

func TestParseLinkRejectsBadInput(t *testing.T) {
	bad := []string{
		"",
		"http://",
		"vmess://notbase64!!",
		"vless://@example.com:443#no-uuid",
		"trojan://@example.com:443#no-pw",
		"tuic://@example.com:443#none",
		"ss://@@@",
		"vless://11111111-2222-3333-4444-555555555555@example.com:99999#badport",
		"unknown://x",
	}
	for _, link := range bad {
		if n, err := ParseLink(link); err == nil {
			t.Errorf("ParseLink(%q) unexpectedly succeeded: %+v", link, n)
		}
	}
}

func ExampleParseLinks() {
	res := ParseLinks(fmt.Sprintf("trojan://pw@example.com:443#%s", "ok"))
	fmt.Println(len(res.Nodes), len(res.Errors))
	// Output: 1 0
}

func TestParseHTTPH2Transports(t *testing.T) {
	n, err := ParseLink("vless://11111111-2222-3333-4444-555555555555@a.example.com:443?security=tls&type=h2&host=h2.example.com&path=/h2#H2")
	if err != nil {
		t.Fatal(err)
	}
	if n.Transport.Type != "h2" || n.Transport.Host != "h2.example.com" || n.Transport.Path != "/h2" {
		t.Fatalf("h2 link transport: %+v", n.Transport)
	}
	n, err = ParseLink("vless://11111111-2222-3333-4444-555555555555@a.example.com:443?security=tls&type=http&host=h.example.com&path=/h#HTTP")
	if err != nil {
		t.Fatal(err)
	}
	if n.Transport.Type != "http" {
		t.Fatalf("http link transport: %+v", n.Transport)
	}
	res, err := ParseClash(`
proxies:
  - name: H2
    type: vless
    server: a.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    network: h2
    h2-opts:
      host: h2.example.com
      path: /h2
  - name: HTTP
    type: vless
    server: a.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    network: http
    http-opts:
      path:
        - /h
      headers:
        Host:
          - h.example.com
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Nodes) != 2 {
		t.Fatalf("clash nodes = %d: %+v", len(res.Nodes), res.Errors)
	}
	if res.Nodes[0].Transport.Type != "h2" || res.Nodes[0].Transport.Host != "h2.example.com" {
		t.Fatalf("clash h2 transport: %+v", res.Nodes[0].Transport)
	}
	if res.Nodes[1].Transport.Type != "http" || res.Nodes[1].Transport.Path != "/h" || res.Nodes[1].Transport.Host != "h.example.com" {
		t.Fatalf("clash http transport: %+v", res.Nodes[1].Transport)
	}
}
