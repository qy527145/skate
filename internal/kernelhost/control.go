package kernelhost

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"

	"skate/internal/gateway"
)

type controlRequest struct {
	Secret           string          `json:"secret"`
	Cmd              string          `json:"cmd"`
	ConfigPath       string          `json:"configPath,omitempty"`
	ControllerAddr   string          `json:"controllerAddr,omitempty"`
	ControllerSecret string          `json:"controllerSecret,omitempty"`
	Kernel           string          `json:"kernel,omitempty"`
	HomeDir          string          `json:"homeDir,omitempty"`
	Port             int             `json:"port,omitempty"`
	Gateway          *gateway.Config `json:"gateway,omitempty"`
	GatewayStatePath string          `json:"gatewayStatePath,omitempty"`
}

// protocolVersion identifies the helper control protocol. It is bumped when
// new commands are added so an updated app does not adopt a resident helper
// launched by an older binary (which would reject the new commands).
const protocolVersion = 2

type controlResponse struct {
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Protocol int    `json:"protocol,omitempty"`
}

// SendControl sends one command to a running kernel helper.
func SendControl(addr, secret, cmd, configPath string, timeout time.Duration) error {
	return sendControlRequest(addr, controlRequest{Secret: secret, Cmd: cmd, ConfigPath: configPath}, timeout)
}

func sendControlRequest(addr string, req controlRequest, timeout time.Duration) error {
	_, err := sendControlRequestWithResponse(addr, req, timeout)
	return err
}

func sendControlRequestWithResponse(addr string, req controlRequest, timeout time.Duration) (controlResponse, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	var resp controlResponse
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return resp, fmt.Errorf("连接内核失败：%w", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return resp, fmt.Errorf("向内核发送命令失败：%w", err)
	}
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return resp, fmt.Errorf("读取内核响应失败：%w", err)
	}
	if !resp.OK {
		if resp.Error != "" {
			return resp, errors.New(resp.Error)
		}
		return resp, errors.New("内核拒绝了请求")
	}
	return resp, nil
}

// CheckPort asks the helper whether port can be bound on loopback, returning
// the reason it is unavailable or "" when it is free. The probe runs inside
// the elevated helper so it shares the kernel's uid: on macOS SO_REUSEADDR /
// SO_REUSEPORT port sharing is restricted to sockets owned by the same user,
// and an unprivileged probe in the UI process cannot rebind a port that still
// holds TIME_WAIT connections from a root helper's kernel.
func CheckPort(addr, secret string, port int, timeout time.Duration) (string, error) {
	resp, err := sendControlRequestWithResponse(addr, controlRequest{
		Secret: secret,
		Cmd:    "check-port",
		Port:   port,
	}, timeout)
	return resp.Reason, err
}

// Ping checks that a kernel helper is accepting control commands and speaks
// the current control protocol.
func Ping(addr, secret string, timeout time.Duration) error {
	resp, err := sendControlRequestWithResponse(addr, controlRequest{Secret: secret, Cmd: "ping"}, timeout)
	if err != nil {
		return err
	}
	if resp.Protocol != protocolVersion {
		return fmt.Errorf("内核辅助进程协议版本不匹配（%d，需要 %d）", resp.Protocol, protocolVersion)
	}
	return nil
}

// Reload asks the kernel helper to apply a config file.
func Reload(addr, secret, configPath string) error {
	return SendControl(addr, secret, "reload", configPath, 60*time.Second)
}

// ReloadKernel asks the kernel helper to apply configPath using kernel and
// homeDir. A resident helper can switch between mihomo and sing-box in place
// without another authorization prompt.
func ReloadKernel(addr, secret, configPath, kernel, homeDir string) error {
	return sendControlRequest(addr, controlRequest{
		Secret:     secret,
		Cmd:        "reload",
		ConfigPath: configPath,
		Kernel:     kernel,
		HomeDir:    homeDir,
	}, 60*time.Second)
}

// Stop asks the kernel helper to stop and exit.
func Stop(addr, secret string) error {
	return SendControl(addr, secret, "stop", "", 30*time.Second)
}

// StopKernel asks the kernel helper to stop the kernel but stay alive so a
// later start can reuse the already-authorized elevated process.
func StopKernel(addr, secret string) error {
	return SendControl(addr, secret, "stop-kernel", "", 30*time.Second)
}

// FlushDNS asks the root kernel helper to flush the system DNS cache.
func FlushDNS(addr, secret string) error {
	return SendControl(addr, secret, "flush-dns", "", 5*time.Second)
}

// SetSystemDNS asks the root helper to point the system resolver at its local
// DNS relay, which forwards queries to the running kernel controller.
func SetSystemDNS(addr, secret, controllerAddr, controllerSecret string) error {
	return sendControlRequest(addr, controlRequest{
		Secret:           secret,
		Cmd:              "system-dns-on",
		ControllerAddr:   controllerAddr,
		ControllerSecret: controllerSecret,
	}, 10*time.Second)
}

// ClearSystemDNS asks the root helper to restore the original system DNS.
func ClearSystemDNS(addr, secret string) error {
	return SendControl(addr, secret, "system-dns-off", "", 10*time.Second)
}

// ApplyGateway asks the root helper to install the LAN gateway firewall and
// forwarding rules around the running kernel's TUN device.
func ApplyGateway(addr, secret, statePath string, cfg gateway.Config) error {
	return sendControlRequest(addr, controlRequest{
		Secret:           secret,
		Cmd:              "gateway-on",
		Gateway:          &cfg,
		GatewayStatePath: statePath,
	}, 30*time.Second)
}

// ClearGateway asks the root helper to remove the LAN gateway rules.
func ClearGateway(addr, secret string) error {
	return SendControl(addr, secret, "gateway-off", "", 30*time.Second)
}
