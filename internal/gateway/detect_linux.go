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

func defaultRouteInterface() (string, error) {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return "", fmt.Errorf("读取路由表失败：%w", err)
	}
	return parseDefaultRoute(string(data))
}

func parseDefaultRoute(data string) (string, error) {
	for _, line := range strings.Split(data, "\n")[1:] {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		if fields[1] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(fields[3], 16, 32)
		if err != nil || flags&0x1 == 0 {
			continue
		}
		return fields[0], nil
	}
	return "", errors.New("未找到默认出口接口")
}

func detectLANInterfaces() ([]string, error) {
	defIface, err := defaultRouteInterface()
	if err != nil {
		return nil, errors.New("无法识别默认出口接口，请手动填写局域网接口")
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("枚举网络接口失败：%w", err)
	}
	skipPrefixes := []string{"lo", "tun", "tap", "wg", "utun", "skate", "docker", "veth", "virbr"}
	var out []string
	for _, iface := range ifaces {
		if iface.Name == defIface || iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		skip := false
		for _, prefix := range skipPrefixes {
			if strings.HasPrefix(iface.Name, prefix) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		hasPrivate := false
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
				hasPrivate = true
				break
			}
		}
		if hasPrivate {
			out = append(out, iface.Name)
		}
	}
	return out, nil
}
