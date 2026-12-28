package desktop

import "github.com/egoist/mygo"

// DesktopService exposes OS-level desktop integration (login item, quit).
type DesktopService struct{}

// NewDesktopService binds a DesktopService.
func NewDesktopService() *DesktopService { return &DesktopService{} }

// OpenAtLogin reports whether the app starts when the user logs in.
func (s *DesktopService) OpenAtLogin() bool {
	return mygo.App.OpenAtLogin()
}

// SetOpenAtLogin enables or disables starting the app at login.
func (s *DesktopService) SetOpenAtLogin(enabled bool) error {
	return mygo.App.SetOpenAtLogin(enabled)
}

// Quit requests a full application quit, running the normal quit sequence.
func (s *DesktopService) Quit() {
	mygo.App.Quit()
}
