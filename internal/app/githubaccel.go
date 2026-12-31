package app

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// githubAccelPrefixes are reverse proxies that take a whole GitHub URL after
// the host, as https://gh-proxy.com/https://github.com/… . The empty entry is
// the official host, which answers when GitHub itself is reachable.
//
// Only this shape is listed: it works for both release assets and the API, and
// the empty prefix keeps the updater on GitHub whenever that is faster.
var githubAccelPrefixes = []string{
	"",
	"https://gh-proxy.com/",
	"https://ghproxy.net/",
	"https://ghfast.top/",
}

// githubHosts are the GitHub hosts the accelerator proxies cover.
// github.com redirects release downloads to release-assets.githubusercontent.com
// with a signed URL; the Go client follows that redirect, so the asset host
// must be accelerable too or the second hop goes straight to the blocked host.
// gh-proxy.com serves the prefixed release-assets URL (ghproxy.net answers 403
// for it, and the race simply skips that answer).
var githubHosts = map[string]bool{
	"github.com":                           true,
	"api.github.com":                       true,
	"raw.githubusercontent.com":            true,
	"codeload.github.com":                  true,
	"release-assets.githubusercontent.com": true,
}

// githubAccelTransport sends GitHub GETs to every accelerator at once and
// returns the first response that is not an error, so a blocked or slow source
// costs no more than the fastest one. Requests elsewhere go straight to base.
type githubAccelTransport struct {
	base     http.RoundTripper
	prefixes []string
}

// newGitHubAccelTransport wraps base with the accelerator race. base nil means
// http.DefaultTransport.
func newGitHubAccelTransport(base http.RoundTripper, prefixes []string) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &githubAccelTransport{base: base, prefixes: append([]string(nil), prefixes...)}
}

func (t *githubAccelTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || !accelerableURL(req.URL) {
		return t.base.RoundTrip(req)
	}
	urls := t.candidates(req.URL)
	if len(urls) <= 1 {
		return t.base.RoundTrip(req)
	}

	type attempt struct {
		index  int
		resp   *http.Response
		err    error
		cancel context.CancelFunc
	}
	results := make(chan attempt, len(urls))
	cancels := make([]context.CancelFunc, len(urls))
	for i, raw := range urls {
		ctx, cancel := context.WithCancel(req.Context())
		cancels[i] = cancel
		clone := req.Clone(ctx)
		if raw != req.URL.String() {
			u, err := url.Parse(raw)
			if err != nil {
				cancel()
				results <- attempt{index: i, err: err, cancel: cancel}
				continue
			}
			clone.URL = u
			clone.Host = ""
		}
		go func(index int, r *http.Request, cancel context.CancelFunc) {
			resp, err := t.base.RoundTrip(r)
			results <- attempt{index: index, resp: resp, err: err, cancel: cancel}
		}(i, clone, cancel)
	}

	var fallback *attempt
	failures := make([]string, 0, len(urls))
	for range urls {
		a := <-results
		if a.err == nil && a.resp != nil && a.resp.StatusCode >= 200 && a.resp.StatusCode < 400 {
			for j, cancel := range cancels {
				if j != a.index {
					cancel()
				}
			}
			a.resp.Request = req
			return a.resp, nil
		}
		a.cancel()
		if a.resp != nil {
			if fallback == nil {
				fallback = &attempt{index: a.index, resp: a.resp}
			} else {
				a.resp.Body.Close()
			}
			failures = append(failures, fmt.Sprintf("%s: HTTP %d", sourceLabel(urls[a.index]), a.resp.StatusCode))
			continue
		}
		failures = append(failures, fmt.Sprintf("%s: %v", sourceLabel(urls[a.index]), a.err))
	}
	if fallback != nil {
		// Every source answered with an error status; hand the client one of
		// them so it sees a real status (404 of a release not published yet,
		// for example) instead of a transport error.
		fallback.resp.Request = req
		return fallback.resp, nil
	}
	return nil, fmt.Errorf("GitHub 请求失败：%s", strings.Join(failures, "；"))
}

// candidates expands url into the official address and one address per
// accelerator, in preference order, without duplicates.
func (t *githubAccelTransport) candidates(u *url.URL) []string {
	official := u.String()
	out := make([]string, 0, len(t.prefixes)+1)
	seen := map[string]bool{}
	for _, prefix := range t.prefixes {
		candidate := official
		if prefix != "" {
			candidate = prefix + official
		}
		if !seen[candidate] {
			seen[candidate] = true
			out = append(out, candidate)
		}
	}
	if !seen[official] {
		out = append(out, official)
	}
	return out
}

// accelerableURL reports whether the accelerators can proxy u.
func accelerableURL(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && githubHosts[u.Hostname()]
}

// sourceLabel names a URL by its host, for error messages.
func sourceLabel(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return raw
	}
	return u.Hostname()
}
