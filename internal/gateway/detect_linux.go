//go:build linux

package gateway

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

// Supported reports whether gateway mode is supported on this platform.
func Supported() bool { return true }

// RedirectSupported reports whether the TCP REDIRECT acceleration path
// (iptables REDIRECT into the kernel redirect inbound) is available. It is
// Linux-only; macOS uses pf and keeps the pure TUN path.
func RedirectSupported() bool { return true }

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
