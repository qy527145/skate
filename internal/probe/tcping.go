// Package probe runs latency, connectivity and throughput tests against nodes.
package probe

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"
)

// Result is the outcome of one connectivity test.
type Result struct {
	DelayMs int64  `json:"delayMs"`
	Error   string `json:"error,omitempty"`
}

// TCPing opens a TCP connection to addr (host:port) and measures how long
// the handshake takes. It returns an error result instead of an error so a
// batch can report per-node outcomes.
func TCPing(ctx context.Context, host string, port int, timeout time.Duration) Result {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	start := time.Now()
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, fmt.Sprint(port)))
	if err != nil {
		return Result{Error: friendlyDialError(err, ctx)}
	}
	conn.Close()
	return Result{DelayMs: time.Since(start).Milliseconds()}
}

func friendlyDialError(err error, ctx context.Context) string {
	if ctx.Err() != nil {
		return "已取消"
	}
	if ne, ok := err.(net.Error); ok && ne.Timeout() {
		return "连接超时"
	}
	return "连接失败：" + err.Error()
}

// Target is one host/port to test.
type Target struct {
	Key  string
	Host string
	Port int
}

// TCPingAll tests all targets with at most concurrency workers. Results are
// keyed by Target.Key.
func TCPingAll(ctx context.Context, targets []Target, concurrency int, timeout time.Duration) map[string]Result {
	if concurrency <= 0 {
		concurrency = 16
	}
	results := make(map[string]Result, len(targets))
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan Target)
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range jobs {
				r := TCPing(ctx, t.Host, t.Port, timeout)
				mu.Lock()
				results[t.Key] = r
				mu.Unlock()
			}
		}()
	}
	for _, t := range targets {
		select {
		case <-ctx.Done():
			mu.Lock()
			results[t.Key] = Result{Error: "已取消"}
			mu.Unlock()
		case jobs <- t:
		}
	}
	close(jobs)
	wg.Wait()
	return results
}
