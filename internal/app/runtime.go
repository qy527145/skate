package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"skate/internal/assets"
	"skate/internal/capture"
	"skate/internal/compiler"
	"skate/internal/core/mihomo"
	"skate/internal/core/singbox"
	"skate/internal/gateway"
	"skate/internal/model"
	"skate/internal/node"
	"skate/internal/strategy"
	"skate/internal/sysproxy"
)

const (
	settingMixedPort             = "mixedPort"
	settingSystemProxy           = "systemProxy"
	settingDelayURL              = "delayTestUrl"
	settingSpeedURL              = "speedTestUrl"
	settingLogLevel              = "logLevel"
	settingDNSPreset             = "dnsPreset"
	settingDNSNameservers        = "dnsNameservers"
	settingDNSFallback           = "dnsFallback"
	settingKernel                = "kernel"
	settingTunMode               = "tunMode"
	settingGatewayMode           = "gatewayMode"
	settingGatewayInterfaces     = "gatewayInterfaces"
	settingGatewayLanCidrs       = "gatewayLanCidrs"
	settingAllowLan              = "allowLan"
	settingAutoStart             = "autoStartProxy"
	settingCaptureEnabled        = "captureEnabled"
	settingCaptureProcs          = "captureProcesses"
	settingCaptureDomains        = "captureDomains"
	settingCaptureExclude        = "captureExclude"
	settingCaptureExcludeDomains = "captureExcludeDomains"
	settingCaptureMitmweb        = "captureMitmwebPath"
	settingUDPDirect             = "udpDirect"
	settingRejectQuic            = "rejectQuic"

	backendEmbedded = "embedded"
	backendHelper   = "helper"

	defaultSpeedTestURL = "https://speed.cloudflare.com/__down?bytes=25000000"
)

// GroupMember maps a group member to its kernel proxy name. GroupID is set
// when the member is a referenced group entry (select group or fallback
// source) rather than a concrete node.
type GroupMember struct {
	NodeID  string `json:"nodeId,omitempty"`
	GroupID string `json:"groupId,omitempty"`
	Name    string `json:"name"`
}

// GroupView describes one proxy group of the running strategy.
type GroupView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Now       string `json:"now"`
	NowNodeID string `json:"nowNodeId,omitempty"`
	// ExitNodeID is the concrete node ultimately reached when the selected
	// member is a nested group; empty when it cannot be resolved.
	ExitNodeID string        `json:"exitNodeId,omitempty"`
	All        []string      `json:"all"`
	Members    []GroupMember `json:"members,omitempty"`
}

// RuntimeStatus is the kernel state shown in the UI.
type RuntimeStatus struct {
	Running              bool        `json:"running"`
	Phase                string      `json:"phase"` // stopped | running | probing
	Strategy             string      `json:"strategy"`
	StrategyName         string      `json:"strategyName,omitempty"`
	MixedPort            int         `json:"mixedPort"`
	ProbePort            int         `json:"probePort,omitempty"`
	SystemProxy          bool        `json:"systemProxy"`
	SystemProxySupported bool        `json:"systemProxySupported"`
	SystemProxyRecovered bool        `json:"systemProxyRecovered,omitempty"`
	Kernel               string      `json:"kernel,omitempty"`
	KernelVersion        string      `json:"kernelVersion,omitempty"`
	TUN                  bool        `json:"tun"`
	Gateway              bool        `json:"gateway"`
	GatewaySupported     bool        `json:"gatewaySupported"`
	GatewayInterfaces    []string    `json:"gatewayInterfaces,omitempty"`
	GatewayLanCidrs      []string    `json:"gatewayLanCidrs,omitempty"`
	GatewayMode          string      `json:"gatewayMode,omitempty"`
	Capture              bool        `json:"capture"`
	CaptureEnabled       bool        `json:"captureEnabled"`
	CapturePort          int         `json:"capturePort,omitempty"`
	CaptureReentryPort   int         `json:"captureReentryPort,omitempty"`
	CaptureWarning       string      `json:"captureWarning,omitempty"`
	AllowLan             bool        `json:"allowLan"`
	LanIP                string      `json:"lanIp,omitempty"`
	StartedAt            int64       `json:"startedAt,omitempty"`
	LastError            string      `json:"lastError,omitempty"`
	Groups               []GroupView `json:"groups,omitempty"`
}

// TrafficSample is one live traffic reading.
type TrafficSample struct {
	Up        int64 `json:"up"`
	Down      int64 `json:"down"`
	UpTotal   int64 `json:"upTotal"`
	DownTotal int64 `json:"downTotal"`
	Time      int64 `json:"time"`
}

// runtimeManager owns the embedded mihomo kernel and the system proxy for
// the lifetime of Core. opMu serializes every operation that starts, stops
// or reconfigures the kernel, including test sessions.
// kernelRuntime is the behavior both embedded kernels expose. The Clash API
// types are shared, so mihomo and sing-box runtimes satisfy it directly.
type kernelRuntime interface {
	Start(cfg []byte) error
	Stop() error
	Reload(cfg []byte) error
	WaitReady(ctx context.Context) error
	Version(ctx context.Context) (string, error)
	Delay(ctx context.Context, name, testURL string, timeout time.Duration) (int, error)
	Select(ctx context.Context, group, node string) error
	Proxies(ctx context.Context) (map[string]mihomo.ProxyInfo, error)
	Traffic(ctx context.Context) (<-chan mihomo.Traffic, error)
	Logs(ctx context.Context, level string) (<-chan mihomo.LogEntry, error)
	Connections(ctx context.Context) (mihomo.ConnectionsSnapshot, error)
	CloseAllConnections(ctx context.Context) error
	CloseConnection(ctx context.Context, id string) error
}

type runtimeManager struct {
	core *Core
	opMu sync.Mutex
	mu   sync.Mutex

	rt        kernelRuntime
	rtKernel  string
	rtBackend string
	ctrlPort  int
	ctrlAddr  string
	secret    string
	sysDNS    []string

	running       bool
	probeOnly     bool
	strategyID    string
	strategyName  string
	plan          *compiler.Result
	probePlan     *compiler.Result
	startedAt     int64
	kernelVersion string
	lastError     string

	sysBackup  *sysproxy.Backup
	sysEnabled bool

	captureActive bool
	captureWarn   string
	captureCancel context.CancelFunc
	// capturePort and captureReentryPort are the randomly allocated ports
	// used for the current capture configuration: the initial compile round
	// allocates them and every reload reuses them while capture stays
	// enabled, so the compiled kernel and the mitmweb process agree. If
	// mitmweb has to move to another capture port (the allocated one was
	// taken), capturePort is updated and the kernel reloaded.
	capturePort        int
	captureReentryPort int
	// redirectPort is the local port used by the gateway hybrid TCP REDIRECT
	// path. It is allocated once per gateway plan (non-ephemeral range) so
	// the compiled kernel listeners and the gateway firewall rules agree.
	redirectPort int

	trafficUp     int64
	trafficDown   int64
	trafficAt     int64
	trafficCancel context.CancelFunc
}

func newRuntimeManager(core *Core) *runtimeManager {
	return &runtimeManager{core: core}
}

func randomSecret() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b)
}

func (r *runtimeManager) testURL() string {
	if v := r.core.getSetting(settingDelayURL, ""); v != "" {
		return v
	}
	return mihomo.DefaultTestURL
}

func (r *runtimeManager) logLevel() string {
	if v := strings.TrimSpace(r.core.getSetting(settingLogLevel, "")); v != "" {
		return v
	}
	// Default to warning: info-level per-connection logs write hundreds of MB
	// per day on a busy gateway and add measurable CPU load. Users can still
	// choose info/debug in settings when troubleshooting.
	return "warning"
}

// dnsConfig reads the DNS preset settings for compilation.
func (c *Core) dnsConfig() *compiler.DNSConfig {
	preset := strings.TrimSpace(c.getSetting(settingDNSPreset, "anti-poison"))
	if preset == "" {
		preset = "anti-poison"
	}
	return &compiler.DNSConfig{
		Preset:      preset,
		Nameservers: compiler.SplitList(c.getSetting(settingDNSNameservers, "")),
		Fallback:    compiler.SplitList(c.getSetting(settingDNSFallback, "")),
	}
}

func (r *runtimeManager) speedURL() string {
	if v := r.core.getSetting(settingSpeedURL, ""); v != "" {
		return v
	}
	return defaultSpeedTestURL
}

func (r *runtimeManager) runtimePtr() kernelRuntime {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rt
}

func (r *runtimeManager) kernelOfRuntime() string {
	r.mu.Lock()
	k := r.rtKernel
	r.mu.Unlock()
	if k != "" {
		return k
	}
	return r.core.kernelSetting()
}

func normalizeKernelSetting(raw string) string {
	return compiler.KernelOf(raw)
}

func (c *Core) kernelSetting() string {
	return compiler.KernelOf(c.getSetting(settingKernel, compiler.DefaultKernel))
}

func (c *Core) tunSetting() bool {
	return c.getSetting(settingTunMode, "0") == "1"
}

func (c *Core) gatewaySetting() bool {
	return c.getSetting(settingGatewayMode, "0") == "1"
}

func (c *Core) allowLanSetting() bool {
	return c.getSetting(settingAllowLan, "0") == "1"
}

func (c *Core) captureEnabledSetting() bool {
	return c.getSetting(settingCaptureEnabled, "0") == "1"
}

// udpDirectSetting routes non-DNS UDP directly instead of through the proxy
// node. It defaults to on because many shadowsocks nodes drop UDP, leaving
// fake-IP UDP flows stuck until they time out.
func (c *Core) udpDirectSetting() bool {
	return c.getSetting(settingUDPDirect, "1") == "1"
}

// rejectQuicSetting rejects UDP 443 from TUN so browsers fall back to TCP
// immediately. It defaults to on to avoid QUIC handshake timeouts.
func (c *Core) rejectQuicSetting() bool {
	return c.getSetting(settingRejectQuic, "1") == "1"
}

// captureConfig builds the compiler capture options from settings and the
// enabled rewrite rules. It returns nil when neither ordinary capture nor an
// active rewrite is configured. Ordinary capture applies to traffic entering
// from the TUN inbound (when TUN is on) and from the mixed proxy port;
// rewrite rules add their own host scope so they work even when ordinary
// capture is off. The capture and reentry ports are not user-configurable:
// the runtime allocates random free ports and passes them in through
// captureConfigWithPorts.
func (c *Core) captureConfig() *compiler.CaptureConfig {
	captureOn := c.captureEnabledSetting()
	rewriteDomains := NewRewriteService(c).Domains()
	if !captureOn && len(rewriteDomains) == 0 {
		return nil
	}
	cfg := &compiler.CaptureConfig{RewriteDomains: rewriteDomains}
	if captureOn {
		cfg.Processes = compiler.SplitList(c.getSetting(settingCaptureProcs, ""))
		cfg.Domains = compiler.SplitList(c.getSetting(settingCaptureDomains, ""))
		cfg.Exclude = compiler.SplitList(c.getSetting(settingCaptureExclude, ""))
		cfg.ExcludeDomains = compiler.SplitList(c.getSetting(settingCaptureExcludeDomains, ""))
		cfg.AllTCP = len(cfg.Processes) == 0 && len(cfg.Domains) == 0
	}
	return cfg
}

