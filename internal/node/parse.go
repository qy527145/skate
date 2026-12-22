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

// ParseError describes why one entry could not be parsed.
type ParseError struct {
	Index  int
	Raw    string
	Reason string
}

func (e ParseError) Error() string {
	return fmt.Sprintf("第 %d 条：%s", e.Index+1, e.Reason)
}

// ParseResult is the outcome of parsing a batch of nodes.
type ParseResult struct {
	Nodes  []Node
	Errors []ParseError
}

// ParseLinks parses one or more share links, one per line.
func ParseLinks(text string) ParseResult {
	var res ParseResult
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	idx := 0
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		n, err := ParseLink(line)
		if err != nil {
			res.Errors = append(res.Errors, ParseError{Index: idx, Raw: truncate(line, 80), Reason: err.Error()})
		} else {
			res.Nodes = append(res.Nodes, n)
		}
		idx++
	}
	return res
}

// ParseLink parses one share link (vmess://, vless://, trojan://, ss://,
// hysteria2://, hy2://, tuic://, anytls://, socks://, http://).
func ParseLink(link string) (Node, error) {
	link = strings.TrimSpace(link)
	scheme, _, ok := strings.Cut(link, "://")
	if !ok {
		return Node{}, errors.New("不是有效的分享链接（缺少 ://）")
	}
	switch strings.ToLower(scheme) {
	case "vmess":
		return parseVMess(link)
	case "vless":
		return parseVLESS(link)
	case "trojan":
		return parseTrojan(link)
	case "ss":
		return parseSS(link)
	case "hysteria2", "hy2":
		return parseHysteria2(link)
	case "tuic":
		return parseTUIC(link)
	case "anytls":
		return parseAnyTLS(link)
	case "socks", "socks5":
		return parseSocks(link, ProtoSocks)
	case "http", "https":
		return parseSocks(link, ProtoHTTP)
	default:
		return Node{}, fmt.Errorf("不支持的链接协议 %q", scheme)
	}
}

func parseURL(link string) (*url.URL, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, fmt.Errorf("链接格式错误：%w", err)
	}
	if u.Hostname() == "" {
		return nil, errors.New("缺少服务器地址")
	}
	return u, nil
}

func hostPort(u *url.URL, defaultPort int) (string, int, error) {
	host := u.Hostname()
	port := defaultPort
	if p := u.Port(); p != "" {
		v, err := strconv.Atoi(p)
		if err != nil {
			return "", 0, fmt.Errorf("端口无效：%q", p)
		}
		port = v
	}
	if port <= 0 || port > 65535 {
		return "", 0, fmt.Errorf("端口 %d 超出范围", port)
	}
	return host, port, nil
}

func fragmentName(u *url.URL, fallback string) string {
	if f := u.Fragment; f != "" {
		if n, err := url.PathUnescape(f); err == nil {
			return n
		}
		return f
	}
	return fallback
}

func b64decode(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.TrimRight(s, "=")
	// accept URL-safe alphabet too
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return nil, errors.New("无效的 base64 编码")
}

func qBool(q url.Values, keys ...string) bool {
	for _, k := range keys {
		v := strings.ToLower(q.Get(k))
		if v == "1" || v == "true" || v == "yes" {
			return true
		}
	}
	return false
}

