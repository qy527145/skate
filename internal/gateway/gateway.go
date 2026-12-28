// Package gateway implements Linux router gateway mode: it enables IP
// forwarding, installs iptables rules to redirect LAN DNS into the TUN
// inbound and allow forwarding between the LAN interfaces and the TUN device.
// Kernel policy routing (sing-tun include_interface) routes LAN traffic into
// the TUN without requiring TPROXY support.
package gateway

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
)

// Config describes the runtime gateway setup for one running kernel.
type Config struct {
	Interfaces   []string
	ExcludeCIDRs []string
	TUNName      string
	DNSIPv4      string
}

// Resolved is the effective interface/CIDR list derived from settings.
type Resolved struct {
	Interfaces   []string
	ExcludeCIDRs []string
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
	} else {
		derived, err := deriveInterfaceCIDRs(ifaces)
		if err != nil {
			return Resolved{}, err
		}
		cidrs = derived
	}
	if len(cidrs) == 0 {
		return Resolved{}, errors.New("未能确定局域网网段，请手动填写（例如 192.168.1.0/24）")
	}
	cidrs = append(cidrs, specialExcludes...)
	cidrs = dedupeCIDRs(cidrs)
	return Resolved{Interfaces: ifaces, ExcludeCIDRs: cidrs}, nil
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
