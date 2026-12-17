package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunPoolConcurrencyAndCancel(t *testing.T) {
	ids := make([]string, 20)
	for i := range ids {
		ids[i] = string(rune('a' + i))
	}
	var active, peak atomic.Int32
	out := RunPool(context.Background(), ids, 4, func(ctx context.Context, id string) Outcome {
		cur := active.Add(1)
		for {
			p := peak.Load()
			if cur <= p || peak.CompareAndSwap(p, cur) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		active.Add(-1)
		return Outcome{ID: id, Value: 1}
	}, nil)
	if len(out) != 20 {
		t.Fatalf("results = %d", len(out))
	}
	if peak.Load() > 4 {
		t.Fatalf("peak concurrency = %d", peak.Load())
	}

	ctx, cancel := context.WithCancel(context.Background())
	var count atomic.Int32
	out = RunPool(ctx, ids, 2, func(ctx context.Context, id string) Outcome {
		if count.Add(1) == 2 {
			cancel()
		}
		<-ctx.Done()
		return Outcome{ID: id, Error: "已取消"}
	}, nil)
	if len(out) >= 20 {
		t.Fatalf("cancel should stop remaining work, got %d results", len(out))
	}
}

// fakeDownloadProxy is a plain HTTP proxy that serves size bytes for any
// request, optionally slowly, so Speed can be tested without a real node.
func fakeDownloadProxy(t *testing.T, size int, slow bool) *httptest.Server {
	t.Helper()
	chunk := make([]byte, size)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		const step = 16 * 1024
		for off := 0; off < len(chunk); off += step {
			end := off + step
			if end > len(chunk) {
				end = len(chunk)
			}
			if _, err := w.Write(chunk[off:end]); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			if slow {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(20 * time.Millisecond):
				}
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSpeedDownloadsThroughProxy(t *testing.T) {
	srv := fakeDownloadProxy(t, 512*1024, false)
	res := Speed(context.Background(), SpeedOptions{
		ProxyURL:    srv.URL,
		URL:         "http://speed.test/10mb",
		MaxDuration: 5 * time.Second,
		MaxBytes:    10 << 20,
	})
	if res.Error != "" {
		t.Fatalf("speed error: %s", res.Error)
	}
	if res.Bytes != 512*1024 {
		t.Fatalf("bytes = %d, want %d", res.Bytes, 512*1024)
	}
	if res.Mbps <= 0 || res.DurationMs < 0 {
		t.Fatalf("speed = %+v", res)
	}
}

func TestSpeedStopsAtByteLimit(t *testing.T) {
	srv := fakeDownloadProxy(t, 2<<20, false)
	res := Speed(context.Background(), SpeedOptions{
		ProxyURL:    srv.URL,
		URL:         "http://speed.test/big",
		MaxDuration: 5 * time.Second,
		MaxBytes:    128 * 1024,
	})
	if res.Error != "" {
		t.Fatalf("speed error: %s", res.Error)
	}
	if res.Bytes > 128*1024 || res.Bytes < 64*1024 {
		t.Fatalf("bytes = %d, want capped near 128 KiB", res.Bytes)
	}
}

func TestSpeedCancelAndErrors(t *testing.T) {
	srv := fakeDownloadProxy(t, 2<<20, true)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(60 * time.Millisecond)
		cancel()
	}()
	res := Speed(ctx, SpeedOptions{
		ProxyURL:    srv.URL,
		URL:         "http://speed.test/big",
		MaxDuration: 5 * time.Second,
		MaxBytes:    10 << 20,
	})
	if res.Error != "已取消" {
		t.Fatalf("cancel result = %+v", res)
	}

	if res := Speed(context.Background(), SpeedOptions{URL: "http://x.test/"}); res.Error == "" {
		t.Fatal("expected error without proxy")
	}
	if res := Speed(context.Background(), SpeedOptions{ProxyURL: "http://127.0.0.1:1", URL: "http://x.test/"}); res.Error == "" {
		t.Fatal("expected error for dead proxy")
	}

	// A target that returns 500 is reported.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer bad.Close()
	u, _ := url.Parse(bad.URL)
	_ = u
	res = Speed(context.Background(), SpeedOptions{ProxyURL: bad.URL, URL: "http://speed.test/x"})
	if !strings.Contains(res.Error, "500") {
		t.Fatalf("status error = %+v", res)
	}
}
