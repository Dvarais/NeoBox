//go:build !windows

package service

// SetGlobalHotkeys on non-Windows is unsupported; returns an explicit reason when enabled.
func (s *AppService) SetGlobalHotkeys(enable bool, toggleCombo, showCombo string) string {
	if !enable {
		return ""
	}
	return "global hotkeys are only supported on Windows"
}

// stopGlobalHotkeys on non-Windows is currently a stub.
func (s *AppService) stopGlobalHotkeys() {}

