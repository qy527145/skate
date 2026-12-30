// Package gateway implements Linux/macOS router gateway mode: it enables IP
// forwarding, installs iptables rules to redirect LAN DNS into the TUN
// inbound and allow forwarding between the LAN interfaces and the TUN device.
// Kernel policy routing routes traffic from the router itself, its LAN
// interfaces and local container bridges into the TUN without requiring
// TPROXY support; destinations inside the configured LAN subnets stay on the
// normal routing path so LAN-to-LAN and container-to-LAN traffic remains
// direct.
package gateway

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
)

// Config describes the runtime gateway setup for one running kernel.
type Config struct {
	Interfaces   []string `json:"interfaces,omitempty"`
	ExcludeCIDRs []string `json:"excludeCidrs,omitempty"`
	TUNName      string   `json:"tunName,omitempty"`
	// TUNIPv4/TUNIPv6 are the addresses assigned to the TUN device. macOS
	// discovers the auto-named utun interface through them.
	TUNIPv4 string `json:"tunIpv4,omitempty"`
	TUNIPv6 string `json:"tunIpv6,omitempty"`
	DNSIPv4 string `json:"dnsIpv4,omitempty"`
	// DNSIPv6 is the IPv6 address LAN AAAA DNS queries are DNATed to.
	// Empty disables IPv6 DNS redirection (legacy callers).
	DNSIPv6 string `json:"dnsIpv6,omitempty"`
	// RedirectPort enables the hybrid gateway path: LAN/container TCP is
	// DNATed (REDIRECT) to the kernel's dual-stack redirect inbound instead of
	// being routed through the TUN stack. UDP and DNS keep using TUN. Zero
	// disables the redirect path.
	RedirectPort int `json:"redirectPort,omitempty"`
	// RejectQuic rejects UDP 443 arriving on the gateway interfaces so LAN
	// clients fall back to TCP immediately. The jump reuses the redirect
	// chain, so existing cleanup logic removes it with the other rules.
	RejectQuic bool `json:"rejectQuic,omitempty"`
}

// Equal reports whether two gateway configs describe the same firewall and
// forwarding rules. The runtime uses it to skip tearing down and rebuilding
// iptables/pf rules when a kernel hot reload leaves gateway settings
// untouched (for example after adding or cloning a node).
func (c Config) Equal(other Config) bool {
	return slices.Equal(c.Interfaces, other.Interfaces) &&
		slices.Equal(c.ExcludeCIDRs, other.ExcludeCIDRs) &&
		c.TUNName == other.TUNName &&
		c.TUNIPv4 == other.TUNIPv4 &&
		c.TUNIPv6 == other.TUNIPv6 &&
		c.DNSIPv4 == other.DNSIPv4 &&
		c.DNSIPv6 == other.DNSIPv6 &&
		c.RedirectPort == other.RedirectPort &&
		c.RejectQuic == other.RejectQuic
}

// Resolved is the effective interface/CIDR list derived from settings.
type Resolved struct {
	Interfaces        []string
	ExcludeInterfaces []string
	// LanCIDRs are the LAN subnets kept direct (configured plus derived from
	// the captured interfaces, without special-purpose ranges).
	LanCIDRs []string
	// ExcludeCIDRs is LanCIDRs plus special-purpose ranges, written to the
	// TUN route exclusions.
	ExcludeCIDRs []string
	// Mode is the detected deployment topology: "router" when a separate LAN
	// interface is captured, or "bypass" for a single-interface bypass router
	// whose captured interface is also the default-route interface.
	Mode string
}

// Manager owns the firewall and sysctl state of gateway mode.
type Manager struct {
	mu        sync.Mutex
	statePath string
	applied   bool
	cfg       Config
}

// New creates a Manager persisting crash-recovery state at statePath.
func New(statePath string) *Manager { return &Manager{statePath: statePath} }

// Status reports whether gateway rules are currently applied and their config.
func (m *Manager) Status() (bool, Config) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applied, m.cfg
}

// specialExcludes are always excluded regardless of user configuration.
var specialExcludes = []string{
	"0.0.0.0/8",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"224.0.0.0/4",
	"255.255.255.255/32",
	"::1/128",
	"fe80::/10",
	"ff00::/8",
}

