// Package desktop contains the mygo-dependent host layer: the native window
// bindings, file dialogs, self-updater and streaming channel adapters. The
// core services in internal/app stay transport-neutral so the same app can
// also run behind the web server in internal/webui.
package desktop

import (
	"context"

	"github.com/egoist/mygo"

	"skate/internal/app"
)

// RuntimeService adapts app.RuntimeService's streaming methods from the
// transport-neutral emit callbacks to mygo channels.
type RuntimeService struct{ *app.RuntimeService }

// NewRuntimeService binds a desktop RuntimeService to core.
func NewRuntimeService(core *app.Core) *RuntimeService {
	return &RuntimeService{RuntimeService: app.NewRuntimeService(core)}
}

// WatchLogs streams new log lines to the mygo channel.
func (s *RuntimeService) WatchLogs(ctx context.Context, ch *mygo.Channel[app.LogLine]) error {
	if ch == nil {
		return s.RuntimeService.WatchLogs(ctx, nil)
	}
	return s.RuntimeService.WatchLogs(ctx, func(line app.LogLine) error {
		return ch.Send(line)
	})
}

// WatchTraffic streams live traffic samples to the mygo channel.
func (s *RuntimeService) WatchTraffic(ctx context.Context, ch *mygo.Channel[app.TrafficSample]) error {
	if ch == nil {
		return s.RuntimeService.WatchTraffic(ctx, nil)
	}
	return s.RuntimeService.WatchTraffic(ctx, func(sample app.TrafficSample) error {
		return ch.Send(sample)
	})
}

// ProbeService adapts app.ProbeService's test progress streams to mygo
// channels.
type ProbeService struct{ *app.ProbeService }

// NewProbeService binds a desktop ProbeService to core.
func NewProbeService(core *app.Core) *ProbeService {
	return &ProbeService{ProbeService: app.NewProbeService(core)}
}

func channelEmit(ch *mygo.Channel[app.TestProgress]) func(app.TestProgress) error {
	if ch == nil {
		return nil
	}
	return func(p app.TestProgress) error { return ch.Send(p) }
}

// TestTCPing streams TCPing progress to the mygo channel.
func (s *ProbeService) TestTCPing(ctx context.Context, ids []string, ch *mygo.Channel[app.TestProgress]) error {
	return s.ProbeService.TestTCPing(ctx, ids, channelEmit(ch))
}

// TestDelay streams delay test progress to the mygo channel.
func (s *ProbeService) TestDelay(ctx context.Context, ids []string, ch *mygo.Channel[app.TestProgress]) error {
	return s.ProbeService.TestDelay(ctx, ids, channelEmit(ch))
}

// TestSpeed streams speed test progress to the mygo channel.
func (s *ProbeService) TestSpeed(ctx context.Context, ids []string, ch *mygo.Channel[app.TestProgress]) error {
	return s.ProbeService.TestSpeed(ctx, ids, channelEmit(ch))
}

// UpdateService adapts app.UpdateService's install progress stream to a mygo
// channel.
type UpdateService struct{ *app.UpdateService }

// NewUpdateService binds a desktop UpdateService to core.
func NewUpdateService(core *app.Core) *UpdateService {
	return &UpdateService{UpdateService: app.NewUpdateService(core)}
}

// Install installs an update, streaming progress to the mygo channel.
func (s *UpdateService) Install(ctx context.Context, ch *mygo.Channel[app.UpdateProgress]) error {
	var emit func(app.UpdateProgress) error
	if ch != nil {
		emit = func(p app.UpdateProgress) error { return ch.Send(p) }
	}
	return s.UpdateService.Install(ctx, emit)
}
