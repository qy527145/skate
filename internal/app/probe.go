package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"skate/internal/core/mihomo"
	"skate/internal/node"
	"skate/internal/probe"
)

// TestProgress is one event of a batch node test. The final result for a
// node carries the stored value and error; Done/Total track the batch.
type TestProgress struct {
	Kind     string  `json:"kind"` // tcping | delay | speed
	Done     int     `json:"done"`
	Total    int     `json:"total"`
	NodeID   string  `json:"nodeId,omitempty"`
	Value    float64 `json:"value"`
	Error    string  `json:"error,omitempty"`
	TestedAt int64   `json:"testedAt,omitempty"`
	// Started marks a start-of-node notice (no result yet); it is only sent
	// for serial tests so the UI can show which node is being tested.
	Started bool `json:"started,omitempty"`
}

// ProbeService runs node tests (TCPing, real delay, speed) with progress
// streaming and cancellation.
type ProbeService struct{ core *Core }

// NewProbeService binds a ProbeService to core.
func NewProbeService(core *Core) *ProbeService { return &ProbeService{core: core} }

func sendProgress(ch *mygo.Channel[TestProgress], p TestProgress) {
	if ch == nil {
		return
	}
	_ = ch.Send(p)
}

func (s *ProbeService) saveTest(tr NodeTest) {
	_ = NewNodesService(s.core).saveTest(tr)
}

// TestTCPing tests TCP reachability of the given nodes (or all enabled
// nodes when ids is empty) and streams a progress event per finished node.
// Cancelling the call (or closing the channel) stops remaining tests without
// overwriting saved results.
func (s *ProbeService) TestTCPing(ctx context.Context, ids []string, ch *mygo.Channel[TestProgress]) error {
	nodes, err := NewNodesService(s.core).selectNodes(ids)
	if err != nil {
		return err
	}
	if len(nodes) == 0 {
		return errors.New("没有可测试的节点")
	}
	byID := make(map[string]node.Node, len(nodes))
	testIDs := make([]string, 0, len(nodes))
	for _, n := range nodes {
		byID[n.ID] = n
		testIDs = append(testIDs, n.ID)
	}
	total := len(nodes)
	var mu sync.Mutex
	done := 0
	probe.RunPool(ctx, testIDs, 16, func(ctx context.Context, id string) probe.Outcome {
		n := byID[id]
		r := probe.TCPing(ctx, n.Server, n.Port, 5*time.Second)
		if ctx.Err() != nil {
			return probe.Outcome{ID: id}
		}
		return probe.Outcome{ID: id, Value: float64(r.DelayMs), Error: r.Error}
	}, func(o probe.Outcome) {
		if ctx.Err() != nil {
			return
		}
		tr := NodeTest{NodeID: o.ID, Kind: "tcping", Value: o.Value, Error: o.Error, TestedAt: time.Now().Unix()}
		s.saveTest(tr)
		mu.Lock()
		done++
		d := done
		mu.Unlock()
		sendProgress(ch, TestProgress{Kind: "tcping", Done: d, Total: total, NodeID: o.ID, Value: o.Value, Error: o.Error, TestedAt: tr.TestedAt})
	})
	return nil
}

