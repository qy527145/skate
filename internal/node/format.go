package node

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// FormatLink renders a node as a standard share link (vless://, vmess://, ...)
// that can be pasted into other clients such as V2RayN. The output round-trips
// through ParseLink.
func FormatLink(n Node) (string, error) {
	if err := n.Validate(); err != nil {
		return "", err
	}
	hostPort := net.JoinHostPort(n.Server, strconv.Itoa(n.Port))
	switch n.Protocol {
	case ProtoVLESS:
		q := url.Values{}
		q.Set("encryption", "none")
		if n.Flow != "" {
			q.Set("flow", n.Flow)
		}
		appendTLSQuery(&q, n)
		appendTransportQuery(&q, n)
		return buildURL("vless", url.User(n.UUID), hostPort, q, n.Name), nil
	case ProtoTrojan:
		q := url.Values{}
		appendTLSQuery(&q, n)
		appendTransportQuery(&q, n)
		return buildURL("trojan", url.User(n.Password), hostPort, q, n.Name), nil
	case ProtoAnyTLS:
		q := url.Values{}
		appendTLSQuery(&q, n)
		appendTransportQuery(&q, n)
		return buildURL("anytls", url.User(n.Password), hostPort, q, n.Name), nil
	case ProtoHysteria2:
		q := url.Values{}
		appendTLSQuery(&q, n)
		if v := extraStr(n.Extra, "obfs"); v != "" {
			q.Set("obfs", v)
		}
		if v := extraStr(n.Extra, "obfsPassword"); v != "" {
			q.Set("obfs-password", v)
		}
		if v := extraStr(n.Extra, "ports"); v != "" {
			q.Set("mport", v)
		}
		if v := extraStr(n.Extra, "upMbps"); v != "" {
			q.Set("upmbps", v)
		}
		if v := extraStr(n.Extra, "downMbps"); v != "" {
			q.Set("downmbps", v)
		}
		return buildURL("hysteria2", url.User(n.Password), hostPort, q, n.Name), nil
	case ProtoTUIC:
		q := url.Values{}
		appendTLSQuery(&q, n)
		if v := extraStr(n.Extra, "congestionControl"); v != "" {
			q.Set("congestion_control", v)
		}
		var user *url.Userinfo
		if n.UUID != "" {
			user = url.UserPassword(n.UUID, n.Password)
		} else {
			user = url.UserPassword("", n.Password)
		}
		return buildURL("tuic", user, hostPort, q, n.Name), nil
	case ProtoSS:
		cred := base64.RawURLEncoding.EncodeToString([]byte(n.Method + ":" + n.Password))
		link := "ss://" + cred + "@" + hostPort
		q := url.Values{}
		if n.Plugin != "" {
			plugin := n.Plugin
			if n.PluginOpt != "" {
				plugin += ";" + n.PluginOpt
			}
			q.Set("plugin", plugin)
		}
		if encoded := q.Encode(); encoded != "" {
			link += "?" + encoded
		}
		return link + "#" + url.PathEscape(n.Name), nil
	case ProtoVMess:
		return formatVMess(n)
	case ProtoSocks, ProtoHTTP:
		scheme := "socks"
		if n.Protocol == ProtoHTTP {
			scheme = "http"
			if n.TLS.Enabled {
				scheme = "https"
			}
		}
		username := extraStr(n.Extra, "username")
		var user *url.Userinfo
		if username != "" || n.Password != "" {
			if n.Password != "" {
				user = url.UserPassword(username, n.Password)
			} else {
				user = url.User(username)
			}
		}
		return buildURL(scheme, user, hostPort, nil, n.Name), nil
	default:
		return "", fmt.Errorf("协议 %q 不支持导出分享链接", n.Protocol)
	}
}

func buildURL(scheme string, user *url.Userinfo, hostPort string, q url.Values, name string) string {
	u := url.URL{
		Scheme:   scheme,
		User:     user,
		Host:     hostPort,
		RawQuery: q.Encode(),
		Fragment: name,
	}
	return u.String()
}

