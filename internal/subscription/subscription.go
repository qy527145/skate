// Package subscription fetches subscription URLs and detects the format of
// their contents (Clash YAML, sing-box JSON, base64 or plain share links).
package subscription

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"skate/internal/node"
)

// MaxBodySize bounds downloaded subscription bodies.
const MaxBodySize = 16 << 20

// Info is the traffic and expiry information from the subscription-userinfo header.
type Info struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
	Total    int64 `json:"total"`
	Expire   int64 `json:"expire"`
}

// Used returns upload + download.
func (i Info) Used() int64 { return i.Upload + i.Download }

// FetchOptions configures a fetch.
type FetchOptions struct {
	UserAgent string
	Timeout   time.Duration
	// ProxyURL, when set, routes the fetch through that HTTP proxy.
	ProxyURL string
}

// FetchResult is a downloaded subscription body.
type FetchResult struct {
	Body   []byte
	Info   Info
	Status int
}

// Fetch downloads raw subscription content.
func Fetch(ctx context.Context, rawURL string, opts FetchOptions) (FetchResult, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return FetchResult{}, errors.New("订阅地址不是有效的 http(s) URL")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if opts.ProxyURL != "" {
		pu, err := url.Parse(opts.ProxyURL)
		if err != nil {
			return FetchResult{}, fmt.Errorf("代理地址无效：%w", err)
		}
		transport.Proxy = http.ProxyURL(pu)
	}
	client := &http.Client{Transport: transport, Timeout: timeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return FetchResult{}, err
	}
	ua := opts.UserAgent
	if ua == "" {
		ua = "clash.meta"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "*/*")
	resp, err := client.Do(req)
	if err != nil {
		return FetchResult{}, fmt.Errorf("拉取订阅失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return FetchResult{}, fmt.Errorf("订阅服务器返回 %s：%s", resp.Status, strings.TrimSpace(string(body)))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBodySize+1))
	if err != nil {
		return FetchResult{}, fmt.Errorf("读取订阅内容失败：%w", err)
	}
	if len(body) > MaxBodySize {
		return FetchResult{}, fmt.Errorf("订阅内容超过 %d MB 上限", MaxBodySize>>20)
	}
	return FetchResult{
		Body:   body,
		Info:   ParseUserInfo(resp.Header.Get("subscription-userinfo")),
		Status: resp.StatusCode,
	}, nil
}

// ParseUserInfo parses a subscription-userinfo header. Missing or malformed
// fields are left at zero.
func ParseUserInfo(header string) Info {
	var info Info
	if header == "" {
		return info
	}
	for _, part := range strings.Split(header, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		n, err := parseUsageNumber(strings.TrimSpace(v))
		if err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "upload":
			info.Upload = n
		case "download":
			info.Download = n
		case "total":
			info.Total = n
		case "expire":
			info.Expire = n
		}
	}
	return info
}

func parseUsageNumber(s string) (int64, error) {
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	return int64(f), nil
}

// DetectAndParse identifies the subscription format and parses its nodes.
func DetectAndParse(body []byte) (node.ParseResult, string, error) {
	text := strings.TrimSpace(strings.TrimPrefix(string(body), "\uFEFF"))
	if text == "" {
		return node.ParseResult{}, "", errors.New("订阅内容为空")
	}
	// sing-box JSON
	if strings.HasPrefix(text, "{") {
		res, err := node.ParseSingBox(text)
		if err != nil {
			return node.ParseResult{}, "singbox", err
		}
		return res, "singbox", nil
	}
	// Clash YAML
	if strings.Contains(text, "proxies:") || strings.Contains(text, "\nproxies:") {
		res, err := node.ParseClash(text)
		if err != nil {
			return node.ParseResult{}, "clash", err
		}
		return res, "clash", nil
	}
	// base64 list of share links
	if !strings.Contains(text, "://") {
		if decoded, err := decodeBase64(text); err == nil {
			decodedText := strings.TrimSpace(string(decoded))
			if strings.Contains(decodedText, "://") {
				return node.ParseLinks(decodedText), "links", nil
			}
		}
	}
	if strings.Contains(text, "://") {
		return node.ParseLinks(text), "links", nil
	}
	return node.ParseResult{}, "", errors.New("无法识别订阅格式（支持 Clash YAML、sing-box JSON、Base64 或分享链接列表）")
}

func decodeBase64(s string) ([]byte, error) {
	s = strings.Join(strings.Fields(s), "")
	encodings := []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding}
	for _, enc := range encodings {
		if b, err := enc.DecodeString(strings.TrimRight(s, "=")); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("不是有效的 base64")
}
