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
//
// The probe must use the same socket options as the kernel's mixed listener
// (SO_REUSEADDR and SO_REUSEPORT): binding a plain listener against a port
// held only by TIME_WAIT connections fails with EADDRINUSE, which used to be
// reported as "another program is listening" right after a dev restart
// because the old kernel's loopback connections were still in TIME_WAIT.
// A probe with REUSEPORT succeeds when only TIME_WAIT sockets remain, and
// fails with EADDRINUSE only when a non-reuseport listener is active.
func portHasStandaloneListener(port int) bool {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	l, err := listenReusePort(addr)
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
