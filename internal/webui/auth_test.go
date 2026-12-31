package webui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func findSession(cookies []*http.Cookie) *http.Cookie {
	for _, c := range cookies {
		if c.Name == sessionCookie && c.Value != "" && c.MaxAge >= 0 {
			return c
		}
	}
	return nil
}

func authStatus(t *testing.T, h http.Handler, cookie *http.Cookie) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
	setCookie(req, cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %d", rec.Code)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAuthFirstRunSetupAndPersistence(t *testing.T) {
	core := testCore(t)
	dir := t.TempDir()
	h, err := New(core, Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}

	st := authStatus(t, h, nil)
	if st["configured"] != false || st["authenticated"] != false {
		t.Fatalf("status before setup = %#v", st)
	}

	// RPC is locked until a password exists and the user signs in.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/rpc", strings.NewReader(`{"method":"AppService.Info","args":[]}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated rpc status = %d", rec.Code)
	}

	// Too-short passwords are rejected.
	rec, _ = authRequest(t, h, "/api/auth/setup", `{"password":"123"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("short password status = %d", rec.Code)
	}

	rec, cookies := authRequest(t, h, "/api/auth/setup", `{"password":"skate-test-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup status = %d body = %s", rec.Code, rec.Body.String())
	}
	cookie := findSession(cookies)
	if cookie == nil {
		t.Fatal("setup did not issue session cookie")
	}
	if st := authStatus(t, h, cookie); st["configured"] != true || st["authenticated"] != true {
		t.Fatalf("status after setup = %#v", st)
	}

	// Setup cannot run a second time.
	rec, _ = authRequest(t, h, "/api/auth/setup", `{"password":"another-pass"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("second setup status = %d", rec.Code)
	}

	// A fresh handler on the same data dir keeps the password and requires
	// signing in again (sessions are in memory).
	h2, err := New(core, Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if st := authStatus(t, h2, cookie); st["configured"] != true || st["authenticated"] != false {
		t.Fatalf("status after restart = %#v", st)
	}
	rec, _ = authRequest(t, h2, "/api/auth/login", `{"password":"wrong-password"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d", rec.Code)
	}
	rec, cookies = authRequest(t, h2, "/api/auth/login", `{"password":"skate-test-1"}`)
	if rec.Code != http.StatusOK || findSession(cookies) == nil {
		t.Fatalf("login status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestAuthLogoutAndChangePassword(t *testing.T) {
	core := testCore(t)
	h, err := New(core, Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	rec, cookies := authRequest(t, h, "/api/auth/setup", `{"password":"skate-test-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	cookie := findSession(cookies)

	// Wrong current password is refused.
	rec, _ = authRequest(t, h, "/api/auth/password", `{"currentPassword":"nope-nope","newPassword":"skate-test-2"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong current password status = %d", rec.Code)
	}

	// Changing the password replaces the session.
	req := httptest.NewRequest(http.MethodPost, "/api/auth/password", strings.NewReader(`{"currentPassword":"skate-test-1","newPassword":"skate-test-2"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("change password status = %d body = %s", rec.Code, rec.Body.String())
	}
	newCookie := findSession(rec.Result().Cookies())
	if newCookie == nil || newCookie.Value == cookie.Value {
		t.Fatal("change password did not issue a fresh session")
	}
	if authStatus(t, h, cookie)["authenticated"] != false {
		t.Fatal("old session survived password change")
	}
	if authStatus(t, h, newCookie)["authenticated"] != true {
		t.Fatal("new session is not authenticated")
	}

	// Logout clears the session.
	req = httptest.NewRequest(http.MethodPost, "/api/auth/logout", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(newCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout status = %d", rec.Code)
	}
	if authStatus(t, h, newCookie)["authenticated"] != false {
		t.Fatal("session still valid after logout")
	}
}

func TestAuthResetPassword(t *testing.T) {
	core := testCore(t)
	dir := t.TempDir()
	h, err := New(core, Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := authRequest(t, h, "/api/auth/setup", `{"password":"skate-test-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	if err := ResetPassword(dir); err != nil {
		t.Fatal(err)
	}
	// Idempotent when nothing is stored.
	if err := ResetPassword(dir); err != nil {
		t.Fatal(err)
	}
	h2, err := New(core, Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if st := authStatus(t, h2, nil); st["configured"] != false || st["authenticated"] != false {
		t.Fatalf("status after reset = %#v", st)
	}
}

func TestAuthLoginThrottle(t *testing.T) {
	core := testCore(t)
	h, err := New(core, Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if rec, _ := authRequest(t, h, "/api/auth/setup", `{"password":"skate-test-1"}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	for i := 0; i < maxLoginFailures; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"wrong-password"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "10.0.0.9:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d", i, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"skate-test-1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "10.0.0.9:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("throttled status = %d body = %s", rec.Code, rec.Body.String())
	}
	// Another address is unaffected.
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"skate-test-1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "10.0.0.10:1234"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("other address status = %d", rec.Code)
	}
}

func TestAuthRejectsCrossOrigin(t *testing.T) {
	core := testCore(t)
	h, err := New(core, Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/setup", strings.NewReader(`{"password":"skate-test-1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin setup status = %d", rec.Code)
	}
}

func TestRequestClientIP(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
	req.RemoteAddr = "192.168.31.199:54321"
	if got := requestClientIP(req); got != "192.168.31.199" {
		t.Fatalf("client IP = %q", got)
	}
	req.Header.Set("X-Forwarded-For", "10.0.0.8, 127.0.0.1")
	if got := requestClientIP(req); got != "10.0.0.8" {
		t.Fatalf("forwarded client IP = %q", got)
	}
}
