// Package mihomo embeds the mihomo proxy core in the current process.
package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/metacubex/mihomo/config"
	"github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/hub/route"
)

// Runtime owns the embedded mihomo instance. mihomo keeps package-level
// global state, so a process has at most one Runtime.
type Runtime struct {
	mu          sync.Mutex
	homeDir     string
	controller  string
	secret      string
	client      *http.Client
	running     bool
	routeReady  bool
	lastGoodCfg []byte
}

// Options configures a Runtime.
type Options struct {
	// HomeDir is where mihomo reads geo data and writes its cache.
	HomeDir string
	// ControllerAddr is the loopback address of the REST controller.
	ControllerAddr string
	// Secret authenticates controller requests.
	Secret string
}

// New creates a Runtime. It does not start the core.
func New(opts Options) (*Runtime, error) {
	if opts.HomeDir == "" {
		return nil, fmt.Errorf("mihomo: HomeDir is required")
	}
	homeDir, err := filepath.Abs(opts.HomeDir)
	if err != nil {
		return nil, fmt.Errorf("mihomo: resolve home dir: %w", err)
	}
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return nil, fmt.Errorf("mihomo: create home dir: %w", err)
	}
	constant.SetHomeDir(homeDir)
	// config.Init creates config.yaml when missing. Without an absolute
	// config path it writes into the process working directory instead of
	// the home dir, so pin it explicitly.
	constant.SetConfig(filepath.Join(homeDir, "config.yaml"))
	if err := config.Init(homeDir); err != nil {
		return nil, fmt.Errorf("mihomo: init config: %w", err)
	}
	route.SetEmbedMode(true)
	return &Runtime{
		homeDir:    homeDir,
		controller: opts.ControllerAddr,
		secret:     opts.Secret,
		client:     &http.Client{Timeout: 10 * time.Second},
	}, nil
}

// Start parses cfg (mihomo YAML, which must set external-controller to the
// Runtime's ControllerAddr) and applies it, starting listeners and controller.
func (r *Runtime) Start(cfg []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.applyLocked(cfg)
}

// Reload applies a new configuration. Parsing happens before the running
// configuration is touched, so an invalid config leaves the old one in place.
func (r *Runtime) Reload(cfg []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.applyLocked(cfg)
}

func (r *Runtime) applyLocked(cfg []byte) error {
	parsed, err := config.Parse(cfg)
	if err != nil {
		return fmt.Errorf("mihomo: parse config: %w", err)
	}
	if r.routeReady {
		// Apply directly instead of hub.ApplyConfig, which would recreate the
		// REST controller: the controller address and secret never change for
		// a Runtime, and closing it on every hot reload drops the live traffic
		// and log streams (and logs "External controller serve error").
		// Existing proxied connections likewise keep their old proxy objects.
		executor.ApplyConfig(parsed, true)
	} else {
		hub.ApplyConfig(parsed)
		r.routeReady = true
	}
	r.running = true
	r.lastGoodCfg = append(r.lastGoodCfg[:0], cfg...)
	return nil
}

// Stop applies an empty config, which closes mixed listeners and the
// controller. mihomo cannot be unloaded from the process, but no sockets
// stay open afterwards.
func (r *Runtime) Stop() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.running {
		return nil
	}
	parsed, err := config.Parse([]byte("mixed-port: 0\n"))
	if err != nil {
		return fmt.Errorf("mihomo: parse empty config: %w", err)
	}
	hub.ApplyConfig(parsed)
	r.routeReady = false
	r.running = false
	return nil
}

// Running reports whether the runtime is started.
func (r *Runtime) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// WaitReady polls the controller until it answers /version or the context ends.
func (r *Runtime) WaitReady(ctx context.Context) error {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := r.Version(ctx); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("mihomo: controller not ready: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

// Version returns the core version reported by the REST controller.
func (r *Runtime) Version(ctx context.Context) (string, error) {
	var out struct {
		Version string `json:"version"`
	}
	if err := r.getJSON(ctx, "/version", &out); err != nil {
		return "", err
	}
	return out.Version, nil
}

// Delay measures the HTTP delay in milliseconds of the named proxy or group.
func (r *Runtime) Delay(ctx context.Context, name, testURL string, timeout time.Duration) (int, error) {
	if testURL == "" {
		testURL = "https://www.gstatic.com/generate_204"
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	q := url.Values{}
	q.Set("url", testURL)
	q.Set("timeout", strconv.Itoa(int(timeout.Milliseconds())))
	var out struct {
		Delay int `json:"delay"`
	}
	path := "/proxies/" + url.PathEscape(name) + "/delay?" + q.Encode()
	if err := r.getJSON(ctx, path, &out); err != nil {
		return 0, err
	}
	return out.Delay, nil
}

// Select switches the named select group to node.
func (r *Runtime) Select(ctx context.Context, group, node string) error {
	body := map[string]string{"name": node}
	return r.doJSON(ctx, http.MethodPut, "/proxies/"+url.PathEscape(group), body, nil)
}

func (r *Runtime) getJSON(ctx context.Context, path string, dst any) error {
	return r.doJSON(ctx, http.MethodGet, path, nil, dst)
}

func (r *Runtime) doJSON(ctx context.Context, method, path string, in, dst any) error {
	var rdr io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+r.controller+path, rdr)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if r.secret != "" {
		req.Header.Set("Authorization", "Bearer "+r.secret)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("mihomo: controller request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("mihomo: controller %s: %s", resp.Status, msgFromBody(body))
	}
	if dst != nil {
		if err := json.Unmarshal(body, dst); err != nil {
			return fmt.Errorf("mihomo: decode response: %w", err)
		}
	}
	return nil
}

func msgFromBody(body []byte) string {
	var m struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &m) == nil && m.Message != "" {
		return m.Message
	}
	if len(body) > 200 {
		body = body[:200]
	}
	return string(body)
}

// LastGoodConfig returns the last successfully applied config.
func (r *Runtime) LastGoodConfig() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]byte(nil), r.lastGoodCfg...)
}

// WriteConfigFile writes cfg into the runtime home for debugging.
func (r *Runtime) WriteConfigFile(cfg []byte) (string, error) {
	p := filepath.Join(r.homeDir, "runtime.yaml")
	return p, os.WriteFile(p, cfg, 0o600)
}