// captureNeeded reports whether the capture pipeline should be running at
// all, either for ordinary packet capture or for active rewrite rules.
func (c *Core) captureNeeded() bool {
	if c.captureEnabledSetting() {
		return true
	}
	return len(NewRewriteService(c).Domains()) > 0
}

// captureConfigWithPorts returns the capture configuration using the given
// allocated ports, or nil when capture is disabled.
func (c *Core) captureConfigWithPorts(port, reentry int) *compiler.CaptureConfig {
	cfg := c.captureConfig()
	if cfg == nil {
		return nil
	}
	cfg.Port = port
	cfg.ReentryPort = reentry
	return cfg
}

// ensureCapturePorts returns the capture/reentry port pair for the current
// configuration, allocating fresh random free ports when none are held yet.
// The ports are remembered on the runtime manager so the compiled kernel and
// the mitmweb process always agree; passing reserved ports (the mixed and
// probe listeners) keeps the random choices clear of user-facing ports.
func (r *runtimeManager) ensureCapturePorts(reserved ...int) (int, int) {
	r.mu.Lock()
	if r.capturePort > 0 && r.captureReentryPort > 0 {
		p, re := r.capturePort, r.captureReentryPort
		r.mu.Unlock()
		return p, re
	}
	r.mu.Unlock()
	p := capture.RandomFreePort(reserved...)
	re := capture.RandomFreePort(append(reserved, p)...)
	if p == 0 || re == 0 {
		return 0, 0
	}
	r.mu.Lock()
	r.capturePort, r.captureReentryPort = p, re
	r.mu.Unlock()
	return p, re
}

// releaseCapturePorts forgets the allocated capture ports so the next capture
// configuration draws fresh ones.
func (r *runtimeManager) releaseCapturePorts() {
	r.mu.Lock()
	r.capturePort, r.captureReentryPort = 0, 0
	r.mu.Unlock()
}

// ensureRedirectPort returns the TCP REDIRECT listener port for the gateway
// hybrid path, allocating a free loopback port on first use. The port is kept
// for the lifetime of the runtime so kernel reloads keep matching firewall
// rules; reserved lists ports that must not be chosen (mixed, probe, capture).
func (r *runtimeManager) ensureRedirectPort(reserved ...int) int {
	r.mu.Lock()
	if r.redirectPort > 0 {
		p := r.redirectPort
		r.mu.Unlock()
		return p
	}
	r.mu.Unlock()
	skip := map[int]bool{}
	for _, p := range reserved {
		if p > 0 {
			skip[p] = true
		}
	}
	if p, err := mihomo.ManagedPort(); err == nil && !skip[p] {
		r.mu.Lock()
		r.redirectPort = p
		r.mu.Unlock()
		return p
	}
	// Fall back to probing the managed range directly.
	for i := 0; i < 64; i++ {
		if p, err := mihomo.ManagedPort(); err == nil && !skip[p] {
			r.mu.Lock()
			r.redirectPort = p
			r.mu.Unlock()
			return p
		}
	}
	return 0
}

func (r *runtimeManager) releaseRedirectPort() {
	r.mu.Lock()
	r.redirectPort = 0
	r.mu.Unlock()
}

// lanCandidate is one IPv4 address together with the interface it belongs to.
type lanCandidate struct {
	Name  string
	Flags net.Flags
	IP    net.IP
}

func isTunnelInterfaceName(name string) bool {
	n := strings.ToLower(name)
	for _, prefix := range []string{"utun", "tun", "tap", "wg", "ipsec", "ppp", "docker", "veth", "virbr", "br-", "bridge"} {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return false
}

func isBenchmarkIPv4(ip net.IP) bool {
	// 198.18.0.0/15 is reserved for benchmarking and used by TUN/fake-ip.
	_, cidr, _ := net.ParseCIDR("198.18.0.0/15")
	return cidr.Contains(ip)
}

// lanIPv4From selects the primary LAN IPv4 address from candidates. Tunnel,
// loopback, link-local and benchmark (198.18.0.0/15) addresses are ignored so
// an active TUN interface cannot shadow the real LAN address.
func lanIPv4From(candidates []lanCandidate) string {
	best := ""
	bestScore := -1
	for _, c := range candidates {
		ip4 := c.IP.To4()
		if ip4 == nil {
			continue
		}
		if c.Flags&net.FlagUp == 0 || c.Flags&net.FlagLoopback != 0 || c.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		if isTunnelInterfaceName(c.Name) {
			continue
		}
		if ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsLinkLocalMulticast() || ip4.IsUnspecified() || ip4.IsMulticast() || isBenchmarkIPv4(ip4) {
			continue
		}
		score := 0
		if ip4.IsPrivate() {
			score += 2
		}
		name := strings.ToLower(c.Name)
		if strings.HasPrefix(name, "en") || strings.HasPrefix(name, "eth") || strings.HasPrefix(name, "wl") {
			score += 4
		}
		if score > bestScore {
			bestScore = score
			best = ip4.String()
		}
	}
	return best
}

// lanIPv4 returns this machine's primary LAN IPv4 address, or "" when it
// cannot be determined. It enumerates interfaces instead of probing a route
// so that TUN mode does not return the TUN interface address.
func lanIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var candidates []lanCandidate
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip != nil {
				candidates = append(candidates, lanCandidate{Name: iface.Name, Flags: iface.Flags, IP: ip})
			}
		}
	}
	return lanIPv4From(candidates)
}

func (r *runtimeManager) desiredBackend() string {
	if !IsElevated() {
		kernel := r.core.kernelSetting()
		if r.core.tunSetting() || r.core.gatewaySetting() {
			// Gateway mode always forces TUN, so it needs the elevated helper
			// just like TUN mode does.
			return backendHelper
		}
		// Keep using an already-authorized helper even when TUN is off, the
		// proxy is stopped or the kernel setting changed: a resident helper
		// can switch kernels in place, so toggling TUN or kernel never asks
		// for the admin password again.
		r.mu.Lock()
		rt := r.rt
		backend := r.rtBackend
		r.mu.Unlock()
		if backend == backendHelper {
			if h, ok := rt.(*helperRuntime); ok && h.ProcAlive() {
				return backendHelper
			}
		}
		// A helper left resident by a previous session is already authorized;
		// bind the kernel to it even with TUN off so a later TUN toggle or
		// kernel switch is an in-place reload that never asks for the admin
		// password again.
		if residentHelperAlive(r.core.dataDir, kernel) {
			return backendHelper
		}
	}
	return backendEmbedded
}

// newControllerAddr allocates a fresh internal controller port and secret.
func newControllerAddr() (int, string, string, error) {
	port, err := mihomo.ManagedPort()
	if err != nil {
		return 0, "", "", err
	}
	return port, fmt.Sprintf("127.0.0.1:%d", port), randomSecret(), nil
}

// terminateRuntime fully releases a runtime. Helper runtimes are asked to
// exit, because their elevated process must not linger once no longer used.
func terminateRuntime(rt kernelRuntime) {
	if rt == nil {
		return
	}
	if h, ok := rt.(*helperRuntime); ok {
		_ = h.Terminate()
		return
	}
	_ = rt.Stop()
}

// newRuntimeLocked constructs a runtime object for the given kernel and
// backend without starting it. The caller must hold opMu.
func (r *runtimeManager) newRuntimeLocked(kernel, backend string) (kernelRuntime, error) {
	home := filepath.Join(r.core.dataDir, kernel)
	if kernel == compiler.KernelSingBox {
		if err := os.MkdirAll(home, 0o700); err != nil {
			return nil, fmt.Errorf("创建 sing-box 数据目录失败：%w", err)
		}
	} else if _, err := assets.Ensure(home); err != nil {
		return nil, fmt.Errorf("准备内置规则数据失败：%w", err)
	}
	if backend == backendHelper {
		return newHelperRuntime(kernel, home, r.ctrlAddr, r.secret, r.core.dataDir)
	}
	if kernel == compiler.KernelSingBox {
		return singbox.New(singbox.Options{
			HomeDir:        home,
			ControllerAddr: r.ctrlAddr,
			Secret:         r.secret,
		})
	}
	return mihomo.New(mihomo.Options{
		HomeDir:        home,
		ControllerAddr: r.ctrlAddr,
		Secret:         r.secret,
	})
}

// ensureRuntimeForLocked creates or reuses a runtime for an explicit kernel
// and backend, allocating a controller port and secret on first use. The
// caller must hold opMu.
func (r *runtimeManager) ensureRuntimeForLocked(kernel, backend string) (kernelRuntime, error) {
	if r.core.dataDir == "" {
		return nil, errors.New("数据目录未初始化")
	}
	if rt := r.runtimePtr(); rt != nil {
		r.mu.Lock()
		same := r.rtKernel == kernel && r.rtBackend == backend
		r.mu.Unlock()
		if same {
			return rt, nil
		}
		terminateRuntime(rt)
		r.mu.Lock()
		r.rt = nil
		r.rtKernel = ""
		r.rtBackend = ""
		r.mu.Unlock()
	}
	if r.ctrlAddr == "" {
		port, addr, secret, err := newControllerAddr()
		if err != nil {
			return nil, err
		}
		r.ctrlPort = port
		r.ctrlAddr = addr
		r.secret = secret
	}
	rt, err := r.newRuntimeLocked(kernel, backend)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.rt = rt
	r.rtKernel = kernel
	r.rtBackend = backend
	r.mu.Unlock()
	return rt, nil
}

// ensureRuntimeLocked creates or reuses the runtime matching the current
// kernel and TUN settings. The caller must hold opMu.
func (r *runtimeManager) ensureRuntimeLocked() (kernelRuntime, error) {
	return r.ensureRuntimeForLocked(r.core.kernelSetting(), r.desiredBackend())
}

// systemDNSUpstreams returns the system DNS servers captured before TUN mode
// redirects the resolver to 127.0.0.1. The list is cached so reloads while the
// override is active still compile with the real upstreams.
func (r *runtimeManager) systemDNSUpstreams() []string {
	if found := readSystemDNSServers(); len(found) > 0 {
		r.mu.Lock()
		r.sysDNS = found
		r.mu.Unlock()
		return found
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.sysDNS...)
}

