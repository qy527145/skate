// Package singbox embeds the sing-box proxy core in the current process.
package singbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	box "github.com/sagernet/sing-box"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	singjson "github.com/sagernet/sing/common/json"

	"skate/internal/core/clashapi"
)

// Version is the bundled sing-box core version.
const Version = "1.14.9"

// Names injected into every compiled configuration.
const (
	// ProbeGroupName is the hidden selector the probe inbound routes through.
	ProbeGroupName = "__skate_probe__"
	// ProbeInboundTag is the mixed inbound tag used for speed tests.
	ProbeInboundTag = "skate-probe"
	// MixedInboundTag is the user-facing mixed inbound tag.
	MixedInboundTag = "mixed-in"
	// TunInboundTag is the tag of the optional TUN inbound.
	TunInboundTag = "tun-in"
	// RedirectInboundTag is the tag of the TCP REDIRECT inbound used by
	// the gateway hybrid mode (TCP via iptables REDIRECT, UDP via TUN).
	// The listener is dual-stack (::) so it serves both IPv4 and IPv6.
	RedirectInboundTag = "redirect-in"
	// DefaultMixedPort is the preferred local mixed port.
	DefaultMixedPort = 7890
	// DefaultTestURL is the default URL used for delay and url-test probes.
	DefaultTestURL = clashapi.DefaultTestURL
)

func init() {
	C.Version = Version
}

// Options configures a Runtime.
type Options struct {
	// HomeDir is where the runtime keeps its logs and temporary files.
	HomeDir string
	// ControllerAddr is the loopback address of the Clash API controller.
	ControllerAddr string
	// Secret authenticates controller requests.
	Secret string
}

// Runtime owns one embedded sing-box instance. Like mihomo, sing-box is
// treated as a process-wide singleton; Reload closes the previous instance
// and restores it if the new one fails to start.
type Runtime struct {
	*clashapi.Client

	mu          sync.Mutex
	homeDir     string
	instance    *box.Box
	cancel      context.CancelFunc
	running     bool
	probePort   int
	lastGoodCfg []byte

	delayMu sync.Mutex
}

// New creates a Runtime. It does not start the core.
func New(opts Options) (*Runtime, error) {
	if !ClashAPIEnabled {
		return nil, errors.New("sing-box 内核需要以 -tags with_clash_api 构建才能启用 Clash API 控制面")
	}
	if opts.HomeDir == "" {
		return nil, errors.New("sing-box: HomeDir is required")
	}
	if opts.ControllerAddr == "" {
		return nil, errors.New("sing-box: ControllerAddr is required")
	}
	homeDir, err := filepath.Abs(opts.HomeDir)
	if err != nil {
		return nil, fmt.Errorf("sing-box: resolve home dir: %w", err)
	}
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return nil, fmt.Errorf("sing-box: create home dir: %w", err)
	}
	return &Runtime{
		Client:  clashapi.New(opts.ControllerAddr, opts.Secret),
		homeDir: homeDir,
	}, nil
}

// ParseOptions decodes a sing-box JSON configuration into the native options
// structure. It validates the schema but does not start anything.
func ParseOptions(cfg []byte) (option.Options, error) {
	ctx := include.Context(context.Background())
	opts, err := singjson.UnmarshalExtendedContext[option.Options](ctx, cfg)
	if err != nil {
		return option.Options{}, fmt.Errorf("sing-box: parse config: %w", err)
	}
	return opts, nil
}

// Start parses cfg and starts listeners and the controller.
func (r *Runtime) Start(cfg []byte) error {
	opts, err := ParseOptions(cfg)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.applyLocked(opts, cfg)
}

// Reload applies a new configuration. The new config is parsed before the
// running instance is touched; if the new instance fails to start, the
// previous configuration is restored.
func (r *Runtime) Reload(cfg []byte) error {
	opts, err := ParseOptions(cfg)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.applyLocked(opts, cfg)
}

func (r *Runtime) applyLocked(opts option.Options, cfg []byte) error {
	oldRunning := r.running
	oldCfg := append([]byte(nil), r.lastGoodCfg...)
	r.stopLocked()
	if err := r.startLocked(opts, cfg); err != nil {
		if oldRunning && len(oldCfg) > 0 {
			if oldOpts, perr := ParseOptions(oldCfg); perr == nil {
				_ = r.startLocked(oldOpts, oldCfg)
			}
		}
		return err
	}
	return nil
}

