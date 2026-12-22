package mihomo

import (
	"net"
	"runtime"
	"strconv"
	"testing"
	"time"
)

func TestFreePort(t *testing.T) {
	// Hold a port so it is unavailable.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	busy := l.Addr().(*net.TCPAddr).Port
	if PortAvailable(busy) {
		t.Fatal("port should be reported busy")
	}
	got, err := FreePort(busy)
	if err != nil {
		t.Fatal(err)
	}
	if got == busy || got <= 0 {
		t.Fatalf("FreePort(%d) = %d, want another free port", busy, got)
	}
	_ = l.Close()
	if !PortAvailable(busy) {
		t.Fatal("port should be available after close")
	}
	if got, err := FreePort(busy); err != nil || got != busy {
		t.Fatalf("FreePort(%d) = %d, %v; want the preferred port", busy, got, err)
	}
}

func TestManagedPortOutsideEphemeralRange(t *testing.T) {
	port, err := ManagedPort()
	if err != nil {
		t.Fatal(err)
	}
	if port < ManagedPortMin || port > ManagedPortMax {
		t.Fatalf("ManagedPort() = %d, want within [%d, %d]", port, ManagedPortMin, ManagedPortMax)
	}
	if !PortAvailable(port) {
		t.Fatalf("ManagedPort() returned unavailable port %d", port)
	}
}

func TestPortAvailableIgnoresTimeWaitOnDarwin(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("TIME_WAIT rebind behavior is macOS-specific")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	client, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	server, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	// Server side closes first, leaving a TIME_WAIT socket on port.
	_ = server.Close()
	_ = l.Close()
	time.Sleep(100 * time.Millisecond)
	if !PortAvailable(port) {
		_ = client.Close()
		t.Fatalf("port %d with only TIME_WAIT should be available", port)
	}
	// The kernel can bind despite TIME_WAIT using reuseport, matching the
	// reuse_addr option in the compiled config.
	l2, err := listenReusePort("127.0.0.1:" + strconv.Itoa(port))
	if err != nil {
		_ = client.Close()
		t.Fatalf("listenReusePort: %v", err)
	}
	_ = l2.Close()
	// An active listener from another program (without reuseport) must still
	// be detected as occupied.
	_ = client.Close()
	l3, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	busy := l3.Addr().(*net.TCPAddr).Port
	if PortAvailable(busy) {
		_ = l3.Close()
		t.Fatalf("port %d with active listener should be unavailable", busy)
	}
	_ = l3.Close()
}

func TestPortUnavailableReasonIgnoresTimeWait(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("TIME_WAIT rebind behavior is macOS-specific")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	client, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	server, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	_ = server.Close()
	_ = l.Close()
	time.Sleep(100 * time.Millisecond)
	if reason := PortUnavailableReason(port); reason != "" {
		_ = client.Close()
		t.Fatalf("port %d with only TIME_WAIT reported as unavailable: %s", port, reason)
	}
	_ = client.Close()
}
