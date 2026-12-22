package singbox

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/metacubex/mihomo/component/geodata/router"
	"github.com/oschwald/maxminddb-golang"
	"github.com/sagernet/sing-box/common/srs"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"google.golang.org/protobuf/proto"

	"skate/internal/assets"
)

// RuleSet is a compiled local .srs resource referenced by a sing-box config.
type RuleSet struct {
	Tag  string
	Path string
}

// lanCIDRs mirror mihomo's GEOIP,lan matcher (private, loopback, link-local,
// multicast and unspecified addresses).
var lanCIDRs = []string{
	"0.0.0.0/32",
	"10.0.0.0/8",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"224.0.0.0/4",
	"::/128",
	"::1/128",
	"fc00::/7",
	"fe80::/10",
	"ff00::/8",
}

// RuleSetTag derives a stable, reference-safe tag/name for kind+code.
func RuleSetTag(kind, code string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	code = strings.ToLower(strings.TrimSpace(code))
	var slug strings.Builder
	for _, r := range code {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			slug.WriteRune(r)
		case r == '_' || r == '.' || r == '!' || r == '@':
			slug.WriteByte('-')
		}
		if slug.Len() >= 32 {
			break
		}
	}
	sum := sha256.Sum256([]byte(kind + ":" + code))
	return fmt.Sprintf("%s-%s-%s", kind, strings.Trim(slug.String(), "-"), hex.EncodeToString(sum[:4]))
}

// EnsureRuleSet converts the bundled geo databases into a sing-box binary
// rule set (.srs) cached under cacheDir. Bundled assets are extracted to
// geoDir first when needed.
func EnsureRuleSet(geoDir, cacheDir, kind, code string) (RuleSet, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	code = strings.ToLower(strings.TrimSpace(code))
	if kind != "geosite" && kind != "geoip" {
		return RuleSet{}, fmt.Errorf("不支持的规则集类型 %q", kind)
	}
	if code == "" {
		return RuleSet{}, errors.New("规则集分类不能为空")
	}
	if cacheDir == "" {
		return RuleSet{}, errors.New("缺少 sing-box 规则集缓存目录")
	}
	tag := RuleSetTag(kind, code)
	path := filepath.Join(cacheDir, tag+".srs")
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		return RuleSet{Tag: tag, Path: path}, nil
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return RuleSet{}, fmt.Errorf("创建规则集目录失败：%w", err)
	}

	rule := option.DefaultHeadlessRule{}
	var err error
	switch kind {
	case "geosite":
		if _, err := assets.Ensure(geoDir); err != nil {
			return RuleSet{}, fmt.Errorf("准备内置地理数据失败：%w", err)
		}
		rule, err = geositeRule(filepath.Join(geoDir, "GeoSite.dat"), code)
	case "geoip":
		if code == "lan" {
			rule.IPCIDR = append([]string(nil), lanCIDRs...)
			break
		}
		if _, err := assets.Ensure(geoDir); err != nil {
			return RuleSet{}, fmt.Errorf("准备内置地理数据失败：%w", err)
		}
		rule, err = geoipRule(filepath.Join(geoDir, "geoip.metadb"), code)
	}
	if err != nil {
		return RuleSet{}, err
	}
	if !rule.IsValid() {
		return RuleSet{}, fmt.Errorf("%s:%s 没有任何规则数据", kind, code)
	}

	rs := option.PlainRuleSet{Rules: []option.HeadlessRule{{
		Type:           C.RuleTypeDefault,
		DefaultOptions: rule,
	}}}
	tmp, err := os.CreateTemp(cacheDir, tag+"-*.tmp")
	if err != nil {
		return RuleSet{}, err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := srs.Write(tmp, rs, C.RuleSetVersionCurrent); err != nil {
		_ = tmp.Close()
		return RuleSet{}, fmt.Errorf("生成规则集 %s:%s 失败：%w", kind, code, err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return RuleSet{}, err
	}
	if err := tmp.Close(); err != nil {
		return RuleSet{}, err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return RuleSet{}, err
	}
	return RuleSet{Tag: tag, Path: path}, nil
}

func geositeRule(path, code string) (option.DefaultHeadlessRule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return option.DefaultHeadlessRule{}, fmt.Errorf("读取 GeoSite 数据失败：%w", err)
	}
	var list router.GeoSiteList
	if err := proto.Unmarshal(data, &list); err != nil {
		return option.DefaultHeadlessRule{}, fmt.Errorf("解析 GeoSite 数据失败：%w", err)
	}
	var matched *router.GeoSite
	for _, entry := range list.Entry {
		if strings.EqualFold(entry.CountryCode, code) {
			matched = entry
			break
		}
	}
	if matched == nil {
		return option.DefaultHeadlessRule{}, fmt.Errorf("GeoSite 数据中未找到分类「%s」", code)
	}
	var keywords, regexes, suffixes, full []string
	seen := map[string]bool{}
	add := func(dst *[]string, prefix, value string) {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" {
			return
		}
		key := prefix + "\x00" + value
		if seen[key] {
			return
		}
		seen[key] = true
		*dst = append(*dst, value)
	}
	for _, d := range matched.Domain {
		switch d.Type {
		case router.Domain_Plain:
			add(&keywords, "k", d.Value)
		case router.Domain_Regex:
			add(&regexes, "r", d.Value)
		case router.Domain_Domain:
			add(&suffixes, "s", d.Value)
		case router.Domain_Full:
			add(&full, "f", d.Value)
		}
	}
	return option.DefaultHeadlessRule{
		Domain:        full,
		DomainSuffix:  suffixes,
		DomainKeyword: keywords,
		DomainRegex:   regexes,
	}, nil
}

