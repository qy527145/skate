package mihomo

import (
	"fmt"
	"net"
	"strconv"
)

// PortAvailable reports whether addr on loopback can be bound right now.
func PortAvailable(port int) bool {
	if port <= 0 || port > 65535 {
		return false
	}
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = l.Close()
	return true
}

// FreePort returns preferred when it is available; otherwise it asks the OS
// for an ephemeral loopback port.
func FreePort(preferred int) (int, error) {
	if preferred > 0 && PortAvailable(preferred) {
		return preferred, nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("find free port: %w", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port, nil
}
