package mihomo

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// ProxyInfo is one entry of the controller's /proxies response.
type ProxyInfo struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Now    string   `json:"now,omitempty"`
	All    []string `json:"all,omitempty"`
	Alive  bool     `json:"alive"`
	Delay  int      `json:"delay,omitempty"`
	Hidden bool     `json:"hidden,omitempty"`
}

// Proxies returns the proxies and groups known to the running kernel.
func (r *Runtime) Proxies(ctx context.Context) (map[string]ProxyInfo, error) {
	var raw struct {
		Proxies map[string]struct {
			Name    string   `json:"name"`
			Type    string   `json:"type"`
			Now     string   `json:"now"`
			All     []string `json:"all"`
			Alive   bool     `json:"alive"`
			Hidden  bool     `json:"hidden"`
			History []struct {
				Delay int `json:"delay"`
			} `json:"history"`
		} `json:"proxies"`
	}
	if err := r.getJSON(ctx, "/proxies", &raw); err != nil {
		return nil, err
	}
	out := make(map[string]ProxyInfo, len(raw.Proxies))
	for k, p := range raw.Proxies {
		info := ProxyInfo{
			Name:   p.Name,
			Type:   p.Type,
			Now:    p.Now,
			All:    p.All,
			Alive:  p.Alive,
			Hidden: p.Hidden,
		}
		if info.Name == "" {
			info.Name = k
		}
		if n := len(p.History); n > 0 {
			info.Delay = p.History[n-1].Delay
		}
		out[k] = info
	}
	return out, nil
}

// GroupNow returns the currently selected proxy of a group.
func (r *Runtime) GroupNow(ctx context.Context, group string) (string, error) {
	proxies, err := r.Proxies(ctx)
	if err != nil {
		return "", err
	}
	p, ok := proxies[group]
	if !ok {
		return "", fmt.Errorf("mihomo: group %q not found", group)
	}
	return p.Now, nil
}

// Traffic is one sample of the kernel's live traffic counters.
type Traffic struct {
	Up        int64 `json:"up"`
	Down      int64 `json:"down"`
	UpTotal   int64 `json:"upTotal"`
	DownTotal int64 `json:"downTotal"`
}

// Traffic streams live traffic samples (roughly one per second) until ctx
// is canceled or the kernel stops.
func (r *Runtime) Traffic(ctx context.Context) (<-chan Traffic, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+r.controller+"/traffic", nil)
	if err != nil {
		return nil, err
	}
	if r.secret != "" {
		req.Header.Set("Authorization", "Bearer "+r.secret)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("mihomo: traffic stream: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, fmt.Errorf("mihomo: traffic stream: %s", resp.Status)
	}
	out := make(chan Traffic, 4)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 4096), 64*1024)
		for sc.Scan() {
			var t Traffic
			if err := json.Unmarshal(sc.Bytes(), &t); err != nil {
				continue
			}
			select {
			case out <- t:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

// LogEntry is one kernel log line.
type LogEntry struct {
	Type    string `json:"type"`
	Payload string `json:"payload"`
}

// Logs streams kernel logs at the given level until ctx is canceled.
func (r *Runtime) Logs(ctx context.Context, level string) (<-chan LogEntry, error) {
	if level == "" {
		level = "info"
	}
	q := url.Values{}
	q.Set("level", level)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+r.controller+"/logs?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if r.secret != "" {
		req.Header.Set("Authorization", "Bearer "+r.secret)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("mihomo: log stream: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, fmt.Errorf("mihomo: log stream: %s", resp.Status)
	}
	out := make(chan LogEntry, 16)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 4096), 256*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var e LogEntry
			if err := json.Unmarshal([]byte(line), &e); err != nil {
				e = LogEntry{Type: "info", Payload: line}
			}
			select {
			case out <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

// ControllerAddr returns the loopback controller address.
func (r *Runtime) ControllerAddr() string { return r.controller }
