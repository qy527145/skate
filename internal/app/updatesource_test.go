package app

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestUpdateSourceFallsBackToGitHubAPIOn404(t *testing.T) {
	const validManifest = `{"version":"0.1.1","url":"https://github.com/me/app/releases/download/v0.1.1/app.tar.gz","signature":"sig"}`
	apiURL := "https://github.com/me/app/releases/download/v0.1.1/update-windows-amd64.json"
	var requested []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requested = append(requested, r.URL.String())
		switch r.URL.String() {
		case "https://github.com/me/app/releases/latest/download/update-windows-amd64.json":
			return fakeResponse(http.StatusNotFound, "not found"), nil
		case "https://api.github.com/repos/me/app/releases/latest":
			return fakeResponse(http.StatusOK, `{"tag_name":"v0.1.1","assets":[{"name":"update-windows-amd64.json","browser_download_url":"`+apiURL+`"}]}`), nil
		case apiURL:
			return fakeResponse(http.StatusOK, validManifest), nil
		default:
			t.Fatalf("unexpected request %s", r.URL)
			return nil, io.ErrUnexpectedEOF
		}
	})}
	src := &skateUpdateSource{client: client, repo: "me/app", target: "windows-amd64"}
	body, err := src.Manifest(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	got, _ := io.ReadAll(body)
	if string(got) != validManifest {
		t.Fatalf("manifest = %q", got)
	}
	if len(requested) != 3 {
		t.Fatalf("requests = %v", requested)
	}
}

func TestUpdateSourceRejectsInvalidManifestAndFallsBack(t *testing.T) {
	const validManifest = `{"version":"0.1.1","url":"https://github.com/me/app/app.tar.gz","signature":"sig"}`
	const apiURL = "https://github.com/me/app/releases/download/v0.1.1/update-windows-amd64.json"
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case "https://github.com/me/app/releases/latest/download/update-windows-amd64.json":
			return fakeResponse(http.StatusOK, "<html>mirror error</html>"), nil
		case "https://api.github.com/repos/me/app/releases/latest":
			return fakeResponse(http.StatusOK, `{"tag_name":"v0.1.1"}`), nil
		case apiURL:
			return fakeResponse(http.StatusOK, validManifest), nil
		default:
			t.Fatalf("unexpected request %s", r.URL)
			return nil, io.ErrUnexpectedEOF
		}
	})}
	src := &skateUpdateSource{client: client, repo: "me/app", target: "windows-amd64"}
	body, err := src.Manifest(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	got, _ := io.ReadAll(body)
	if string(got) != validManifest {
		t.Fatalf("manifest = %q", got)
	}
}

func TestUpdateSourceReportsBothFailures(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return fakeResponse(http.StatusNotFound, "nope"), nil
	})}
	src := &skateUpdateSource{client: client, repo: "me/app", target: "windows-amd64"}
	_, err := src.Manifest(context.Background(), false)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "获取更新清单失败") || !strings.Contains(err.Error(), "GitHub API 回退也失败") {
		t.Fatalf("error = %v", err)
	}
}

func TestIsLoopbackProxyPort(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		port int
		want bool
	}{
		{"http://127.0.0.1:7890", 7890, true},
		{"http://localhost:7890", 7890, true},
		{"http://[::1]:7890", 7890, true},
		{"http://127.0.0.1:7897", 7890, false},
		{"http://10.0.0.2:7890", 7890, false},
		{"socks5://127.0.0.1:1080", 7890, false},
	} {
		u, _ := url.Parse(tc.raw)
		if got := isLoopbackProxyPort(u, tc.port); got != tc.want {
			t.Errorf("isLoopbackProxyPort(%q, %d) = %v, want %v", tc.raw, tc.port, got, tc.want)
		}
	}
}

func TestUpdateHTTPClientUseProxyRequiresRunningProxy(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	svc := NewUpdateService(core)
	if err := core.setSetting(settingUpdateUseProxy, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.updateHTTPClient(); err == nil || !strings.Contains(err.Error(), "代理未运行") {
		t.Fatalf("update client with proxy enabled while stopped = %v", err)
	}
	if err := core.setSetting(settingUpdateUseProxy, "0"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.updateHTTPClient(); err != nil {
		t.Fatalf("update client with proxy disabled: %v", err)
	}
}
