package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRedactLog(t *testing.T) {
	cases := []struct {
		in   string
		want []string // must be hidden
	}{
		{"fetch https://example.com/sub?token=abc123&x=1 failed", []string{"abc123"}},
		{"connect socks5://user:pass@1.2.3.4:1080", []string{"user", "pass@"}},
		{"password=hunter2", []string{"hunter2"}},
		{"Authorization: Bearer eyJabc.def.ghi", []string{"eyJabc"}},
		{"uuid: 11111111-2222-3333-4444-555555555555", []string{"11111111-2222"}},
		{"2026/01/01 level=info msg=\"rule domain matched\"", nil},
	}
	for _, tc := range cases {
		out := RedactLog(tc.in)
		for _, secret := range tc.want {
			if strings.Contains(out, secret) {
				t.Errorf("RedactLog(%q) = %q still contains %q", tc.in, out, secret)
			}
		}
		if tc.want == nil && out != tc.in {
			t.Errorf("RedactLog(%q) changed ordinary line to %q", tc.in, out)
		}
	}
}

func TestLogStoreRingFileAndExport(t *testing.T) {
	dir := t.TempDir()
	l := newLogStore(dir)
	defer l.close()
	for i := 0; i < 3; i++ {
		l.append("info", "kernel", "line "+string(rune('a'+i)))
	}
	l.append("info", "kernel", "url https://example.com/sub?token=supersecret")
	got := l.list(2)
	if len(got) != 2 || !strings.Contains(got[1].Message, "***") {
		t.Fatalf("list = %+v", got)
	}
	text := l.exportText()
	if !strings.Contains(text, "line a") || strings.Contains(text, "supersecret") {
		t.Fatalf("export = %q", text)
	}
	path := filepath.Join(dir, "logs", "skate.log")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("log mode = %o", fi.Mode().Perm())
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "supersecret") {
		t.Fatalf("file contains secret: %s", raw)
	}

	id, ch, unsub := l.subscribe()
	defer unsub()
	_ = id
	l.append("warn", "app", "hello")
	select {
	case line := <-ch:
		if line.Message != "hello" || line.Level != "warn" {
			t.Fatalf("sub line = %+v", line)
		}
	case <-time.After(time.Second):
		t.Fatal("no log line delivered")
	}

	l.clear()
	if len(l.list(0)) != 0 {
		t.Fatalf("entries after clear = %+v", l.list(0))
	}
}

func TestRuntimeServiceLogsAndConnectionsWhenStopped(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	rt := NewRuntimeService(core)
	if _, err := rt.Connections(); err == nil {
		t.Fatal("connections should fail when stopped")
	}
	if err := rt.CloseAllConnections(); err == nil {
		t.Fatal("close connections should fail when stopped")
	}
	if _, err := rt.Reload(); err != nil {
		t.Fatalf("reload when stopped: %v", err)
	}
	logs := rt.Logs(10)
	if len(logs) == 0 {
		t.Fatal("expected startup log entry")
	}
	if _, err := rt.ExportLogs(); err != nil {
		t.Fatal(err)
	}
	rt.ClearLogs()
	if len(rt.Logs(10)) != 0 {
		t.Fatal("logs not cleared")
	}
}
