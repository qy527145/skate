package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"skate/internal/core/mihomo"
)

// FileDialog opens native file pickers. Desktop builds register one backed by
// mygo.Dialog; headless builds leave it nil and the browser handles uploads
// and downloads through DataService.Export/Import instead.
type FileDialog interface {
	// Save asks for a path and returns it, or "" when canceled.
	Save(title, defaultName, ext, message string) (string, error)
	// Open asks for one or more paths, or nil when canceled.
	Open(title, ext string) ([]string, error)
}

// UpdateSource fetches signed update manifests and the files they name.
type UpdateSource interface {
	Manifest(ctx context.Context, prereleases bool) (io.ReadCloser, error)
	Open(ctx context.Context, url string) (io.ReadCloser, error)
}

// UpdateRelease is a newer release found by an UpdateBackend.
type UpdateRelease struct {
	Version string
	Notes   string
	Date    time.Time
	// Install downloads and installs the release, reporting progress.
	Install func(ctx context.Context, progress func(downloaded, total int64)) error
}

// UpdateBackend is the platform-specific self-update implementation. Desktop
// builds use the mygo updater; headless builds report updates disabled.
type UpdateBackend interface {
	Version() string
	Enabled() bool
	// Transport is the base HTTP transport updates use (desktop honors the
	// system proxy while bypassing skate's own mixed port).
	Transport() http.RoundTripper
	Check(ctx context.Context, client *http.Client, source UpdateSource) (*UpdateRelease, error)
	Relaunch()
}

type disabledUpdateBackend struct{}

func (disabledUpdateBackend) Version() string              { return Version }
func (disabledUpdateBackend) Enabled() bool                { return false }
func (disabledUpdateBackend) Transport() http.RoundTripper { return http.DefaultTransport }
func (disabledUpdateBackend) Relaunch()                    {}
func (disabledUpdateBackend) Check(context.Context, *http.Client, UpdateSource) (*UpdateRelease, error) {
	return nil, nil
}

var errNoFileDialog = errors.New("当前运行模式不支持系统文件对话框，请通过浏览器导入或导出")

// SetFileDialog registers the host's native file picker.
func (c *Core) SetFileDialog(d FileDialog) {
	c.mu.Lock()
	c.fileDialog = d
	c.mu.Unlock()
}

func (c *Core) dialogs() FileDialog {
	c.mu.Lock()
	d := c.fileDialog
	c.mu.Unlock()
	return d
}

func (c *Core) saveFile(title, defaultName, ext, message string) (string, error) {
	d := c.dialogs()
	if d == nil {
		return "", errNoFileDialog
	}
	return d.Save(title, defaultName, ext, message)
}

func (c *Core) openFiles(title, ext string) ([]string, error) {
	d := c.dialogs()
	if d == nil {
		return nil, errNoFileDialog
	}
	return d.Open(title, ext)
}

// SetUpdateBackend registers the host's self-updater.
func (c *Core) SetUpdateBackend(b UpdateBackend) {
	c.mu.Lock()
	c.updateBackend = b
	c.mu.Unlock()
}

func (c *Core) updater() UpdateBackend {
	c.mu.Lock()
	b := c.updateBackend
	c.mu.Unlock()
	if b == nil {
		return disabledUpdateBackend{}
	}
	return b
}

// SetMode records which host is running: "desktop" or "server". The frontend
// uses it to hide desktop-only controls.
func (c *Core) SetMode(mode string) {
	c.mu.Lock()
	c.mode = mode
	c.mu.Unlock()
}

func (c *Core) appMode() string {
	c.mu.Lock()
	m := c.mode
	c.mu.Unlock()
	if m == "" {
		return "desktop"
	}
	return m
}

// SelfProxyPort returns the mixed port skate would set as the system proxy,
// or 0 when it cannot be determined. Used by the desktop updater to bypass
// skate's own proxy.
func (c *Core) SelfProxyPort() int {
	return parsePortSetting(c, settingMixedPort, mihomo.DefaultMixedPort)
}
