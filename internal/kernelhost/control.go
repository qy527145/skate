package kernelhost

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"
)

type controlRequest struct {
	Secret           string `json:"secret"`
	Cmd              string `json:"cmd"`
	ConfigPath       string `json:"configPath,omitempty"`
	ControllerAddr   string `json:"controllerAddr,omitempty"`
	ControllerSecret string `json:"controllerSecret,omitempty"`
}

type controlResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// SendControl sends one command to a running kernel helper.
func SendControl(addr, secret, cmd, configPath string, timeout time.Duration) error {
	return sendControlRequest(addr, controlRequest{Secret: secret, Cmd: cmd, ConfigPath: configPath}, timeout)
}

func sendControlRequest(addr string, req controlRequest, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return fmt.Errorf("连接内核辅助进程失败：%w", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return fmt.Errorf("发送内核辅助进程命令失败：%w", err)
	}
	var resp controlResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return fmt.Errorf("读取内核辅助进程响应失败：%w", err)
	}
	if !resp.OK {
		if resp.Error != "" {
			return errors.New(resp.Error)
		}
		return errors.New("内核辅助进程拒绝了请求")
	}
	return nil
}

// Ping checks that a kernel helper is accepting control commands.
func Ping(addr, secret string, timeout time.Duration) error {
	return SendControl(addr, secret, "ping", "", timeout)
}

// Reload asks the kernel helper to apply a config file.
func Reload(addr, secret, configPath string) error {
	return SendControl(addr, secret, "reload", configPath, 60*time.Second)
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
