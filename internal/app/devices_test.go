package app

import "testing"

func TestParseDHCPLeaseLine(t *testing.T) {
	ip, host, mac := parseDHCPLeaseLine("1798774917 b6:27:d0:79:80:9c 192.168.31.199 MacBookPro 01:b6:27:d0:79:80:9c")
	if ip != "192.168.31.199" || host != "MacBookPro" || mac != "b6:27:d0:79:80:9c" {
		t.Fatalf("lease = %q %q %q", ip, host, mac)
	}
	_, host, _ = parseDHCPLeaseLine("1798761981 ec:30:8e:25:91:62 192.168.31.75 * *")
	if host != "" {
		t.Fatalf("wildcard host = %q, want empty", host)
	}
}

func TestParseNeighborLineAndNormalize(t *testing.T) {
	ip, mac := parseNeighborLine("2408:824e:1580:74a0:5d1f:ecb:1cf1:b4cc dev br-lan lladdr 16:0E:0B:A0:10:F0 STALE")
	if ip != "2408:824e:1580:74a0:5d1f:ecb:1cf1:b4cc" || mac != "16:0e:0b:a0:10:f0" {
		t.Fatalf("neighbor = %q %q", ip, mac)
	}
	if ip, _ := parseNeighborLine("2408:824e:1562:d0:61b9:cbec:a030:3b35 dev eth0 FAILED"); ip != "" {
		t.Fatalf("failed neighbor should be skipped, got %q", ip)
	}
	if normalizeMAC("not-a-mac") != "" || normalizeMAC("*") != "" {
		t.Fatal("invalid MACs should normalize to empty")
	}
}
