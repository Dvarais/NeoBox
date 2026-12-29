package service

import (
	"os"
	"path/filepath"
	"time"

	"NeoBox/backend/platform"
	"NeoBox/backend/security"
	"NeoBox/backend/storage"
)

// Kill Switch lifecycle: arming, disarming and recovering leftover firewall rules.

// killSwitchMarkerPath marks that NeoBox currently has firewall rules installed.
//
// Windows Firewall rules outlive the process that created them. NeoBox can die
// without running its shutdown path — a panic in a sing-box goroutine, Task
// Manager, a forced update — and the block-all rule then survives the reboot,
// leaving the machine with NO internet at all and no obvious culprit. The marker
// is what lets the next start recognise that situation and clean up.
func (s *AppService) killSwitchMarkerPath() string {
	return filepath.Join(s.userDataDir, "killswitch.active")
}

func enableKillSwitchViaPlatform(serverHost string) error {
	if p := platform.Current(); p != nil && p.Firewall() != nil {
		return p.Firewall().EnableKillSwitch(serverHost)
	}
	return security.EnableKillSwitch(serverHost)
}

func disableKillSwitchViaPlatform() error {
	if p := platform.Current(); p != nil && p.Firewall() != nil {
		return p.Firewall().DisableKillSwitch()
	}
	return security.DisableKillSwitch()
}

var enableKillSwitchFunc = enableKillSwitchViaPlatform

// enableKillSwitch arms the kill switch and records that it is armed.
func (s *AppService) enableKillSwitch(serverHost string) error {
	if err := enableKillSwitchFunc(serverHost); err != nil {
		return err
	}
	if err := storage.WriteFile(s.killSwitchMarkerPath(), []byte(time.Now().Format(time.RFC3339))); err != nil {
		// The rules are live but unrecorded: a crash from here on would leave them
		// behind silently. Not worth refusing the connection over, but say so.
		s.logWarn("killswitch", "could not record active state, a crash will not be recoverable: %v", err)
	}
	return nil
}

// disableKillSwitch removes the firewall rules and clears the marker. The marker
// is kept when removal fails, so the next start tries again.
func (s *AppService) disableKillSwitch() {
	if err := disableKillSwitchViaPlatform(); err != nil {
		s.logWarn("killswitch", "%v", err)
		return
	}
	_ = os.Remove(s.killSwitchMarkerPath())
}

// recoverKillSwitch removes firewall rules left behind by a previous run that
// did not shut down cleanly. It runs at startup, before the user can be left
// wondering why nothing on the machine can reach the network.
func (s *AppService) recoverKillSwitch() {
	if _, err := os.Stat(s.killSwitchMarkerPath()); err != nil {
		return // no marker — previous run cleaned up after itself
	}

	s.logInfo("killswitch", "rules left over from a previous session — removing")
	var err error
	if p := platform.Current(); p != nil && p.Firewall() != nil {
		err = p.Firewall().RecoverKillSwitch(s.userDataDir)
	} else {
		err = security.DisableKillSwitch()
	}
	if err != nil {
		s.logError("killswitch", "recovery FAILED, the machine may have no internet access: %v", err)
		s.vpn.stateMu.Lock()
		s.vpn.killSwitchStuck = true
		s.vpn.stateMu.Unlock()
		return
	}
	_ = os.Remove(s.killSwitchMarkerPath())
	s.logInfo("killswitch", "leftover rules removed")
}

func (s *AppService) GetKillSwitchState() map[string]interface{} {
	_, err := os.Stat(s.killSwitchMarkerPath())
	s.vpn.stateMu.Lock()
	stuck := s.vpn.killSwitchStuck
	s.vpn.stateMu.Unlock()
	return map[string]interface{}{
		"active": err == nil,
		"stuck":  stuck,
	}
}
