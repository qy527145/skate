package app

import (
	"bufio"
	"context"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"skate/internal/core/mihomo"
)

// deviceCacheTTL bounds how often DHCP leases and neighbor tables are reread.
const deviceCacheTTL = 5 * time.Second

// dhcpLeasePaths are dnsmasq/udhcpc lease files read for IP → MAC/hostname.
var dhcpLeasePaths = []string{
	"/tmp/dhcp.leases",
	"/var/lib/misc/dnsmasq.leases",
	"/data/udhcpd/udhcpd.leases",
}

// deviceTable returns IP → device info for LAN terminals, cached briefly so
// the 2-second connections poll does not reread lease files every time.
func (c *Core) deviceTable() map[string]mihomo.DeviceInfo {
	c.deviceMu.Lock()
	defer c.deviceMu.Unlock()
	if c.deviceCache != nil && time.Since(c.deviceAt) < deviceCacheTTL {
		return c.deviceCache
	}
	c.deviceCache = loadDeviceTable()
	c.deviceAt = time.Now()
	return c.deviceCache
}

// loadDeviceTable merges DHCP leases (hostname + MAC for IPv4), the ARP table
// (IPv4 MAC fallback) and the IPv6 neighbor table (`ip -6 neigh`, MAC only).
// Devices seen only by MAC inherit the hostname learned from DHCP by MAC.
func loadDeviceTable() map[string]mihomo.DeviceInfo {
	table := map[string]mihomo.DeviceInfo{}
	namesByMAC := map[string]string{}

	merge := func(ip, name, mac string) {
		ip = normalizeIP(ip)
		mac = normalizeMAC(mac)
		if ip == "" || (name == "" && mac == "") {
			return
		}
		info := table[ip]
		if info.MAC == "" && mac != "" {
			info.MAC = mac
		}
		if info.Name == "" && name != "" {
			info.Name = name
		}
		table[ip] = info
	}

	for _, path := range dhcpLeasePaths {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			ip, host, mac := parseDHCPLeaseLine(sc.Text())
			merge(ip, host, mac)
			if host != "" {
				if m := normalizeMAC(mac); m != "" {
					namesByMAC[m] = host
				}
			}
		}
		f.Close()
	}

	// IPv4 ARP cache: IP HW-type Flags HW-address Mask Device.
	if f, err := os.Open("/proc/net/arp"); err == nil {
		sc := bufio.NewScanner(f)
		sc.Scan() // header
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 4 {
				continue
			}
			flags, err := strconv.ParseUint(fields[2], 0, 32)
			if err != nil || flags&0x2 == 0 {
				continue
			}
			mac := normalizeMAC(fields[3])
			if mac == "" || mac == "00:00:00:00:00:00" {
				continue
			}
			merge(fields[0], namesByMAC[mac], mac)
		}
		f.Close()
	}

	// IPv6 neighbor cache: `IP dev IFACE lladdr MAC STATE`.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "ip", "-6", "neigh", "show").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			ip, mac := parseNeighborLine(line)
			if ip == "" || mac == "" {
				continue
			}
			merge(ip, namesByMAC[mac], mac)
		}
	}

	return table
}

func normalizeIP(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if ip := net.ParseIP(raw); ip != nil {
		return ip.String()
	}
	return raw
}

func normalizeMAC(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" || raw == "*" {
		return ""
	}
	if _, err := net.ParseMAC(raw); err != nil {
		return ""
	}
	return raw
}

// parseDHCPLeaseLine parses one dnsmasq lease line:
// <expiry> <mac> <ip> <hostname> <client-id>.
func parseDHCPLeaseLine(line string) (ip, host, mac string) {
	fields := strings.Fields(line)
	if len(fields) < 4 {
		return "", "", ""
	}
	mac = fields[1]
	ip = fields[2]
	if host = fields[3]; host == "*" {
		host = ""
	}
	return ip, host, mac
}

// parseNeighborLine parses one `ip neigh` line and returns its IP and MAC
// (lladdr) when present.
func parseNeighborLine(line string) (ip, mac string) {
	fields := strings.Fields(line)
	if len(fields) < 5 {
		return "", ""
	}
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "lladdr" {
			return fields[0], normalizeMAC(fields[i+1])
		}
	}
	return "", ""
}
