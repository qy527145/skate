package app

import (
	"skate/internal/compiler"
	"skate/internal/strategy"

	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// fakeNodeProxy is a minimal HTTP CONNECT proxy that answers tunneled
// requests itself, tagging responses with its label.
func fakeNodeProxy(t *testing.T, label string) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serveFakeNodeConn(c, label)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func serveFakeNodeConn(c net.Conn, label string) {
	defer c.Close()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	if req.Method != http.MethodConnect {
		io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
	inner, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	if inner.Method == http.MethodHead {
		io.WriteString(c, "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n")
		return
	}
	body := "via " + label
	if strings.HasPrefix(inner.URL.Path, "/big") {
		body = strings.Repeat(label, 16*1024)
	}
	fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
}

func requestThroughProxy(proxyPort int, target string) (string, error) {
	pu, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", proxyPort))
	client := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(pu), DisableKeepAlives: true},
		Timeout:   5 * time.Second,
	}
	resp, err := client.Get(target)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return string(b), fmt.Errorf("status %s", resp.Status)
	}
	return string(b), nil
}

// newRuntimeTestCore sets up a core with two fake HTTP nodes.
func newRuntimeTestCore(t *testing.T) (*Core, *NodesService) {
	t.Helper()
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(core.Close)
	ns := NewNodesService(core)
	portA := fakeNodeProxy(t, "A")
	portB := fakeNodeProxy(t, "B")
	links := fmt.Sprintf("http://127.0.0.1:%d#节点 A\nhttp://127.0.0.1:%d#节点 B\n", portA, portB)
	if _, err := ns.ImportLinks(links); err != nil {
		t.Fatalf("import: %v", err)
	}
	if err := core.setSetting(settingMixedPort, fmt.Sprint(freePortForTest(t))); err != nil {
		t.Fatal(err)
	}
	// Existing runtime tests exercise the mihomo kernel; the default kernel
	// is covered separately.
	if err := core.setSetting(settingKernel, compiler.KernelMihomo); err != nil {
		t.Fatal(err)
	}
	if err := core.setSetting(settingSpeedURL, "http://speed.test/big"); err != nil {
		t.Fatal(err)
	}
	if err := core.setSetting(settingDelayURL, "http://test.local/204"); err != nil {
		t.Fatal(err)
	}
	return core, ns
}

