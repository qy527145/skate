//go:build windows

package kernelhost

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServiceFakeHelperProcess(t *testing.T) {
	if os.Getenv("SKATE_SERVICE_FAKE_HELPER") != "1" {
		return
	}
	specPath := os.Getenv("SKATE_SERVICE_FAKE_SPEC")
	if err := runFakeServiceHelper(specPath); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func runFakeServiceHelper(specPath string) error {
	raw, err := os.ReadFile(specPath)
	if err != nil {
		return err
	}
	var spec Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return err
	}
	logf := func(msg string) {
		if spec.LogPath == "" {
			return
		}
		if f, err := os.OpenFile(spec.LogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			_, _ = fmt.Fprintln(f, msg)
			_ = f.Close()
		}
	}
	if spec.ControlSecret == "fail" {
		logf("boom: simulated kernel start failure")
		return errors.New("simulated failure")
	}
	ln, err := net.Listen("tcp", spec.ControlAddr)
	if err != nil {
		return err
	}
	logf("fake helper ready")
	for {
		conn, err := ln.Accept()
		if err != nil {
			return nil
		}
		var req controlRequest
		err = json.NewDecoder(conn).Decode(&req)
		if err != nil {
			_ = conn.Close()
			continue
		}
		resp := controlResponse{OK: true}
		if req.Secret != spec.ControlSecret {
			resp = controlResponse{Error: "auth"}
		}
		_ = json.NewEncoder(conn).Encode(resp)
		_ = conn.Close()
		if req.Cmd == "stop" || req.Cmd == "stop-kernel" {
			_ = ln.Close()
			return nil
		}
	}
}

type serviceTestFixture struct {
	svc     *kernelService
	dataDir string
	cfg     kernelServiceConfig
}