func readSystemDNSServers() []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	out, err := exec.Command("/usr/sbin/scutil", "--dns").Output()
	if err != nil {
		return nil
	}
	var servers []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "nameserver[") {
			continue
		}
		_, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		server := strings.TrimSpace(value)
		if server == "" || strings.HasPrefix(server, "127.") || seen[server] {
			continue
		}
		seen[server] = true
		servers = append(servers, server)
	}
	return servers
}

// hostHasGlobalIPv6 reports whether any up, non-loopback interface owns a
// globally routable IPv6 address. The common macOS setup only has a
// link-local address on en0: DNS answers still carry AAAA records, clients
// prefer them, and direct dials fail with "no route to host". Only when a
// real global address exists should the kernel keep answering AAAA.
func hostHasGlobalIPv6() bool {
	interfaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		if hasGlobalIPv6Addr(addrs) {
			return true
		}
	}
	return false
}

// hasGlobalIPv6Addr reports whether addrs contains a usable global IPv6
// address: not IPv4, loopback, unspecified, link-local, multicast or
// unique-local (fc00::/7, which covers sing-box's own TUN address).
func hasGlobalIPv6Addr(addrs []net.Addr) bool {
	for _, addr := range addrs {
		var ip net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		default:
			continue
		}
		if ip == nil || ip.To4() != nil || ip.IsLoopback() || ip.IsUnspecified() {
			continue
		}
		if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
			ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
			continue
		}
		if len(ip) == net.IPv6len && ip[0]&0xfe == 0xfc {
			continue
		}
		return true
	}
	return false
}

// compileStrategy loads a strategy and its persisted selections and
// compiles it into a kernel configuration bound to the given ports.
func (r *runtimeManager) compileStrategy(strategyID string, mixedPort, probePort int) (*compiler.Result, model.Strategy, error) {
	return r.compileStrategyForKernel(strategyID, mixedPort, probePort, r.kernelOfRuntime())
}

func (r *runtimeManager) compileStrategyForKernel(strategyID string, mixedPort, probePort int, kernel string) (*compiler.Result, model.Strategy, error) {
	row, err := r.core.loadStrategyRow(strategyID)
	if err != nil {
		return nil, model.Strategy{}, err
	}
	sel, err := r.core.loadSelections(strategyID)
	if err != nil {
		return nil, model.Strategy{}, err
	}
	nodes, err := NewNodesService(r.core).ListNodes()
	if err != nil {
		return nil, model.Strategy{}, err
	}
	base := r.core.dataDir
	gatewayCfg, err := r.gatewayCompileOptions()
	if err != nil {
		return nil, model.Strategy{}, err
	}
	if gatewayCfg != nil && gateway.RedirectSupported() {
		skip := []int{mixedPort, probePort}
		if cp, cr := r.capturePorts(); cp > 0 {
			skip = append(skip, cp, cr)
		}
		gatewayCfg.RedirectPort = r.ensureRedirectPort(skip...)
	}
	tun := r.core.tunSetting() || gatewayCfg != nil
	capture, captureWarning := r.resolveCapture(mixedPort, probePort)
	allRuleSets, err := NewRuleSetService(r.core).PrepareRuleSets()
	if err != nil {
		return nil, model.Strategy{}, err
	}
	ruleSets := compiler.RuleSetFilesFor(row.Data, allRuleSets)
	var gwPlan *compiler.GatewayPlan
	if gatewayCfg != nil {
		plan, err := r.allocateGatewayPlan(gatewayCfg)
		if err != nil {
			return nil, model.Strategy{}, err
		}
		gwPlan = plan
	}
	res, err := compiler.CompileStrategy(row.Data, nodes, compiler.Options{
		MixedPort:   mixedPort,
		ProbePort:   probePort,
		Controller:  r.ctrlAddr,
		Secret:      r.secret,
		TestURL:     r.testURL(),
		LogLevel:    r.logLevel(),
		DNS:         r.core.dnsConfig(),
		SystemDNS:   r.systemDNSUpstreams(),
		DNSIPv4Only: !hostHasGlobalIPv6(),
		Selections:  sel,
		Kernel:      kernel,
		TUN:         tun,
		Gateway:     gatewayCfg,
		GatewayPlan: gwPlan,
		Capture:     capture,
		UDPDirect:   r.core.udpDirectSetting(),
		RejectQuic:  r.core.rejectQuicSetting(),
		AllowLan:    r.core.allowLanSetting(),
		GeoDir:      filepath.Join(base, "singbox", "geo"),
		RuleSetDir:  filepath.Join(base, "singbox", "rulesets"),
		WorkDir:     filepath.Join(base, "singbox"),
		RuleSets:    ruleSets,
	})
	if err != nil {
		return nil, model.Strategy{}, err
	}
	res.CaptureWarning = captureWarning
	return res, row.Data, nil
}

// gatewayCompileOptions resolves the LAN gateway settings for compilation.
// It returns nil when gateway mode is disabled.
func (r *runtimeManager) gatewayCompileOptions() (*compiler.GatewayConfig, error) {
	if !r.core.gatewaySetting() {
		return nil, nil
	}
	if !gateway.Supported() {
		return nil, errors.New("局域网网关模式仅支持 Linux 与 macOS")
	}
	resolved, err := gateway.Resolve(
		compiler.SplitList(r.core.getSetting(settingGatewayInterfaces, "")),
		compiler.SplitList(r.core.getSetting(settingGatewayLanCidrs, "")),
	)
	if err != nil {
		return nil, fmt.Errorf("网关模式配置无效：%w", err)
	}
	return &compiler.GatewayConfig{
		Interfaces:        resolved.Interfaces,
		ExcludeInterfaces: resolved.ExcludeInterfaces,
		ExcludeCIDRs:      resolved.ExcludeCIDRs,
		RejectQuic:        r.core.rejectQuicSetting(),
	}, nil
}

// allocateGatewayPlan picks non-overlapping TUN/fake-IP prefixes for the
// current network state so gateway mode never collides with a LAN subnet, a
// Docker bridge, a route or a local client's 198.18.0.0/15 fake-IP pool.
func (r *runtimeManager) allocateGatewayPlan(cfg *compiler.GatewayConfig) (*compiler.GatewayPlan, error) {
	plan, err := gateway.Allocate(cfg.ExcludeCIDRs, true)
	if err != nil {
		return nil, fmt.Errorf("分配网关地址失败：%w", err)
	}
	return &compiler.GatewayPlan{
		TUNIPv4:  plan.TUNIPv4,
		TUNIPv6:  plan.TUNIPv6,
		FakeIPv4: plan.FakeIPv4,
		FakeIPv6: plan.FakeIPv6,
	}, nil
}

// gatewayConfigOf projects the compiled gateway info into the firewall
// config shape so the runtime can apply it and detect unchanged rules.
func gatewayConfigOf(plan *compiler.Result) gateway.Config {
	if plan == nil || plan.Gateway == nil {
		return gateway.Config{}
	}
	return gateway.Config{
		Interfaces:   plan.Gateway.Interfaces,
		ExcludeCIDRs: plan.Gateway.ExcludeCIDRs,
		TUNName:      plan.Gateway.TUNName,
		TUNIPv4:      plan.Gateway.TUNIPv4,
		TUNIPv6:      plan.Gateway.TUNIPv6,
		DNSIPv4:      plan.Gateway.DNSIPv4,
		DNSIPv6:      plan.Gateway.DNSIPv6,
		RedirectPort: plan.Gateway.RedirectPort,
		RejectQuic:   plan.Gateway.RejectQuic,
	}
}

func (r *runtimeManager) applyGateway(plan *compiler.Result) error {
	if plan == nil || plan.Gateway == nil {
		return nil
	}
	cfg := gatewayConfigOf(plan)
	// When TUN runs in the elevated helper (non-root desktop app), gateway
	// rules must be installed by that root process as well.
	if h, ok := r.runtimePtr().(*helperRuntime); ok && h.ProcAlive() {
		return h.ApplyGateway(cfg)
	}
	mgr := r.core.gatewayManager()
	if mgr == nil {
		return errors.New("局域网网关管理器未初始化")
	}
	return mgr.Apply(cfg)
}

func (r *runtimeManager) stopGateway() {
	if h, ok := r.runtimePtr().(*helperRuntime); ok && h.ProcAlive() {
		if err := h.ClearGateway(); err != nil && r.core.logs != nil {
			r.core.logs.app("warn", "清理局域网网关规则失败：%v", err)
		}
		return
	}
	mgr := r.core.gatewayManager()
	if mgr == nil {
		return
	}
	if err := mgr.Stop(); err != nil && r.core.logs != nil {
		r.core.logs.app("warn", "清理局域网网关规则失败：%v", err)
	}
}

// resolveCapture decides whether capture rules should be compiled. Capture
// works for both the TUN inbound and the mixed proxy port, so it does not
// depend on TUN mode. The capture and reentry ports are allocated randomly by
// skate. When mitmproxy is not listening on the capture port, capture is
// skipped so matched traffic simply follows the normal strategy (default
// routing).
func (r *runtimeManager) resolveCapture(reserved ...int) (*compiler.CaptureConfig, string) {
	base := r.core.captureConfig()
	if base == nil {
		return nil, ""
	}
	port, reentry := r.ensureCapturePorts(reserved...)
	cfg := r.core.captureConfigWithPorts(port, reentry)
	if cfg == nil {
		return nil, ""
	}
	if !capturePortListening(cfg.Port) {
		cfg.Fallback = true
		return cfg, fmt.Sprintf("抓包端口 127.0.0.1:%d 未启动（mitmproxy 未监听），已回落到默认路由", cfg.Port)
	}
	return cfg, ""
}

func capturePortListening(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// capturePorts returns the currently allocated capture and reentry ports,
// or zeros when none have been allocated yet.
func (r *runtimeManager) capturePorts() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.capturePort, r.captureReentryPort
}

func (r *runtimeManager) setCaptureState(active bool, warning string) {
	r.mu.Lock()
	prevActive := r.captureActive
	prevWarn := r.captureWarn
	r.captureActive = active
	r.captureWarn = warning
	r.mu.Unlock()
	if r.core.logs == nil {
		return
	}
	if warning != "" && warning != prevWarn {
		r.core.logs.app("warn", "%s", warning)
	}
	if active && !prevActive {
		port, reentry := r.capturePorts()
		if port > 0 && reentry > 0 {
			r.core.logs.app("info", "抓包已生效：捕获流量发往 127.0.0.1:%d，回程入站 127.0.0.1:%d", port, reentry)
		}
	}
}

