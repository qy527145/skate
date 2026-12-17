package node

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ParseClash parses a Clash/mihomo YAML config's proxies section.
func ParseClash(text string) (ParseResult, error) {
	var root map[string]any
	if err := yaml.Unmarshal([]byte(text), &root); err != nil {
		return ParseResult{}, fmt.Errorf("不是有效的 YAML：%w", err)
	}
	rawProxies, ok := root["proxies"]
	if !ok {
		return ParseResult{}, errors.New("未找到 proxies 列表")
	}
	list, ok := rawProxies.([]any)
	if !ok {
		return ParseResult{}, errors.New("proxies 不是列表")
	}
	var res ParseResult
	for i, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			res.Errors = append(res.Errors, ParseError{Index: i, Reason: "代理项不是对象"})
			continue
		}
		n, err := nodeFromClashMap(m)
		if err != nil {
			res.Errors = append(res.Errors, ParseError{Index: i, Raw: truncate(strMap(m, "name"), 80), Reason: err.Error()})
			continue
		}
		res.Nodes = append(res.Nodes, n)
	}
	return res, nil
}

func nodeFromClashMap(m map[string]any) (Node, error) {
	typ := strings.ToLower(strMap(m, "type"))
	server := strMap(m, "server")
	port := intMap(m, "port")
	name := strMap(m, "name")
	if server == "" || port <= 0 || port > 65535 {
		return Node{}, errors.New("缺少有效的 server/port")
	}
	if name == "" {
		name = server
	}
	n := Node{
		Name:    name,
		Server:  server,
		Port:    port,
		Enabled: boolDefault(m["udp"], false) || true,
		TLS:     TLS{Enabled: boolMap(m, "tls")},
		Transport: Transport{
			Type: "",
		},
	}
	n.Enabled = true
	if tls, ok := m["tls"].(bool); ok {
		n.TLS.Enabled = tls
	}
	if sni := firstStr(m, "sni", "servername"); sni != "" {
		n.TLS.SNI = sni
	}
	n.TLS.Insecure = boolMap(m, "skip-cert-verify")
	if fp := strMap(m, "client-fingerprint"); fp != "" {
		n.TLS.Fingerprint = fp
	}
	if alpn := strSlice(m, "alpn"); len(alpn) > 0 {
		n.TLS.ALPN = alpn
	}

	network := strings.ToLower(firstStr(m, "network"))
	switch network {
	case "ws":
		n.Transport.Type = "ws"
		opts := mapMap(m, "ws-opts")
		if p := strMap(opts, "path"); p != "" {
			n.Transport.Path = p
		} else {
			n.Transport.Path = "/"
		}
		if hdrs := mapMap(opts, "headers"); hdrs != nil {
			n.Transport.Host = hostValue(firstStrFromMap(hdrs, "Host", "host"))
		}
		if n.Transport.Host == "" {
			n.Transport.Host = strMap(opts, "Host")
		}
		if eh := strMap(opts, "v2ray-http-upgrade"); eh == "true" {
			n.Transport.Type = "httpupgrade"
		}
	case "grpc":
		n.Transport.Type = "grpc"
		opts := mapMap(m, "grpc-opts")
		n.Transport.ServiceName = firstStr(opts, "grpc-service-name", "serviceName")
	case "h2":
		n.Transport.Type = "h2"
		opts := mapMap(m, "h2-opts")
		n.Transport.Host = hostValue(firstStr(opts, "host", "Host"))
		n.Transport.Path = strMap(opts, "path")
	case "http":
		n.Transport.Type = "http"
		opts := mapMap(m, "http-opts")
		n.Transport.Path = firstStrFromSlice(opts["path"])
		if hdrs := mapMap(opts, "headers"); hdrs != nil {
			for k, v := range hdrs {
				if strings.EqualFold(k, "host") {
					n.Transport.Host = hostValue(firstStrFromSlice(v))
				}
			}
		}
		if n.Transport.Host == "" {
			n.Transport.Host = hostValue(firstStrFromSlice(opts["host"]))
		}
	case "httpupgrade":
		n.Transport.Type = "httpupgrade"
		opts := mapMap(m, "http-opts")
		n.Transport.Path = strMap(opts, "path")
		n.Transport.Host = hostValue(strMap(opts, "host"))
	case "xhttp", "splithttp":
		n.Transport.Type = "xhttp"
		opts := mapMap(m, "xhttp-opts")
		n.Transport.Path = strMap(opts, "path")
		n.Transport.Host = hostValue(strMap(opts, "host"))
		n.Transport.Mode = strMap(opts, "mode")
	case "quic":
		n.Transport.Type = "quic"
	}

	if reality := mapMap(m, "reality-opts"); reality != nil {
		n.TLS.Enabled = true
		n.TLS.PublicKey = firstStr(reality, "public-key", "publicKey")
		n.TLS.ShortID = firstStr(reality, "short-id", "shortId")
	}

	switch typ {
	case "ss", "shadowsocks":
		n.Protocol = ProtoSS
		n.Method = firstStr(m, "cipher", "method")
		n.Password = strMap(m, "password")
		if p := strMap(m, "plugin"); p != "" {
			n.Plugin = p
			if opts := mapMap(m, "plugin-opts"); opts != nil {
				parts := []string{}
				for k, v := range opts {
					parts = append(parts, fmt.Sprintf("%s=%v", k, v))
				}
				n.PluginOpt = strings.Join(parts, ";")
			}
		}
	case "vmess":
		n.Protocol = ProtoVMess
		n.UUID = strMap(m, "uuid")
		n.AlterID = intMap(m, "alterId")
		n.Security = defaultStr(strMap(m, "cipher"), "auto")
	case "vless":
		n.Protocol = ProtoVLESS
		n.UUID = strMap(m, "uuid")
		n.Flow = strMap(m, "flow")
	case "trojan":
		n.Protocol = ProtoTrojan
		n.Password = strMap(m, "password")
		n.TLS.Enabled = true
	case "hysteria2", "hy2":
		n.Protocol = ProtoHysteria2
		n.Password = strMap(m, "password")
		n.TLS.Enabled = true
		if obfs := strMap(m, "obfs"); obfs != "" {
			ensureExtra(&n)["obfs"] = obfs
		}
		if op := strMap(m, "obfs-password"); op != "" {
			ensureExtra(&n)["obfsPassword"] = op
		}
		if up := strMap(m, "up"); up != "" {
			ensureExtra(&n)["upMbps"] = up
		}
		if down := strMap(m, "down"); down != "" {
			ensureExtra(&n)["downMbps"] = down
		}
		if ports := strMap(m, "ports"); ports != "" {
			ensureExtra(&n)["ports"] = ports
		}
	case "tuic":
		n.Protocol = ProtoTUIC
		n.UUID = strMap(m, "uuid")
		n.Password = strMap(m, "password")
		n.TLS.Enabled = true
		if cc := firstStr(m, "congestion-controller", "congestion_control"); cc != "" {
			ensureExtra(&n)["congestionControl"] = cc
		}
	case "anytls":
		n.Protocol = ProtoAnyTLS
		n.Password = strMap(m, "password")
		n.TLS.Enabled = true
	case "socks5", "socks":
		n.Protocol = ProtoSocks
		if u := strMap(m, "username"); u != "" {
			ensureExtra(&n)["username"] = u
		}
		n.Password = strMap(m, "password")
	case "http":
		n.Protocol = ProtoHTTP
		if u := strMap(m, "username"); u != "" {
			ensureExtra(&n)["username"] = u
		}
		n.Password = strMap(m, "password")
	default:
		return Node{}, fmt.Errorf("不支持的代理类型 %q", typ)
	}
	if err := n.Validate(); err != nil {
		return Node{}, err
	}
	return n, nil
}

func strMap(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(t)
	}
}

func intMap(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch t := m[key].(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		v, _ := strconv.Atoi(t)
		return v
	}
	return 0
}

func boolMap(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	switch t := m[key].(type) {
	case bool:
		return t
	case string:
		return t == "true" || t == "1"
	case int:
		return t != 0
	}
	return false
}

func boolDefault(v any, def bool) bool {
	if v == nil {
		return def
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t == "true" || t == "1"
	}
	return def
}

func firstStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := strMap(m, k); s != "" {
			return s
		}
	}
	return ""
}

func firstStrFromMap(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ""
}

func strSlice(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	v, ok := m[key]
	if !ok {
		return nil
	}
	switch t := v.(type) {
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return t
	case string:
		if t == "" {
			return nil
		}
		return strings.Split(t, ",")
	}
	return nil
}

func mapMap(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	v, ok := m[key]
	if !ok {
		return nil
	}
	out, _ := v.(map[string]any)
	return out
}

func firstStrFromSlice(v any) string {
	switch t := v.(type) {
	case []any:
		if len(t) > 0 {
			return fmt.Sprint(t[0])
		}
	case []string:
		if len(t) > 0 {
			return t[0]
		}
	case string:
		return t
	}
	return ""
}
