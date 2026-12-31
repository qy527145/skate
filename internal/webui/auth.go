package webui

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"skate/internal/app"
)

const (
	authFileName     = "web-auth.json"
	sessionCookie    = "skate_session"
	sessionTTL       = 7 * 24 * time.Hour
	minPasswordRunes = 6
	maxPasswordRunes = 128

	// Login throttling: after maxLoginFailures failures within loginFailWindow
	// from one address, further attempts are rejected for loginLockDuration.
	maxLoginFailures  = 5
	loginFailWindow   = 5 * time.Minute
	loginLockDuration = 30 * time.Second

	argonTime    = 1
	argonMemory  = 64 * 1024
	argonThreads = 4
	argonKeyLen  = 32
	argonSaltLen = 16
)

// authRecord is the on-disk representation of the web console password.
type authRecord struct {
	Version   int    `json:"version"`
	Algorithm string `json:"algorithm"`
	Time      uint32 `json:"time"`
	Memory    uint32 `json:"memory"`
	Threads   uint8  `json:"threads"`
	Salt      string `json:"salt"`
	Hash      string `json:"hash"`
	UpdatedAt int64  `json:"updatedAt"`
}

// authStore reads and writes the password hash in <data-dir>/web-auth.json.
// When dir is empty the record lives only in memory (used by tests).
type authStore struct {
	path string
	mu   sync.Mutex
	rec  *authRecord
}

func newAuthStore(dir string) (*authStore, error) {
	s := &authStore{}
	if dir != "" {
		s.path = filepath.Join(dir, authFileName)
		data, err := os.ReadFile(s.path)
		switch {
		case err == nil:
			var rec authRecord
			if err := json.Unmarshal(data, &rec); err != nil {
				return nil, fmt.Errorf("解析 %s 失败：%w", authFileName, err)
			}
			if rec.Salt == "" || rec.Hash == "" || rec.Memory == 0 || rec.Time == 0 || rec.Threads == 0 {
				return nil, fmt.Errorf("%s 内容不完整", authFileName)
			}
			s.rec = &rec
		case errors.Is(err, os.ErrNotExist):
			// Not configured yet.
		default:
			return nil, fmt.Errorf("读取 %s 失败：%w", authFileName, err)
		}
	}
	return s, nil
}