func applyQuery(n *Node, q url.Values) {
	// transport
	t := strings.ToLower(q.Get("type"))
	if t == "" {
		t = strings.ToLower(q.Get("network"))
	}
	if t == "tcp" {
		t = ""
	}
	switch t {
	case "ws", "websocket":
		n.Transport.Type = "ws"
		n.Transport.Host = hostValue(q.Get("host"))
		n.Transport.Path = defaultStr(q.Get("path"), "/")
	case "grpc", "gun":
		n.Transport.Type = "grpc"
		n.Transport.ServiceName = q.Get("serviceName")
		caseInsensitiveQuery(q, "serviceName")
		if n.Transport.ServiceName == "" {
			n.Transport.ServiceName = q.Get("path")
		}
	case "http":
		n.Transport.Type = "http"
		n.Transport.Host = hostValue(q.Get("host"))
		n.Transport.Path = q.Get("path")
	case "h2":
		n.Transport.Type = "h2"
		n.Transport.Host = hostValue(q.Get("host"))
		n.Transport.Path = q.Get("path")
	case "quic":
		n.Transport.Type = "quic"
	case "httpupgrade":
		n.Transport.Type = "httpupgrade"
		n.Transport.Host = hostValue(q.Get("host"))
		n.Transport.Path = defaultStr(q.Get("path"), "/")
	case "xhttp", "splithttp":
		n.Transport.Type = "xhttp"
		n.Transport.Host = hostValue(q.Get("host"))
		n.Transport.Path = defaultStr(q.Get("path"), "/")
		n.Transport.Mode = q.Get("mode")
	}
	if ht := q.Get("headerType"); ht != "" && ht != "none" {
		n.Transport.HeaderType = ht
	}

	// security
	sec := strings.ToLower(q.Get("security"))
	switch sec {
	case "tls":
		n.TLS.Enabled = true
	case "reality":
		n.TLS.Enabled = true
		n.TLS.PublicKey = q.Get("pbk")
		n.TLS.ShortID = q.Get("sid")
		n.TLS.SpiderX = q.Get("spx")
	case "none", "":
		// leave disabled
	}
	if sni := q.Get("sni"); sni != "" {
		n.TLS.SNI = sni
	} else if peer := q.Get("peer"); peer != "" {
		n.TLS.SNI = peer
	}
	if qBool(q, "allowInsecure", "insecure", "allow_insecure", "allowinsecure", "skip-cert-verify") {
		n.TLS.Insecure = true
	}
	if fp := q.Get("fp"); fp != "" {
		n.TLS.Fingerprint = fp
	}
	if alpn := q.Get("alpn"); alpn != "" {
		for _, part := range strings.Split(alpn, ",") {
			if part = strings.TrimSpace(part); part != "" {
				n.TLS.ALPN = append(n.TLS.ALPN, part)
			}
		}
	}
}

func caseInsensitiveQuery(q url.Values, key string) string {
	for k, vs := range q {
		if strings.EqualFold(k, key) && len(vs) > 0 {
			return vs[0]
		}
	}
	return ""
}

