//go:build windows

package windows

import (
	"os"
	"path/filepath"

	"NeoBox/backend/security"
)

type FirewallManager struct{}

func (f *FirewallManager) EnableKillSwitch(serverHost string) error {
	return security.EnableKillSwitch(serverHost)
}

func (f *FirewallManager) DisableKillSwitch() error {
	return security.DisableKillSwitch()
}

func (f *FirewallManager) RulesPresent() bool {
	return security.KillSwitchRulesPresent()
}

func (f *FirewallManager) RecoverKillSwitch(dir string) error {
	marker := filepath.Join(dir, "killswitch.active")
	if _, err := os.Stat(marker); err != nil {
		return nil
	}
	if err := security.DisableKillSwitch(); err != nil {
		return err
	}
	_ = os.Remove(marker)
	return nil
}

type PrivilegeManager struct{}

func (m *PrivilegeManager) CanRunTUN() bool            { return IsElevated() }
func (m *PrivilegeManager) CanConfigureFirewall() bool { return IsElevated() }
func (m *PrivilegeManager) PrivilegeHelpMessage() string {
	return "Требуются права администратора Windows для настройки TUN и брандмауэра."
}

type LifecycleManager struct{}

func (l *LifecycleManager) HideConsoleIfNeeded() {
	security.HideConsoleIfNeeded()
}

func (l *LifecycleManager) TerminateProcess(code int) {
	ExitNow(code)
}
