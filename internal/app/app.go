// Package app wires the persistent store and the proxy kernel to the
// methods the frontend calls.
package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"skate/internal/capture"
	"skate/internal/core/mihomo"
	"skate/internal/gateway"
	"skate/internal/store"
	"skate/internal/sysproxy"
)

// Version is the application version shown in the UI.
const Version = "0.1.6"

// Core is shared state of the bound services.
type Core struct {
	dataDir string
	mu      sync.Mutex
	store   *store.Store
	rtm     *runtimeManager
	sys     *sysproxy.Manager
	cap     *capture.Manager
	gw      *gateway.Manager

	proxyRecoveredAt int64

	geoMu  sync.Mutex
	geo    *mihomo.Geo
	geoErr error

	logs     *logStore
	bgCancel context.CancelFunc

	// reload serializes and coalesces background kernel hot reloads.
	reloadMu      sync.Mutex
	reloadPending bool
	reloadClosed  bool
	reloadTimer   *time.Timer
	reloadWG      sync.WaitGroup

	stateObserver func()

	deviceMu    sync.Mutex
	deviceAt    time.Time
	deviceCache map[string]mihomo.DeviceInfo

	mode          string
	fileDialog    FileDialog
	updateBackend UpdateBackend
}

// reloadDebounce coalesces bursts of data changes into one kernel reload.
const reloadDebounce = 100 * time.Millisecond

// requestReload schedules a hot reload of the running kernel after a change
// in background data (rule sets, node lists). It never blocks the caller:
// bursts of changes within the debounce window collapse into a single reload
// on a background goroutine.
func (c *Core) requestReload() {
	if c.rtm == nil {
		return
	}
	c.reloadMu.Lock()
	if c.reloadClosed {
		c.reloadMu.Unlock()
		return
	}
	c.reloadPending = true
	if c.reloadTimer == nil {
		c.reloadWG.Add(1)
		c.reloadTimer = time.AfterFunc(reloadDebounce, c.runReload)
	}
	c.reloadMu.Unlock()
}

func (c *Core) runReload() {
	defer c.reloadWG.Done()
	c.reloadMu.Lock()
	if c.reloadClosed || !c.reloadPending {
		c.reloadPending = false
		c.reloadTimer = nil
		c.reloadMu.Unlock()
		return
	}
	c.reloadPending = false
	// Clear the timer before releasing the lock so a request arriving during
	// the reload schedules a fresh one instead of being dropped.
	c.reloadTimer = nil
	c.reloadMu.Unlock()
	if err := c.rtm.reloadRunning(); err != nil && c.logs != nil {
		c.logs.app("warn", "热重载内核失败：%v", err)
	}
}

// stopReloads stops accepting new reload requests and waits for any in-flight
// reload to finish so Close can tear down the store safely.
func (c *Core) stopReloads() {
	c.reloadMu.Lock()
	c.reloadClosed = true
	if c.reloadTimer != nil {
		if c.reloadTimer.Stop() {
			// The timer never fired, so runReload will not balance the Add
			// done in requestReload.
			c.reloadWG.Done()
		}
		c.reloadTimer = nil
	}
	c.reloadPending = false
	c.reloadMu.Unlock()
	c.reloadWG.Wait()
}

// SetStateObserver registers a callback invoked (on its own goroutine) after
// runtime or strategy state changes, so a native tray menu can refresh.
func (c *Core) SetStateObserver(fn func()) {
	c.mu.Lock()
	c.stateObserver = fn
	c.mu.Unlock()
}

func (c *Core) notifyState() {
	c.mu.Lock()
	fn := c.stateObserver
	c.mu.Unlock()
	if fn != nil {
		go fn()
	}
}

// NewCore creates the Core. The data directory is set once the app knows its
// user data path, and Open is called after binding generation (not during it).
func NewCore(dataDir string) *Core {
	c := &Core{dataDir: dataDir}
	c.rtm = newRuntimeManager(c)
	c.cap = capture.NewManager()
	return c
}

// SetDataDir sets where the database lives. It must be called before Open.
func (c *Core) SetDataDir(dir string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dataDir = dir
}

// Open opens the local database. It is safe to call more than once.
func (c *Core) Open() error {
	c.mu.Lock()
	if c.store != nil {
		c.mu.Unlock()
		return nil
	}
	if c.dataDir == "" {
		c.mu.Unlock()
		return errors.New("data directory is not configured")
	}
	c.reloadMu.Lock()
	c.reloadClosed = false
	c.reloadMu.Unlock()
	s, err := store.Open(filepath.Join(c.dataDir, "skate.db"))
	if err != nil {
		c.mu.Unlock()
		return err
	}
	c.store = s
	c.logs = newLogStore(c.dataDir)
	if c.sys == nil {
		c.sys = sysproxy.New(filepath.Join(c.dataDir, "system-proxy.json"))
	}
	c.gw = gateway.New(filepath.Join(c.dataDir, "gateway.json"))
	gw := c.gw
	sys := c.sys
	c.mu.Unlock()
	if gw != nil {
		gw.Recover()
	}

	if err := c.ensureGroups(); err != nil {
		return fmt.Errorf("初始化代理组数据失败：%w", err)
	}
	if err := c.ensureStrategies(); err != nil {
		return fmt.Errorf("初始化策略数据失败：%w", err)
	}
	if err := c.ensureRuleSetTables(); err != nil {
		return fmt.Errorf("初始化规则集表失败：%w", err)
	}
	if err := NewRuleSetService(c).ensureBuiltinRuleSets(); err != nil {
		return fmt.Errorf("初始化规则集数据失败：%w", err)
	}
	if err := NewRewriteService(c).Bootstrap(); err != nil {
		c.logs.app("warn", "初始化响应改写失败：%v", err)
	}

	// Restore a system proxy left behind by an unclean exit.
	if restored, err := sys.RecoverRestores(); err == nil && restored {
		c.mu.Lock()
		c.proxyRecoveredAt = time.Now().Unix()
		c.mu.Unlock()
		c.logs.app("warn", "检测到上次异常退出残留的系统代理设置，已恢复")
	}
	c.logs.app("info", "skate %s 已启动，数据目录 %s", Version, c.dataDir)
	c.startBackground()
	return nil
}

