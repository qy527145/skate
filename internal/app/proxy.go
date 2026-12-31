package app

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const (
	// settingRuleSetUseProxy routes remote rule set downloads through the
	// local mixed port when enabled.
	settingRuleSetUseProxy = "ruleSetUseProxy"
	// settingUpdateUseProxy routes software update checks and downloads through
	// the local mixed port when enabled.
	settingUpdateUseProxy = "updateUseProxy"
)

// settingFlag reads a boolean setting; an unset value returns def.
func (c *Core) settingFlag(key string, def bool) bool {
	if c == nil {
		return def
	}
	v := strings.TrimSpace(c.getSetting(key, ""))
	if v == "" {
		return def
	}
	return v != "0" && !strings.EqualFold(v, "false")
}

// localProxyURL returns the local mixed-proxy URL used to route app
// maintenance requests (subscription, rule set and software updates) through
// the running kernel.
func (c *Core) localProxyURL() (string, error) {
	if c == nil || c.rtm == nil {
		return "", errors.New("代理未运行")
	}
	st := c.rtm.status()
	if !st.Running || st.MixedPort <= 0 {
		return "", errors.New("代理未运行")
	}
	return fmt.Sprintf("http://127.0.0.1:%d", st.MixedPort), nil
}

// proxyTransport returns the HTTP transport for outbound app requests. When
// useProxy is true requests go through the local mixed port of the running
// kernel; otherwise the default transport (HTTP(S)_PROXY environment) is used.
func (c *Core) proxyTransport(useProxy bool) (http.RoundTripper, error) {
	if !useProxy {
		return http.DefaultTransport, nil
	}
	raw, err := c.localProxyURL()
	if err != nil {
		return nil, err
	}
	pu, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	return &http.Transport{Proxy: http.ProxyURL(pu)}, nil
}
