//go:build !linux && !darwin

package gateway

import "errors"

var errUnsupported = errors.New("局域网网关模式仅支持 Linux 与 macOS")

// Apply is unsupported outside Linux.
func (m *Manager) Apply(Config) error { return errUnsupported }

// Stop is a no-op outside Linux.
func (m *Manager) Stop() error { return nil }

// Recover is a no-op outside Linux.
func (m *Manager) Recover() {}
