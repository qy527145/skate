package app

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestGitHubAccelCandidates(t *testing.T) {
	tr := newGitHubAccelTransport(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return fakeResponse(200, ""), nil
	}), []string{"", "https://gh-proxy.com/", "https://ghproxy.net/"}).(*githubAccelTransport)
	u, _ := url.Parse("https://github.com/qy527145/skate/releases/latest/download/update-darwin-arm64.json")
	got := tr.candidates(u)
	want := []string{
		"https://github.com/qy527145/skate/releases/latest/download/update-darwin-arm64.json",
		"https://gh-proxy.com/https://github.com/qy527145/skate/releases/latest/download/update-darwin-arm64.json",
		"https://ghproxy.net/https://github.com/qy527145/skate/releases/latest/download/update-darwin-arm64.json",
	}
	if len(got) != len(want) {
		t.Fatalf("candidates = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidates[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestGitHubAccelRacesToTheFirstAnswer(t *testing.T) {
	base := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Hostname() {
		case "gh-proxy.com":
			return fakeResponse(200, "from accelerator"), nil
		default:
			time.Sleep(300 * time.Millisecond)
			return fakeResponse(503, "nope"), nil
		}
	})
	tr := newGitHubAccelTransport(base, []string{"", "https://gh-proxy.com/", "https://ghproxy.net/"})
	req, _ := http.NewRequest(http.MethodGet, "https://github.com/qy527145/skate/releases/latest/download/update-darwin-arm64.json", nil)
	start := time.Now()
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != "from accelerator" {
		t.Fatalf("response = %d %q", resp.StatusCode, body)
	}
	if resp.Request != req {
		t.Fatalf("response request = %v, want the original", resp.Request.URL)
	}
	if elapsed := time.Since(start); elapsed >= 250*time.Millisecond {
		t.Fatalf("took %v, want the fast source to win", elapsed)
	}
}

func TestGitHubAccelKeepsErrorStatusWhenAllFail(t *testing.T) {
	tr := newGitHubAccelTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Hostname() == "gh-proxy.com" {
			return fakeResponse(404, "not found"), nil
		}
		return nil, io.ErrUnexpectedEOF
	}), []string{"", "https://gh-proxy.com/"})
	req, _ := http.NewRequest(http.MethodGet, "https://github.com/qy527145/skate/releases/latest/download/update-darwin-arm64.json", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestGitHubAccelProxiesReleaseAssetRedirect(t *testing.T) {
	base := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Hostname() {
		case "github.com":
			resp := fakeResponse(302, "")
			resp.Header.Set("Location", "https://release-assets.githubusercontent.com/asset?sig=abc")
			return resp, nil
		case "gh-proxy.com":
			return fakeResponse(200, "from accelerator"), nil
		default:
			// The direct release-assets host is unreachable.
			time.Sleep(300 * time.Millisecond)
			return nil, io.ErrUnexpectedEOF
		}
	})
	client := &http.Client{
		Transport: newGitHubAccelTransport(base, []string{"", "https://gh-proxy.com/"}),
	}
	resp, err := client.Get("https://github.com/qy527145/skate/releases/latest/download/update-darwin-arm64.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != "from accelerator" {
		t.Fatalf("response = %d %q", resp.StatusCode, body)
	}
}

func TestGitHubAccelLeavesOtherRequestsAlone(t *testing.T) {
	calls := 0
	tr := newGitHubAccelTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return fakeResponse(200, r.URL.String()), nil
	}), []string{"", "https://gh-proxy.com/"})
	for _, raw := range []string{
		"https://example.com/file",
		"https://github.com/qy527145/skate", // not a GET
	} {
		req, _ := http.NewRequest(http.MethodGet, raw, nil)
		if strings.HasSuffix(raw, "skate") {
			req.Method = http.MethodPost
		}
		resp, err := tr.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if calls != 2 {
		t.Fatalf("base calls = %d, want 2", calls)
	}
}