// ResetPassword removes the stored web console password so the next visit
// asks the user to set a new one.
func ResetPassword(dataDir string) error {
	err := os.Remove(filepath.Join(dataDir, authFileName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *authStore) configured() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rec != nil
}

func (s *authStore) setPassword(password string) error {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return fmt.Errorf("生成随机盐失败：%w", err)
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	rec := &authRecord{
		Version:   1,
		Algorithm: "argon2id",
		Time:      argonTime,
		Memory:    argonMemory,
		Threads:   argonThreads,
		Salt:      base64.RawStdEncoding.EncodeToString(salt),
		Hash:      base64.RawStdEncoding.EncodeToString(hash),
		UpdatedAt: time.Now().Unix(),
	}
	if s.path != "" {
		data, err := json.MarshalIndent(rec, "", "  ")
		if err != nil {
			return err
		}
		if err := writeFileAtomic(s.path, append(data, '\n'), 0o600); err != nil {
			return fmt.Errorf("保存管理密码失败：%w", err)
		}
	}
	s.mu.Lock()
	s.rec = rec
	s.mu.Unlock()
	return nil
}

func (s *authStore) verify(password string) bool {
	s.mu.Lock()
	rec := s.rec
	s.mu.Unlock()
	if rec == nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(rec.Salt)
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(rec.Hash)
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, rec.Time, rec.Memory, rec.Threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// writeFileAtomic writes data to a temporary file in the same directory and
// renames it into place so a crash never leaves a truncated credential file.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".web-auth-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

type loginFailure struct {
	count  int
	first  time.Time
	locked time.Time
}

// authService owns password state, sessions and login throttling. Sessions
// live in memory: restarting the server logs everyone out.
type authService struct {
	store *authStore

	mu       sync.Mutex
	sessions map[string]time.Time
	failures map[string]*loginFailure
}

func newAuthService(dataDir string) (*authService, error) {
	st, err := newAuthStore(dataDir)
	if err != nil {
		return nil, err
	}
	return &authService{
		store:    st,
		sessions: map[string]time.Time{},
		failures: map[string]*loginFailure{},
	}, nil
}

func validatePassword(password string) error {
	n := utf8.RuneCountInString(password)
	if n == 0 {
		return errors.New("请输入管理密码")
	}
	if n < minPasswordRunes {
		return fmt.Errorf("管理密码至少需要 %d 位", minPasswordRunes)
	}
	if n > maxPasswordRunes {
		return fmt.Errorf("管理密码不能超过 %d 位", maxPasswordRunes)
	}
	return nil
}

func (a *authService) newSession(w http.ResponseWriter, r *http.Request) error {
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return fmt.Errorf("生成登录会话失败：%w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(tokenBytes)
	expires := time.Now().Add(sessionTTL)
	a.mu.Lock()
	a.pruneSessionsLocked(time.Now())
	a.sessions[token] = expires
	a.mu.Unlock()

	cookie := &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	}
	http.SetCookie(w, cookie)
	return nil
}

func (a *authService) pruneSessionsLocked(now time.Time) {
	for token, exp := range a.sessions {
		if now.After(exp) {
			delete(a.sessions, token)
		}
	}
}

func (a *authService) authenticated(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return false
	}
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.sessions[cookie.Value]
	if !ok {
		return false
	}
	if now.After(exp) {
		delete(a.sessions, cookie.Value)
		return false
	}
	return true
}

func (a *authService) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil && cookie.Value != "" {
		a.mu.Lock()
		delete(a.sessions, cookie.Value)
		a.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
}

func (a *authService) dropAllSessions() {
	a.mu.Lock()
	a.sessions = map[string]time.Time{}
	a.mu.Unlock()
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// lockedRemaining reports how long the address must wait before trying again.
func (a *authService) lockedRemaining(ip string) time.Duration {
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.failures[ip]
	if f == nil {
		return 0
	}
	if now.Before(f.locked) {
		return f.locked.Sub(now)
	}
	if now.Sub(f.first) > loginFailWindow {
		delete(a.failures, ip)
	}
	return 0
}

func (a *authService) recordFailure(ip string) {
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.failures[ip]
	if f == nil || now.Sub(f.first) > loginFailWindow {
		f = &loginFailure{first: now}
		a.failures[ip] = f
	}
	f.count++
	if f.count >= maxLoginFailures {
		f.locked = now.Add(loginLockDuration)
		f.count = 0
		f.first = now
	}
}

func (a *authService) clearFailures(ip string) {
	a.mu.Lock()
	delete(a.failures, ip)
	a.mu.Unlock()
}

type credRequest struct {
	Password        string `json:"password"`
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (s *server) authStatusBody(r *http.Request) map[string]any {
	return map[string]any{
		"configured":    s.auth.store.configured(),
		"authenticated": s.auth.authenticated(r),
		"language":      s.language(),
		"clientIp":      requestClientIP(r),
	}
}

// requestClientIP returns the IP address of the client that made r, preferring
// the first X-Forwarded-For entry when a local reverse proxy sets it.
func requestClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		first = strings.TrimSpace(first)
		if net.ParseIP(first) != nil {
			return first
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

// language reads the interface language without requiring authentication so
// the login page can honor it. Any read failure falls back to Chinese.
func (s *server) language() string {
	if s.core == nil {
		return "zh"
	}
	all, err := app.NewSettingsService(s.core).All()
	if err != nil {
		return "zh"
	}
	if all["language"] == "en" {
		return "en"
	}
	return "zh"
}

func decodeCredRequest(w http.ResponseWriter, r *http.Request) (credRequest, bool) {
	var req credRequest
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, rpcResponse{Error: "请求格式错误"})
		return req, false
	}
	return req, true
}

func (s *server) authPreflight(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return false
	}
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, rpcResponse{Error: "跨域请求被拒绝"})
		return false
	}
	if !requireJSONContentType(w, r) {
		return false
	}
	return true
}

