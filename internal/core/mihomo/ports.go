package mihomo

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"runtime"
	"strconv"
	"time"
)

// PortAvailable reports whether a loopback listener can be bound on port.
// On macOS a port with TIME_WAIT connections from a previous kernel cannot be
// bound with plain SO_REUSEADDR; if nothing is actively listening, try
// SO_REUSEPORT as the kernel's mixed inbound does (reuse_addr: true).
func PortAvailable(port int) bool {
	return PortUnavailableReason(port) == ""
}

// PortUnavailableReason explains why port cannot be bound, or returns "" when
// it is available. It is user-facing: callers include it in error messages.
func PortUnavailableReason(port int) string {
	if port <= 0 || port > 65535 {
		return "端口无效"
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if runtime.GOOS == "darwin" {
		l, err := listenReusePort(addr)
		if err == nil {
			_ = l.Close()
			return ""
		}
		if portHasStandaloneListener(port) {
			return "已被其他程序监听"
		}
		return "仍被占用（" + trimErr(err) + "）"
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return "已被占用（" + trimErr(err) + "）"
	}
	_ = l.Close()
	return ""
}

func trimErr(err error) string {
	msg := err.Error()
	if len(msg) > 80 {
		msg = msg[:80]
	}
	return msg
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

// ManagedPortMin and ManagedPortMax bound the port range used for internal
// listeners such as the Clash controller, probe inbound and the kernel helper
// control port. The range stays below the OS ephemeral port range (49152-65535
// on macOS, 32768-60999 on Linux): outbound connections draw their source
// ports from that range, and a listener bound to such a port can later be
// blocked from rebinding by an active outbound connection (especially under
// TUN mode, where all system traffic uses ephemeral source ports).
const (
	ManagedPortMin = 20000
	ManagedPortMax = 29999
)

// ManagedPort returns a free loopback port from the reserved non-ephemeral
// range [ManagedPortMin, ManagedPortMax].
func ManagedPort() (int, error) {
	span := ManagedPortMax - ManagedPortMin + 1
	start := 0
	var buf [2]byte
	if _, err := rand.Read(buf[:]); err == nil {
		start = int(binary.BigEndian.Uint16(buf[:])) % span
	} else {
		start = int(time.Now().UnixNano() % int64(span))
	}
	for i := 0; i < span; i++ {
		port := ManagedPortMin + (start+i)%span
		if PortAvailable(port) {
			return port, nil
		}
	}
	return 0, errors.New("find free managed port: range exhausted")
}
