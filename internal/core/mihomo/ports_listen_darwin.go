//go:build darwin

package mihomo

import (
	"context"
	"net"
	"strconv"
	"syscall"
)

// portHasStandaloneListener reports whether another program listens on port
// without SO_REUSEPORT (which would make a reuseport bind collide).
func portHasStandaloneListener(port int) bool {
	// Probe against a normal listener: on macOS binding with SO_REUSEPORT
	// against a plain listener fails with EADDRINUSE.
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return true
	}
	_ = l.Close()
	return false
}

func listenReusePort(addr string) (net.Listener, error) {
	lc := net.ListenConfig{
		Control: func(network, address string, c syscall.RawConn) error {
			var sockErr error
			if err := c.Control(func(fd uintptr) {
				if err := syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1); err != nil {
					sockErr = err
					return
				}
				sockErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEPORT, 1)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	return lc.Listen(context.Background(), "tcp", addr)
}
