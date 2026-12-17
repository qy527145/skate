package probe

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// Outcome is the result of testing one node.
type Outcome struct {
	ID    string
	Value float64
	Error string
}

// RunPool runs fn for each id with at most concurrency workers. It stops
// handing out work once ctx is canceled. onResult, when non-nil, is called
// for every completed item from the worker goroutine that finished it.
func RunPool(ctx context.Context, ids []string, concurrency int, fn func(ctx context.Context, id string) Outcome, onResult func(Outcome)) []Outcome {
	if concurrency <= 0 {
		concurrency = 8
	}
	jobs := make(chan string)
	var mu sync.Mutex
	results := make([]Outcome, 0, len(ids))
	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				if ctx.Err() != nil {
					continue
				}
				res := fn(ctx, id)
				mu.Lock()
				results = append(results, res)
				mu.Unlock()
				if onResult != nil {
					onResult(res)
				}
			}
		}()
	}
feed:
	for _, id := range ids {
		select {
		case <-ctx.Done():
			break feed
		case jobs <- id:
		}
	}
	close(jobs)
	wg.Wait()
	return results
}

// SpeedOptions configures a throughput test.
type SpeedOptions struct {
	// ProxyURL is the local proxy endpoint, e.g. http://127.0.0.1:7891.
	ProxyURL string
	// URL is the file to download through the proxy.
	URL string
	// MaxDuration stops the download when reached; partial bytes still count.
	MaxDuration time.Duration
	// MaxBytes stops the download when reached; partial bytes still count.
	MaxBytes int64
}

// SpeedResult is the outcome of one throughput test.
type SpeedResult struct {
	Bytes      int64   `json:"bytes"`
	DurationMs int64   `json:"durationMs"`
	Mbps       float64 `json:"mbps"`
	Error      string  `json:"error,omitempty"`
}

const defaultSpeedDuration = 10 * time.Second
const defaultMaxSpeedBytes = 25 << 20

// Speed downloads URL through the local proxy and measures throughput.
// Reaching the byte or time limit is a normal end, not an error. Cancelling
// ctx reports "已取消".
func Speed(ctx context.Context, opts SpeedOptions) SpeedResult {
	if opts.URL == "" {
		return SpeedResult{Error: "未配置测速地址"}
	}
	if opts.ProxyURL == "" {
		return SpeedResult{Error: "探针端口不可用"}
	}
	if opts.MaxDuration <= 0 {
		opts.MaxDuration = defaultSpeedDuration
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = defaultMaxSpeedBytes
	}
	proxyURL, err := url.Parse(opts.ProxyURL)
	if err != nil {
		return SpeedResult{Error: "代理地址无效：" + err.Error()}
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyURL(proxyURL),
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     false,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}

	runCtx, cancel := context.WithTimeout(ctx, opts.MaxDuration)
	defer cancel()
	req, err := http.NewRequestWithContext(runCtx, http.MethodGet, opts.URL, nil)
	if err != nil {
		return SpeedResult{Error: "测速地址无效：" + err.Error()}
	}
	req.Header.Set("User-Agent", "skate/speedtest")
	req.Header.Set("Accept-Encoding", "identity")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return SpeedResult{Error: friendlySpeedError(err, ctx, runCtx)}
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return SpeedResult{Error: fmt.Sprintf("测速地址返回 %s", resp.Status)}
	}

	buf := make([]byte, 32*1024)
	var total int64
	var readErr error
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			total += int64(n)
			if total >= opts.MaxBytes {
				total = opts.MaxBytes
				break
			}
		}
		if err != nil {
			if err != io.EOF {
				readErr = err
			}
			break
		}
	}
	elapsed := time.Since(start)
	res := SpeedResult{
		Bytes:      total,
		DurationMs: elapsed.Milliseconds(),
	}
	if elapsed > 0 {
		res.Mbps = float64(total) * 8 / elapsed.Seconds() / 1e6
	}
	if ctx.Err() != nil {
		res.Error = "已取消"
		res.Mbps = 0
		return res
	}
	if total == 0 {
		if readErr != nil {
			res.Error = friendlySpeedError(readErr, ctx, runCtx)
		} else {
			res.Error = "未下载到数据"
		}
		return res
	}
	// A read error after some bytes (e.g. the time limit closed the body)
	// still yields a useful partial measurement.
	return res
}

func friendlySpeedError(err error, parent, run context.Context) string {
	if parent.Err() != nil {
		return "已取消"
	}
	if run.Err() != nil {
		return "下载超时"
	}
	if ne, ok := err.(interface{ Timeout() bool }); ok && ne.Timeout() {
		return "下载超时"
	}
	msg := err.Error()
	if len(msg) > 160 {
		msg = msg[:160]
	}
	return "下载失败：" + msg
}
