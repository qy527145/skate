package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"skate/internal/core/mihomo"
)

const (
	maxLogEntries  = 600
	maxLogFileSize = 2 << 20
)

// LogLine is one entry of the in-memory kernel/application log.
type LogLine struct {
	Seq     int64  `json:"seq"`
	Time    int64  `json:"time"`
	Level   string `json:"level"`
	Source  string `json:"source"` // kernel | app
	Message string `json:"message"`
}

var (
	reURLUserInfo  = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)([^/\s:@]+)(?::([^/\s@]*))?@`)
	reQuerySecret  = regexp.MustCompile(`(?i)([?&](?:token|access_token|key|api_key|apikey|secret|password|passwd|pass|auth|uuid|sub)=)([^&\s"'<>]+)`)
	reAssignSecret = regexp.MustCompile(`(?i)\b(password|passwd|secret|token|authorization|uuid|private[_-]?key|psk|obfs-password)(\s*[:=]\s*)("[^"]*"|'[^']*'|\S+)`)
	reBearer       = regexp.MustCompile(`(?i)\b(bearer\s+)([A-Za-z0-9._~+/=-]+)`)
)

// RedactLog masks credentials that may appear in kernel or application logs:
// URL userinfo, query secrets, bearer tokens and key=value credentials.
func RedactLog(s string) string {
	s = reURLUserInfo.ReplaceAllString(s, "${1}***@")
	s = reQuerySecret.ReplaceAllString(s, "${1}***")
	s = reBearer.ReplaceAllString(s, "${1}***")
	s = reAssignSecret.ReplaceAllString(s, "${1}${2}***")
	return s
}

type logStore struct {
	mu      sync.Mutex
	dir     string
	path    string
	file    *os.File
	seq     int64
	entries []LogLine
	subs    map[int]chan LogLine
	nextSub int
	cancel  context.CancelFunc
	gen     uint64
}

func newLogStore(dataDir string) *logStore {
	l := &logStore{subs: map[int]chan LogLine{}}
	if dataDir != "" {
		l.dir = filepath.Join(dataDir, "logs")
		l.path = filepath.Join(l.dir, "skate.log")
	}
	return l
}

func (l *logStore) openFileLocked() {
	if l.file != nil || l.path == "" {
		return
	}
	if err := os.MkdirAll(l.dir, 0o700); err != nil {
		return
	}
	if fi, err := os.Stat(l.path); err == nil && fi.Size() > maxLogFileSize {
		old := l.path + ".1"
		_ = os.Remove(old)
		_ = os.Rename(l.path, old)
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_ = f.Chmod(0o600)
	l.file = f
}

func (l *logStore) append(level, source, msg string) {
	msg = RedactLog(strings.TrimSpace(strings.ReplaceAll(msg, "\n", " ")))
	if msg == "" {
		return
	}
	if level == "" {
		level = "info"
	}
	now := time.Now()
	line := LogLine{Time: now.UnixMilli(), Level: strings.ToLower(level), Source: source, Message: msg}

	l.mu.Lock()
	l.seq++
	line.Seq = l.seq
	l.entries = append(l.entries, line)
	if len(l.entries) > maxLogEntries {
		l.entries = append([]LogLine(nil), l.entries[len(l.entries)-maxLogEntries:]...)
	}
	l.openFileLocked()
	if l.file != nil {
		_, _ = fmt.Fprintf(l.file, "%s [%s] %s\n", now.Format("2006-01-02 15:04:05"), line.Level, line.Message)
	}
	subs := make([]chan LogLine, 0, len(l.subs))
	for _, ch := range l.subs {
		subs = append(subs, ch)
	}
	l.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- line:
		default:
		}
	}
}

func (l *logStore) app(level, format string, args ...any) {
	if l == nil {
		return
	}
	l.append(level, "app", fmt.Sprintf(format, args...))
}

