// Package app wires the persistent store and the proxy kernel to the
// methods the frontend calls.
package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"skate/internal/core/mihomo"
	"skate/internal/store"
	"skate/internal/sysproxy"
)

// Version is the application version shown in the UI.
const Version = "0.1.0"

// Core is shared state of the bound services.
type Core struct {
	dataDir string
	mu      sync.Mutex
	store   *store.Store
	rtm     *runtimeManager
	sys     *sysproxy.Manager

	proxyRecoveredAt int64

	geoMu  sync.Mutex
	geo    *mihomo.Geo
	geoErr error
}

// NewCore creates the Core. The data directory is set once the app knows its
// user data path, and Open is called after binding generation (not during it).
func NewCore(dataDir string) *Core {
	c := &Core{dataDir: dataDir}
	c.rtm = newRuntimeManager(c)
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
	s, err := store.Open(filepath.Join(c.dataDir, "skate.db"))
	if err != nil {
		c.mu.Unlock()
		return err
	}
	c.store = s
	if c.sys == nil {
		c.sys = sysproxy.New(filepath.Join(c.dataDir, "system-proxy.json"))
	}
	sys := c.sys
	c.mu.Unlock()

	if err := c.ensureStrategies(); err != nil {
		return fmt.Errorf("初始化策略数据失败：%w", err)
	}

	// Restore a system proxy left behind by an unclean exit.
	if restored, err := sys.RecoverRestores(); err == nil && restored {
		c.mu.Lock()
		c.proxyRecoveredAt = time.Now().Unix()
		c.mu.Unlock()
	}
	return nil
}

// Close stops the kernel, restores the system proxy and releases the
// database.
func (c *Core) Close() {
	if c.rtm != nil {
		c.rtm.shutdown()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.store != nil {
		_ = c.store.Close()
		c.store = nil
	}
}

func (c *Core) sysproxyManager() *sysproxy.Manager {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sys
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
	st, err := s.core.db()
	if err != nil {
		return err
	}
	_, err = st.DB().Exec(`INSERT INTO settings(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}