func (s *server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.authStatusBody(r))
}

func (s *server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if !s.authPreflight(w, r) {
		return
	}
	req, ok := decodeCredRequest(w, r)
	if !ok {
		return
	}
	if s.auth.store.configured() {
		writeJSON(w, http.StatusConflict, rpcResponse{Error: "管理密码已设置，请直接登录"})
		return
	}
	if err := validatePassword(req.Password); err != nil {
		writeJSON(w, http.StatusBadRequest, rpcResponse{Error: err.Error()})
		return
	}
	if err := s.auth.store.setPassword(req.Password); err != nil {
		writeJSON(w, http.StatusInternalServerError, rpcResponse{Error: err.Error()})
		return
	}
	if err := s.auth.newSession(w, r); err != nil {
		writeJSON(w, http.StatusInternalServerError, rpcResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if !s.authPreflight(w, r) {
		return
	}
	req, ok := decodeCredRequest(w, r)
	if !ok {
		return
	}
	if !s.auth.store.configured() {
		writeJSON(w, http.StatusConflict, rpcResponse{Error: "尚未设置管理密码，请先完成初始化"})
		return
	}
	ip := clientIP(r)
	if wait := s.auth.lockedRemaining(ip); wait > 0 {
		secs := int(wait.Seconds()) + 1
		writeJSON(w, http.StatusTooManyRequests, rpcResponse{Error: fmt.Sprintf("尝试次数过多，请 %d 秒后再试", secs)})
		return
	}
	if !s.auth.store.verify(req.Password) {
		s.auth.recordFailure(ip)
		// Argon2 already costs tens of milliseconds; a fixed small extra
		// delay keeps online guessing slow without stalling the UI noticeably.
		time.Sleep(200 * time.Millisecond)
		writeJSON(w, http.StatusUnauthorized, rpcResponse{Error: "管理密码错误"})
		return
	}
	s.auth.clearFailures(ip)
	if err := s.auth.newSession(w, r); err != nil {
		writeJSON(w, http.StatusInternalServerError, rpcResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if !s.authPreflight(w, r) {
		return
	}
	s.auth.logout(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleAuthPassword(w http.ResponseWriter, r *http.Request) {
	if !s.authPreflight(w, r) {
		return
	}
	if !s.auth.authenticated(r) {
		writeJSON(w, http.StatusUnauthorized, rpcResponse{Error: "需要登录"})
		return
	}
	req, ok := decodeCredRequest(w, r)
	if !ok {
		return
	}
	if !s.auth.store.verify(req.CurrentPassword) {
		writeJSON(w, http.StatusUnauthorized, rpcResponse{Error: "当前密码不正确"})
		return
	}
	if err := validatePassword(req.NewPassword); err != nil {
		writeJSON(w, http.StatusBadRequest, rpcResponse{Error: err.Error()})
		return
	}
	if req.NewPassword == req.CurrentPassword {
		writeJSON(w, http.StatusBadRequest, rpcResponse{Error: "新密码不能与当前密码相同"})
		return
	}
	if err := s.auth.store.setPassword(req.NewPassword); err != nil {
		writeJSON(w, http.StatusInternalServerError, rpcResponse{Error: err.Error()})
		return
	}
	// Changing the password invalidates every existing session.
	s.auth.dropAllSessions()
	if err := s.auth.newSession(w, r); err != nil {
		writeJSON(w, http.StatusInternalServerError, rpcResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// requireAuth guards RPC endpoints; unauthenticated callers get 401 so the
// frontend can switch back to the login screen.
func (s *server) requireAuth(w http.ResponseWriter, r *http.Request) bool {
	if s.auth.authenticated(r) {
		return true
	}
	writeJSON(w, http.StatusUnauthorized, rpcResponse{Error: "需要登录", Code: "unauthorized"})
	return false
}