// startKernelLocked applies plan and waits for the controller to answer.
// The caller must hold opMu.
func (r *runtimeManager) startKernelLocked(plan *compiler.Result) error {
	rt, err := r.ensureRuntimeLocked()
	if err != nil {
		return err
	}
	return r.startPreparedLocked(rt, plan)
}

func (r *runtimeManager) stopKernelLocked() {
	r.stopGateway()
	r.stopCaptureWatcher()
	r.stopTrafficSampler()
	if r.core.logs != nil {
		r.core.logs.detach()
	}
	rt := r.runtimePtr()
	if rt != nil {
		if err := rt.Stop(); err != nil && r.core.logs != nil {
			r.core.logs.app("error", "停止内核失败：%v", err)
		}
	}
	r.mu.Lock()
	r.running = false
	r.probeOnly = false
	r.strategyID = ""
	r.strategyName = ""
	r.plan = nil
	r.probePlan = nil
	r.startedAt = 0
	r.captureActive = false
	r.captureWarn = ""
	r.mu.Unlock()
	r.releaseRedirectPort()
}

func (r *runtimeManager) setError(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil {
		r.lastError = ""
		return
	}
	r.lastError = err.Error()
	if r.core.logs != nil {
		go r.core.logs.app("error", "%v", err)
	}
}

func parsePortSetting(core *Core, key string, def int) int {
	v := core.getSetting(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 || n > 65535 {
		return def
	}
	return n
}

// portUnavailableReason explains why port cannot be bound, or returns "" when
// it is free. When the kernel runs in the elevated helper the probe is done
// there so it runs with the kernel's own uid; otherwise it is local.
func (r *runtimeManager) portUnavailableReason(port int) string {
	if h, ok := r.runtimePtr().(*helperRuntime); ok {
		if reason, err := h.CheckPort(port); err == nil {
			return reason
		}
	}
	return mihomo.PortUnavailableReason(port)
}

func (r *runtimeManager) start(strategyID string, systemProxy bool) (RuntimeStatus, error) {
	if strategyID == "" {
		strategyID = r.core.activeStrategyID()
	}
	r.opMu.Lock()
	defer r.opMu.Unlock()
	defer r.core.notifyState()
	return r.startLocked(strategyID, systemProxy, 0)
}

// startLocked starts the proxy while the caller holds opMu. preferredPort <= 0
// reads the configured mixed port.
// resetRuntimeLocked discards the current runtime and its controller port so
// the next start creates a fresh kernel instance bound to a fresh internal
// port. Stale listeners (for example a just-exited helper's controller) can
// otherwise linger and make the next start fail with "address already in use".
func (r *runtimeManager) resetRuntimeLocked() {
	r.stopGateway()
	terminateRuntime(r.runtimePtr())
	r.mu.Lock()
	r.rt = nil
	r.rtKernel = ""
	r.rtBackend = ""
	r.ctrlPort = 0
	r.ctrlAddr = ""
	r.secret = ""
	r.mu.Unlock()
}

func isControllerBindConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "address already in use") &&
		(strings.Contains(msg, "external controller") || strings.Contains(msg, "controller listen"))
}

func (r *runtimeManager) startLocked(strategyID string, systemProxy bool, preferredPort int) (RuntimeStatus, error) {
	r.mu.Lock()
	already := r.running
	r.mu.Unlock()
	if already {
		return r.status(), errors.New("代理已在运行")
	}
	// A leftover system-proxy backup from a previous crash means the system
	// proxy may still point at an old port; restore the user's settings
	// before applying a new system proxy on start.
	if r.core.getSetting(settingSystemProxy, "0") == "1" {
		if mgr := r.core.sysproxyManager(); mgr != nil && mgr.HasBackup() {
			if _, err := mgr.RecoverRestores(); err == nil && r.core.logs != nil {
				r.core.logs.app("info", "已恢复上次残留的系统代理设置")
			}
		}
	}

	// Keep an already-authorized helper process across stop/start (rotating
	// only the internal controller port); otherwise start from a clean runtime.
	reuseHelper := false
	if rt := r.runtimePtr(); rt != nil {
		if h, ok := rt.(*helperRuntime); ok && h.ProcAlive() && r.desiredBackend() == backendHelper {
			reuseHelper = true
		}
	}
	if reuseHelper {
		h := r.runtimePtr().(*helperRuntime)
		kernel := r.core.kernelSetting()
		if err := h.SetKernel(kernel); err != nil {
			r.setError(err)
			return r.status(), err
		}
		port, addr, secret, err := newControllerAddr()
		if err != nil {
			r.setError(err)
			return r.status(), err
		}
		r.mu.Lock()
		r.rtKernel = kernel
		r.ctrlPort = port
		r.ctrlAddr = addr
		r.secret = secret
		r.mu.Unlock()
		h.SetController(addr, secret)
	} else {
		r.resetRuntimeLocked()
		if _, err := r.ensureRuntimeLocked(); err != nil {
			r.setError(err)
			return r.status(), err
		}
	}
	// A helper adopted at startup (or kept from a previous run) may still be
	// running a kernel from before: `mygo dev` hot reload kills the app
	// without running shutdown, leaving the kernel (and its mixed port and TUN
	// routes) alive in the resident helper. Stop it before probing the port,
	// otherwise the probe sees our own listener and reports it busy.
	if h, ok := r.runtimePtr().(*helperRuntime); ok {
		if err := h.StopStaleKernel(); err != nil && r.core.logs != nil {
			r.core.logs.app("warn", "清理残留内核失败：%v", err)
		}
	}
	preferred := preferredPort
	if preferred <= 0 {
		preferred = parsePortSetting(r.core, settingMixedPort, mihomo.DefaultMixedPort)
	}
	mixedPort := preferred
	// The configured port is user-visible; never silently fall back to a
	// random port. Allow a short grace period for a previous kernel's
	// listener to finish closing.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if reason := r.portUnavailableReason(mixedPort); reason == "" {
			break
		}
		if time.Now().After(deadline) {
			reason := r.portUnavailableReason(mixedPort)
			err := fmt.Errorf("混合端口 %d 不可用：%s（请更换端口或关闭占用它的程序）", mixedPort, reason)
			r.setError(err)
			return r.status(), err
		}
		time.Sleep(50 * time.Millisecond)
	}
	var plan *compiler.Result
	var st model.Strategy
	for attempt := 0; ; attempt++ {
		probePort, err := mihomo.ManagedPort()
		if err != nil {
			r.setError(err)
			return r.status(), err
		}
		if mixedPort == probePort {
			probePort, err = mihomo.ManagedPort()
			if err != nil {
				r.setError(err)
				return r.status(), err
			}
		}
		plan, st, err = r.compileStrategy(strategyID, mixedPort, probePort)
		if err != nil {
			r.setError(err)
			return r.status(), err
		}
		if err = r.startKernelLocked(plan); err == nil {
			break
		}
		if attempt >= 2 || !isControllerBindConflict(err) {
			r.setError(err)
			return r.status(), err
		}
		// The controller port was taken between allocation and bind; rotate
		// to a fresh port and try again.
		if reuseHelper {
			h := r.runtimePtr().(*helperRuntime)
			port, addr, secret, err := newControllerAddr()
			if err != nil {
				r.setError(err)
				return r.status(), err
			}
			r.mu.Lock()
			r.ctrlPort = port
			r.ctrlAddr = addr
			r.secret = secret
			r.mu.Unlock()
			h.SetController(addr, secret)
			continue
		}
		r.resetRuntimeLocked()
		if _, err := r.ensureRuntimeLocked(); err != nil {
			r.setError(err)
			return r.status(), err
		}
	}
	r.mu.Lock()
	r.running = true
	r.strategyID = strategyID
	r.strategyName = st.Name
	r.plan = plan
	r.startedAt = time.Now().Unix()
	r.lastError = ""
	r.mu.Unlock()
	r.startCaptureWatcher()
	_ = r.core.setSetting(settingActiveStrategy, strategyID)
	_ = r.core.setSetting(settingSystemProxy, boolString(systemProxy))
	if r.core.logs != nil {
		listenAddr := "127.0.0.1"
		if plan.AllowLan {
			listenAddr = "0.0.0.0"
		}
		r.core.logs.app("info", "代理已启动：策略「%s」，混合端口 %s:%d，TUN=%v，局域网可见=%v，系统代理=%v", st.Name, listenAddr, mixedPort, plan.TUN, plan.AllowLan, systemProxy)
	}

	if systemProxy {
		if err := r.enableSystemProxyLocked(mixedPort); err != nil {
			// Do not leave the kernel running when the user asked for the
			// system proxy and it could not be applied.
			r.stopKernelLocked()
			r.setError(err)
			return r.status(), err
		}
	}
	return r.status(), nil
}

func (r *runtimeManager) stop() (RuntimeStatus, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	defer r.core.notifyState()
	var firstErr error
	if err := r.disableSystemProxyLocked(); err != nil {
		firstErr = err
	}
	r.stopKernelLocked()
	if r.core.logs != nil {
		r.core.logs.app("info", "代理已停止")
	}
	return r.status(), firstErr
}

func (r *runtimeManager) setStrategy(strategyID string) (RuntimeStatus, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	defer r.core.notifyState()

	row, err := r.core.loadStrategyRow(strategyID)
	if err != nil {
		return r.status(), err
	}
	r.mu.Lock()
	running := r.running
	plan := r.plan
	r.mu.Unlock()
	if !running || plan == nil {
		if r.core.activeStrategyID() == strategyID {
			return r.status(), nil
		}
		// Stopped: make sure the strategy is structurally valid before
		// making it the active choice.
		nodes, _ := NewNodesService(r.core).ListNodes()
		val := strategy.Validate(row.Data, nodes)
		if !val.Valid {
			msg := "策略校验未通过"
			if len(val.Errors) > 0 {
				msg = val.Errors[0].Message
			}
			return r.status(), errors.New(msg)
		}
		if err := r.core.setSetting(settingActiveStrategy, strategyID); err != nil {
			return r.status(), err
		}
		r.mu.Lock()
		r.strategyID = strategyID
		r.strategyName = row.Data.Name
		r.mu.Unlock()
		return r.status(), nil
	}

	newPlan, st, err := r.compileStrategy(strategyID, plan.MixedPort, plan.ProbePort)
	if err != nil {
		return r.status(), err
	}
	rt := r.runtimePtr()
	if rt == nil {
		return r.status(), errors.New("内核未运行")
	}
	if err := rt.Reload(newPlan.Config); err != nil {
		// Reload validates before touching the running config, so the old
		// strategy is still active.
		return r.status(), fmt.Errorf("切换策略失败：%w", err)
	}
	r.syncTunDNS(rt, newPlan.TUN)
	if r.core.logs != nil {
		r.core.logs.attach(rt, r.logLevel())
	}
	if err := r.core.setSetting(settingActiveStrategy, strategyID); err != nil {
		return r.status(), err
	}
	r.mu.Lock()
	r.plan = newPlan
	r.strategyID = strategyID
	r.strategyName = st.Name
	r.lastError = ""
	r.mu.Unlock()
	if r.core.logs != nil {
		r.core.logs.app("info", "已切换策略：%s（热加载）", st.Name)
	}
	return r.status(), nil
}