// TestDelay measures real HTTP latency through the proxy kernel for each
// node. It reuses the running kernel when the proxy is on, and otherwise
// starts a temporary probe-only kernel that is stopped afterwards.
func (s *ProbeService) TestDelay(ctx context.Context, ids []string, ch *mygo.Channel[TestProgress]) error {
	nodes, err := NewNodesService(s.core).selectNodes(ids)
	if err != nil {
		return err
	}
	if len(nodes) == 0 {
		return errors.New("没有可测试的节点")
	}
	rtm := s.core.rtm
	rtm.opMu.Lock()
	defer rtm.opMu.Unlock()
	if ctx.Err() != nil {
		return nil
	}

	plan, probeStarted, err := rtm.planForTestLocked(nodes)
	if err != nil {
		return err
	}
	if probeStarted {
		defer rtm.stopProbeLocked()
	}
	rt := rtm.runtimePtr()
	if rt == nil {
		return errors.New("内核未就绪")
	}
	testURL := rtm.testURL()
	const concurrency = 8
	const timeout = 5 * time.Second

	testIDs := make([]string, 0, len(nodes))
	for _, n := range nodes {
		testIDs = append(testIDs, n.ID)
	}
	total := len(nodes)
	var mu sync.Mutex
	done := 0
	probe.RunPool(ctx, testIDs, concurrency, func(ctx context.Context, id string) probe.Outcome {
		name, ok := plan.KernelNames[id]
		if !ok {
			return probe.Outcome{ID: id, Error: "节点未启用，请重新开启代理后再测"}
		}
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		ms, err := rt.Delay(callCtx, name, testURL, timeout)
		if err != nil {
			if ctx.Err() != nil {
				return probe.Outcome{ID: id}
			}
			return probe.Outcome{ID: id, Error: delayErrorMessage(err, callCtx)}
		}
		return probe.Outcome{ID: id, Value: float64(ms)}
	}, func(o probe.Outcome) {
		if ctx.Err() != nil {
			return
		}
		tr := NodeTest{NodeID: o.ID, Kind: "delay", Value: o.Value, Error: o.Error, TestedAt: time.Now().Unix()}
		s.saveTest(tr)
		mu.Lock()
		done++
		d := done
		mu.Unlock()
		sendProgress(ch, TestProgress{Kind: "delay", Done: d, Total: total, NodeID: o.ID, Value: o.Value, Error: o.Error, TestedAt: tr.TestedAt})
	})
	return nil
}

func delayErrorMessage(err error, ctx context.Context) string {
	if ctx.Err() != nil {
		return "超时"
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "504"), strings.Contains(lower, "timeout"), strings.Contains(lower, "deadline"):
		return "超时"
	case strings.Contains(lower, "503"):
		return "不可用"
	}
	if len(msg) > 120 {
		msg = msg[:120]
	}
	return "测试失败：" + msg
}

// TestSpeed measures download throughput for each node, one at a time,
// through the probe listener bound to the hidden probe group. It streams a
// progress event per finished node and cancels cleanly.
func (s *ProbeService) TestSpeed(ctx context.Context, ids []string, ch *mygo.Channel[TestProgress]) error {
	nodes, err := NewNodesService(s.core).selectNodes(ids)
	if err != nil {
		return err
	}
	if len(nodes) == 0 {
		return errors.New("没有可测试的节点")
	}
	rtm := s.core.rtm
	rtm.opMu.Lock()
	defer rtm.opMu.Unlock()
	if ctx.Err() != nil {
		return nil
	}

	plan, probeStarted, err := rtm.planForTestLocked(nodes)
	if err != nil {
		return err
	}
	if probeStarted {
		defer rtm.stopProbeLocked()
	}
	rt := rtm.runtimePtr()
	if rt == nil {
		return errors.New("内核未就绪")
	}
	speedURL := rtm.speedURL()
	proxyURL := "http://127.0.0.1:" + strconv.Itoa(plan.ProbePort)
	total := len(nodes)

	for i, n := range nodes {
		if ctx.Err() != nil {
			return nil
		}
		sendProgress(ch, TestProgress{Kind: "speed", Done: i, Total: total, NodeID: n.ID, Started: true})
		var res probe.SpeedResult
		name, ok := plan.KernelNames[n.ID]
		if !ok {
			res.Error = "节点未启用，请重新开启代理后再测"
		} else if err := rt.Select(ctx, mihomo.ProbeGroupName, name); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			res.Error = "切换探针节点失败：" + err.Error()
		} else {
			res = probe.Speed(ctx, probe.SpeedOptions{
				ProxyURL:    proxyURL,
				URL:         speedURL,
				MaxDuration: 10 * time.Second,
				MaxBytes:    25 << 20,
			})
		}
		if ctx.Err() != nil {
			// Cancelled mid-test: do not overwrite the previous result.
			return nil
		}
		tr := NodeTest{NodeID: n.ID, Kind: "speed", Value: res.Mbps, Error: res.Error, TestedAt: time.Now().Unix()}
		s.saveTest(tr)
		sendProgress(ch, TestProgress{Kind: "speed", Done: i + 1, Total: total, NodeID: n.ID, Value: res.Mbps, Error: res.Error, TestedAt: tr.TestedAt})
	}
	return nil
}
