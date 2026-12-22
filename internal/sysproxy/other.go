//go:build !darwin && !windows

package sysproxy

// Manager is a no-op on platforms without system proxy support.
type Manager struct {
	backupPath string
}

// New creates an unsupported Manager.
func New(backupPath string) *Manager { return &Manager{backupPath: backupPath} }

// Available reports false on unsupported platforms.
func (m *Manager) Available() bool { return false }

// Snapshot returns an error on unsupported platforms.
func (m *Manager) Snapshot() (Backup, error) { return Backup{}, ErrUnsupported }

// Enable returns ErrUnsupported.
func (m *Manager) Enable(host string, port int) (Backup, error) { return Backup{}, ErrUnsupported }

// Restore returns ErrUnsupported.
func (m *Manager) Restore(b Backup) error { return ErrUnsupported }

// Current returns an unsupported status.
func (m *Manager) Current() (Status, error) { return Status{Supported: false}, nil }

// HasBackup reports false.
func (m *Manager) HasBackup() bool { return false }

// LoadBackup returns ErrUnsupported.
func (m *Manager) LoadBackup() (*Backup, error) { return nil, ErrUnsupported }

// RecoverRestores does nothing.
func (m *Manager) RecoverRestores() (bool, error) { return false, nil }

// ClearBackup does nothing.
func (m *Manager) ClearBackup() error { return nil }