// reloadRunning recompiles and hot reloads the active strategy. It is a
// no-op when the proxy is stopped.
func (r *runtimeManager) reloadRunning() error {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	err := r.reloadRunningLocked()
	if err == nil {
		r.core.notifyState()
	}
	return err
}

func (r *runtimeManager) reloadRunningLocked() error {
	r.mu.Lock()
	running := r.running
	plan := r.plan
	strategyID := r.strategyID
	r.mu.Unlock()
	if !running || plan == nil {
		return nil
	}
	newPlan, _, err := r.compileStrategy(strategyID, plan.MixedPort, plan.ProbePort)
	if err != nil {
		return err
	}
	rt := r.runtimePtr()
	if rt == nil {
		return errors.New("内核未运行")
	}
	// Gateway rules depend only on interfaces, TUN name/addresses, DNS and
	// the redirect port, not on the node list. Rebuilding iptables/pf on every
	// node change costs seconds on a router and briefly leaves LAN traffic
	// unmanaged, so skip it when the compiled gateway config is unchanged.
	// macOS keeps rebuilding because the system-assigned utun name can change
	// when the kernel restarts (TUNName there is empty).
	oldGw := gatewayConfigOf(plan)
	newGw := gatewayConfigOf(newPlan)
	gatewayChanged := !oldGw.Equal(newGw) || newGw.TUNName == ""
	if gatewayChanged && plan.Gateway != nil {
		r.stopGateway()
	}
	if err := rt.Reload(newPlan.Config); err != nil {
		if gatewayChanged && plan.Gateway != nil {
			_ = r.applyGateway(plan)
		}
		return err
	}
	r.syncTunDNS(rt, newPlan.TUN)
	if newPlan.Gateway != nil && gatewayChanged {
		if err := r.applyGateway(newPlan); err != nil {
			if rerr := rt.Reload(plan.Config); rerr == nil {
				r.syncTunDNS(rt, plan.TUN)
				if plan.Gateway != nil {
					_ = r.applyGateway(plan)
				}
			}
			return err
		}
	}
	if r.core.logs != nil {
		r.core.logs.attach(rt, r.logLevel())
	}
	r.mu.Lock()
	r.plan = newPlan
	r.lastError = ""
	r.mu.Unlock()
	r.setCaptureState(newPlan.Capture, newPlan.CaptureWarning)
	return nil
}

// compileCapturePorts ensures the capture configuration has allocated ports
// and returns them. When the proxy is running and capture is enabled, the
// kernel is reloaded if the compiled config does not yet carry the allocated
// ports (for example capture was just enabled or mitmweb moved to another
// port), so the kernel's capture rules and outbound always target the port
// mitmweb listens on.
func (r *runtimeManager) compileCapturePorts() (int, int, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	if r.core.captureConfig() == nil {
		return 0, 0, nil
	}
	r.mu.Lock()
	running := r.running && !r.probeOnly
	plan := r.plan
	r.mu.Unlock()
	var reserved []int
	if plan != nil {
		reserved = []int{plan.MixedPort, plan.ProbePort}
	} else {
		reserved = []int{parsePortSetting(r.core, settingMixedPort, mihomo.DefaultMixedPort)}
	}
	port, reentry := r.ensureCapturePorts(reserved...)
	if port <= 0 || reentry <= 0 {
		return 0, 0, nil
	}
	if running {
		if plan == nil || plan.CapturePort != port || plan.CaptureReentryPort != reentry {
			if err := r.reloadRunningLocked(); err != nil {
				return port, reentry, err
			}
		}
	}
	return port, reentry, nil
}

// adaptCapturePort forces the kernel to use port for the capture outbound.
// It is called after mitmweb moved to a different port than the one the
// kernel compiled (the requested port was occupied).
func (r *runtimeManager) adaptCapturePort(port, reentry int) (int, int, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	r.mu.Lock()
	r.capturePort, r.captureReentryPort = port, reentry
	r.mu.Unlock()
	if r.core.captureConfig() == nil {
		return port, reentry, nil
	}
	r.mu.Lock()
	running := r.running && !r.probeOnly
	r.mu.Unlock()
	if running {
		return port, reentry, r.reloadRunningLocked()
	}
	return port, reentry, nil
}

// reloadCurrent recompiles and hot reloads the running strategy so changed
// settings (DNS, log level, ...) take effect without stopping the proxy.
func (r *runtimeManager) reloadCurrent() (RuntimeStatus, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	defer r.core.notifyState()
	return r.reloadCurrentLocked()
}

// reloadCurrentLocked is reloadCurrent without acquiring opMu.
func (r *runtimeManager) reloadCurrentLocked() (RuntimeStatus, error) {
	r.mu.Lock()
	running := r.running
	probeOnly := r.probeOnly
	rt := r.rt
	r.mu.Unlock()
	if !running || probeOnly || rt == nil {
		return r.status(), nil
	}
	r.mu.Lock()
	oldKernel := r.rtKernel
	oldBackend := r.rtBackend
	plan := r.plan
	strategyID := r.strategyID
	r.mu.Unlock()
	wantKernel := r.core.kernelSetting()
	wantBackend := r.desiredBackend()
	if oldKernel != "" && (wantKernel != oldKernel || wantBackend != oldBackend) {
		if err := r.switchRuntimeLocked(strategyID, plan, oldKernel, oldBackend, wantKernel, wantBackend); err != nil {
			_ = r.core.setSetting(settingKernel, oldKernel)
			if plan != nil {
				_ = r.core.setSetting(settingTunMode, boolString(plan.TUN))
			}
			r.setError(err)
			return r.status(), err
		}
		if r.core.logs != nil {
			if wantKernel != oldKernel {
				r.core.logs.app("info", "已切换内核：%s", kernelDisplayName(wantKernel))
			} else {
				r.core.logs.app("info", "已重新加载内核模式（TUN=%v）", r.core.tunSetting())
			}
		}
		return r.status(), nil
	}
	if err := r.reloadRunningLocked(); err != nil {
		if plan != nil {
			_ = r.core.setSetting(settingTunMode, boolString(plan.TUN))
		}
		r.setError(err)
		return r.status(), err
	}
	if r.core.logs != nil {
		r.core.logs.app("info", "已重新加载内核配置（设置已应用）")
	}
	return r.status(), nil
}

func kernelDisplayName(kernel string) string {
	if kernel == compiler.KernelSingBox {
		return "sing-box"
	}
	return "mihomo"
}

// switchRuntimeLocked rebuilds the running kernel under another core or TUN
// backend while keeping the mixed/probe ports. If the new runtime fails to
// start, the old runtime and strategy are restored. The caller must hold opMu.
func (r *runtimeManager) switchRuntimeLocked(strategyID string, oldPlan *compiler.Result, oldKernel, oldBackend, newKernel, newBackend string) error {
	if oldPlan == nil {
		return errors.New("内核未运行")
	}
	newPlan, _, err := r.compileStrategyForKernel(strategyID, oldPlan.MixedPort, oldPlan.ProbePort, newKernel)
	if err != nil {
		return fmt.Errorf("切换内核失败：%w", err)
	}
	r.stopGateway()
	oldRT := r.runtimePtr()
	// When both kernels run in the elevated helper, keep the authorized helper
	// process and let it switch kernels in place instead of terminating it and
	// launching another elevated helper (which would prompt for a password).
	keepHelper := false
	if oldHelper, ok := oldRT.(*helperRuntime); ok && newBackend == backendHelper && !IsElevated() && oldHelper.ProcAlive() {
		if stopErr := oldHelper.Stop(); stopErr == nil {
			keepHelper = true
		} else {
			terminateRuntime(oldRT)
		}
	}
	newRT, err := r.newRuntimeLocked(newKernel, newBackend)
	if err != nil {
		if keepHelper {
			if restoreErr := r.startPreparedLocked(oldRT, oldPlan); restoreErr != nil {
				r.mu.Lock()
				r.running = false
				r.plan = nil
				r.probeOnly = false
				r.mu.Unlock()
				return fmt.Errorf("切换内核失败：%v（恢复原内核也失败：%v）", err, restoreErr)
			}
		} else if oldPlan.Gateway != nil {
			_ = r.applyGateway(oldPlan)
		}
		return fmt.Errorf("切换内核失败：%w", err)
	}
	if oldRT != nil && !keepHelper {
		terminateRuntime(oldRT)
	}
	if r.core.logs != nil {
		r.core.logs.detach()
	}
	r.mu.Lock()
	r.rt = newRT
	r.rtKernel = newKernel
	r.rtBackend = newBackend
	r.mu.Unlock()
	startErr := r.startPreparedLocked(newRT, newPlan)
	if startErr == nil {
		r.mu.Lock()
		r.plan = newPlan
		r.lastError = ""
		r.mu.Unlock()
		return nil
	}
	if _, ok := newRT.(*helperRuntime); ok {
		// Keep the helper resident so the restored kernel can reuse it without
		// another authorization prompt.
		_ = newRT.Stop()
	} else {
		terminateRuntime(newRT)
	}
	// Restore the previous kernel, backend and config.
	restoreRT, restoreErr := r.newRuntimeLocked(oldKernel, oldBackend)
	if restoreErr == nil {
		r.mu.Lock()
		r.rt = restoreRT
		r.rtKernel = oldKernel
		r.rtBackend = oldBackend
		r.mu.Unlock()
		restoreErr = r.startPreparedLocked(restoreRT, oldPlan)
		if restoreErr != nil {
			if _, ok := restoreRT.(*helperRuntime); !ok {
				terminateRuntime(restoreRT)
			}
		}
	}
	if restoreErr != nil {
		r.mu.Lock()
		r.running = false
		r.plan = nil
		r.probeOnly = false
		r.mu.Unlock()
		return fmt.Errorf("切换内核失败：%v（恢复原内核也失败：%v）", startErr, restoreErr)
	}
	return fmt.Errorf("切换内核失败：%w", startErr)
}

type dnSCacheFlusher interface {
	FlushDNSCache() error
}

type systemDNSSyncer interface {
	EnableSystemDNS(controllerAddr, secret string) error
	DisableSystemDNS() error
}

