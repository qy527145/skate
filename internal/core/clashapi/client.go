// Package clashapi is a small client for the Clash-compatible REST/stream
// API exposed by both the embedded mihomo and sing-box kernels.
package clashapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultTestURL is used when a delay test does not specify one.
const DefaultTestURL = "https://www.gstatic.com/generate_204"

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

// Traffic is one sample of the kernel's live traffic counters.
type Traffic struct {
	Up        int64 `json:"up"`
	Down      int64 `json:"down"`
	UpTotal   int64 `json:"upTotal"`
	DownTotal int64 `json:"downTotal"`
}

// LogEntry is one kernel log line.
type LogEntry struct {
	Type    string `json:"type"`
	Payload string `json:"payload"`
}

// Connection is one active connection reported by the kernel controller.
type Connection struct {
	ID              string   `json:"id"`
	Host            string   `json:"host"`
	Network         string   `json:"network"`
	Type            string   `json:"type"`
	SourceIP        string   `json:"sourceIp,omitempty"`
	SourcePort      string   `json:"sourcePort,omitempty"`
	DestinationIP   string   `json:"destIp,omitempty"`
	DestinationPort string   `json:"destPort,omitempty"`
	ProcessPath     string   `json:"processPath,omitempty"`
	Upload          int64    `json:"upload"`
	Download        int64    `json:"download"`
	Start           string   `json:"start,omitempty"`
	Chains          []string `json:"chains,omitempty"`
	Rule            string   `json:"rule,omitempty"`
	RulePayload     string   `json:"rulePayload,omitempty"`
}

// DeviceInfo describes a LAN terminal observed for a source IP, when the
// host can resolve it from DHCP leases or the neighbor table. Fields are
// optional: whatever cannot be probed is left empty.
type DeviceInfo struct {
	Name string `json:"name,omitempty"`
	MAC  string `json:"mac,omitempty"`
}

// ConnectionsSnapshot is the controller's /connections response.
type ConnectionsSnapshot struct {
	UploadTotal   int64                 `json:"uploadTotal"`
	DownloadTotal int64                 `json:"downloadTotal"`
	Connections   []Connection          `json:"connections"`
	Devices       map[string]DeviceInfo `json:"devices,omitempty"`
}

// Client talks to a kernel controller over loopback HTTP.
type Client struct {
	addr   string
	secret string
	hc     *http.Client
}

// New creates a controller client. addr is host:port without a scheme.
func New(addr, secret string) *Client {
	return &Client{
		addr:   addr,
		secret: secret,
		hc:     &http.Client{Timeout: 10 * time.Second},
	}
}

// WithHTTPClient replaces the HTTP client used for non-streaming requests.
func (c *Client) WithHTTPClient(hc *http.Client) *Client {
	if hc != nil {
		c.hc = hc
	}
	return c
}

// Addr returns the loopback controller address.
func (c *Client) Addr() string { return c.addr }

// Version returns the core version reported by /version.
func (c *Client) Version(ctx context.Context) (string, error) {
	var out struct {
		Version string `json:"version"`
	}
	if err := c.getJSON(ctx, "/version", &out); err != nil {
		return "", err
	}
	return out.Version, nil
}