func (l *logStore) list(limit int) []LogLine {
	if l == nil {
		return []LogLine{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if limit <= 0 || limit > len(l.entries) {
		limit = len(l.entries)
	}
	out := make([]LogLine, limit)
	copy(out, l.entries[len(l.entries)-limit:])
	return out
}

func (l *logStore) clear() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
	if l.path != "" {
		if l.file != nil {
			_ = l.file.Close()
			l.file = nil
		}
		_ = os.Truncate(l.path, 0)
	}
}

func (l *logStore) exportText() string {
	lines := l.list(0)
	var b strings.Builder
	for _, e := range lines {
		fmt.Fprintf(&b, "%s [%s] %s\n", time.UnixMilli(e.Time).Format("2006-01-02 15:04:05"), e.Level, e.Message)
	}
	return b.String()
}

func (l *logStore) subscribe() (int, chan LogLine, func()) {
	l.mu.Lock()
	id := l.nextSub
	l.nextSub++
	ch := make(chan LogLine, 64)
	l.subs[id] = ch
	l.mu.Unlock()
	return id, ch, func() {
		l.mu.Lock()
		delete(l.subs, id)
		l.mu.Unlock()
	}
}

// attach starts streaming kernel logs into the store, replacing any
// previous stream.
func (l *logStore) attach(rt kernelRuntime, level string) {
	if l == nil || rt == nil {
		return
	}
	l.detach()
	if level == "" {
		level = "info"
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.mu.Lock()
	l.cancel = cancel
	l.gen++
	gen := l.gen
	l.mu.Unlock()

	go func() {
		stream, err := rt.Logs(ctx, level)
		if err != nil {
			return
		}
		for e := range stream {
			l.mu.Lock()
			live := l.gen == gen
			l.mu.Unlock()
			if !live {
				return
			}
			l.append(e.Type, "kernel", e.Payload)
		}
	}()
}

func (l *logStore) detach() {
	if l == nil {
		return
	}
	l.mu.Lock()
	cancel := l.cancel
	l.cancel = nil
	l.gen++
	l.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// close releases the log file.
func (l *logStore) close() {
	if l == nil {
		return
	}
	l.detach()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

// Logs returns the most recent log lines (default limit 200).
func (s *RuntimeService) Logs(limit int) []LogLine {
	logs := s.core.logs
	if logs == nil {
		return []LogLine{}
	}
	if limit <= 0 {
		limit = 200
	}
	return logs.list(limit)
}

// ClearLogs clears the in-memory log and truncates the log file.
func (s *RuntimeService) ClearLogs() {
	if s.core.logs != nil {
		s.core.logs.clear()
	}
}

// ExportLogs returns the redacted recent log as plain text.
func (s *RuntimeService) ExportLogs() (string, error) {
	if s.core.logs == nil {
		return "", nil
	}
	return s.core.logs.exportText(), nil
}

// WatchLogs streams new log lines until the call is canceled.
func (s *RuntimeService) WatchLogs(ctx context.Context, emit func(LogLine) error) error {
	logs := s.core.logs
	if logs == nil || emit == nil {
		return nil
	}
	_, sub, unsubscribe := logs.subscribe()
	defer unsubscribe()
	for {
		select {
		case <-ctx.Done():
			return nil
		case line := <-sub:
			if err := emit(line); err != nil {
				return nil
			}
		}
	}
}

// Connections returns a snapshot of active kernel connections.
func (s *RuntimeService) Connections() (mihomo.ConnectionsSnapshot, error) {
	r := s.core.rtm
	r.mu.Lock()
	running := r.running
	rt := r.rt
	r.mu.Unlock()
	if !running || rt == nil {
		return mihomo.ConnectionsSnapshot{}, fmt.Errorf("代理未运行")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap, err := rt.Connections(ctx)
	if err != nil {
		return snap, err
	}
	if len(snap.Connections) > 0 {
		devices := s.core.deviceTable()
		used := map[string]mihomo.DeviceInfo{}
		for _, conn := range snap.Connections {
			ip := normalizeIP(conn.SourceIP)
			if ip == "" {
				continue
			}
			if info, ok := devices[ip]; ok && (info.Name != "" || info.MAC != "") {
				used[ip] = info
			}
		}
		if len(used) > 0 {
			snap.Devices = used
		}
	}
	return snap, nil
}

// CloseAllConnections closes every active kernel connection.
func (s *RuntimeService) CloseAllConnections() error {
	r := s.core.rtm
	r.mu.Lock()
	running := r.running
	rt := r.rt
	r.mu.Unlock()
	if !running || rt == nil {
		return fmt.Errorf("代理未运行")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return rt.CloseAllConnections(ctx)
}

// Reload recompiles the active strategy with current settings and hot
// reloads the kernel when the proxy is running.
func (s *RuntimeService) Reload() (RuntimeStatus, error) {
	return s.core.rtm.reloadCurrent()
}