// Resolve turns the configured interface list and LAN CIDR list into the
// effective gateway config. Empty lists are auto-detected on Linux.
func Resolve(interfacesRaw, cidrsRaw []string) (Resolved, error) {
	ifacesRaw := trimList(interfacesRaw)
	var ifaces []string
	if len(ifacesRaw) > 0 {
		for _, name := range ifacesRaw {
			iface, err := net.InterfaceByName(name)
			if err != nil {
				return Resolved{}, fmt.Errorf("局域网接口 %s 不存在", name)
			}
			if iface.Flags&net.FlagUp == 0 {
				return Resolved{}, fmt.Errorf("局域网接口 %s 未启用", name)
			}
			ifaces = append(ifaces, name)
		}
	} else {
		detected, err := detectLANInterfaces()
		if err != nil {
			return Resolved{}, err
		}
		ifaces = detected
		if len(ifaces) == 0 {
			return Resolved{}, errors.New("未能自动识别局域网接口，请手动填写（例如 br-lan）")
		}
	}
	ifaces = trimList(ifaces)

	cidrsRaw = trimList(cidrsRaw)
	var cidrs []string
	if len(cidrsRaw) > 0 {
		for _, raw := range cidrsRaw {
			p, err := netip.ParsePrefix(raw)
			if err != nil {
				return Resolved{}, fmt.Errorf("局域网网段格式无效：%s（示例：192.168.1.0/24）", raw)
			}
			cidrs = append(cidrs, p.Masked().String())
		}
	}
	// Always keep the subnets attached to the captured interfaces out of the
	// TUN routes, even when the user supplied custom CIDRs, so LAN-to-LAN and
	// container-to-LAN traffic stay on the normal routing path.
	derived, err := deriveInterfaceCIDRs(ifaces)
	if err != nil {
		return Resolved{}, err
	}
	cidrs = append(cidrs, derived...)
	lan := dedupeCIDRs(cidrs)
	if len(lan) == 0 {
		return Resolved{}, errors.New("未能确定局域网网段，请手动填写（例如 192.168.1.0/24）")
	}
	excludes := dedupeCIDRs(append(append([]string{}, lan...), specialExcludes...))
	return Resolved{
		Interfaces:        ifaces,
		ExcludeInterfaces: otherInterfaces(ifaces),
		LanCIDRs:          lan,
		ExcludeCIDRs:      excludes,
		Mode:              classifyTopology(ifaces),
	}, nil
}

// classifyTopology reports whether the captured interfaces look like a main
// router (separate LAN interface(s), default route on another interface) or a
// single-interface bypass router (the captured interface carries the default
// route to the upstream main router).
func classifyTopology(ifaces []string) string {
	def, err := defaultRouteInterface()
	if err != nil || def == "" {
		return ""
	}
	if slices.Contains(ifaces, def) {
		return "bypass"
	}
	return "router"
}

// autoDetectSkipPrefixes are virtual interface families that never carry
// forwarded LAN traffic (container veth peers, tunnels, the TUN device).
// Container bridges (docker0, br-*, virbr*, lxcbr*, ...) are intentionally
// not skipped so their traffic is captured by gateway mode.
var autoDetectSkipPrefixes = []string{"lo", "tun", "tap", "wg", "utun", "skate", "veth"}

func shouldSkipAutoDetectInterface(name string) bool {
	for _, prefix := range autoDetectSkipPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// otherInterfaces returns every non-loopback interface that is not captured
// as a gateway LAN interface. TUN auto_route excludes their ingress so only
// captured interfaces and locally generated traffic enter the TUN. Loopback
// must never be excluded: locally generated traffic uses it as its policy
// routing input interface.
func otherInterfaces(selected []string) []string {
	picked := make(map[string]bool, len(selected))
	for _, name := range selected {
		picked[name] = true
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, iface := range ifaces {
		if picked[iface.Name] || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if strings.HasPrefix(iface.Name, "skate") {
			continue
		}
		out = append(out, iface.Name)
	}
	return out
}

func trimList(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func dedupeCIDRs(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			continue
		}
		norm := p.Masked().String()
		if seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	return out
}

func deriveInterfaceCIDRs(ifaces []string) ([]string, error) {
	var out []string
	for _, name := range ifaces {
		iface, err := net.InterfaceByName(name)
		if err != nil {
			return nil, fmt.Errorf("局域网接口 %s 不存在", name)
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP
			if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				bits, _ := ipnet.Mask.Size()
				if bits == 0 || bits == 32 {
					// A /32 offers no LAN segment; use the standard classful
					// fallback only if the user did not configure CIDRs.
					bits = 24
					mask := net.CIDRMask(bits, 32)
					out = append(out, (&net.IPNet{IP: v4.Mask(mask), Mask: mask}).String())
					continue
				}
				out = append(out, (&net.IPNet{IP: v4.Mask(ipnet.Mask), Mask: ipnet.Mask}).String())
				continue
			}
			bits, _ := ipnet.Mask.Size()
			if bits == 128 {
				bits = 64
			}
			if bits > 64 {
				bits = 64
			}
			mask := net.CIDRMask(bits, 128)
			masked := ip.Mask(mask)
			out = append(out, (&net.IPNet{IP: masked, Mask: mask}).String())
		}
	}
	return dedupeCIDRs(out), nil
}
