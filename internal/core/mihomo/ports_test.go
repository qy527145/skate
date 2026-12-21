package mihomo

import (
	"net"
	"testing"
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
