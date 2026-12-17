// Package sysproxy reads, sets and restores the operating system's HTTP and
// SOCKS proxy settings. Only macOS is implemented today; other platforms
// report Available() == false.
package sysproxy

import (
	"errors"
	"time"
)

// Endpoint is one system proxy slot (web, secure web or SOCKS).
type Endpoint struct {
	Enabled bool   `json:"enabled"`
	Server  string `json:"server"`
	Port    int    `json:"port"`
}

// ServiceState is the proxy state of one network service, e.g. Wi-Fi.
type ServiceState struct {
	Service          string   `json:"service"`
	Web              Endpoint `json:"web"`
	SecureWeb        Endpoint `json:"secureWeb"`
	Socks            Endpoint `json:"socks"`
	AutoProxyEnabled bool     `json:"autoProxyEnabled"`
	Bypass           []string `json:"bypass,omitempty"`
}

// Backup is the full pre-change state saved before skate touches the system
// proxy, so stopping or crashing can restore the user's own settings.
type Backup struct {
	Services []ServiceState `json:"services"`
	Host     string         `json:"host"`
	Port     int            `json:"port"`
	SavedAt  int64          `json:"savedAt"`
}

// Status is what the UI shows about the system proxy.
type Status struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Host      string `json:"host,omitempty"`
	Port      int    `json:"port,omitempty"`
	Services  int    `json:"services,omitempty"`
	Residue   bool   `json:"residue,omitempty"`
}

// DefaultBypass is the host list that should never be sent to the local
// proxy, to avoid loops for local and LAN traffic.
var DefaultBypass = []string{
	"127.0.0.1",
	"localhost",
	"*.local",
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"169.254.0.0/16",
	"100.64.0.0/10",
}

// ErrUnsupported is returned on platforms without system proxy support.
var ErrUnsupported = errors.New("当前平台暂不支持设置系统代理")

// SetTime is replaced in tests to keep backups deterministic.
var nowUnix = func() int64 { return time.Now().Unix() }
