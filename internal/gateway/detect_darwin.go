//go:build darwin

package gateway

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"strings"
)

// Supported reports whether gateway mode is supported on this platform.
func Supported() bool { return true }

// RedirectSupported reports whether the TCP REDIRECT acceleration path is
// available. macOS uses pf and keeps the pure TUN path.
func RedirectSupported() bool { return false }

// readRouteDefault queries the default route for the given address family via
// `route -n get`. The output is stable across macOS releases:
//
//	destination: default
//	    gateway: 192.168.1.1
//	  interface: en0
func readRouteDefault(family string) (defaultRoute, error) {
	args := []string{"-n", "get"}
	if family != "" {
		args = append(args, family)
	}
	args = append(args, "default")
	out, err := exec.Command("route", args...).CombinedOutput()
	if err != nil {
		return defaultRoute{}, fmt.Errorf("route %s 失败：%s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return parseRouteGetDefault(string(out))
}

func parseRouteGetDefault(output string) (defaultRoute, error) {
	var dr defaultRoute
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "interface:"):
			dr.iface = strings.TrimSpace(strings.TrimPrefix(line, "interface:"))
		case strings.HasPrefix(line, "gateway:"):
			raw := strings.TrimSpace(strings.TrimPrefix(line, "gateway:"))
			// Link-local IPv6 gateways carry an interface scope suffix.
			if i := strings.IndexByte(raw, '%'); i >= 0 {
				raw = raw[:i]
			}
			if gw, err := netip.ParseAddr(raw); err == nil {
				dr.gateway = gw
			}
		}
	}
	if dr.iface == "" {
		return defaultRoute{}, errors.New("未找到默认出口接口")
	}
	return dr, nil
}

func readDefaultRoute() (defaultRoute, error) {
	dr, err := readRouteDefault("")
	if err != nil {
		return defaultRoute{}, err
	}
	// An IPv6 default route is only relevant for the bypass heuristic if the
	// IPv4 one has no gateway (on-link); keep the IPv4 result otherwise.
	if !dr.gateway.IsValid() {
		if dr6, err6 := readRouteDefault("-inet6"); err6 == nil && dr6.iface != "" {
			dr = dr6
		}
	}
	return dr, nil
}

func defaultRouteInterface() (string, error) {
	dr, err := readDefaultRoute()
	if err != nil {
		return "", err
	}
	return dr.iface, nil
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
	return detectLANInterfacesWith(def, ifaces), nil
}