func hostValue(s string) string {
	// A host list may be comma separated; the transport uses the first.
	if i := strings.IndexByte(s, ','); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

func defaultStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func requireUUID(n *Node) error {
	if n.UUID == "" {
		return errors.New("缺少 UUID")
	}
	return nil
}

func parseVLESS(link string) (Node, error) {
	u, err := parseURL(link)
	if err != nil {
		return Node{}, err
	}
	host, port, err := hostPort(u, 0)
	if err != nil {
		return Node{}, err
	}
	uuid := u.User.Username()
	if pw, ok := u.User.Password(); ok && pw != "" {
		// some clients put uuid:password; keep the uuid part
		_ = pw
	}
	if uuid == "" {
		return Node{}, errors.New("缺少 UUID")
	}
	n := Node{
		Name:     fragmentName(u, host),
		Protocol: ProtoVLESS,
		Server:   host,
		Port:     port,
		UUID:     uuid,
		Enabled:  true,
	}
	q := u.Query()
	n.Flow = q.Get("flow")
	applyQuery(&n, q)
	if n.TLS.Enabled && n.TLS.SNI == "" {
		n.TLS.SNI = n.Transport.Host
		if n.TLS.SNI == "" {
			n.TLS.SNI = host
		}
	}
	return n, nil
}

func parseTrojan(link string) (Node, error) {
	u, err := parseURL(link)
	if err != nil {
		return Node{}, err
	}
	host, port, err := hostPort(u, 0)
	if err != nil {
		return Node{}, err
	}
	pw, _ := url.QueryUnescape(u.User.Username())
	if pw == "" {
		return Node{}, errors.New("缺少密码")
	}
	n := Node{
		Name:     fragmentName(u, host),
		Protocol: ProtoTrojan,
		Server:   host,
		Port:     port,
		Password: pw,
		Enabled:  true,
		TLS:      TLS{Enabled: true},
	}
	applyQuery(&n, u.Query())
	return n, nil
}

func parseAnyTLS(link string) (Node, error) {
	n, err := parseTrojan(link)
	if err != nil {
		return Node{}, err
	}
	n.Protocol = ProtoAnyTLS
	n.TLS.Enabled = true
	return n, nil
}

func parseHysteria2(link string) (Node, error) {
	u, err := parseURL(link)
	if err != nil {
		return Node{}, err
	}
	host, port, err := hostPort(u, 443)
	if err != nil {
		return Node{}, err
	}
	pw, _ := url.QueryUnescape(u.User.Username())
	if pw == "" {
		return Node{}, errors.New("缺少密码")
	}
	n := Node{
		Name:     fragmentName(u, host),
		Protocol: ProtoHysteria2,
		Server:   host,
		Port:     port,
		Password: pw,
		Enabled:  true,
		TLS:      TLS{Enabled: true},
	}
	q := u.Query()
	applyQuery(&n, q)
	// hysteria2-specific fields live in Extra for the compiler.
	if q.Get("obfs") != "" {
		ensureExtra(&n)["obfs"] = q.Get("obfs")
	}
	if q.Get("obfs-password") != "" {
		ensureExtra(&n)["obfsPassword"] = q.Get("obfs-password")
	}
	if q.Get("mport") != "" {
		ensureExtra(&n)["ports"] = q.Get("mport")
	}
	if up := q.Get("upmbps"); up != "" {
		ensureExtra(&n)["upMbps"] = up
	}
	if down := q.Get("downmbps"); down != "" {
		ensureExtra(&n)["downMbps"] = down
	}
	if n.TLS.SNI == "" {
		n.TLS.SNI = host
	}
	return n, nil
}

func ensureExtra(n *Node) map[string]any {
	if n.Extra == nil {
		n.Extra = map[string]any{}
	}
	return n.Extra
}

func parseTUIC(link string) (Node, error) {
	u, err := parseURL(link)
	if err != nil {
		return Node{}, err
	}
	host, port, err := hostPort(u, 0)
	if err != nil {
		return Node{}, err
	}
	user := u.User.Username()
	pw, hasPw := u.User.Password()
	if !hasPw {
		// uuid:password or just password
		pw = user
		user = ""
	}
	if user == "" && pw == "" {
		return Node{}, errors.New("缺少 UUID/密码")
	}
	// TUIC: <uuid>:<password>; keep uuid in UUID field when it looks like one.
	n := Node{
		Name:     fragmentName(u, host),
		Protocol: ProtoTUIC,
		Server:   host,
		Port:     port,
		Password: pw,
		Enabled:  true,
		TLS:      TLS{Enabled: true},
	}
	if looksLikeUUID(user) {
		n.UUID = user
	} else if user != "" {
		n.UUID = user
	}
	q := u.Query()
	applyQuery(&n, q)
	if cc := q.Get("congestion_control"); cc != "" {
		ensureExtra(&n)["congestionControl"] = cc
	}
	if n.UUID == "" && n.Password == "" {
		return Node{}, errors.New("tuic 需要 uuid 或密码")
	}
	return n, nil
}

func parseSocks(link string, proto string) (Node, error) {
	u, err := parseURL(link)
	if err != nil {
		return Node{}, err
	}
	host, port, err := hostPort(u, 0)
	if err != nil {
		return Node{}, err
	}
	user := u.User.Username()
	pw, _ := u.User.Password()
	n := Node{
		Name:     fragmentName(u, host),
		Protocol: proto,
		Server:   host,
		Port:     port,
		Enabled:  true,
	}
	if user != "" || pw != "" {
		ensureExtra(&n)["username"] = user
		n.Password = pw
	}
	if proto == ProtoHTTP || u.Scheme == "https" {
		n.TLS.Enabled = u.Scheme == "https"
	}
	return n, nil
}

func looksLikeUUID(s string) bool {
	return len(s) == 36 && strings.Count(s, "-") == 4
}

func parseSS(link string) (Node, error) {
	// Two forms:
	//   ss://base64(method:password)@host:port#name   (SIP002)
	//   ss://base64(method:password@host:port)#name   (legacy)
	body := strings.TrimPrefix(link, "ss://")
	name := ""
	if i := strings.IndexByte(body, '#'); i >= 0 {
		if n, err := url.PathUnescape(body[i+1:]); err == nil {
			name = n
		} else {
			name = body[i+1:]
		}
		body = body[:i]
	}
	query := ""
	if i := strings.IndexByte(body, '?'); i >= 0 {
		query = body[i+1:]
		body = body[:i]
	}

	var userinfo, hostport string
	if i := strings.LastIndexByte(body, '@'); i >= 0 {
		userinfo, hostport = body[:i], body[i+1:]
	} else {
		decoded, err := b64decode(body)
		if err != nil {
			return Node{}, errors.New("ss 链接无法解码")
		}
		at := strings.LastIndexByte(string(decoded), '@')
		if at < 0 {
			// base64 of method:password only, no host: invalid
			return Node{}, errors.New("ss 链接缺少服务器地址")
		}
		userinfo = string(decoded[:at])
		hostport = string(decoded[at+1:])
	}
	// userinfo may itself be base64(method:password) or plain method:password
	cred := userinfo
	if !strings.Contains(cred, ":") {
		if dec, err := b64decode(userinfo); err == nil {
			cred = string(dec)
		}
	} else if dec, err := url.QueryUnescape(cred); err == nil {
		cred = dec
	}
	method, password, ok := strings.Cut(cred, ":")
	if !ok || method == "" || password == "" {
		return Node{}, errors.New("ss 凭据格式错误")
	}
	host, portStr, err := net.SplitHostPort(hostport)
	if err != nil {
		return Node{}, fmt.Errorf("ss 地址格式错误：%s", hostport)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return Node{}, fmt.Errorf("ss 端口无效：%s", portStr)
	}
	if name == "" {
		name = host
	}
	n := Node{
		Name:     name,
		Protocol: ProtoSS,
		Server:   strings.Trim(host, "[]"),
		Port:     port,
		Method:   method,
		Password: password,
		Enabled:  true,
	}
	if query != "" {
		q, _ := url.ParseQuery(query)
		if plugin := q.Get("plugin"); plugin != "" {
			parts := strings.Split(plugin, ";")
			n.Plugin = parts[0]
			if len(parts) > 1 {
				n.PluginOpt = strings.Join(parts[1:], ";")
			}
		}
	}
	return n, nil
}

func parseVMess(link string) (Node, error) {
	body := strings.TrimPrefix(link, "vmess://")
	// Two forms: base64 JSON (standard) or URL form vmess://uuid@host:port?...
	if strings.Contains(body, "@") {
		return parseVMessURL(link)
	}
	if i := strings.IndexByte(body, '#'); i >= 0 {
		body = body[:i]
	}
	decoded, err := b64decode(body)
	if err != nil {
		return Node{}, errors.New("vmess 链接无法解码")
	}
	var raw map[string]any
	if err := json.Unmarshal(decoded, &raw); err != nil {
		return Node{}, fmt.Errorf("vmess 内容不是有效 JSON：%w", err)
	}
	str := func(k string) string {
		v, ok := raw[k]
		if !ok || v == nil {
			return ""
		}
		switch t := v.(type) {
		case string:
			return t
		case float64:
			return strconv.FormatInt(int64(t), 10)
		case bool:
			return strconv.FormatBool(t)
		default:
			return fmt.Sprint(t)
		}
	}
	port, err := strconv.Atoi(str("port"))
	if err != nil || port <= 0 {
		return Node{}, errors.New("vmess 端口无效")
	}
	server := str("add")
	if server == "" {
		return Node{}, errors.New("vmess 缺少服务器地址")
	}
	n := Node{
		Name:     defaultStr(str("ps"), server),
		Protocol: ProtoVMess,
		Server:   server,
		Port:     port,
		UUID:     str("id"),
		AlterID:  atoiDefault(str("aid"), 0),
		Security: defaultStr(str("scy"), "auto"),
		Enabled:  true,
	}
	if n.UUID == "" {
		return Node{}, errors.New("vmess 缺少 UUID")
	}
	netw := strings.ToLower(str("net"))
	switch netw {
	case "", "tcp":
		if ht := str("type"); ht != "" && ht != "none" {
			n.Transport.HeaderType = ht
		}
		if str("host") != "" {
			n.Transport.Host = str("host")
		}
		if str("path") != "" {
			n.Transport.Path = str("path")
		}
	case "ws", "websocket":
		n.Transport.Type = "ws"
		n.Transport.Host = hostValue(str("host"))
		n.Transport.Path = defaultStr(str("path"), "/")
	case "grpc", "gun":
		n.Transport.Type = "grpc"
		n.Transport.ServiceName = str("path")
		if n.Transport.ServiceName == "" {
			n.Transport.ServiceName = str("host")
		}
	case "http":
		n.Transport.Type = "http"
		n.Transport.Host = hostValue(str("host"))
		n.Transport.Path = str("path")
	case "h2":
		n.Transport.Type = "h2"
		n.Transport.Host = hostValue(str("host"))
		n.Transport.Path = str("path")
	case "quic":
		n.Transport.Type = "quic"
	case "httpupgrade":
		n.Transport.Type = "httpupgrade"
		n.Transport.Host = hostValue(str("host"))
		n.Transport.Path = defaultStr(str("path"), "/")
	case "xhttp", "splithttp":
		n.Transport.Type = "xhttp"
		n.Transport.Host = hostValue(str("host"))
		n.Transport.Path = defaultStr(str("path"), "/")
		n.Transport.Mode = str("type")
	default:
		n.Transport.Type = netw
	}
	tlsMode := strings.ToLower(str("tls"))
	if tlsMode == "tls" || tlsMode == "true" || tlsMode == "1" {
		n.TLS.Enabled = true
	}
	if sni := str("sni"); sni != "" {
		n.TLS.SNI = sni
	} else if tlsMode == "tls" || tlsMode == "true" {
		n.TLS.SNI = str("host")
	}
	if fp := str("fp"); fp != "" {
		n.TLS.Fingerprint = fp
	}
	if alpn := str("alpn"); alpn != "" {
		for _, part := range strings.Split(alpn, ",") {
			if part = strings.TrimSpace(part); part != "" {
				n.TLS.ALPN = append(n.TLS.ALPN, part)
			}
		}
	}
	if str("insecure") == "1" || strings.EqualFold(str("insecure"), "true") || strings.EqualFold(str("allowInsecure"), "true") {
		n.TLS.Insecure = true
	}
	return n, nil
}

func parseVMessURL(link string) (Node, error) {
	u, err := parseURL(link)
	if err != nil {
		return Node{}, err
	}
	host, port, err := hostPort(u, 0)
	if err != nil {
		return Node{}, err
	}
	n := Node{
		Name:     fragmentName(u, host),
		Protocol: ProtoVMess,
		Server:   host,
		Port:     port,
		UUID:     u.User.Username(),
		AlterID:  atoiDefault(u.Query().Get("alterId"), 0),
		Security: defaultStr(u.Query().Get("encryption"), "auto"),
		Enabled:  true,
	}
	if err := requireUUID(&n); err != nil {
		return Node{}, err
	}
	applyQuery(&n, u.Query())
	return n, nil
}

func atoiDefault(s string, def int) int {
	if s == "" {
		return def
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return v
}
