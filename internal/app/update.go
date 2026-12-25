package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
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
	// replaced in place, and builds without an update key.
	Enabled   bool `json:"enabled"`
	AutoCheck bool `json:"autoCheck"`
	Accel     bool `json:"accel"`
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

// Status reports the running version and the update settings.
func (s *UpdateService) Status() UpdateStatus {
	return UpdateStatus{
		Version:   mygo.App.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Enabled:   mygo.Updater.Enabled(),
		AutoCheck: s.settingOn(settingUpdateAutoCheck),
		Accel:     s.settingOn(settingUpdateAccel),
	}
}

// Check asks the release feed for a version newer than this one. A build
// without updates returns Enabled false and no error, so the UI can explain
// instead of showing a failure.
func (s *UpdateService) Check(ctx context.Context) (UpdateCheck, error) {
	current := mygo.App.Version()
	if !mygo.Updater.Enabled() {
		return UpdateCheck{Enabled: false, Current: current}, nil
	}
	s.configureClient()
	up, err := mygo.Updater.Check(ctx)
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
// through ch, then relaunches the app. Normally the call does not return:
// the process exits for the new version to start.
func (s *UpdateService) Install(ctx context.Context, ch *mygo.Channel[UpdateProgress]) error {
	if !mygo.Updater.Enabled() {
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

	s.configureClient()
	up, err := mygo.Updater.Check(ctx)
	if err != nil {
		return err
	}
	if up == nil {
		return errors.New("已经是最新版本")
	}

	send := func(p UpdateProgress) {
		if ch != nil {
			_ = ch.Send(p)
		}
	}
	send(UpdateProgress{Phase: "downloading"})
	var last time.Time
	if err := up.Install(ctx, func(downloaded, total int64) {
		// mygo calls back per chunk; cap the IPC traffic at five updates a
		// second but always report the final byte count.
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
		mygo.App.Relaunch()
	}()
	return nil
}

// configureClient applies the GitHub accelerator setting to the updater and
// installs the app's update source, which adds the GitHub API fallback and
// bypasses skate's own system proxy.
func (s *UpdateService) configureClient() {
	base := s.updaterTransport()
	var client *http.Client
	if s.settingOn(settingUpdateAccel) {
		client = &http.Client{Transport: newGitHubAccelTransport(base, githubAccelPrefixes)}
	} else {
		client = &http.Client{Transport: base}
	}
	mygo.Updater.SetHTTPClient(client)
	mygo.Updater.SetSource(&skateUpdateSource{
		client: client,
		repo:   skateUpdateRepo,
		target: runtimeUpdateTarget(),
	})
}

// updaterTransport returns the system-proxy transport of the updater, except
// that a system proxy pointing at skate's own mixed port is bypassed. When
// skate sets the system proxy, requests to GitHub would otherwise run through
// the running strategy and its nodes; a node that blocks or 404s GitHub then
// breaks every update check even though the accelerators work.
func (s *UpdateService) updaterTransport() *http.Transport {
	base := netproxy.Transport().Clone()
	proxy := base.Proxy
	if proxy == nil {
		proxy = netproxy.Proxy
	}
	selfPort := selfProxyPort(s.core)
	if selfPort > 0 {
		base.Proxy = func(req *http.Request) (*url.URL, error) {
			p, err := proxy(req)
			if err != nil || p == nil {
				return p, err
			}
			if isLoopbackProxyPort(p, selfPort) {
				return nil, nil
			}
			return p, nil
		}
	}
	return base
}

// settingOn reads a boolean setting, defaulting to on when it was never set.
func (s *UpdateService) settingOn(key string) bool {
	if s.core == nil {
		return true
	}
	return s.core.getSetting(key, "1") != "0"
}