// syncTunDNS keeps the macOS system resolver in sync with TUN mode. On macOS,
// mDNSResponder scopes its DNS queries to the physical interface and bypasses
// the TUN routes, so a root helper runs a local loopback DNS relay backed by
// the kernel's DNS API and temporarily points the system resolver at it.
func (r *runtimeManager) syncTunDNS(rt kernelRuntime, tun bool) {
	if f, ok := rt.(dnSCacheFlusher); ok {
		_ = f.FlushDNSCache()
	}
	syncer, ok := rt.(systemDNSSyncer)
	if !ok {
		return
	}
	var err error
	if tun {
		r.mu.Lock()
		addr, secret := r.ctrlAddr, r.secret
		r.mu.Unlock()
		err = syncer.EnableSystemDNS(addr, secret)
	} else {
		err = syncer.DisableSystemDNS()
	}
	if err != nil && r.core.logs != nil {
		r.core.logs.app("warn", "同步 TUN 系统 DNS 失败：%v", err)
	}
}

// isTunRouteTransient reports whether a kernel start error is the known
// transient route failure right after a TUN device is (re)created. On Linux
// the IPv6 address assigned to the new TUN stays tentative during DAD for up
// to ~1s; sing-tun installs routes via that gateway immediately, and the
// kernel rejects them with ENETUNREACH/EHOSTUNREACH ("no route to host").
// A short retry succeeds once DAD finishes.
func isTunRouteTransient(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "add route") ||
		strings.Contains(msg, "set routes") ||
		strings.Contains(msg, "no route to host")
}

// startKernelWithRetry starts the kernel, retrying transient TUN route
// failures caused by IPv6 DAD on a freshly created device.
func startKernelWithRetry(rt kernelRuntime, plan *compiler.Result) error {
	const attempts = 4
	var lastErr error
	for i := 0; i < attempts; i++ {
		if lastErr = rt.Start(plan.Config); lastErr == nil {
			return nil
		}
		if !isTunRouteTransient(lastErr) || i == attempts-1 {
			return lastErr
		}
		time.Sleep(1200 * time.Millisecond)
	}
	return lastErr
}

