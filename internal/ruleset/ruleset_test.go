package ruleset

import (
	"net"
	"strings"
	"testing"
)

func TestNormalizeDomain(t *testing.T) {
	entries := []string{"Example.COM", "+.foo.com", ".bar.com", "keyword:ad", "re:^x\\.", "DOMAIN-SUFFIX,baz.com", "full:exact.com", "# comment", ""}
	clean, errs := Normalize(KindDomain, entries)
	if len(errs) > 0 {
		t.Fatalf("errs = %v", errs)
	}
	want := []string{"example.com", "+.foo.com", "+.bar.com", "keyword:ad", "re:^x\\.", "domain-suffix,baz.com", "exact.com"}
	if strings.Join(clean, "|") != strings.Join(want, "|") {
		t.Fatalf("clean = %v, want %v", clean, want)
	}
}

func TestNormalizeIP(t *testing.T) {
	clean, errs := Normalize(KindIPCIDR, []string{"10.0.0.0/8", "192.168.1.1", "bad"})
	if len(errs) != 1 || !strings.Contains(errs[0], "bad") {
		t.Fatalf("errs = %v", errs)
	}
	if strings.Join(clean, ",") != "10.0.0.0/8,192.168.1.1/32" {
		t.Fatalf("clean = %v", clean)
	}
}

func TestParseRemoteFormats(t *testing.T) {
	yaml := `payload:
  - '+.ads.example.com'
  - 'telemetry.example.org'
  - 'keyword:pixel'
`
	got, err := ParseRemote(KindDomain, yaml)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("yaml entries = %v", got)
	}
	classical := `# header
DOMAIN-SUFFIX,cdn.example.com
DOMAIN,exact.example.com
DOMAIN-KEYWORD,adser
DOMAIN-REGEX,^track[0-9]*\.
DOMAIN-SUFFIX,extra.example.com
`
	got, err = ParseRemote(KindDomain, classical)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "+.cdn.example.com|exact.example.com|keyword:adser|re:^track[0-9]*\\.|+.extra.example.com" {
		t.Fatalf("classical entries = %v", got)
	}
	ipClassical := `IP-CIDR,10.0.0.0/8,no-resolve
IP-CIDR6,2001:db8::/32,no-resolve
DOMAIN,ignored.com
IP-CIDR,192.168.0.0/16
IP-CIDR,172.16.0.0/12`
	got, err = ParseRemoteWithHint(KindIPCIDR, "classical", ipClassical)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("ip entries = %v", got)
	}
}

func TestMatchDomainAndIP(t *testing.T) {
	entries, _ := Normalize(KindDomain, []string{"example.com", "+.ads.test", "keyword:track", "re:^stats[0-9]+\\."})
	cases := []struct {
		host string
		want bool
	}{
		{"example.com", true},
		{"sub.example.com", false},
		{"a.b.ads.test", true},
		{"ads.test", true},
		{"mytracker.cn", true},
		{"stats42.cn", true},
		{"stats.cn", false},
		{"other.org", false},
	}
	for _, c := range cases {
		if got := MatchDomain("test", entries, c.host).Matched; got != c.want {
			t.Errorf("MatchDomain(%q) = %v, want %v", c.host, got, c.want)
		}
	}
	ips, _ := Normalize(KindIPCIDR, []string{"10.0.0.0/8", "2001:db8::/32"})
	if !MatchIP("test-ip", ips, net.ParseIP("10.1.2.3")).Matched {
		t.Error("10.1.2.3 should match")
	}
	if !MatchIP("test-ip", ips, net.ParseIP("2001:db8::1")).Matched {
		t.Error("2001:db8::1 should match")
	}
	if MatchIP("test-ip", ips, net.ParseIP("192.168.1.1")).Matched {
		t.Error("192.168.1.1 should not match")
	}
}

func TestBuiltinPresetsParse(t *testing.T) {
	presets := Builtin()
	if len(presets) < 5 {
		t.Fatalf("presets = %d", len(presets))
	}
	seen := map[string]bool{}
	for _, p := range presets {
		if p.ID == "" || p.Name == "" {
			t.Errorf("preset missing id/name: %+v", p)
		}
		if seen[p.ID] {
			t.Errorf("duplicate preset id %s", p.ID)
		}
		seen[p.ID] = true
		clean, errs := Normalize(p.Kind, p.Entries)
		if len(errs) > 0 || len(clean) == 0 {
			t.Errorf("preset %s invalid: errs=%v entries=%d", p.ID, errs, len(clean))
		}
	}
	ads := presets[0]
	if !MatchDomain(ads.ID, ads.Entries, "pagead2.googlesyndication.com").Matched {
		t.Error("ads preset should match googlesyndication")
	}
}
