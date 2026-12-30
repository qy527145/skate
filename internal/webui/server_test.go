package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"skate/internal/app"
)

func testCore(t *testing.T) *app.Core {
	t.Helper()
	core := app.NewCore(t.TempDir())
	core.SetMode("server")
	if err := core.Open(); err != nil {
		t.Fatalf("open core: %v", err)
	}
	t.Cleanup(core.Close)
	return core
}

func authRequest(t *testing.T, h http.Handler, path, body string) (*httptest.ResponseRecorder, []*http.Cookie) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, rec.Result().Cookies()
}

// newAuthedHandler builds a handler backed by a temp data dir and completes
// the first-run password setup, returning the resulting session cookie.
func newAuthedHandler(t *testing.T, core *app.Core) (http.Handler, *http.Cookie) {
	t.Helper()
	h, err := New(core, Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	rec, cookies := authRequest(t, h, "/api/auth/setup", `{"password":"skate-test-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup status = %d, body = %s", rec.Code, rec.Body.String())
	}
	for _, c := range cookies {
		if c.Name == sessionCookie {
			return h, c
		}
	}
	t.Fatal("setup did not set session cookie")
	return nil, nil
}

func setCookie(req *http.Request, cookie *http.Cookie) {
	if cookie != nil {
		req.AddCookie(cookie)
	}
}

func rpcCall(t *testing.T, h http.Handler, cookie *http.Cookie, method string, args ...any) rpcResponse {
	t.Helper()
	rawArgs := make([]json.RawMessage, len(args))
	for i, a := range args {
		b, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		rawArgs[i] = b
	}
	body, _ := json.Marshal(rpcRequest{Method: method, Args: rawArgs})
	req := httptest.NewRequest(http.MethodPost, "/api/rpc", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	setCookie(req, cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status = %d, body = %s", method, rec.Code, rec.Body.String())
	}
	var out rpcResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: decode: %v (%s)", method, err, rec.Body.String())
	}
	return out
}

func TestRPCInfoAndSettings(t *testing.T) {
	core := testCore(t)
	h, cookie := newAuthedHandler(t, core)

	out := rpcCall(t, h, cookie, "AppService.Info")
	if out.Error != "" {
		t.Fatalf("Info error: %s", out.Error)
	}
	info, ok := out.Result.(map[string]any)
	if !ok || info["mode"] != "server" {
		t.Fatalf("Info = %#v", out.Result)
	}

	if out := rpcCall(t, h, cookie, "SettingsService.Set", "language", "en"); out.Error != "" {
		t.Fatalf("Set error: %s", out.Error)
	}
	out = rpcCall(t, h, cookie, "SettingsService.All")
	all, ok := out.Result.(map[string]any)
	if !ok || all["language"] != "en" {
		t.Fatalf("All = %#v", out.Result)
	}

	out = rpcCall(t, h, cookie, "DataService.Export", false)
	if out.Error != "" {
		t.Fatalf("Export error: %s", out.Error)
	}
	if _, ok := out.Result.(string); !ok {
		t.Fatalf("Export = %#v", out.Result)
	}
}

func TestRPCUnknownMethod(t *testing.T) {
	core := testCore(t)
	h, cookie := newAuthedHandler(t, core)
	out := rpcCall(t, h, cookie, "NoSuchService.Method")
	if out.Error == "" {
		t.Fatal("expected error for unknown method")
	}
}

type fakeStreamService struct{}

func (fakeStreamService) Count(ctx context.Context, n int, emit func(int) error) error {
	for i := 0; i < n; i++ {
		if err := emit(i); err != nil {
			return err
		}
	}
	return nil
}

func TestRegistryStream(t *testing.T) {
	reg := &Registry{methods: map[string]*method{}}
	if err := reg.register("FakeService", fakeStreamService{}); err != nil {
		t.Fatal(err)
	}
	var values []int
	res, err := reg.Call(context.Background(), "FakeService.Count", []json.RawMessage{json.RawMessage("3"), json.RawMessage("null")}, func(channel int, v any) error {
		if channel != 0 {
			t.Fatalf("channel = %d", channel)
		}
		values = append(values, v.(int))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if res != nil {
		t.Fatalf("result = %#v", res)
	}
	if len(values) != 3 || values[0] != 0 || values[2] != 2 {
		t.Fatalf("values = %v", values)
	}
}

func TestStreamHTTP(t *testing.T) {
	core := testCore(t)
	h, cookie := newAuthedHandler(t, core)
	body := `{"method":"ProbeService.TestTCPing","args":[[],null]}`
	req := httptest.NewRequest(http.MethodPost, "/api/rpc/stream", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	setCookie(req, cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	if len(lines) == 0 {
		t.Fatal("empty stream response")
	}
	var last map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatalf("decode %q: %v", lines[len(lines)-1], err)
	}
	if last["type"] != "error" || last["error"] != "没有可测试的节点" {
		t.Fatalf("last line = %v", last)
	}
}

func TestOriginAndContentType(t *testing.T) {
	core := testCore(t)
	h, cookie := newAuthedHandler(t, core)

	req := httptest.NewRequest(http.MethodPost, "/api/rpc", strings.NewReader(`{"method":"AppService.Info","args":[]}`))
	req.Header.Set("Content-Type", "application/json")
	setCookie(req, cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("plain rpc status = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/rpc", strings.NewReader(`{"method":"AppService.Info","args":[]}`))
	req.Header.Set("Content-Type", "text/plain")
	setCookie(req, cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("content-type status = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/rpc", strings.NewReader(`{"method":"AppService.Info","args":[]}`))
	req.Header.Set("Content-Type", "application/json")
	setCookie(req, cookie)
	req.Header.Set("Origin", "http://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("origin status = %d", rec.Code)
	}
}

func TestStreamErrorPropagation(t *testing.T) {
	reg := &Registry{methods: map[string]*method{}}
	if err := reg.register("FailService", failService{}); err != nil {
		t.Fatal(err)
	}
	_, err := reg.Call(context.Background(), "FailService.Do", nil, nil)
	if err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
}

type failService struct{}

func (failService) Do() error { return errors.New("boom") }
