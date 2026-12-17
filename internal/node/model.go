// Package node defines proxy nodes and parses the share-link, Clash and
// sing-box formats they come in.
package node

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
)

// Node is the canonical, core-independent representation of a proxy node.
type Node struct {
	// ID is the stable local identifier, assigned by the store.
	ID string `json:"id"`
	// Name is the display name; group regexes match against it.
	Name string `json:"name"`
	// Protocol is one of the Protocol* constants.
	Protocol string `json:"protocol"`
	Server   string `json:"server"`
	Port     int    `json:"port"`

	UUID      string `json:"uuid,omitempty"`
	Password  string `json:"password,omitempty"`
	Method    string `json:"method,omitempty"`   // Shadowsocks cipher
	Flow      string `json:"flow,omitempty"`     // VLESS flow
	AlterID   int    `json:"alterId,omitempty"`  // VMess alterId
	Security  string `json:"security,omitempty"` // VMess cipher, e.g. auto
	Plugin    string `json:"plugin,omitempty"`   // Shadowsocks plugin name
	PluginOpt string `json:"pluginOpts,omitempty"`

	Transport Transport `json:"transport"`
	TLS       TLS       `json:"tls"`
	UDP       bool      `json:"udp"`

	// Extra keeps protocol-specific or unknown fields so conversions do not
	// lose information.
	Extra map[string]any `json:"extra,omitempty"`

	// Local state, not part of the remote definition.
	Enabled        bool   `json:"enabled"`
	SubscriptionID string `json:"subscriptionId,omitempty"`
	Fingerprint    string `json:"fingerprint,omitempty"`
	Renamed        bool   `json:"renamed,omitempty"`
}

// Protocol names.
const (
	ProtoSS        = "ss"
	ProtoSSR       = "ssr"
	ProtoVMess     = "vmess"
	ProtoVLESS     = "vless"
	ProtoTrojan    = "trojan"
	ProtoHysteria2 = "hysteria2"
	ProtoTUIC      = "tuic"
	ProtoAnyTLS    = "anytls"
	ProtoSocks     = "socks"
	ProtoHTTP      = "http"
)

// Transport describes the stream transport below the proxy protocol.
type Transport struct {
	Type        string `json:"type,omitempty"` // tcp | ws | grpc | http | h2 | quic | httpupgrade | xhttp
	Host        string `json:"host,omitempty"`
	Path        string `json:"path,omitempty"`
	ServiceName string `json:"serviceName,omitempty"`
	HeaderType  string `json:"headerType,omitempty"`
	Mode        string `json:"mode,omitempty"`
}

// TLS describes the transport security layer.
type TLS struct {
	Enabled     bool     `json:"enabled,omitempty"`
	SNI         string   `json:"sni,omitempty"`
	Insecure    bool     `json:"insecure,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
	ALPN        []string `json:"alpn,omitempty"`
	PublicKey   string   `json:"publicKey,omitempty"` // REALITY
	ShortID     string   `json:"shortId,omitempty"`   // REALITY
	SpiderX     string   `json:"spiderX,omitempty"`   // REALITY
}

// Validate checks the invariants every node must satisfy.
func (n Node) Validate() error {
	if strings.TrimSpace(n.Name) == "" {
		return fmt.Errorf("node name is required")
	}
	if strings.TrimSpace(n.Server) == "" {
		return fmt.Errorf("server address is required")
	}
	if n.Port <= 0 || n.Port > 65535 {
		return fmt.Errorf("port %d is out of range", n.Port)
	}
	switch n.Protocol {
	case ProtoSS:
		if n.Method == "" || n.Password == "" {
			return fmt.Errorf("shadowsocks node needs cipher and password")
		}
	case ProtoVMess, ProtoVLESS:
		if n.UUID == "" {
			return fmt.Errorf("%s node needs a UUID", n.Protocol)
		}
	case ProtoTrojan, ProtoHysteria2, ProtoAnyTLS:
		if n.Password == "" {
			return fmt.Errorf("%s node needs a password", n.Protocol)
		}
	case ProtoTUIC:
		if n.UUID == "" {
			if n.Password == "" {
				return fmt.Errorf("tuic node needs a UUID or password")
			}
		}
	case ProtoSocks, ProtoHTTP:
	default:
		return fmt.Errorf("unsupported protocol %q", n.Protocol)
	}
	return nil
}

// Fingerprint identifies the remote endpoint and credentials, stable across
// subscription refreshes regardless of name changes.
func (n Node) ComputeFingerprint() string {
	secret := n.UUID
	if secret == "" {
		secret = n.Password
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%s|%d|%s|%s", n.Protocol, strings.ToLower(n.Server), canonicalIP(n.Server), n.Port, secret, n.Method)
	return hex.EncodeToString(h.Sum(nil))[:32]
}

func canonicalIP(host string) string {
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return ip.String()
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

// Clone returns a deep-enough copy for storing.
func (n Node) Clone() Node {
	out := n
	out.TLS.ALPN = append([]string(nil), n.TLS.ALPN...)
	if n.Extra != nil {
		out.Extra = make(map[string]any, len(n.Extra))
		for k, v := range n.Extra {
			out.Extra[k] = v
		}
	}
	return out
}
