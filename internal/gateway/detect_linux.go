//go:build linux

package gateway

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// Supported reports whether gateway mode is supported on this platform.
func Supported() bool { return true }

type defaultRoute struct {
	iface   string
	gateway netip.Addr
}

func readDefaultRoute() (defaultRoute, error) {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return defaultRoute{}, fmt.Errorf("读取路由表失败：%w", err)
	}
	return parseDefaultRouteInfo(string(data))
}

func defaultRouteInterface() (string, error) {
	dr, err := readDefaultRoute()
	if err != nil {
		return "", err
	}
	return dr.iface, nil
}

func parseDefaultRoute(data string) (string, error) {
	dr, err := parseDefaultRouteInfo(data)
	if err != nil {
		return "", err
	}
	return dr.iface, nil
}

// parseDefaultRouteInfo returns the interface and next-hop gateway of the
// first default route (flags UP) in /proc/net/route. The gateway is zero for
// an on-link default route.
func parseDefaultRouteInfo(data string) (defaultRoute, error) {
	for _, line := range strings.Split(data, "\n")[1:] {
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		if fields[1] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(fields[3], 16, 32)
		if err != nil || flags&0x1 == 0 {
			continue
		}
		dr := defaultRoute{iface: fields[0]}
		if gw := parseProcIPv4(fields[2]); gw.IsValid() && !gw.IsUnspecified() {
			dr.gateway = gw
		}
		return dr, nil
	}
	return defaultRoute{}, errors.New("未找到默认出口接口")
}

// isSingleArmBypassCandidate reports whether the default-route interface
// looks like a single-interface bypass router: it carries a private IPv4
// address and its default gateway sits inside that same interface subnet,
// i.e. the upstream main router is on the same LAN segment as the clients.
func isSingleArmBypassCandidate(addrs []net.Addr, gateway netip.Addr) bool {
	if !gateway.IsValid() || !gateway.Is4() {
		return false
	}
	gw := net.IP(gateway.AsSlice())
	for _, addr := range addrs {
		ipnet, ok := addr.(*net.IPNet)
		if !ok || ipnet.IP.To4() == nil {
			continue
		}
		ones, bits := ipnet.Mask.Size()
		if bits != 32 || ones == 0 || ones == 32 {
			continue
		}
		if net.IP(ipnet.IP.To4()).IsPrivate() && ipnet.Contains(gw) {
			return true
		}
	}
	return false
}

func detectLANInterfaces() ([]string, error) {
	def, err := readDefaultRoute()
	if err != nil {
		return nil, errors.New("无法识别默认出口接口，请手动填写局域网接口")
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("枚举网络接口失败：%w", err)
	}
	var out []string
	var defIface *net.Interface
	for i := range ifaces {
		iface := &ifaces[i]
		if iface.Name == def.iface {
			defIface = iface
			continue
		}
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if shouldSkipAutoDetectInterface(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		if hasPrivateIPv4(addrs) {
			out = append(out, iface.Name)
		}
	}
	// A single-interface bypass router carries its LAN and its upstream on
	// the default-route interface itself (private address with the upstream
	// gateway inside the same subnet). A main router whose WAN address is
	// private still has a distinct LAN interface, so the check below only
	// applies when no other non-container LAN interface exists.
	bypass := false
	if defIface != nil && defIface.Flags&net.FlagUp != 0 && defIface.Flags&net.FlagLoopback == 0 &&
		!shouldSkipAutoDetectInterface(defIface.Name) {
		addrs, err := defIface.Addrs()
		bypass = err == nil && isSingleArmBypassCandidate(addrs, def.gateway)
	}
	if len(out) > 0 {
		// A host that also runs Docker/containers only has container bridges
		// as other candidates; the physical interface still serves the LAN.
		if bypass && allContainerBridges(out) {
			return append([]string{defIface.Name}, out...), nil
		}
		return out, nil
	}
	if bypass {
		return []string{defIface.Name}, nil
	}
	return out, nil
}

// isContainerBridgeInterface reports whether name is a container/libvirt
// bridge automatically created on a host (docker0, br-<12 hex>, virbr*,
// lxcbr*, podman*, cni-*). A router LAN bridge such as br-lan is not one.
func isContainerBridgeInterface(name string) bool {
	if name == "docker0" ||
		strings.HasPrefix(name, "virbr") ||
		strings.HasPrefix(name, "lxcbr") ||
		strings.HasPrefix(name, "podman") ||
		strings.HasPrefix(name, "cni-") {
		return true
	}
	if suffix, ok := strings.CutPrefix(name, "br-"); ok && len(suffix) == 12 {
		for _, r := range suffix {
			if !strings.ContainsRune("0123456789abcdef", r) {
				return false
			}
		}
		return true
	}
	return false
}

func allContainerBridges(names []string) bool {
	for _, name := range names {
		if !isContainerBridgeInterface(name) {
			return false
		}
	}
	return true
}

func hasPrivateIPv4(addrs []net.Addr) bool {
	for _, addr := range addrs {
		ipnet, ok := addr.(*net.IPNet)
		if !ok {
			continue
		}
		ip := ipnet.IP
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
			continue
		}
		if ip.IsPrivate() {
			return true
		}
	}
	return false
}