func geoipRule(path, code string) (option.DefaultHeadlessRule, error) {
	reader, err := maxminddb.Open(path)
	if err != nil {
		return option.DefaultHeadlessRule{}, fmt.Errorf("读取 GeoIP 数据失败：%w", err)
	}
	defer func() { _ = reader.Close() }()
	var rule option.DefaultHeadlessRule
	networks := reader.Networks(maxminddb.SkipAliasedNetworks)
	for networks.Next() {
		var record any
		nw, err := networks.Network(&record)
		if err != nil {
			return option.DefaultHeadlessRule{}, fmt.Errorf("解析 GeoIP 数据失败：%w", err)
		}
		if recordHasCode(record, code) {
			rule.IPCIDR = append(rule.IPCIDR, canonicalPrefix(nw))
		}
	}
	if err := networks.Err(); err != nil {
		return option.DefaultHeadlessRule{}, fmt.Errorf("遍历 GeoIP 数据失败：%w", err)
	}
	if len(rule.IPCIDR) == 0 {
		return option.DefaultHeadlessRule{}, fmt.Errorf("GeoIP 数据中未找到国家/地区「%s」", code)
	}
	return rule, nil
}

func canonicalPrefix(nw interface{ String() string }) string {
	// net.IPNet.String() is already canonical, but normalizing through
	// netip keeps IPv6 output stable and verified.
	p, err := netip.ParsePrefix(nw.String())
	if err != nil {
		return nw.String()
	}
	return p.Masked().String()
}

func recordHasCode(record any, code string) bool {
	switch v := record.(type) {
	case string:
		return strings.EqualFold(v, code)
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && strings.EqualFold(s, code) {
				return true
			}
		}
	case map[string]any:
		if country, ok := v["country"].(map[string]any); ok {
			if iso, ok := country["iso_code"].(string); ok && strings.EqualFold(iso, code) {
				return true
			}
		}
		if iso, ok := v["iso_code"].(string); ok && strings.EqualFold(iso, code) {
			return true
		}
	}
	return false
}

// ParseRuleSetFile reads a compiled .srs file. It is used by tests to verify
// generated resources without starting a kernel.
func ParseRuleSetFile(path string) (option.PlainRuleSetCompat, error) {
	f, err := os.Open(path)
	if err != nil {
		return option.PlainRuleSetCompat{}, err
	}
	defer func() { _ = f.Close() }()
	return srs.Read(f, false)
}

