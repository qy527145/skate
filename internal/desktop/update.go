package desktop

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"

	"skate/internal/app"
)

// updateBackend implements app.UpdateBackend with mygo's signed self-updater.
type updateBackend struct {
	core *app.Core
}

// NewUpdateBackend returns the desktop updater backend.
func NewUpdateBackend(core *app.Core) app.UpdateBackend {
	return &updateBackend{core: core}
}

func (b *updateBackend) Version() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return app.Version
}

func (b *updateBackend) Enabled() bool { return mygo.Updater.Enabled() }

// Transport returns the system-proxy transport of the updater, except that a
// system proxy pointing at skate's own mixed port is bypassed. When skate
// sets the system proxy, requests to GitHub would otherwise run through the
// running strategy and its nodes; a node that blocks or 404s GitHub then
// breaks every update check even though the accelerators work.
func (b *updateBackend) Transport() http.RoundTripper {
	base := netproxy.Transport().Clone()
	proxy := base.Proxy
	if proxy == nil {
		proxy = netproxy.Proxy
	}
	selfPort := 0
	if b.core != nil {
		selfPort = b.core.SelfProxyPort()
	}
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

func isLoopbackProxyPort(p *url.URL, port int) bool {
	if p == nil || port <= 0 {
		return false
	}
	host := strings.ToLower(p.Hostname())
	loopback := host == "localhost" || host == "::1" || strings.HasPrefix(host, "127.")
	if !loopback {
		return false
	}
	proxyPort := p.Port()
	if proxyPort == "" {
		if p.Scheme == "https" {
			proxyPort = "443"
		} else {
			proxyPort = "80"
		}
	}
	return proxyPort == strconv.Itoa(port)
}

func (b *updateBackend) Check(ctx context.Context, client *http.Client, source app.UpdateSource) (*app.UpdateRelease, error) {
	mygo.Updater.SetHTTPClient(client)
	mygo.Updater.SetSource(source)
	up, err := mygo.Updater.Check(ctx)
	if err != nil || up == nil {
		return nil, err
	}
	rel := &app.UpdateRelease{
		Version: up.Version,
		Notes:   up.Notes,
		Date:    up.Date,
	}
	rel.Install = func(ctx context.Context, progress func(downloaded, total int64)) error {
		return up.Install(ctx, progress)
	}
	return rel, nil
}

func (b *updateBackend) Relaunch() { mygo.App.Relaunch() }