func newServiceTestFixture(t *testing.T) *serviceTestFixture {
	t.Helper()
	dataDir := t.TempDir()
	if err := os.MkdirAll(serviceDir(dataDir), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := kernelServiceConfig{Addr: "127.0.0.1:0", Token: "test-token"}
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(serviceConfigPath(dataDir), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	k, err := newKernelService(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	k.spawn = func(specPath string) (*exec.Cmd, error) {
		cmd := exec.Command(exe, "-test.run=TestServiceFakeHelperProcess", "--")
		cmd.Env = append(os.Environ(),
			"SKATE_SERVICE_FAKE_HELPER=1",
			"SKATE_SERVICE_FAKE_SPEC="+specPath,
		)
		return cmd, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	k.cfg.Addr = ln.Addr().String()
	k.ln = ln
	go k.serve(ln)
	t.Cleanup(func() {
		_ = ln.Close()
		k.stopChild()
	})
	return &serviceTestFixture{svc: k, dataDir: dataDir, cfg: kernelServiceConfig{Addr: ln.Addr().String(), Token: cfg.Token}}
}

func writeServiceTestSpec(t *testing.T, dataDir, name, secret string) (string, int) {
	t.Helper()
	port, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	controlPort := port.Addr().(*net.TCPAddr).Port
	_ = port.Close()
	spec := Spec{
		Kernel:         "mihomo",
		ConfigPath:     filepath.Join(dataDir, "helper", "kernel-mihomo.yaml"),
		HomeDir:        filepath.Join(dataDir, "mihomo"),
		ControllerAddr: "127.0.0.1:29999",
		Secret:         "controller-secret",
		ControlAddr:    fmt.Sprintf("127.0.0.1:%d", controlPort),
		ControlSecret:  secret,
		LogPath:        filepath.Join(dataDir, "helper", "helper-"+name+".log"),
		ParentPID:      os.Getpid(),
	}
	raw, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dataDir, "helper", "spec-"+name+".json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, controlPort
}

func TestKernelServiceAuthAndValidation(t *testing.T) {
	fx := newServiceTestFixture(t)
	specPath, _ := writeServiceTestSpec(t, fx.dataDir, "a", "s1")

	// Wrong token must be rejected.
	badCfg := fx.cfg
	badCfg.Token = "wrong"
	req := serviceRequest{Token: badCfg.Token, Cmd: "ping"}
	conn, err := net.DialTimeout("tcp", badCfg.Addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		t.Fatal(err)
	}
	var resp serviceResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if resp.OK || !strings.Contains(resp.Error, "认证失败") {
		t.Fatalf("bad token response = %+v", resp)
	}

	// Paths outside the data dir are rejected.
	outside := filepath.Join(t.TempDir(), "spec.json")
	raw, _ := os.ReadFile(specPath)
	_ = os.WriteFile(outside, raw, 0o600)
	if _, err := sendServiceRequest(fx.cfg, serviceRequest{Cmd: "ensure", SpecPath: outside}, 5*time.Second); err == nil {
		t.Fatal("ensure accepted spec outside data dir")
	}

	// A spec pointing its config outside the data dir is rejected.
	var spec Spec
	_ = json.Unmarshal(raw, &spec)
	spec.ConfigPath = outside
	badRaw, _ := json.Marshal(spec)
	badSpecPath := filepath.Join(fx.dataDir, "helper", "spec-bad.json")
	_ = os.WriteFile(badSpecPath, badRaw, 0o600)
	if _, err := sendServiceRequest(fx.cfg, serviceRequest{Cmd: "ensure", SpecPath: badSpecPath}, 5*time.Second); err == nil || !strings.Contains(err.Error(), "configPath") {
		t.Fatalf("outside configPath error = %v", err)
	}

	// Non-loopback control address is rejected.
	spec.ConfigPath = filepath.Join(fx.dataDir, "helper", "kernel-mihomo.yaml")
	spec.ControlAddr = "192.168.1.5:12345"
	badRaw, _ = json.Marshal(spec)
	_ = os.WriteFile(badSpecPath, badRaw, 0o600)
	if _, err := sendServiceRequest(fx.cfg, serviceRequest{Cmd: "ensure", SpecPath: badSpecPath}, 5*time.Second); err == nil || !strings.Contains(err.Error(), "controlAddr") {
		t.Fatalf("non-loopback controlAddr error = %v", err)
	}
}

func TestKernelServiceEnsureLifecycle(t *testing.T) {
	fx := newServiceTestFixture(t)
	specPath, port1 := writeServiceTestSpec(t, fx.dataDir, "a", "secret-1")

	resp, err := sendServiceRequest(fx.cfg, serviceRequest{Cmd: "ensure", SpecPath: specPath}, 20*time.Second)
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if resp.PID <= 0 {
		t.Fatalf("ensure pid = %d", resp.PID)
	}
	if err := Ping(fmt.Sprintf("127.0.0.1:%d", port1), "secret-1", time.Second); err != nil {
		t.Fatalf("helper control not reachable: %v", err)
	}
	// Repeated ensure with the same spec reuses the running helper.
	resp2, err := sendServiceRequest(fx.cfg, serviceRequest{Cmd: "ensure", SpecPath: specPath}, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if resp2.PID != resp.PID {
		t.Fatalf("ensure spawned a second helper: %d vs %d", resp2.PID, resp.PID)
	}
	// Rewriting the spec with a new control port/secret replaces the helper.
	var spec Spec
	raw, _ := os.ReadFile(specPath)
	_ = json.Unmarshal(raw, &spec)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port2 := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	spec.ControlAddr = fmt.Sprintf("127.0.0.1:%d", port2)
	spec.ControlSecret = "secret-2"
	raw, _ = json.Marshal(spec)
	_ = os.WriteFile(specPath, raw, 0o600)

	resp3, err := sendServiceRequest(fx.cfg, serviceRequest{Cmd: "ensure", SpecPath: specPath}, 20*time.Second)
	if err != nil {
		t.Fatalf("ensure after spec change: %v", err)
	}
	if resp3.PID == resp.PID {
		t.Fatalf("spec change reused old helper pid %d", resp3.PID)
	}
	if err := Ping(fmt.Sprintf("127.0.0.1:%d", port1), "secret-1", 300*time.Millisecond); err == nil {
		t.Fatal("old helper still answering")
	}
	if err := Ping(fmt.Sprintf("127.0.0.1:%d", port2), "secret-2", time.Second); err != nil {
		t.Fatalf("new helper control not reachable: %v", err)
	}
	fx.svc.stopChild()
	if err := Ping(fmt.Sprintf("127.0.0.1:%d", port2), "secret-2", 300*time.Millisecond); err == nil {
		t.Fatal("helper still alive after stopChild")
	}
}

func TestKernelServiceReportsHelperFailure(t *testing.T) {
	fx := newServiceTestFixture(t)
	specPath, _ := writeServiceTestSpec(t, fx.dataDir, "fail", "fail")
	_, err := sendServiceRequest(fx.cfg, serviceRequest{Cmd: "ensure", SpecPath: specPath}, 20*time.Second)
	if err == nil {
		t.Fatal("ensure succeeded for failing helper")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error should include helper log: %v", err)
	}
}