// EnsureRemoteRuleSet converts a local text rule set (the same entry format
// mihomo consumes) into a sing-box binary rule set (.srs) cached under
// cacheDir. kind is "domain" or "ipcidr". The file is rewritten when the
// source content changes.
func EnsureRemoteRuleSet(cacheDir, kind, id string, entries []string) (RuleSet, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "domain" && kind != "ipcidr" {
		return RuleSet{}, fmt.Errorf("不支持的规则集类型 %q", kind)
	}
	if strings.TrimSpace(id) == "" {
		return RuleSet{}, errors.New("规则集 ID 不能为空")
	}
	if cacheDir == "" {
		return RuleSet{}, errors.New("缺少 sing-box 规则集缓存目录")
	}
	tag := RuleSetTag("rs", id)
	path := filepath.Join(cacheDir, tag+".srs")
	var rule option.DefaultHeadlessRule
	if kind == "domain" {
		var exact, suffix, keywords, regexes []string
		seen := map[string]bool{}
		add := func(dst *[]string, v string) {
			v = strings.ToLower(strings.TrimSpace(v))
			if v == "" || seen[v] {
				return
			}
			seen[v] = true
			*dst = append(*dst, v)
		}
		for _, raw := range entries {
			lower := strings.ToLower(strings.TrimSpace(raw))
			switch {
			case strings.HasPrefix(lower, "keyword:"):
				add(&keywords, strings.TrimPrefix(lower, "keyword:"))
			case strings.HasPrefix(lower, "re:"):
				add(&regexes, strings.TrimPrefix(lower, "re:"))
			case strings.HasPrefix(lower, "domain-wildcard:"):
				add(&keywords, strings.ReplaceAll(strings.TrimPrefix(lower, "domain-wildcard:"), "*", ""))
			case strings.HasPrefix(lower, "+."):
				add(&suffix, strings.TrimPrefix(lower, "+."))
			case strings.HasPrefix(lower, "."):
				add(&suffix, strings.TrimPrefix(lower, "."))
			case lower != "":
				add(&exact, lower)
			}
		}
		rule = option.DefaultHeadlessRule{Domain: exact, DomainSuffix: suffix, DomainKeyword: keywords, DomainRegex: regexes}
	} else {
		var cidrs []string
		for _, raw := range entries {
			v := strings.TrimSpace(raw)
			if v == "" {
				continue
			}
			if _, _, err := net.ParseCIDR(v); err != nil {
				return RuleSet{}, fmt.Errorf("规则集「%s」包含无效 IP 段 %q", id, v)
			}
			cidrs = append(cidrs, v)
		}
		rule = option.DefaultHeadlessRule{IPCIDR: cidrs}
	}
	if !rule.IsValid() {
		return RuleSet{}, fmt.Errorf("规则集「%s」没有任何规则数据", id)
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return RuleSet{}, fmt.Errorf("创建规则集目录失败：%w", err)
	}
	// Reuse the cached file when its mod time is newer than the change
	// marker is not reliable; rewrite atomically only when the tag exists
	// with the same content hash recorded in a sibling file.
	if _, err := os.Stat(path); err == nil && sourceHash(cacheDir, tag, kind, entries) {
		return RuleSet{Tag: tag, Path: path}, nil
	}
	rs := option.PlainRuleSet{Rules: []option.HeadlessRule{{
		Type:           C.RuleTypeDefault,
		DefaultOptions: rule,
	}}}
	tmp, err := os.CreateTemp(cacheDir, tag+"-*.tmp")
	if err != nil {
		return RuleSet{}, err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := srs.Write(tmp, rs, C.RuleSetVersionCurrent); err != nil {
		_ = tmp.Close()
		return RuleSet{}, fmt.Errorf("生成规则集 %s 失败：%w", id, err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return RuleSet{}, err
	}
	if err := tmp.Close(); err != nil {
		return RuleSet{}, err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return RuleSet{}, err
	}
	_ = os.WriteFile(path+".hash", []byte(contentDigest(kind, entries)), 0o600)
	return RuleSet{Tag: tag, Path: path}, nil
}

func contentDigest(kind string, entries []string) string {
	h := sha256.New()
	h.Write([]byte(kind))
	for _, e := range entries {
		h.Write([]byte{0})
		h.Write([]byte(e))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func sourceHash(cacheDir, tag, kind string, entries []string) bool {
	raw, err := os.ReadFile(filepath.Join(cacheDir, tag+".srs.hash"))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(raw)) == contentDigest(kind, entries)
}