// Close stops the kernel, restores the system proxy and releases the
// database.
func (c *Core) Close() {
	c.stopBackground()
	if c.cap != nil {
		_ = c.cap.Stop()
	}
	if c.rtm != nil {
		c.rtm.shutdown()
	}
	c.stopReloads()
	c.mu.Lock()
	logs := c.logs
	c.mu.Unlock()
	if logs != nil {
		logs.close()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.store != nil {
		_ = c.store.Close()
		c.store = nil
	}
}

func (c *Core) captureManager() *capture.Manager {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cap
}

func (c *Core) sysproxyManager() *sysproxy.Manager {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sys
}

func (c *Core) gatewayManager() *gateway.Manager {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gw
}

func (c *Core) proxyRecovered() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.proxyRecoveredAt > 0
}

func (c *Core) getSetting(key, def string) string {
	st, err := c.db()
	if err != nil {
		return def
	}
	var v string
	if err := st.DB().QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v); err != nil {
		return def
	}
	return v
}

func (c *Core) setSetting(key, value string) error {
	st, err := c.db()
	if err != nil {
		return err
	}
	_, err = st.DB().Exec(`INSERT INTO settings(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (c *Core) db() (*store.Store, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.store == nil {
		return nil, errors.New("database is not open")
	}
	return c.store, nil
}

// Info describes the app and the machine it runs on.
type Info struct {
	Version   string `json:"version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	GoVersion string `json:"goVersion"`
	DataDir   string `json:"dataDir"`
	// Mode is "desktop" for the mygo window app or "server" for the headless
	// web host.
	Mode string `json:"mode"`
}

// AppService exposes app-level information to the frontend.
type AppService struct{ core *Core }

// NewAppService binds an AppService to core.
func NewAppService(core *Core) *AppService { return &AppService{core: core} }

// Info returns app and platform information.
func (s *AppService) Info() (Info, error) {
	if s.core == nil {
		return Info{}, errors.New("app is not initialized")
	}
	return Info{
		Version:   Version,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		GoVersion: runtime.Version(),
		DataDir:   s.core.dataDir,
		Mode:      s.core.appMode(),
	}, nil
}

// SettingsService reads and writes simple key/value settings.
type SettingsService struct{ core *Core }

// NewSettingsService binds a SettingsService to core.
func NewSettingsService(core *Core) *SettingsService { return &SettingsService{core: core} }

// All returns every stored setting.
func (s *SettingsService) All() (map[string]string, error) {
	st, err := s.core.db()
	if err != nil {
		return nil, err
	}
	rows, err := st.DB().Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, fmt.Errorf("read settings: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// Set stores one setting.
func (s *SettingsService) Set(key, value string) error {
	if key == "" {
		return errors.New("setting key must not be empty")
	}
	if key == settingKernel {
		value = normalizeKernelSetting(value)
	}
	if key == settingTunMode || key == settingGatewayMode || key == settingAllowLan || key == settingCaptureEnabled || key == settingRewriteEnabled || key == settingUDPDirect || key == settingRejectQuic {
		if value == "1" {
			value = "1"
		} else {
			value = "0"
		}
	}
	st, err := s.core.db()
	if err != nil {
		return err
	}
	_, err = st.DB().Exec(`INSERT INTO settings(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// ensureRuleSetTables creates the rule set tables when they are missing. A
// database that recorded every migration version before the rule set
// migration was added (or a database restored from an older backup) would
// otherwise fail every rule set query at startup.
func (c *Core) ensureRuleSetTables() error {
	st, err := c.db()
	if err != nil {
		return err
	}
	var n int
	if err := st.DB().QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('rule_sets','rule_set_toggles')`).Scan(&n); err != nil {
		return err
	}
	if n == 2 {
		return nil
	}
	_, err = st.DB().Exec(`
CREATE TABLE IF NOT EXISTS rule_sets (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  kind       TEXT NOT NULL DEFAULT 'domain',
  builtin    INTEGER NOT NULL DEFAULT 0,
  position   INTEGER NOT NULL DEFAULT 0,
  data       TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS rule_set_toggles (
  id     TEXT PRIMARY KEY,
  toggle TEXT NOT NULL
);`)
	if err != nil {
		return err
	}
	_, err = st.DB().Exec(`INSERT OR IGNORE INTO schema_migrations(version, applied_at) VALUES (5, strftime('%s','now'))`)
	return err
}
