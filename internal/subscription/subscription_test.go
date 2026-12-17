package subscription

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseUserInfo(t *testing.T) {
	info := ParseUserInfo("upload=1024; download=2048.5; total=10737418240; expire=1893456000")
	if info.Upload != 1024 || info.Download != 2048 || info.Total != 10737418240 || info.Expire != 1893456000 {
		t.Fatalf("info = %+v", info)
	}
	if info.Used() != 3072 {
		t.Fatalf("used = %d", info.Used())
	}
	if got := ParseUserInfo(""); got != (Info{}) {
		t.Fatalf("empty header = %+v", got)
	}
	if got := ParseUserInfo("upload=oops; total=100"); got.Upload != 0 || got.Total != 100 {
		t.Fatalf("malformed field = %+v", got)
	}
}

func TestDetectAndParseFormats(t *testing.T) {
	clash := "proxies:\n  - name: A\n    type: trojan\n    server: a.example.com\n    port: 443\n    password: pw\n"
	res, format, err := DetectAndParse([]byte(clash))
	if err != nil || format != "clash" || len(res.Nodes) != 1 {
		t.Fatalf("clash: format=%q nodes=%d err=%v", format, len(res.Nodes), err)
	}

	sb := `{"outbounds":[{"type":"vless","tag":"B","server":"b.example.com","server_port":443,"uuid":"11111111-2222-3333-4444-555555555555"}]}`
	res, format, err = DetectAndParse([]byte(sb))
	if err != nil || format != "singbox" || len(res.Nodes) != 1 {
		t.Fatalf("singbox: format=%q nodes=%d err=%v", format, len(res.Nodes), err)
	}

	links := "trojan://pw@c.example.com:443#C\nvless://11111111-2222-3333-4444-555555555555@d.example.com:443?security=tls#D\n"
	res, format, err = DetectAndParse([]byte(links))
	if err != nil || format != "links" || len(res.Nodes) != 2 {
		t.Fatalf("links: format=%q nodes=%d err=%v", format, len(res.Nodes), err)
	}

	b64 := base64.StdEncoding.EncodeToString([]byte(links))
	res, format, err = DetectAndParse([]byte(b64))
	if err != nil || format != "links" || len(res.Nodes) != 2 {
		t.Fatalf("base64: format=%q nodes=%d err=%v", format, len(res.Nodes), err)
	}

	if _, _, err := DetectAndParse([]byte("")); err == nil {
		t.Fatal("expected empty error")
	}
	if _, _, err := DetectAndParse([]byte("just some text")); err == nil {
		t.Fatal("expected unknown format error")
	}
}

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "test-ua" {
			t.Errorf("ua = %q", r.Header.Get("User-Agent"))
		}
		w.Header().Set("subscription-userinfo", "upload=1; download=2; total=3; expire=4")
		w.Write([]byte("trojan://pw@a.example.com:443#A"))
	}))
	defer srv.Close()
	res, err := Fetch(context.Background(), srv.URL, FetchOptions{UserAgent: "test-ua", Timeout: 0})
	if err != nil {
		t.Fatal(err)
	}
	if res.Info.Total != 3 || !strings.Contains(string(res.Body), "trojan://") {
		t.Fatalf("res = %+v", res)
	}
}

func TestFetchErrors(t *testing.T) {
	if _, err := Fetch(context.Background(), "ftp://x", FetchOptions{}); err == nil {
		t.Fatal("expected scheme error")
	}
	if _, err := Fetch(context.Background(), "not a url", FetchOptions{}); err == nil {
		t.Fatal("expected url error")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusForbidden)
	}))
	defer srv.Close()
	if _, err := Fetch(context.Background(), srv.URL, FetchOptions{}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected 403 error, got %v", err)
	}
}
