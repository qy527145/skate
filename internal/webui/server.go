// Package webui serves the skate frontend and its Go services over HTTP so the
// app can run headless on Linux, a router or in a container.
package webui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"

	"skate/internal/app"
)

const maxRPCBody = 64 << 20

// Config configures the web handler.
type Config struct {
	// Password is deprecated and ignored: the web console no longer uses HTTP
	// Basic auth (home LAN deployment). Kept so existing call sites compile.
	Password string
	// Assets overrides the embedded frontend (useful for local development
	// with --assets-dir).
	Assets fs.FS
	// DataDir holds web-auth.json (the hashed admin password). When empty the
	// password only lives in memory for the lifetime of the handler.
	DataDir string
}

type server struct {
	registry *Registry
	assets   fs.FS
	core     *app.Core
	auth     *authService
}

// New builds the HTTP handler for the web host.
func New(core *app.Core, cfg Config) (http.Handler, error) {
	reg, err := NewRegistry(core)
	if err != nil {
		return nil, err
	}
	assets := cfg.Assets
	if assets == nil {
		assets = EmbeddedAssets()
	}
	auth, err := newAuthService(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	s := &server{registry: reg, assets: assets, core: core, auth: auth}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("/api/auth/setup", s.handleAuthSetup)
	mux.HandleFunc("/api/auth/login", s.handleAuthLogin)
	mux.HandleFunc("/api/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("/api/auth/password", s.handleAuthPassword)
	mux.HandleFunc("/api/rpc", s.handleRPC)
	mux.HandleFunc("/api/rpc/stream", s.handleStream)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/", s.handleStatic)
	return mux, nil
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func requireJSONContentType(w http.ResponseWriter, r *http.Request) bool {
	ct := r.Header.Get("Content-Type")
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil || mt != "application/json" {
		http.Error(w, "Content-Type 必须是 application/json", http.StatusUnsupportedMediaType)
		return false
	}
	return true
}

type rpcRequest struct {
	Method string            `json:"method"`
	Args   []json.RawMessage `json:"args"`
}

type rpcResponse struct {
	Result any    `json:"result"`
	Error  string `json:"error,omitempty"`
	Code   string `json:"code,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeRPCRequest(w http.ResponseWriter, r *http.Request) (rpcRequest, bool) {
	var req rpcRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxRPCBody)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, rpcResponse{Error: "请求体过大"})
			return req, false
		}
		writeJSON(w, http.StatusBadRequest, rpcResponse{Error: "请求格式错误：" + err.Error()})
		return req, false
	}
	if req.Method == "" {
		writeJSON(w, http.StatusBadRequest, rpcResponse{Error: "缺少 method"})
		return req, false
	}
	return req, true
}

func (s *server) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "跨域请求被拒绝", http.StatusForbidden)
		return
	}
	if !requireJSONContentType(w, r) {
		return
	}
	if !s.requireAuth(w, r) {
		return
	}
	req, ok := decodeRPCRequest(w, r)
	if !ok {
		return
	}
	res, err := s.registry.Call(r.Context(), req.Method, req.Args, nil)
	if err != nil {
		writeJSON(w, http.StatusOK, rpcResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rpcResponse{Result: res})
}

// streamWriter serializes NDJSON lines written from user-space goroutines
// (for example parallel probe workers) to the HTTP response.
type streamWriter struct {
	mu     sync.Mutex
	w      http.ResponseWriter
	rc     *http.ResponseController
	closed bool
}

func (sw *streamWriter) value(channel int, v any) error {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	if sw.closed {
		return errors.New("stream closed")
	}
	line, err := json.Marshal(struct {
		Type    string `json:"type"`
		Channel int    `json:"channel"`
		Value   any    `json:"value"`
	}{Type: "value", Channel: channel, Value: v})
	if err != nil {
		return err
	}
	if _, err := sw.w.Write(append(line, '\n')); err != nil {
		return err
	}
	return sw.rc.Flush()
}

func (sw *streamWriter) finish(res any, callErr error) {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	if sw.closed {
		return
	}
	sw.closed = true
	var line []byte
	if callErr != nil {
		line, _ = json.Marshal(struct {
			Type  string `json:"type"`
			Error string `json:"error"`
		}{Type: "error", Error: callErr.Error()})
	} else {
		line, _ = json.Marshal(struct {
			Type   string `json:"type"`
			Result any    `json:"result"`
		}{Type: "result", Result: res})
	}
	_, _ = sw.w.Write(append(line, '\n'))
	_ = sw.rc.Flush()
}

func (s *server) handleStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "跨域请求被拒绝", http.StatusForbidden)
		return
	}
	if !requireJSONContentType(w, r) {
		return
	}
	if !s.requireAuth(w, r) {
		return
	}
	req, ok := decodeRPCRequest(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	sw := &streamWriter{w: w, rc: http.NewResponseController(w)}
	// Make sure the headers reach the client before a long-running method
	// starts producing values.
	_ = sw.rc.Flush()
	res, err := s.registry.Call(r.Context(), req.Method, req.Args, sw.value)
	sw.finish(res, err)
}

func (s *server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	clean := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" || strings.HasSuffix(r.URL.Path, "/") {
		rel = "index.html"
	}
	data, err := fs.ReadFile(s.assets, rel)
	if err != nil {
		// SPA fallback for client-side routes.
		data, err = fs.ReadFile(s.assets, "index.html")
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>skate</title><p>前端资源尚未构建。请运行 <code>bun run web:build</code> 重新构建服务端。</p>`)
			return
		}
		rel = "index.html"
	}
	ct := mime.TypeByExtension(path.Ext(rel))
	if ct == "" {
		switch strings.ToLower(path.Ext(rel)) {
		case ".js", ".mjs":
			ct = "text/javascript; charset=utf-8"
		case ".svg":
			ct = "image/svg+xml"
		case ".ico":
			ct = "image/x-icon"
		case ".png":
			ct = "image/png"
		default:
			ct = "application/octet-stream"
		}
	}
	if strings.HasPrefix(strings.ToLower(ct), "text/") && !strings.Contains(strings.ToLower(ct), "charset") {
		ct += "; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	if rel == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}
