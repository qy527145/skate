//go:build !darwin && !linux && !freebsd

package mihomo

import (
	"errors"
	"net"
)

func portHasStandaloneListener(port int) bool { return false }

func listenReusePort(addr string) (net.Listener, error) {
	return nil, errors.New("reuseport not supported")
}
