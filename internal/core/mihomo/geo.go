package mihomo

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/metacubex/mihomo/component/geodata"
	_ "github.com/metacubex/mihomo/component/geodata/memconservative"
	"github.com/metacubex/mihomo/component/mmdb"
	"github.com/metacubex/mihomo/constant"

	"skate/internal/assets"
)

// EnsureGeoData writes the bundled geo databases into home and points
// mihomo's geo loaders at that directory. Rule testing and the running kernel
// read the same files.
func EnsureGeoData(home string) error {
	if home == "" {
		return errors.New("mihomo: home dir is required")
	}
	homeAbs, err := filepath.Abs(home)
	if err != nil {
		return fmt.Errorf("mihomo: resolve home dir: %w", err)
	}
	if err := os.MkdirAll(homeAbs, 0o700); err != nil {
		return fmt.Errorf("mihomo: create home dir: %w", err)
	}
	if _, err := assets.Ensure(homeAbs); err != nil {
		return err
	}
	constant.SetHomeDir(homeAbs)
	return nil
}

// Geo evaluates GeoSite and GeoIP rules with the same data and code path as
// the embedded kernel.
type Geo struct{}

// NewGeo prepares the geo databases under home and returns a Geo matcher.
func NewGeo(home string) (*Geo, error) {
	if err := EnsureGeoData(home); err != nil {
		return nil, err
	}
	if err := geodata.InitGeoSite(); err != nil {
		return nil, fmt.Errorf("加载 GeoSite 数据失败：%w", err)
	}
	if err := geodata.InitGeoIP(); err != nil {
		return nil, fmt.Errorf("加载 GeoIP 数据失败：%w", err)
	}
	return &Geo{}, nil
}

// MatchGeoSite reports whether host belongs to the named GeoSite category.
func (g *Geo) MatchGeoSite(category, host string) (bool, error) {
	category = strings.TrimSpace(category)
	if category == "" {
		return false, errors.New("geosite 分类为空")
	}
	if host == "" {
		return false, nil
	}
	matcher, err := geodata.LoadGeoSiteMatcher(category)
	if err != nil {
		return false, err
	}
	return matcher.ApplyDomain(strings.ToLower(host)), nil
}

// MatchGeoIP reports whether ip belongs to the named country/region code.
func (g *Geo) MatchGeoIP(code string, ip netip.Addr) (bool, error) {
	if !ip.IsValid() {
		return false, nil
	}
	code = strings.ToLower(strings.TrimSpace(code))
	if code == "" {
		return false, errors.New("geoip 地区代码为空")
	}
	if code == "lan" {
		return isLanAddr(ip), nil
	}
	// Mirror mihomo's GEOIP rule: geodata mode uses GeoIP.dat, otherwise the
	// bundled metadb is queried for country codes.
	if geodata.GeodataMode() {
		matcher, err := geodata.LoadGeoIPMatcher(code)
		if err != nil {
			return false, err
		}
		return matcher.Match(ip), nil
	}
	for _, c := range mmdb.IPInstance().LookupCode(ip.AsSlice()) {
		if strings.EqualFold(c, code) {
			return true, nil
		}
	}
	return false, nil
}

// isLanAddr matches mihomo's GEOIP,lan implementation.
func isLanAddr(ip netip.Addr) bool {
	return ip.IsPrivate() ||
		ip.IsUnspecified() ||
		ip.IsLoopback() ||
		ip.IsMulticast() ||
		ip.IsLinkLocalUnicast()
}