// appendTLSQuery writes the TLS/REALITY query parameters shared by the
// URL-style share links into q.
func appendTLSQuery(q *url.Values, n Node) {
	reality := n.TLS.PublicKey != ""
	switch {
	case reality:
		q.Set("security", "reality")
		q.Set("pbk", n.TLS.PublicKey)
		if n.TLS.ShortID != "" {
			q.Set("sid", n.TLS.ShortID)
		}
		if n.TLS.SpiderX != "" {
			q.Set("spx", n.TLS.SpiderX)
		}
	case n.TLS.Enabled:
		q.Set("security", "tls")
	}
	if n.TLS.SNI != "" {
		q.Set("sni", n.TLS.SNI)
	}
	if n.TLS.Insecure {
		q.Set("allowInsecure", "1")
	}
	if n.TLS.Fingerprint != "" {
		q.Set("fp", n.TLS.Fingerprint)
	}
	if len(n.TLS.ALPN) > 0 {
		q.Set("alpn", strings.Join(n.TLS.ALPN, ","))
	}
}

// appendTransportQuery writes the transport parameters in the query form
// understood by applyQuery.
func appendTransportQuery(q *url.Values, n Node) {
	host := n.Transport.Host
	path := n.Transport.Path
	switch n.Transport.Type {
	case "", "tcp":
		if n.Transport.HeaderType != "" && n.Transport.HeaderType != "none" {
			q.Set("headerType", n.Transport.HeaderType)
		}
	case "ws":
		q.Set("type", "ws")
		if host != "" {
			q.Set("host", host)
		}
		q.Set("path", defaultStr(path, "/"))
	case "grpc":
		q.Set("type", "grpc")
		if n.Transport.ServiceName != "" {
			q.Set("serviceName", n.Transport.ServiceName)
		}
	case "http", "h2":
		q.Set("type", n.Transport.Type)
		if host != "" {
			q.Set("host", host)
		}
		if path != "" {
			q.Set("path", path)
		}
	case "quic":
		q.Set("type", "quic")
	case "httpupgrade":
		q.Set("type", "httpupgrade")
		if host != "" {
			q.Set("host", host)
		}
		q.Set("path", defaultStr(path, "/"))
	case "xhttp":
		q.Set("type", "xhttp")
		if host != "" {
			q.Set("host", host)
		}
		q.Set("path", defaultStr(path, "/"))
		if n.Transport.Mode != "" {
			q.Set("mode", n.Transport.Mode)
		}
	default:
		q.Set("type", n.Transport.Type)
	}
}

func formatVMess(n Node) (string, error) {
	netw := n.Transport.Type
	if netw == "" {
		netw = "tcp"
	}
	m := map[string]any{
		"v":    "2",
		"ps":   n.Name,
		"add":  n.Server,
		"port": strconv.Itoa(n.Port),
		"id":   n.UUID,
		"aid":  strconv.Itoa(n.AlterID),
		"scy":  defaultStr(n.Security, "auto"),
		"net":  netw,
		"type": "none",
	}
	host := n.Transport.Host
	path := n.Transport.Path
	switch netw {
	case "tcp":
		if n.Transport.HeaderType != "" && n.Transport.HeaderType != "none" {
			m["type"] = n.Transport.HeaderType
		}
		if host != "" {
			m["host"] = host
		}
		if path != "" {
			m["path"] = path
		}
	case "ws", "http", "h2", "httpupgrade":
		if host != "" {
			m["host"] = host
		}
		if path != "" {
			m["path"] = path
		} else if netw == "ws" || netw == "httpupgrade" {
			m["path"] = "/"
		}
	case "grpc":
		m["path"] = n.Transport.ServiceName
	case "quic":
	case "xhttp":
		if host != "" {
			m["host"] = host
		}
		if path != "" {
			m["path"] = path
		} else {
			m["path"] = "/"
		}
		m["type"] = n.Transport.Mode
	}
	if n.TLS.Enabled {
		m["tls"] = "tls"
	} else {
		m["tls"] = ""
	}
	if n.TLS.SNI != "" {
		m["sni"] = n.TLS.SNI
	}
	if n.TLS.Fingerprint != "" {
		m["fp"] = n.TLS.Fingerprint
	}
	if n.TLS.Insecure {
		m["insecure"] = "1"
	}
	if len(n.TLS.ALPN) > 0 {
		m["alpn"] = strings.Join(n.TLS.ALPN, ",")
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return "", errors.New("vmess 节点序列化失败")
	}
	return "vmess://" + base64.StdEncoding.EncodeToString(raw), nil
}

func extraStr(m map[string]any, key string) string {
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
		return strconv.FormatBool(t)
	default:
		return fmt.Sprint(t)
	}
}