func (r *Runtime) startLocked(opts option.Options, cfg []byte) error {
	if opts.Log == nil {
		opts.Log = &option.LogOptions{}
	}
	if opts.Log.Output == "" {
		opts.Log.Output = filepath.Join(r.homeDir, "kernel.log")
	}
	if opts.Log.Level == "" {
		opts.Log.Level = "info"
	}
	opts.Log.Timestamp = true

	ctx, cancel := context.WithCancel(include.Context(context.Background()))
	instance, err := box.New(box.Options{Context: ctx, Options: opts})
	if err != nil {
		cancel()
		return fmt.Errorf("sing-box: create service: %w", err)
	}
	if err := instance.Start(); err != nil {
		_ = instance.Close()
		cancel()
		return fmt.Errorf("sing-box: start service: %w", err)
	}
	r.instance = instance
	r.cancel = cancel
	r.running = true
	r.probePort = probeInboundPort(opts)
	r.lastGoodCfg = append(r.lastGoodCfg[:0], cfg...)
	return nil
}

// Stop closes all listeners and the controller.
func (r *Runtime) Stop() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopLocked()
	return nil
}

func (r *Runtime) stopLocked() {
	if !r.running && r.instance == nil {
		return
	}
	instance := r.instance
	cancel := r.cancel
	r.instance = nil
	r.cancel = nil
	r.running = false
	if instance != nil {
		_ = instance.Close()
	}
	if cancel != nil {
		cancel()
	}
	r.probePort = 0
}

func probeInboundPort(opts option.Options) int {
	for _, inbound := range opts.Inbounds {
		if inbound.Tag != ProbeInboundTag {
			continue
		}
		switch o := inbound.Options.(type) {
		case *option.HTTPMixedInboundOptions:
			return int(o.ListenPort)
		case option.HTTPMixedInboundOptions:
			return int(o.ListenPort)
		}
	}
	return 0
}

// Running reports whether the runtime is started.
func (r *Runtime) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// WaitReady polls the controller until it answers /version or ctx ends.
func (r *Runtime) WaitReady(ctx context.Context) error {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := r.Client.Version(ctx); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("sing-box: controller not ready: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

// Delay measures HTTP latency through the named outbound. sing-box's Clash
// API delay endpoint replaces plain http URLs with its default HTTPS probe,
// so plain http URLs are measured through the hidden probe inbound instead.
func (r *Runtime) Delay(ctx context.Context, name, testURL string, timeout time.Duration) (int, error) {
	if strings.HasPrefix(strings.ToLower(testURL), "http://") {
		return r.delayViaProbe(ctx, name, testURL, timeout)
	}
	return r.Client.Delay(ctx, name, testURL, timeout)
}

func (r *Runtime) delayViaProbe(ctx context.Context, name, testURL string, timeout time.Duration) (int, error) {
	r.delayMu.Lock()
	defer r.delayMu.Unlock()
	r.mu.Lock()
	port := r.probePort
	r.mu.Unlock()
	if port == 0 {
		return 0, errors.New("sing-box: probe inbound is not configured")
	}
	if err := r.Client.Select(ctx, ProbeGroupName, name); err != nil {
		return 0, err
	}
	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
	transport := &http.Transport{
		Proxy:             http.ProxyURL(proxyURL),
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, testURL, nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	ms := int(time.Since(start).Milliseconds())
	if ms <= 0 {
		ms = 1
	}
	return ms, nil
}

// Logs streams kernel logs, normalizing level names to sing-box spelling.
func (r *Runtime) Logs(ctx context.Context, level string) (<-chan clashapi.LogEntry, error) {
	switch level {
	case "", "info":
		level = "info"
	case "warning", "warn":
		level = "warn"
	case "all":
		level = "trace"
	}
	return r.Client.Logs(ctx, level)
}

// Connections returns the kernel snapshot with connection chains reordered so
// the final outbound comes first. sing-box records chains outermost-group
// first ([group, node]) while mihomo records them node first ([node, group]);
// the UI reads chains[0] as the node the traffic actually used.
func (r *Runtime) Connections(ctx context.Context) (clashapi.ConnectionsSnapshot, error) {
	snap, err := r.Client.Connections(ctx)
	if err != nil {
		return snap, err
	}
	for i := range snap.Connections {
		chains := snap.Connections[i].Chains
		if len(chains) < 2 {
			continue
		}
		nodeFirst := make([]string, len(chains))
		for j, name := range chains {
			nodeFirst[len(chains)-1-j] = name
		}
		snap.Connections[i].Chains = nodeFirst
	}
	return snap, nil
}

// LastGoodConfig returns the last successfully applied config.
func (r *Runtime) LastGoodConfig() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]byte(nil), r.lastGoodCfg...)
}

// WriteConfigFile writes cfg into the runtime home for debugging.
func (r *Runtime) WriteConfigFile(cfg []byte) (string, error) {
	p := filepath.Join(r.homeDir, "runtime.json")
	return p, os.WriteFile(p, cfg, 0o600)
}
