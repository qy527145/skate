package node

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ParseSingBox parses a sing-box JSON config's outbounds list.
func ParseSingBox(text string) (ParseResult, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(text), &root); err != nil {
		return ParseResult{}, fmt.Errorf("不是有效的 JSON：%w", err)
	}
	raw, ok := root["outbounds"]
	if !ok {
		return ParseResult{}, errors.New("未找到 outbounds 列表")
	}
	list, ok := raw.([]any)
	if !ok {
		return ParseResult{}, errors.New("outbounds 不是列表")
	}
	var res ParseResult
	for i, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		typ := strings.ToLower(strMap(m, "type"))
		switch typ {
		case "selector", "urltest", "direct", "block", "dns", "tor", "ssh", "wireguard", "hysteria":
			continue
		}
		n, err := nodeFromSingBox(m)
		if err != nil {
			res.Errors = append(res.Errors, ParseError{Index: i, Raw: truncate(strMap(m, "tag"), 80), Reason: err.Error()})
			continue
		}
		res.Nodes = append(res.Nodes, n)
	}
	return res, nil
}

func nodeFromSingBox(m map[string]any) (Node, error) {
	typ := strings.ToLower(strMap(m, "type"))
	server := strMap(m, "server")
	port := intMap(m, "server_port")
	if port == 0 {
		port = intMap(m, "server_port")
	}
	if server == "" || port <= 0 || port > 65535 {
		return Node{}, errors.New("缺少有效的 server/server_port")
	}
	name := defaultStr(strMap(m, "tag"), server)
	n := Node{
		Name:    name,
		Server:  server,
		Port:    port,
		Enabled: true,
	}
	if tls := mapMap(m, "tls"); tls != nil {
		if boolMap(tls, "enabled") {
			n.TLS.Enabled = true
		}
		n.TLS.SNI = firstStr(tls, "server_name", "sni")
		n.TLS.Insecure = boolMap(tls, "insecure")
		if utls := mapMap(tls, "utls"); utls != nil && boolMap(utls, "enabled") {
			n.TLS.Fingerprint = strMap(utls, "fingerprint")
		}
		if alpn := strSlice(tls, "alpn"); len(alpn) > 0 {
			n.TLS.ALPN = alpn
		}
		if reality := mapMap(tls, "reality"); reality != nil && boolMap(reality, "enabled") {
			n.TLS.PublicKey = firstStr(reality, "public_key", "publicKey")
			n.TLS.ShortID = firstStr(reality, "short_id", "shortId")
		}
	}
	if tr := mapMap(m, "transport"); tr != nil {
		switch strings.ToLower(strMap(tr, "type")) {
		case "ws":
			n.Transport.Type = "ws"
			n.Transport.Path = defaultStr(strMap(tr, "path"), "/")
			if hdrs := mapMap(tr, "headers"); hdrs != nil {
				n.Transport.Host = hostValue(firstStrFromMap(hdrs, "Host", "host"))
			}
			if n.Transport.Host == "" {
				n.Transport.Host = hostValue(strMap(tr, "host"))
			}
		case "http":
			n.Transport.Type = "http"
			n.Transport.Path = strMap(tr, "path")
			n.Transport.Host = hostValue(strMap(tr, "host"))
			if hdrs := mapMap(tr, "headers"); hdrs != nil {
				n.Transport.Host = hostValue(firstStrFromMap(hdrs, "Host", "host"))
			}
		case "grpc":
			n.Transport.Type = "grpc"
			n.Transport.ServiceName = strMap(tr, "service_name")
		case "httpupgrade":
			n.Transport.Type = "httpupgrade"
			n.Transport.Path = defaultStr(strMap(tr, "path"), "/")
			n.Transport.Host = hostValue(strMap(tr, "host"))
		case "quic":
			n.Transport.Type = "quic"
		}
	}

	switch typ {
	case "shadowsocks":
		n.Protocol = ProtoSS
		n.Method = strMap(m, "method")
		n.Password = strMap(m, "password")
		if plugin := strMap(m, "plugin"); plugin != "" {
			n.Plugin = plugin
		}
	case "vmess":
		n.Protocol = ProtoVMess
		n.UUID = strMap(m, "uuid")
		n.AlterID = intMap(m, "alter_id")
		n.Security = defaultStr(strMap(m, "security"), "auto")
	case "vless":
		n.Protocol = ProtoVLESS
		n.UUID = strMap(m, "uuid")
		n.Flow = strMap(m, "flow")
	case "trojan":
		n.Protocol = ProtoTrojan
		n.Password = strMap(m, "password")
		n.TLS.Enabled = true
	case "hysteria2":
		n.Protocol = ProtoHysteria2
		n.Password = strMap(m, "password")
		n.TLS.Enabled = true
		if obfs := mapMap(m, "obfs"); obfs != nil {
			if t := strMap(obfs, "type"); t != "" {
				ensureExtra(&n)["obfs"] = t
			}
			if p := strMap(obfs, "password"); p != "" {
				ensureExtra(&n)["obfsPassword"] = p
			}
		}
		if up := intMap(m, "up_mbps"); up > 0 {
			ensureExtra(&n)["upMbps"] = up
		}
		if down := intMap(m, "down_mbps"); down > 0 {
			ensureExtra(&n)["downMbps"] = down
		}
	case "tuic":
		n.Protocol = ProtoTUIC
		n.UUID = strMap(m, "uuid")
		n.Password = strMap(m, "password")
		n.TLS.Enabled = true
		if cc := firstStr(m, "congestion_control", "congestion_controller"); cc != "" {
			ensureExtra(&n)["congestionControl"] = cc
		}
	case "anytls":
		n.Protocol = ProtoAnyTLS
		n.Password = strMap(m, "password")
		n.TLS.Enabled = true
	case "socks":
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
		return Node{}, fmt.Errorf("不支持的出站类型 %q", typ)
	}
	if err := n.Validate(); err != nil {
		return Node{}, err
	}
	return n, nil
}
