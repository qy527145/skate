package mihomo

import (
	"fmt"
	"strconv"
	"strings"

	"skate/internal/node"
)

// Names injected into every compiled configuration.
const (
	// ProbeGroupName is the hidden select group the probe listener routes
	// through. Tests switch it to the node under test.
	ProbeGroupName = "__skate_probe__"
	// ProbeListenerName is the mixed listener bound to the probe group.
	ProbeListenerName = "skate-probe"
	// RedirectListenerName is the TCP REDIRECT listener used by the gateway
	// hybrid mode (TCP via iptables REDIRECT, UDP via TUN).
	RedirectListenerName = "skate-redirect"
	// DefaultMixedPort is the preferred local mixed port.
	DefaultMixedPort = 7890
	// DefaultTestURL is the default URL used for delay and url-test probes.
	DefaultTestURL = "https://www.gstatic.com/generate_204"
)

// ProxyConfig converts one canonical node to a mihomo proxy entry.
func ProxyConfig(n node.Node, name string) (map[string]any, error) {
	m := map[string]any{
		"name":   name,
		"server": n.Server,
		"port":   n.Port,
	}
	if n.UDP {
		m["udp"] = true
	}
	switch n.Protocol {
	case node.ProtoVLESS:
		m["type"] = "vless"
		m["uuid"] = n.UUID
		if n.Flow != "" {
			m["flow"] = n.Flow
		}
		if n.TLS.Enabled {
			m["tls"] = true
		}
		applyTLSCommon(m, n.TLS, "servername")
		if n.TLS.PublicKey != "" {
			m["reality-opts"] = map[string]any{
				"public-key": n.TLS.PublicKey,
				"short-id":   n.TLS.ShortID,
			}
		}
		applyTransport(m, n.Transport)
	case node.ProtoVMess:
		m["type"] = "vmess"
		m["uuid"] = n.UUID
		m["alterId"] = n.AlterID
		cipher := n.Security
		if cipher == "" {
			cipher = "auto"
		}
		m["cipher"] = cipher
		if n.TLS.Enabled {
			m["tls"] = true
		}
		applyTLSCommon(m, n.TLS, "servername")
		applyTransport(m, n.Transport)
	case node.ProtoTrojan:
		m["type"] = "trojan"
		m["password"] = n.Password
		applyTLSCommon(m, n.TLS, "sni")
		if n.TLS.PublicKey != "" {
			m["reality-opts"] = map[string]any{
				"public-key": n.TLS.PublicKey,
				"short-id":   n.TLS.ShortID,
			}
		}
		applyTransport(m, n.Transport)
	case node.ProtoSS:
		m["type"] = "ss"
		m["cipher"] = n.Method
		m["password"] = n.Password
		if n.Plugin != "" {
			plugin, opts := parseSSPlugin(n.Plugin, n.PluginOpt)
			m["plugin"] = plugin
			if len(opts) > 0 {
				m["plugin-opts"] = opts
			}
		}
	case node.ProtoHysteria2:
		m["type"] = "hysteria2"
		m["password"] = n.Password
		applyTLSCommon(m, n.TLS, "sni")
		setExtraString(m, n.Extra, "obfs", "obfs")
		setExtraString(m, n.Extra, "obfsPassword", "obfs-password")
		setExtraString(m, n.Extra, "ports", "ports")
		setExtraString(m, n.Extra, "upMbps", "up")
		setExtraString(m, n.Extra, "downMbps", "down")
	case node.ProtoTUIC:
		m["type"] = "tuic"
		if n.UUID != "" {
			m["uuid"] = n.UUID
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
		applyTLSCommon(m, n.TLS, "sni")
		setExtraString(m, n.Extra, "congestionControl", "congestion-controller")
		setExtraString(m, n.Extra, "udpRelayMode", "udp-relay-mode")
		if n.TLS.Insecure {
			m["skip-cert-verify"] = true
		}
	case node.ProtoAnyTLS:
		m["type"] = "anytls"
		m["password"] = n.Password
		applyTLSCommon(m, n.TLS, "sni")
	case node.ProtoSocks:
		m["type"] = "socks5"
		if u, ok := n.Extra["username"].(string); ok && u != "" {
			m["username"] = u
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
		if n.TLS.Enabled {
			m["tls"] = true
			if n.TLS.Insecure {
				m["skip-cert-verify"] = true
			}
		}
	case node.ProtoHTTP:
		m["type"] = "http"
		if u, ok := n.Extra["username"].(string); ok && u != "" {
			m["username"] = u
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
		if n.TLS.Enabled {
			m["tls"] = true
		}
		if n.TLS.SNI != "" {
			m["sni"] = n.TLS.SNI
		}
		if n.TLS.Insecure {
			m["skip-cert-verify"] = true
		}
	default:
		return nil, fmt.Errorf("不支持的协议 %q", n.Protocol)
	}
	return m, nil
}

// applyTLSCommon writes the TLS fields shared by the stream protocols. The
// server name field is called "sni" (trojan, hysteria2, tuic, anytls, http)
// or "servername" (vless, vmess).
func applyTLSCommon(m map[string]any, tls node.TLS, serverNameKey string) {
	if tls.SNI != "" {
		m[serverNameKey] = tls.SNI
	}
	if tls.Insecure {
		m["skip-cert-verify"] = true
	}
	if len(tls.ALPN) > 0 {
		m["alpn"] = tls.ALPN
	}
	if tls.Fingerprint != "" {
		m["client-fingerprint"] = tls.Fingerprint
	}
}

// applyTransport writes the stream transport options for vless/vmess/trojan.
func applyTransport(m map[string]any, t node.Transport) {
	switch t.Type {
	case "", "tcp":
		if t.HeaderType != "" {
			// HTTP header obfuscation; mihomo models it as the http network.
			m["network"] = "http"
			m["http-opts"] = httpOpts(t)
		}
	case "ws":
		m["network"] = "ws"
		ws := map[string]any{"path": defaultPath(t.Path)}
		if t.Host != "" {
			ws["headers"] = map[string]string{"Host": t.Host}
		}
		m["ws-opts"] = ws
	case "httpupgrade":
		m["network"] = "ws"
		ws := map[string]any{
			"path":               defaultPath(t.Path),
			"v2ray-http-upgrade": true,
		}
		if t.Host != "" {
			ws["headers"] = map[string]string{"Host": t.Host}
		}
		m["ws-opts"] = ws
	case "grpc":
		m["network"] = "grpc"
		m["grpc-opts"] = map[string]any{"grpc-service-name": t.ServiceName}
	case "h2":
		m["network"] = "h2"
		opts := map[string]any{"path": defaultPath(t.Path)}
		if t.Host != "" {
			opts["host"] = []string{t.Host}
		}
		m["h2-opts"] = opts
	case "http":
		m["network"] = "http"
		m["http-opts"] = httpOpts(t)
	case "xhttp":
		m["network"] = "xhttp"
		opts := map[string]any{"path": defaultPath(t.Path)}
		if t.Host != "" {
			opts["host"] = t.Host
		}
		if t.Mode != "" {
			opts["mode"] = t.Mode
		}
		m["xhttp-opts"] = opts
	case "quic":
		m["network"] = "quic"
	}
}

func httpOpts(t node.Transport) map[string]any {
	path := t.Path
	if path == "" {
		path = "/"
	}
	opts := map[string]any{
		"method": "GET",
		"path":   []string{path},
	}
	if t.Host != "" {
		opts["headers"] = map[string][]string{"Host": {t.Host}}
	}
	return opts
}

func defaultPath(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

func setExtraString(m map[string]any, extra map[string]any, key, target string) {
	if extra == nil {
		return
	}
	v, ok := extra[key]
	if !ok || v == nil {
		return
	}
	s := fmt.Sprint(v)
	if s != "" {
		m[target] = s
	}
}

// parseSSPlugin splits the SIP002 plugin string ("obfs-local;obfs=http;obfs-host=x")
// or a Clash-style plugin-options string ("mode=http;host=x") into the mihomo
// plugin name and an option map. Unknown option values stay strings except
// booleans and integers, which mihomo decodes weakly anyway.
func parseSSPlugin(plugin, rawOpts string) (string, map[string]any) {
	name := strings.ToLower(strings.TrimSpace(plugin))
	switch name {
	case "obfs-local", "simple-obfs", "obfs":
		name = "obfs"
	case "v2ray-plugin":
	default:
		// Keep unknown plugin names as-is so mihomo reports them clearly.
	}
	opts := map[string]any{}
	for _, part := range strings.Split(rawOpts, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			// SIP002 flags without values are booleans (e.g. "tls").
			opts[normalizePluginKey(name, strings.TrimSpace(k))] = true
			continue
		}
		k = normalizePluginKey(name, strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		switch v {
		case "true":
			opts[k] = true
		case "false":
			opts[k] = false
		default:
			if n, err := strconv.Atoi(v); err == nil {
				opts[k] = n
			} else {
				opts[k] = v
			}
		}
	}
	return name, opts
}

func normalizePluginKey(plugin, key string) string {
	switch strings.ToLower(key) {
	case "obfs":
		if plugin == "obfs" {
			return "mode"
		}
		return key
	case "obfs-host":
		if plugin == "obfs" {
			return "host"
		}
		return key
	case "mode", "host", "path", "tls", "mux", "skip-cert-verify", "v2ray-http-upgrade", "headers":
		return strings.ToLower(key)
	}
	return key
}
