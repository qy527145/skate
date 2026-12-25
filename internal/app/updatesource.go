package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"

	"skate/internal/core/mihomo"
)

const (
	skateUpdateRepo = "qy527145/skate"
	maxManifestSize = 1 << 20
	// updateHeaderTimeout bounds the wait for the manifest (or the API
	// answer) without limiting the download of a large archive.
	updateHeaderTimeout = 20 * time.Second
	updateUserAgent     = "mygo-updater"
)

// runtimeUpdateTarget is the mygo update target of this build, such as
// windows-amd64 or darwin-arm64.
func runtimeUpdateTarget() string { return runtime.GOOS + "-" + runtime.GOARCH }

// skateUpdateSource fetches the signed update manifest and the files the
// manifest names through the app's own client: GitHub accelerators race and
// the system proxy is honored unless it is skate's own mixed port.
//
// The feed URL stays releases/latest/download/update-<target>.json. When it
// answers 404 (a mirror may have cached the release before this platform's
// manifest was uploaded, or an accelerator answered for GitHub), the source
// asks the GitHub API for the latest release and fetches the manifest by its
// exact tag URL instead of failing the check.
type skateUpdateSource struct {
	client *http.Client
	repo   string
	target string
}

// Manifest implements mygo.UpdateSource. prereleases is ignored: releases
// are only published as stable versions.
func (s *skateUpdateSource) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	name := "update-" + s.target + ".json"
	feed := fmt.Sprintf("https://github.com/%s/releases/latest/download/%s", s.repo, name)
	body, err := s.fetchManifest(ctx, feed)
	if err == nil {
		return io.NopCloser(bytes.NewReader(body)), nil
	}
	assetURL, apiErr := s.latestManifestURL(ctx, name)
	if apiErr != nil {
		return nil, fmt.Errorf("获取更新清单失败：%v；GitHub API 回退也失败：%v", err, apiErr)
	}
	body, fallbackErr := s.fetchManifest(ctx, assetURL)
	if fallbackErr != nil {
		return nil, fmt.Errorf("获取更新清单失败：%v；改用 %s 也失败：%v", err, assetURL, fallbackErr)
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}

// Open implements mygo.UpdateSource: it downloads the archive or delta named
// by the manifest.
func (s *skateUpdateSource) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", updateUserAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", rawURL, resp.Status)
	}
	return resp.Body, nil
}

// fetchManifest downloads and validates one manifest. Validating here catches
// a mirror that answers 200 with an HTML error page, so the caller can try
// the API fallback.
func (s *skateUpdateSource) fetchManifest(ctx context.Context, rawURL string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, updateHeaderTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", updateUserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", rawURL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestSize+1))
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败：%v", rawURL, err)
	}
	if len(data) > maxManifestSize {
		return nil, fmt.Errorf("GET %s: 更新清单过大", rawURL)
	}
	var m struct {
		Version   string `json:"version"`
		URL       string `json:"url"`
		Signature string `json:"signature"`
	}
	if err := json.Unmarshal(data, &m); err != nil || m.Version == "" || m.URL == "" || m.Signature == "" {
		return nil, fmt.Errorf("GET %s: 返回的不是有效的更新清单", rawURL)
	}
	return data, nil
}

// latestManifestURL resolves the latest release through the GitHub API and
// returns the manifest's download URL for that exact tag.
func (s *skateUpdateSource) latestManifestURL(ctx context.Context, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, updateHeaderTimeout)
	defer cancel()
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", s.repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", updateUserAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", apiURL, resp.Status)
	}
	var rel struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxManifestSize)).Decode(&rel); err != nil {
		return "", fmt.Errorf("解析 GitHub API 响应失败：%v", err)
	}
	for _, a := range rel.Assets {
		if a.Name == name && a.URL != "" {
			return a.URL, nil
		}
	}
	if rel.TagName == "" {
		return "", errors.New("GitHub API 响应缺少 tag_name")
	}
	return fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", s.repo, rel.TagName, name), nil
}

// isLoopbackProxyPort reports whether p points at a proxy listening on
// loopback at port.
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

// selfProxyPort returns the mixed port skate sets the system proxy to, or 0
// when it cannot be determined.
func selfProxyPort(core *Core) int {
	if core == nil {
		return 0
	}
	return parsePortSetting(core, settingMixedPort, mihomo.DefaultMixedPort)
}