func TestRuntimeStartSelectStrategyStop(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	rt := NewRuntimeService(core)

	st := rt.Status()
	if st.Running || st.Phase != "stopped" || st.Strategy != strategy.BuiltinRuleID {
		t.Fatalf("initial status = %+v", st)
	}
	if !st.SystemProxySupported {
		t.Log("system proxy not supported on this platform")
	}

	st, err := rt.Start(strategy.BuiltinGlobalID, false)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if !st.Running || st.Phase != "running" || st.MixedPort == 0 || st.ProbePort == 0 {
		t.Fatalf("started status = %+v", st)
	}
	if st.KernelVersion == "" {
		t.Fatalf("missing kernel version")
	}
	if len(st.Groups) != 1 || st.Groups[0].Name != "全部节点" || len(st.Groups[0].All) != 2 {
		t.Fatalf("groups = %+v", st.Groups)
	}
	mixedPort := st.MixedPort
	group := st.Groups[0]
	if body, err := requestThroughProxy(mixedPort, "http://target.invalid/"); err != nil || body != "via A" {
		t.Fatalf("through mixed port = %q, %v", body, err)
	}

	// Select the second node in the group.
	var second string
	for _, n := range group.All {
		if n != group.Now {
			second = n
		}
	}
	if err := rt.SelectGroup(group.Name, second); err != nil {
		t.Fatalf("select: %v", err)
	}
	if body, err := requestThroughProxy(mixedPort, "http://target.invalid/"); err != nil || !strings.HasPrefix(body, "via ") {
		t.Fatalf("after select = %q, %v", body, err)
	}
	st = rt.Status()
	if st.Groups[0].Now != second {
		t.Fatalf("group now = %q, want %q", st.Groups[0].Now, second)
	}
	// Which label is selected depends on node ordering; check it matches.
	want := "via B"
	if second == group.All[0] {
		want = "via A"
	}
	if body, _ := requestThroughProxy(mixedPort, "http://target.invalid/"); body != want {
		t.Fatalf("selected node response = %q, want %q", body, want)
	}

	// Starting again while running is refused.
	if _, err := rt.Start(strategy.BuiltinGlobalID, false); err == nil {
		t.Fatal("expected error starting twice")
	}

	// Switching strategy hot reloads without changing the mixed port.
	st, err = rt.SetStrategy(strategy.BuiltinRuleID)
	if err != nil {
		t.Fatalf("set strategy: %v", err)
	}
	if st.Strategy != strategy.BuiltinRuleID || st.MixedPort != mixedPort {
		t.Fatalf("after strategy switch = %+v", st)
	}
	if len(st.Groups) != 1 || st.Groups[0].ID != strategy.BuiltinAllGroupID {
		t.Fatalf("rule groups = %+v", st.Groups)
	}
	if body, err := requestThroughProxy(mixedPort, "http://target.invalid/"); err != nil || !strings.HasPrefix(body, "via ") {
		t.Fatalf("through rule strategy = %q, %v", body, err)
	}
	st, err = rt.SetStrategy(strategy.BuiltinDirectID)
	if err != nil {
		t.Fatalf("set direct: %v", err)
	}
	if len(st.Groups) != 0 {
		t.Fatalf("direct groups = %+v", st.Groups)
	}
	if _, err := rt.SetStrategy("bogus"); err == nil {
		t.Fatal("expected error for unknown strategy")
	}
	if st = rt.Status(); st.Strategy != strategy.BuiltinDirectID {
		t.Fatalf("strategy should stay direct after failed switch: %+v", st)
	}

	proxies, err := rt.Proxies()
	if err != nil {
		t.Fatalf("proxies: %v", err)
	}
	if len(proxies) == 0 {
		t.Fatal("expected proxies")
	}

	st, err = rt.Stop()
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if st.Running || st.Phase != "stopped" {
		t.Fatalf("stopped status = %+v", st)
	}
	// The mixed port must be closed after stop.
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", mixedPort), 200*time.Millisecond)
	if err == nil {
		c.Close()
		t.Fatal("mixed port still open after stop")
	}
	// Strategy preference survives a restart.
	st, err = rt.Start("", false)
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	if st.Strategy != strategy.BuiltinDirectID {
		t.Fatalf("restarted strategy = %q, want builtin:direct", st.Strategy)
	}
	if _, err := rt.Stop(); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeStartRequiresEnabledNodes(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	rt := NewRuntimeService(core)
	if _, err := rt.Start(strategy.BuiltinRuleID, false); err == nil {
		t.Fatal("expected error without nodes")
	}
	if st := rt.Status(); st.Running || st.LastError == "" {
		t.Fatalf("status after failed start = %+v", st)
	}
}

func TestDelayAndSpeedWhileRunning(t *testing.T) {
	core, ns := newRuntimeTestCore(t)
	rt := NewRuntimeService(core)
	if _, err := rt.Start(strategy.BuiltinGlobalID, false); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer rt.Stop()

	ps := NewProbeService(core)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := ps.TestDelay(ctx, nil, nil); err != nil {
		t.Fatalf("delay: %v", err)
	}
	tests, err := ns.ListTests()
	if err != nil {
		t.Fatal(err)
	}
	for id, kinds := range tests {
		d, ok := kinds["delay"]
		if !ok || d.Error != "" || d.Value <= 0 {
			t.Fatalf("node %s delay = %+v (ok=%v)", id, d, ok)
		}
	}
	if len(tests) != 2 {
		t.Fatalf("delay results = %d, want 2", len(tests))
	}

	if err := ps.TestSpeed(ctx, nil, nil); err != nil {
		t.Fatalf("speed: %v", err)
	}
	tests, _ = ns.ListTests()
	for id, kinds := range tests {
		s, ok := kinds["speed"]
		if !ok || s.Error != "" || s.Value <= 0 {
			t.Fatalf("node %s speed = %+v (ok=%v)", id, s, ok)
		}
	}
}

func TestDelayAndSpeedWithProbeRuntimeWhenStopped(t *testing.T) {
	core, ns := newRuntimeTestCore(t)
	rt := NewRuntimeService(core)
	ps := NewProbeService(core)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := ps.TestDelay(ctx, nil, nil); err != nil {
		t.Fatalf("delay: %v", err)
	}
	if st := rt.Status(); st.Running || st.Phase != "stopped" {
		t.Fatalf("probe kernel should be stopped after delay test: %+v", st)
	}
	tests, _ := ns.ListTests()
	for id, kinds := range tests {
		d := kinds["delay"]
		if d.Error != "" || d.Value <= 0 {
			t.Fatalf("node %s delay = %+v", id, d)
		}
	}

	if err := ps.TestSpeed(ctx, nil, nil); err != nil {
		t.Fatalf("speed: %v", err)
	}
	if st := rt.Status(); st.Running || st.Phase != "stopped" {
		t.Fatalf("probe kernel should be stopped after speed test: %+v", st)
	}
	tests, _ = ns.ListTests()
	for id, kinds := range tests {
		s := kinds["speed"]
		if s.Error != "" || s.Value <= 0 {
			t.Fatalf("node %s speed = %+v", id, s)
		}
	}
}

func TestProbeTestsRespectDisabledNodesWhileRunning(t *testing.T) {
	core, ns := newRuntimeTestCore(t)
	rt := NewRuntimeService(core)
	all, _ := ns.ListNodes()
	// Disable the second node, start, then explicitly test both.
	if err := ns.SetNodeEnabled(all[1].ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Start(strategy.BuiltinGlobalID, false); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer rt.Stop()
	ps := NewProbeService(core)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := ps.TestDelay(ctx, []string{all[0].ID, all[1].ID}, nil); err != nil {
		t.Fatalf("delay: %v", err)
	}
	tests, _ := ns.ListTests()
	if d := tests[all[1].ID]["delay"]; !strings.Contains(d.Error, "未启用") {
		t.Fatalf("disabled node result = %+v", d)
	}
	if d := tests[all[0].ID]["delay"]; d.Error != "" || d.Value <= 0 {
		t.Fatalf("enabled node result = %+v", d)
	}
}

func TestWatchTraffic(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	rt := NewRuntimeService(core)
	// Not running: the call returns immediately.
	if err := rt.WatchTraffic(context.Background(), nil); err != nil {
		t.Fatalf("watch while stopped: %v", err)
	}
	if _, err := rt.Start(strategy.BuiltinGlobalID, false); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer rt.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	streamDone := make(chan error, 1)
	go func() {
		streamDone <- rt.WatchTraffic(ctx, nil)
	}()
	// Generate some traffic through the proxy.
	if _, err := requestThroughProxy(rt.Status().MixedPort, "http://target.invalid/"); err != nil {
		t.Fatalf("request: %v", err)
	}
	select {
	case err := <-streamDone:
		if err != nil && ctx.Err() == nil {
			t.Fatalf("watch returned: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("watch traffic did not return after cancel")
	}
}

func TestCanceledProbeLeavesResultsUntouched(t *testing.T) {
	core, ns := newRuntimeTestCore(t)
	ps := NewProbeService(core)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ps.TestDelay(ctx, nil, nil); err != nil {
		t.Fatalf("canceled delay: %v", err)
	}
	if err := ps.TestSpeed(ctx, nil, nil); err != nil {
		t.Fatalf("canceled speed: %v", err)
	}
	tests, _ := ns.ListTests()
	if len(tests) != 0 {
		t.Fatalf("canceled tests should not store results: %+v", tests)
	}
	if st := NewRuntimeService(core).Status(); st.Running || st.Phase != "stopped" {
		t.Fatalf("kernel should stay stopped: %+v", st)
	}
}

func TestRuntimeSetAllowLanAndMixedPort(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	rt := NewRuntimeService(core)
	st, err := rt.Start(strategy.BuiltinGlobalID, false)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if st.AllowLan {
		t.Fatalf("allowLan should default to false: %+v", st)
	}
	port := st.MixedPort
	if body, err := requestThroughProxy(port, "http://target.invalid/"); err != nil || !strings.HasPrefix(body, "via ") {
		t.Fatalf("before allow-lan = %q, %v", body, err)
	}

	st, err = rt.SetAllowLan(true)
	if err != nil {
		t.Fatalf("set allow lan: %v", err)
	}
	if !st.Running || !st.AllowLan {
		t.Fatalf("allow-lan status = %+v", st)
	}
	core.rtm.mu.Lock()
	plan := core.rtm.plan
	core.rtm.mu.Unlock()
	if plan == nil || !plan.AllowLan {
		t.Fatalf("plan = %+v", plan)
	}
	if body, err := requestThroughProxy(port, "http://target.invalid/"); err != nil || !strings.HasPrefix(body, "via ") {
		t.Fatalf("after allow-lan = %q, %v", body, err)
	}
	st, err = rt.SetAllowLan(false)
	if err != nil || st.AllowLan {
		t.Fatalf("disable allow-lan: status=%+v err=%v", st, err)
	}

	newPort := freePortForTest(t)
	if newPort == port {
		t.Fatalf("free port equals current port %d", port)
	}
	st, err = rt.SetMixedPort(newPort)
	if err != nil {
		t.Fatalf("set mixed port: %v", err)
	}
	if !st.Running || st.MixedPort != newPort {
		t.Fatalf("port status = %+v, want port %d", st, newPort)
	}
	if body, err := requestThroughProxy(newPort, "http://target.invalid/"); err != nil || !strings.HasPrefix(body, "via ") {
		t.Fatalf("through new port = %q, %v", body, err)
	}
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond); err == nil {
		c.Close()
		t.Fatalf("old port %d still accepting connections", port)
	}
	if got := core.getSetting(settingMixedPort, ""); got != fmt.Sprint(newPort) {
		t.Fatalf("persisted mixedPort = %q, want %d", got, newPort)
	}

	// An occupied port must fail without stopping the running proxy.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	busyPort := ln.Addr().(*net.TCPAddr).Port
	defer ln.Close()
	if _, err := rt.SetMixedPort(busyPort); err == nil {
		t.Fatalf("expected occupied port %d to fail", busyPort)
	}
	st = rt.Status()
	if !st.Running || st.MixedPort != newPort {
		t.Fatalf("status after failed port change = %+v", st)
	}
	if body, err := requestThroughProxy(newPort, "http://target.invalid/"); err != nil || !strings.HasPrefix(body, "via ") {
		t.Fatalf("after failed port change = %q, %v", body, err)
	}

	if _, err := rt.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
	nextPort := freePortForTest(t)
	st, err = rt.SetMixedPort(nextPort)
	if err != nil || st.Running {
		t.Fatalf("set port while stopped: status=%+v err=%v", st, err)
	}
	if got := core.getSetting(settingMixedPort, ""); got != fmt.Sprint(nextPort) {
		t.Fatalf("persisted mixedPort while stopped = %q, want %d", got, nextPort)
	}
	if _, err := rt.SetMixedPort(70000); err == nil {
		t.Fatalf("expected invalid port error")
	}
}
