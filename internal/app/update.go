package app

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"sync"
	"time"
)

const (
	settingUpdateAutoCheck = "updateAutoCheck"
	settingUpdateAccel     = "updateAccel"
)

// UpdateStatus describes whether this build can update itself.
type UpdateStatus struct {
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	// Enabled is false for dev builds, apps whose installer cannot be
	// replaced in place, web/server builds and builds without an update key.
	Enabled   bool `json:"enabled"`
	AutoCheck bool `json:"autoCheck"`
	Accel     bool `json:"accel"`
	UseProxy  bool `json:"useProxy"`
}

// UpdateCheck is the outcome of one update check.
type UpdateCheck struct {
	Enabled   bool   `json:"enabled"`
	HasUpdate bool   `json:"hasUpdate"`
	Current   string `json:"current"`
	Version   string `json:"version,omitempty"`
	Notes     string `json:"notes,omitempty"`
	Date      string `json:"date,omitempty"`
}

// UpdateProgress is one step of downloading or installing an update.
type UpdateProgress struct {
	// Phase is "downloading", "installing" or "restarting".
	Phase      string `json:"phase"`
	Downloaded int64  `json:"downloaded,omitempty"`
	Total      int64  `json:"total,omitempty"`
}

// UpdateService checks for and installs signed updates from the GitHub
// releases that mygo.config.ts points at.
type UpdateService struct {
	core *Core

	mu       sync.Mutex
	updating bool
}

// NewUpdateService binds an UpdateService to core.
func NewUpdateService(core *Core) *UpdateService {
	return &UpdateService{core: core}
}

func (s *UpdateService) backend() UpdateBackend {
	if s.core == nil {
		return disabledUpdateBackend{}
	}
	return s.core.updater()
}

// Status reports the running version and the update settings.
func (s *UpdateService) Status() UpdateStatus {
	b := s.backend()
	return UpdateStatus{
		Version:   b.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Enabled:   b.Enabled(),
		AutoCheck: s.settingOn(settingUpdateAutoCheck),
		Accel:     s.settingOn(settingUpdateAccel),
		UseProxy:  s.settingFlag(settingUpdateUseProxy, false),
	}
}

// Check asks the release feed for a version newer than this one. A build
// without updates returns Enabled false and no error, so the UI can explain
// instead of showing a failure.
func (s *UpdateService) Check(ctx context.Context) (UpdateCheck, error) {
	b := s.backend()
	current := b.Version()
	if !b.Enabled() {
		return UpdateCheck{Enabled: false, Current: current}, nil
	}
	client, err := s.updateHTTPClient()
	if err != nil {
		return UpdateCheck{Enabled: true, Current: current}, err
	}
	source := &skateUpdateSource{
		client: client,
		repo:   skateUpdateRepo,
		target: runtimeUpdateTarget(),
	}
	up, err := b.Check(ctx, client, source)
	if err != nil {
		return UpdateCheck{Enabled: true, Current: current}, err
	}
	if up == nil {
		return UpdateCheck{Enabled: true, Current: current}, nil
	}
	out := UpdateCheck{
		Enabled:   true,
		HasUpdate: true,
		Current:   current,
		Version:   up.Version,
		Notes:     up.Notes,
	}
	if !up.Date.IsZero() {
		out.Date = up.Date.Format(time.RFC3339)
	}
	return out, nil
}

// Install downloads and installs the newest update, reporting progress
// through emit, then relaunches the app. Normally the call does not return:
// the process exits for the new version to start.
func (s *UpdateService) Install(ctx context.Context, emit func(UpdateProgress) error) error {
	b := s.backend()
	if !b.Enabled() {
		return errors.New("当前构建不支持自动更新，请到 Release 页面手动下载")
	}
	s.mu.Lock()
	if s.updating {
		s.mu.Unlock()
		return errors.New("更新已在进行中")
	}
	s.updating = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.updating = false
		s.mu.Unlock()
	}()

	client, err := s.updateHTTPClient()
	if err != nil {
		return err
	}
	source := &skateUpdateSource{
		client: client,
		repo:   skateUpdateRepo,
		target: runtimeUpdateTarget(),
	}
	up, err := b.Check(ctx, client, source)
	if err != nil {
		return err
	}
	if up == nil || up.Install == nil {
		return errors.New("已经是最新版本")
	}

	send := func(p UpdateProgress) {
		if emit != nil {
			_ = emit(p)
		}
	}
	send(UpdateProgress{Phase: "downloading"})
	var last time.Time
	if err := up.Install(ctx, func(downloaded, total int64) {
		// The updater calls back per chunk; cap the IPC traffic at five
		// updates a second but always report the final byte count.
		now := time.Now()
		if downloaded < total && now.Sub(last) < 200*time.Millisecond {
			return
		}
		last = now
		send(UpdateProgress{Phase: "downloading", Downloaded: downloaded, Total: total})
	}); err != nil {
		return err
	}
	send(UpdateProgress{Phase: "installing"})
	send(UpdateProgress{Phase: "restarting"})
	go func() {
		// Give the progress frame time to reach the page before the process
		// is replaced; the new version starts by itself.
		time.Sleep(600 * time.Millisecond)
		b.Relaunch()
	}()
	return nil
}

// updateHTTPClient builds the HTTP client for update checks and downloads.
// When "updateUseProxy" is on it routes through the running kernel's local
// mixed port like subscription and rule set updates; otherwise it uses the
// backend transport (the system proxy with skate's own mixed port bypassed,
// so update checks do not depend on the selected node). The GitHub
// accelerator wraps either base transport.
func (s *UpdateService) updateHTTPClient() (*http.Client, error) {
	var base http.RoundTripper
	if s.settingFlag(settingUpdateUseProxy, false) {
		tr, err := s.core.proxyTransport(true)
		if err != nil {
			return nil, errors.New("代理未运行，无法经本地代理更新软件")
		}
		base = tr
	} else {
		base = s.backend().Transport()
		if base == nil {
			base = http.DefaultTransport
		}
	}
	if s.settingOn(settingUpdateAccel) {
		return &http.Client{Transport: newGitHubAccelTransport(base, githubAccelPrefixes)}, nil
	}
	return &http.Client{Transport: base}, nil
}

// settingFlag reads a boolean setting with an explicit default.
func (s *UpdateService) settingFlag(key string, def bool) bool {
	if s.core == nil {
		return def
	}
	return s.core.settingFlag(key, def)
}

// settingOn reads a boolean setting, defaulting to on when it was never set.
func (s *UpdateService) settingOn(key string) bool {
	if s.core == nil {
		return true
	}
	return s.core.getSetting(key, "1") != "0"
}