// Proxies returns the proxies and groups known to the running kernel.
func (c *Client) Proxies(ctx context.Context) (map[string]ProxyInfo, error) {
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
	if err := c.getJSON(ctx, "/proxies", &raw); err != nil {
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

// Delay measures the HTTP delay in milliseconds of the named proxy or group.
func (c *Client) Delay(ctx context.Context, name, testURL string, timeout time.Duration) (int, error) {
	if testURL == "" {
		testURL = DefaultTestURL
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
	if err := c.getJSON(ctx, path, &out); err != nil {
		return 0, err
	}
	return out.Delay, nil
}

// Select switches the named select group to node.
func (c *Client) Select(ctx context.Context, group, node string) error {
	body := map[string]string{"name": node}
	return c.doJSON(ctx, http.MethodPut, "/proxies/"+url.PathEscape(group), body, nil)
}

// Traffic streams live traffic samples (roughly one per second) until ctx
// is canceled or the kernel stops.
func (c *Client) Traffic(ctx context.Context) (<-chan Traffic, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/traffic", nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("controller traffic stream: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, fmt.Errorf("controller traffic stream: %s", resp.Status)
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

// Logs streams kernel logs at the given level until ctx is canceled.
func (c *Client) Logs(ctx context.Context, level string) (<-chan LogEntry, error) {
	if level == "" {
		level = "info"
	}
	q := url.Values{}
	q.Set("level", level)
	req, err := c.newRequest(ctx, http.MethodGet, "/logs?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("controller log stream: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, fmt.Errorf("controller log stream: %s", resp.Status)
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

// Connections returns a snapshot of active connections.
func (c *Client) Connections(ctx context.Context) (ConnectionsSnapshot, error) {
	var raw struct {
		UploadTotal   int64 `json:"uploadTotal"`
		DownloadTotal int64 `json:"downloadTotal"`
		Connections   []struct {
			ID          string   `json:"id"`
			Upload      int64    `json:"upload"`
			Download    int64    `json:"download"`
			Start       string   `json:"start"`
			Chains      []string `json:"chains"`
			Rule        string   `json:"rule"`
			RulePayload string   `json:"rulePayload"`
			Metadata    struct {
				Network         string `json:"network"`
				Type            string `json:"type"`
				Host            string `json:"host"`
				SniffHost       string `json:"sniffHost"`
				SourceIP        string `json:"sourceIP"`
				SourcePort      string `json:"sourcePort"`
				DestinationIP   string `json:"destinationIP"`
				DestinationPort string `json:"destinationPort"`
				ProcessPath     string `json:"processPath"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if err := c.getJSON(ctx, "/connections", &raw); err != nil {
		return ConnectionsSnapshot{}, err
	}
	out := ConnectionsSnapshot{
		UploadTotal:   raw.UploadTotal,
		DownloadTotal: raw.DownloadTotal,
		Connections:   make([]Connection, 0, len(raw.Connections)),
	}
	for _, conn := range raw.Connections {
		host := conn.Metadata.Host
		if host == "" {
			host = conn.Metadata.SniffHost
		}
		out.Connections = append(out.Connections, Connection{
			ID:              conn.ID,
			Host:            host,
			Network:         conn.Metadata.Network,
			Type:            conn.Metadata.Type,
			SourceIP:        conn.Metadata.SourceIP,
			SourcePort:      conn.Metadata.SourcePort,
			DestinationIP:   conn.Metadata.DestinationIP,
			DestinationPort: conn.Metadata.DestinationPort,
			ProcessPath:     normalizeProcessPath(conn.Metadata.ProcessPath),
			Upload:          conn.Upload,
			Download:        conn.Download,
			Start:           conn.Start,
			Chains:          conn.Chains,
			Rule:            conn.Rule,
			RulePayload:     conn.RulePayload,
		})
	}
	return out, nil
}

// CloseAllConnections asks the kernel to close every active connection.
func (c *Client) CloseAllConnections(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodDelete, "/connections", nil, nil)
}

// CloseConnection closes one active connection by ID.
func (c *Client) CloseConnection(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete, "/connections/"+url.PathEscape(id), nil, nil)
}

var processOwnerCache sync.Map // suffix token -> bool

func isProcessOwnerToken(token string) bool {
	if token == "" || strings.ContainsAny(token, "()") {
		return false
	}
	if cached, ok := processOwnerCache.Load(token); ok {
		return cached.(bool)
	}
	known := false
	if token == "root" {
		known = true
	} else if _, err := strconv.ParseUint(token, 10, 32); err == nil {
		known = true
	} else if current, err := user.Current(); err == nil && current.Username == token {
		known = true
	} else if u, err := user.Lookup(token); err == nil && u != nil {
		known = true
	}
	processOwnerCache.Store(token, known)
	return known
}

// normalizeProcessPath removes the " (user)" annotation sing-box appends to
// processPath in its Clash API. The rest of the app (and sing-box itself)
// treats processPath as the executable path: process_name rules match
// filepath.Base(path), and path-prefix rules match against the path. Keeping
// the annotation would turn process names into "Feishu (xuqiao)" and make
// process-scoped capture or routing rules never match.
func normalizeProcessPath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	open := strings.LastIndex(raw, " (")
	if open <= 0 || !strings.HasSuffix(raw, ")") {
		return raw
	}
	token := raw[open+2 : len(raw)-1]
	if !isProcessOwnerToken(token) {
		return raw
	}
	return raw[:open]
}

func (c *Client) newRequest(ctx context.Context, method, path string, in any) (*http.Request, error) {
	var rdr io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+c.addr+path, rdr)
	if err != nil {
		return nil, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	return req, nil
}

func (c *Client) getJSON(ctx context.Context, path string, dst any) error {
	return c.doJSON(ctx, http.MethodGet, path, nil, dst)
}

func (c *Client) doJSON(ctx context.Context, method, path string, in, dst any) error {
	req, err := c.newRequest(ctx, method, path, in)
	if err != nil {
		return err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("controller request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("controller %s: %s", resp.Status, msgFromBody(body))
	}
	if dst != nil {
		if err := json.Unmarshal(body, dst); err != nil {
			return fmt.Errorf("decode response: %w", err)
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