// startPreparedLocked starts an already constructed runtime and waits for its
// controller. Logs are re-attached on success.
func (r *runtimeManager) startPreparedLocked(rt kernelRuntime, plan *compiler.Result) error {
	if err := startKernelWithRetry(rt, plan); err != nil {
		return fmt.Errorf("启动内核失败：%w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := rt.WaitReady(ctx); err != nil {
		_ = rt.Stop()
		return fmt.Errorf("内核未就绪：%w", err)
	}
	ver, _ := rt.Version(ctx)
	r.mu.Lock()
	r.kernelVersion = ver
	r.mu.Unlock()
	if plan.TUN {
		r.syncTunDNS(rt, true)
	}
	if plan.Gateway != nil {
		if err := r.applyGateway(plan); err != nil {
			_ = rt.Stop()
			if plan.TUN {
				r.syncTunDNS(rt, false)
			}
			return fmt.Errorf("配置局域网网关失败：%w", err)
		}
	}
	if r.core.logs != nil {
		for _, w := range plan.Warnings {
			r.core.logs.app("warn", "%s", w)
		}
		r.core.logs.attach(rt, r.logLevel())
	}
	r.setCaptureState(plan.Capture, plan.CaptureWarning)
	r.startTrafficSampler(rt)
	return nil
}

// startTrafficSampler keeps the latest traffic rate from the kernel so the
// tray title and status tooltip can show live rates without opening their
// own controller stream.
func (r *runtimeManager) startTrafficSampler(rt kernelRuntime) {
	r.stopTrafficSampler()
	if rt == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.mu.Lock()
	r.trafficCancel = cancel
	r.trafficUp = 0
	r.trafficDown = 0
	r.trafficAt = 0
	r.mu.Unlock()
	go func() {
		stream, err := rt.Traffic(ctx)
		if err != nil {
			return
		}
		for t := range stream {
			r.mu.Lock()
			r.trafficUp = t.Up
			r.trafficDown = t.Down
			r.trafficAt = time.Now().Unix()
			r.mu.Unlock()
		}
	}()
}

func (r *runtimeManager) stopTrafficSampler() {
	r.mu.Lock()
	cancel := r.trafficCancel
	r.trafficCancel = nil
	r.trafficUp = 0
	r.trafficDown = 0
	r.trafficAt = 0
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// selectNode switches a select group of the active strategy to the given
// node ID through the kernel controller. A fallback (composition) group is
// resolved to its source group holding the node; the node is selected inside
// the source that the failure chain reaches first.
func (r *runtimeManager) selectNode(groupID, nodeID string) error {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	r.mu.Lock()
	running := r.running
	plan := r.plan
	rt := r.rt
	r.mu.Unlock()
	if !running || plan == nil || rt == nil {
		return errors.New("代理未运行")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, ok := plan.GroupNames[groupID]; ok {
		member, ok := plan.SelectKernelName(groupID, nodeID)
		if !ok {
			return errors.New("所选节点不在该代理组中")
		}
		return rt.Select(ctx, plan.GroupNames[groupID], member)
	}
	kernelNode, ok := plan.KernelNames[nodeID]
	if !ok {
		return errors.New("所选节点不在内核配置中")
	}
	for _, src := range plan.FallbackSourcesFor(groupID) {
		if _, ok := plan.GroupNames[src]; !ok || !plan.ContainsNode(src, nodeID) {
			continue
		}
		return rt.Select(ctx, plan.GroupNames[src], kernelNode)
	}
	return fmt.Errorf("代理组不存在：%s", groupID)
}

func (r *runtimeManager) setSystemProxy(enabled bool) (RuntimeStatus, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	defer r.core.notifyState()

	r.mu.Lock()
	sysEnabled := r.sysEnabled
	running := r.running
	plan := r.plan
	r.mu.Unlock()

	if enabled {
		if sysEnabled {
			return r.status(), nil
		}
		if !running || plan == nil {
			return r.status(), errors.New("请先开启代理")
		}
		if err := r.enableSystemProxyLocked(plan.MixedPort); err != nil {
			return r.status(), err
		}
	} else {
		if !sysEnabled {
			return r.status(), nil
		}
		if err := r.disableSystemProxyLocked(); err != nil {
			return r.status(), err
		}
	}
	_ = r.core.setSetting(settingSystemProxy, boolString(enabled))
	return r.status(), nil
}

func (r *runtimeManager) enableSystemProxyLocked(port int) error {
	mgr := r.core.sysproxyManager()
	if mgr == nil {
		return errors.New("数据目录未初始化")
	}
	if !mgr.Available() {
		return sysproxy.ErrUnsupported
	}
	backup, err := mgr.Enable("127.0.0.1", port)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.sysBackup = &backup
	r.sysEnabled = true
	r.mu.Unlock()
	return nil
}

func (r *runtimeManager) disableSystemProxyLocked() error {
	mgr := r.core.sysproxyManager()
	r.mu.Lock()
	backup := r.sysBackup
	r.mu.Unlock()
	if mgr == nil || backup == nil {
		r.mu.Lock()
		r.sysEnabled = false
		r.sysBackup = nil
		r.mu.Unlock()
		return nil
	}
	if err := mgr.Restore(*backup); err != nil {
		return fmt.Errorf("恢复系统代理失败：%w", err)
	}
	r.mu.Lock()
	r.sysEnabled = false
	r.sysBackup = nil
	r.mu.Unlock()
	return nil
}

// setTun updates the TUN mode setting and applies it to a running proxy.
func (r *runtimeManager) setTun(enabled bool) (RuntimeStatus, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	defer r.core.notifyState()
	if err := r.core.setSetting(settingTunMode, boolString(enabled)); err != nil {
		return r.status(), err
	}
	r.mu.Lock()
	running := r.running
	probeOnly := r.probeOnly
	r.mu.Unlock()
	if !running || probeOnly {
		r.setError(nil)
		return r.status(), nil
	}
	if _, err := r.reloadCurrentLocked(); err != nil {
		r.setError(err)
		return r.status(), err
	}
	if r.core.logs != nil {
		r.core.logs.app("info", "TUN 模式已%s", map[bool]string{true: "开启", false: "关闭"}[enabled])
	}
	return r.status(), nil
}

// setCapture turns packet capture on or off, hot reloading a running kernel.
// On reload failure the previous setting is restored.
func (r *runtimeManager) setCapture(enabled bool) (RuntimeStatus, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	defer r.core.notifyState()
	prev := r.core.captureEnabledSetting()
	if err := r.core.setSetting(settingCaptureEnabled, boolString(enabled)); err != nil {
		return r.status(), err
	}
	savedPort, savedReentry := r.capturePorts()
	if !enabled {
		r.releaseCapturePorts()
	}
	r.mu.Lock()
	running := r.running && !r.probeOnly
	r.mu.Unlock()
	if !running {
		r.setError(nil)
		return r.status(), nil
	}
	if _, err := r.reloadCurrentLocked(); err != nil {
		// Restore the previous ports when a failed reload had released them.
		if !enabled && savedPort > 0 && savedReentry > 0 {
			r.mu.Lock()
			r.capturePort, r.captureReentryPort = savedPort, savedReentry
			r.mu.Unlock()
		}
		_ = r.core.setSetting(settingCaptureEnabled, boolString(prev))
		r.setError(err)
		return r.status(), err
	}
	if r.core.logs != nil {
		r.core.logs.app("info", "抓包已%s", map[bool]string{true: "开启", false: "关闭"}[enabled])
	}
	return r.status(), nil
}

// SetCaptureAndMitmweb is used by the overview page toggle: enabling capture
// also starts the managed mitmweb process, and disabling capture stops it.
func (s *RuntimeService) SetCaptureAndMitmweb(enabled bool) (RuntimeStatus, error) {
	st, err := s.core.rtm.setCapture(enabled)
	if err != nil {
		return st, err
	}
	cs := NewCaptureService(s.core)
	if enabled {
		if _, serr := cs.Start(); serr != nil && s.core.logs != nil {
			s.core.logs.app("warn", "抓包已开启，但 mitmweb 启动失败：%v", serr)
		}
	} else {
		if _, serr := cs.Stop(); serr != nil && s.core.logs != nil {
			s.core.logs.app("warn", "停止 mitmweb 失败：%v", serr)
		}
	}
	return s.core.rtm.status(), nil
}

// setAllowLan persists the LAN visibility setting and hot reloads the running
// kernel so the mixed listener rebinds to all interfaces (or loopback).
func (r *runtimeManager) setAllowLan(enabled bool) (RuntimeStatus, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	defer r.core.notifyState()

	prev := r.core.allowLanSetting()
	if err := r.core.setSetting(settingAllowLan, boolString(enabled)); err != nil {
		return r.status(), err
	}
	r.mu.Lock()
	running := r.running && !r.probeOnly && r.plan != nil
	r.mu.Unlock()
	if running {
		if err := r.reloadRunningLocked(); err != nil {
			_ = r.core.setSetting(settingAllowLan, boolString(prev))
			r.setError(err)
			return r.status(), err
		}
		if r.core.logs != nil {
			r.core.logs.app("info", "局域网可见已%s", map[bool]string{true: "开启", false: "关闭"}[enabled])
		}
	}
	return r.status(), nil
}

// setMixedPort persists the mixed port and, when the proxy is running,
// restarts the kernel on the new port while preserving the system proxy
// state. If the new port is unavailable or the kernel fails to start, the
// previous port is restored.
func (r *runtimeManager) setMixedPort(port int) (RuntimeStatus, error) {
	if port <= 0 || port > 65535 {
		return r.status(), fmt.Errorf("端口无效：%d", port)
	}
	r.opMu.Lock()
	defer r.opMu.Unlock()
	defer r.core.notifyState()

	r.mu.Lock()
	running := r.running
	probeOnly := r.probeOnly
	strategyID := r.strategyID
	plan := r.plan
	sysEnabled := r.sysEnabled
	r.mu.Unlock()

	oldPort := parsePortSetting(r.core, settingMixedPort, mihomo.DefaultMixedPort)
	if !running || probeOnly || plan == nil {
		if err := r.core.setSetting(settingMixedPort, strconv.Itoa(port)); err != nil {
			return r.status(), err
		}
		if r.core.logs != nil {
			r.core.logs.app("info", "混合端口已设为 %d（下次开启代理时生效）", port)
		}
		return r.status(), nil
	}
	if plan.MixedPort == port {
		if err := r.core.setSetting(settingMixedPort, strconv.Itoa(port)); err != nil {
			return r.status(), err
		}
		return r.status(), nil
	}
	if free, err := mihomo.FreePort(port); err != nil {
		return r.status(), err
	} else if free != port {
		return r.status(), fmt.Errorf("端口 %d 已被占用，请换一个端口", port)
	}
	if err := r.core.setSetting(settingMixedPort, strconv.Itoa(port)); err != nil {
		return r.status(), err
	}
	if strategyID == "" {
		strategyID = r.core.activeStrategyID()
	}
	if sysEnabled {
		if err := r.disableSystemProxyLocked(); err != nil {
			_ = r.core.setSetting(settingMixedPort, strconv.Itoa(oldPort))
			return r.status(), err
		}
	}
	r.stopKernelLocked()
	st, err := r.startLocked(strategyID, sysEnabled, port)
	if err == nil && st.MixedPort != port {
		err = fmt.Errorf("端口 %d 已被占用，请换一个端口", port)
		_ = r.disableSystemProxyLocked()
		r.stopKernelLocked()
	}
	if err == nil {
		if r.core.logs != nil {
			r.core.logs.app("info", "混合端口已切换为 %d", port)
		}
		return st, nil
	}
	// Roll back to the previous port so a failed change never leaves the
	// proxy stopped.
	_ = r.core.setSetting(settingMixedPort, strconv.Itoa(oldPort))
	if _, restoreErr := r.startLocked(strategyID, sysEnabled, oldPort); restoreErr != nil {
		return r.status(), fmt.Errorf("修改端口失败：%v（恢复原端口也失败：%v）", err, restoreErr)
	}
	return r.status(), fmt.Errorf("修改端口失败：%w", err)
}

// startCaptureWatcher launches a loop that watches the mitmproxy capture
// port while the proxy is running. When mitmproxy starts or stops (or the
// port becomes unreachable), the kernel is reloaded so capture rules are
// enabled or skipped, falling back to normal strategy routing.
func (r *runtimeManager) startCaptureWatcher() {
	r.stopCaptureWatcher()
	ctx, cancel := context.WithCancel(context.Background())
	r.mu.Lock()
	r.captureCancel = cancel
	r.mu.Unlock()
	go r.watchCapture(ctx)
}

func (r *runtimeManager) stopCaptureWatcher() {
	r.mu.Lock()
	cancel := r.captureCancel
	r.captureCancel = nil
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (r *runtimeManager) watchCapture(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	lastErr := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.mu.Lock()
			running := r.running && !r.probeOnly
			active := r.captureActive
			r.mu.Unlock()
			if !running {
				return
			}
			if !r.core.captureNeeded() {
				continue
			}
			port, _ := r.capturePorts()
			if port <= 0 {
				continue
			}
			up := capturePortListening(port)
			if up == active {
				continue
			}
			r.opMu.Lock()
			r.mu.Lock()
			stillRunning := r.running && !r.probeOnly
			r.mu.Unlock()
			var err error
			if stillRunning {
				err = r.reloadRunningLocked()
			}
			r.opMu.Unlock()
			if err != nil {
				msg := err.Error()
				if msg != lastErr && r.core.logs != nil {
					r.core.logs.app("warn", "重新加载抓包配置失败：%v", err)
				}
				lastErr = msg
			} else {
				lastErr = ""
				r.core.notifyState()
			}
		}
	}
}

// shutdown stops everything on application exit.
func (r *runtimeManager) shutdown() {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	_ = r.disableSystemProxyLocked()
	r.stopKernelLocked()
	// Keep a resident helper alive (idle) so the next app launch can reuse
	// the existing authorization without prompting again until reboot.
	r.mu.Lock()
	r.rt = nil
	r.rtKernel = ""
	r.rtBackend = ""
	r.mu.Unlock()
}

func (r *runtimeManager) status() RuntimeStatus {
	r.mu.Lock()
	running := r.running
	probeOnly := r.probeOnly
	strategyID := r.strategyID
	strategyName := r.strategyName
	plan := r.plan
	startedAt := r.startedAt
	kernelVersion := r.kernelVersion
	lastError := r.lastError
	sysEnabled := r.sysEnabled
	rt := r.rt
	rtKernel := r.rtKernel
	captureActive := r.captureActive
	captureWarn := r.captureWarn
	capturePort := r.capturePort
	captureReentry := r.captureReentryPort
	r.mu.Unlock()

	if strategyID == "" {
		strategyID = r.core.activeStrategyID()
		if row, err := r.core.loadStrategyRow(strategyID); err == nil {
			strategyName = row.Data.Name
		}
	}
	phase := "stopped"
	if probeOnly {
		phase = "probing"
	} else if running {
		phase = "running"
	}
	kernelName := r.core.kernelSetting()
	if (running || probeOnly) && rtKernel != "" {
		kernelName = rtKernel
	}
	tunActive := r.core.tunSetting() || r.core.gatewaySetting()
	gatewayActive := r.core.gatewaySetting()
	captureEnabled := r.core.captureEnabledSetting()
	allowLan := r.core.allowLanSetting()
	var gatewayIfaces, gatewayCidrs []string
	var gatewayMode string
	if running && plan != nil {
		tunActive = plan.TUN
		allowLan = plan.AllowLan
		gatewayActive = plan.Gateway != nil
		if plan.Gateway != nil {
			gatewayIfaces = plan.Gateway.Interfaces
		}
	}
	if gatewayActive {
		if resolved, err := gateway.Resolve(
			compiler.SplitList(r.core.getSetting(settingGatewayInterfaces, "")),
			compiler.SplitList(r.core.getSetting(settingGatewayLanCidrs, "")),
		); err == nil {
			gatewayIfaces = resolved.Interfaces
			gatewayCidrs = resolved.LanCIDRs
			gatewayMode = resolved.Mode
		}
	}
	lanIP := lanIPv4()
	st := RuntimeStatus{
		Running:              running,
		Phase:                phase,
		Strategy:             strategyID,
		StrategyName:         strategyName,
		SystemProxy:          sysEnabled,
		SystemProxySupported: r.core.systemProxySupported(),
		SystemProxyRecovered: r.core.proxyRecovered(),
		Kernel:               kernelName,
		KernelVersion:        kernelVersion,
		TUN:                  tunActive,
		Gateway:              gatewayActive,
		GatewaySupported:     gateway.Supported(),
		GatewayInterfaces:    gatewayIfaces,
		GatewayLanCidrs:      gatewayCidrs,
		GatewayMode:          gatewayMode,
		Capture:              captureActive && running,
		CaptureEnabled:       captureEnabled,
		CapturePort:          capturePort,
		CaptureReentryPort:   captureReentry,
		CaptureWarning:       captureWarn,
		AllowLan:             allowLan,
		LanIP:                lanIP,
		StartedAt:            startedAt,
		LastError:            lastError,
	}
	if plan != nil {
		st.MixedPort = plan.MixedPort
		st.ProbePort = plan.ProbePort
	}
	if running && plan != nil && rt != nil {
		st.Groups = r.groupViews(rt, plan)
	}
	return st
}

func (r *runtimeManager) groupViews(rt kernelRuntime, plan *compiler.Result) []GroupView {
	if len(plan.Groups) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	proxies, err := rt.Proxies(ctx)
	if err != nil {
		return nil
	}
	nodeIDByKernel := make(map[string]string, len(plan.KernelNames))
	for id, kname := range plan.KernelNames {
		nodeIDByKernel[kname] = id
	}
	groupKernelToID := make(map[string]string, len(plan.Groups))
	groupNameByID := make(map[string]string, len(plan.Groups))
	for _, g := range plan.Groups {
		groupKernelToID[g.KernelName] = g.ID
		groupNameByID[g.ID] = g.Name
	}
	out := make([]GroupView, 0, len(plan.Groups))
	for _, g := range plan.Groups {
		p, ok := proxies[g.KernelName]
		if !ok {
			continue
		}
		members := make([]GroupMember, 0, len(g.MemberNames))
		ids := make(map[string]string, len(g.MemberNames))
		for i, kname := range g.MemberNames {
			id := ""
			if i < len(g.MemberIDs) {
				id = g.MemberIDs[i]
			}
			isGroup := i < len(g.MemberGroups) && g.MemberGroups[i]
			if isGroup {
				name := groupNameByID[id]
				if name == "" {
					name = kname
				}
				members = append(members, GroupMember{GroupID: id, Name: name})
			} else {
				members = append(members, GroupMember{NodeID: id, Name: kname})
			}
			ids[kname] = id
		}
		groupType := g.Type
		if groupType == "" {
			groupType = strings.ToLower(p.Type)
		}
		out = append(out, GroupView{
			ID:         g.ID,
			Name:       g.Name,
			Type:       groupType,
			Now:        p.Now,
			NowNodeID:  ids[p.Now],
			ExitNodeID: resolveExitNodeID(p.Now, proxies, groupKernelToID, nodeIDByKernel),
			All:        p.All,
			Members:    members,
		})
	}
	// The overview list follows the proxy group library order instead of the
	// compilation order (which moves referenced groups before their referrer).
	if lib, err := r.core.groupLibrary(); err == nil {
		rank := make(map[string]int, len(lib))
		for i, g := range lib {
			rank[g.ID] = i
		}
		sort.SliceStable(out, func(i, j int) bool {
			ri, iok := rank[out[i].ID]
			rj, jok := rank[out[j].ID]
			if iok && jok {
				return ri < rj
			}
			if iok != jok {
				return iok
			}
			return false
		})
	}
	return out
}

// resolveExitNodeID follows nested group outbounds from start until a
// concrete node kernel name is reached, and returns its node ID.
func resolveExitNodeID(start string, proxies map[string]mihomo.ProxyInfo, groupKernelToID, nodeIDByKernel map[string]string) string {
	cur := start
	seen := map[string]bool{}
	for cur != "" && !seen[cur] {
		seen[cur] = true
		if id, ok := nodeIDByKernel[cur]; ok {
			return id
		}
		if _, ok := groupKernelToID[cur]; !ok {
			return ""
		}
		p, ok := proxies[cur]
		if !ok || p.Now == "" || p.Now == cur {
			return ""
		}
		cur = p.Now
	}
	return ""
}

// planForTestLocked returns the kernel plan to test against. When the user
// proxy is stopped it starts a probe-only kernel, which the caller must stop
// by calling stopProbeLocked when the returned bool is true. The caller must
// hold opMu.
func (r *runtimeManager) planForTestLocked(nodes []node.Node) (*compiler.Result, bool, error) {
	r.mu.Lock()
	running := r.running
	plan := r.plan
	probeOnly := r.probeOnly
	probePlan := r.probePlan
	r.mu.Unlock()
	if running && plan != nil {
		return plan, false, nil
	}
	if probeOnly && probePlan != nil {
		return probePlan, false, nil
	}
	kernel := r.core.kernelSetting()
	backend := backendEmbedded
	if existing := r.runtimePtr(); existing != nil {
		if h, ok := existing.(*helperRuntime); ok && h.ProcAlive() && r.kernelOfRuntime() == kernel {
			backend = backendHelper
		}
	}
	rt, err := r.ensureRuntimeForLocked(kernel, backend)
	if err != nil {
		return nil, false, err
	}
	probePort, err := mihomo.ManagedPort()
	if err != nil {
		return nil, false, err
	}
	p, err := compiler.CompileProbeOnly(nodes, compiler.Options{
		ProbePort:  probePort,
		Controller: r.ctrlAddr,
		Secret:     r.secret,
		TestURL:    r.testURL(),
		Kernel:     kernel,
	})
	if err != nil {
		return nil, false, err
	}
	if err := r.startPreparedLocked(rt, p); err != nil {
		return nil, false, err
	}
	r.mu.Lock()
	r.probeOnly = true
	r.probePlan = p
	r.mu.Unlock()
	return p, true, nil
}

func (r *runtimeManager) stopProbeLocked() {
	r.mu.Lock()
	active := r.probeOnly
	rt := r.rt
	r.mu.Unlock()
	if !active {
		return
	}
	if rt != nil {
		_ = rt.Stop()
	}
	r.mu.Lock()
	r.probeOnly = false
	r.probePlan = nil
	r.mu.Unlock()
}

func boolString(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// RuntimeService exposes kernel lifecycle and group selection to the UI.
type RuntimeService struct{ core *Core }

// NewRuntimeService binds a RuntimeService to core.
func NewRuntimeService(core *Core) *RuntimeService { return &RuntimeService{core: core} }

// Status returns the current runtime state.
func (s *RuntimeService) Status() RuntimeStatus {
	return s.core.rtm.status()
}

// Start compiles the given strategy (default: the active strategy) with the
// enabled nodes and starts the proxy. It optionally points the system proxy
// at the local mixed port.
func (s *RuntimeService) Start(strategy string, systemProxy bool) (RuntimeStatus, error) {
	return s.core.rtm.start(strategy, systemProxy)
}

// Stop stops the proxy and restores the system proxy.
func (s *RuntimeService) Stop() (RuntimeStatus, error) {
	return s.core.rtm.stop()
}

// AutoStart starts the proxy at application launch when the autoStartProxy
// setting is enabled. It is a no-op when the setting is off or the proxy is
// already running. The saved tunMode/systemProxy preferences are honored.
func (s *RuntimeService) AutoStart() error {
	if s.core.getSetting(settingAutoStart, "0") != "1" {
		return nil
	}
	r := s.core.rtm
	r.mu.Lock()
	running := r.running
	r.mu.Unlock()
	if running {
		return nil
	}
	_, err := r.start(s.core.activeStrategyID(), s.core.getSetting(settingSystemProxy, "0") == "1")
	return err
}

// SetStrategy activates a strategy by ID, hot reloading when running.
func (s *RuntimeService) SetStrategy(strategy string) (RuntimeStatus, error) {
	return s.core.rtm.setStrategy(strategy)
}

// SetSystemProxy turns the system proxy on or off while running.
func (s *RuntimeService) SetSystemProxy(enabled bool) (RuntimeStatus, error) {
	return s.core.rtm.setSystemProxy(enabled)
}

// SetTun turns TUN mode on or off, applying it immediately when running.
func (s *RuntimeService) SetTun(enabled bool) (RuntimeStatus, error) {
	return s.core.rtm.setTun(enabled)
}

// SetGateway turns router LAN gateway mode on or off and updates its
// interface/CIDR configuration, applying it immediately when the proxy is
// running.
func (s *RuntimeService) SetGateway(enabled bool, interfaces, cidrs string) (RuntimeStatus, error) {
	return s.core.rtm.setGateway(enabled, interfaces, cidrs)
}

func (r *runtimeManager) setGateway(enabled bool, interfaces, cidrs string) (RuntimeStatus, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	defer r.core.notifyState()
	interfaces = strings.TrimSpace(interfaces)
	cidrs = strings.TrimSpace(cidrs)
	prevEnabled := r.core.getSetting(settingGatewayMode, "0")
	prevIfaces := r.core.getSetting(settingGatewayInterfaces, "")
	prevCidrs := r.core.getSetting(settingGatewayLanCidrs, "")
	if enabled {
		if !gateway.Supported() {
			return r.status(), errors.New("局域网网关模式仅支持 Linux 与 macOS")
		}
		if _, err := gateway.Resolve(compiler.SplitList(interfaces), compiler.SplitList(cidrs)); err != nil {
			return r.status(), fmt.Errorf("网关模式配置无效：%w", err)
		}
	}
	if err := r.core.setSetting(settingGatewayMode, boolString(enabled)); err != nil {
		return r.status(), err
	}
	if err := r.core.setSetting(settingGatewayInterfaces, interfaces); err != nil {
		return r.status(), err
	}
	if err := r.core.setSetting(settingGatewayLanCidrs, cidrs); err != nil {
		return r.status(), err
	}
	r.mu.Lock()
	running := r.running && !r.probeOnly && r.plan != nil
	r.mu.Unlock()
	if running {
		if _, err := r.reloadCurrentLocked(); err != nil {
			_ = r.core.setSetting(settingGatewayMode, prevEnabled)
			_ = r.core.setSetting(settingGatewayInterfaces, prevIfaces)
			_ = r.core.setSetting(settingGatewayLanCidrs, prevCidrs)
			r.setError(err)
			return r.status(), err
		}
		if r.core.logs != nil {
			r.core.logs.app("info", "局域网网关模式已%s", map[bool]string{true: "开启", false: "关闭"}[enabled])
		}
	}
	return r.status(), nil
}

// SetCapture turns packet capture on or off, applying it immediately when
// the proxy is running.
func (s *RuntimeService) SetCapture(enabled bool) (RuntimeStatus, error) {
	return s.core.rtm.setCapture(enabled)
}

// SetAllowLan exposes or hides the mixed listener on the LAN, applying the
// change immediately when the proxy is running.
func (s *RuntimeService) SetAllowLan(enabled bool) (RuntimeStatus, error) {
	return s.core.rtm.setAllowLan(enabled)
}

// SetMixedPort stores the mixed port and restarts a running kernel on it.
func (s *RuntimeService) SetMixedPort(port int) (RuntimeStatus, error) {
	return s.core.rtm.setMixedPort(port)
}

// SelectGroup switches a select group to the given kernel proxy name.
func (s *RuntimeService) SelectGroup(group, node string) error {
	rt := s.core.rtm.runtimePtr()
	if rt == nil || !s.core.rtm.status().Running {
		return errors.New("代理未运行")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return rt.Select(ctx, group, node)
}

// TrafficRate returns the most recent traffic sample sampled by the runtime.
// Rates are zero when the proxy is not running or no sample arrived yet.
func (s *RuntimeService) TrafficRate() TrafficSample {
	r := s.core.rtm
	r.mu.Lock()
	up, down, at := r.trafficUp, r.trafficDown, r.trafficAt
	r.mu.Unlock()
	if at == 0 {
		return TrafficSample{}
	}
	return TrafficSample{Up: up, Down: down, Time: at * 1000}
}

// SelectGroupNode switches a proxy group (by strategy group ID) to a node
// (by node ID) in the running kernel.
func (s *RuntimeService) SelectGroupNode(groupID, nodeID string) error {
	if err := s.core.rtm.selectNode(groupID, nodeID); err != nil {
		return err
	}
	s.core.notifyState()
	return nil
}

// Proxies returns the kernel's proxies and groups with their current state.
func (s *RuntimeService) Proxies() (map[string]mihomo.ProxyInfo, error) {
	if !s.core.rtm.status().Running {
		return nil, errors.New("代理未运行")
	}
	rt := s.core.rtm.runtimePtr()
	if rt == nil {
		return nil, errors.New("代理未运行")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return rt.Proxies(ctx)
}

// WatchTraffic streams live traffic samples until the call is canceled or
// the kernel stops.
func (s *RuntimeService) WatchTraffic(ctx context.Context, emit func(TrafficSample) error) error {
	r := s.core.rtm
	r.mu.Lock()
	rt := r.rt
	running := r.running
	r.mu.Unlock()
	if !running || rt == nil {
		return nil
	}
	stream, err := rt.Traffic(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	for t := range stream {
		sample := TrafficSample{
			Up:        t.Up,
			Down:      t.Down,
			UpTotal:   t.UpTotal,
			DownTotal: t.DownTotal,
			Time:      time.Now().UnixMilli(),
		}
		if emit != nil {
			if err := emit(sample); err != nil {
				return nil
			}
		}
	}
	return nil
}

// systemProxySupported reports whether this platform can set the system
// proxy.
func (c *Core) systemProxySupported() bool {
	if mgr := c.sysproxyManager(); mgr != nil {
		return mgr.Available()
	}
	return false
}
