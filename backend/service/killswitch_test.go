package service

import (
	"errors"
	"os"
	"testing"

	"NeoBox/backend/platform"
)

// The marker is the only thing that tells a fresh start that a previous session
// died with firewall rules installed, so its lifecycle is what makes recovery
// possible at all.
func TestKillSwitchMarkerLifecycle(t *testing.T) {
	s := newTestService(t)

	if _, err := os.Stat(s.killSwitchMarkerPath()); !os.IsNotExist(err) {
		t.Fatal("a fresh data directory must not contain a marker")
	}

	if err := os.WriteFile(s.killSwitchMarkerPath(), []byte("2026-07-26T00:00:00Z"), 0600); err != nil {
		t.Fatalf("failed to seed the marker: %v", err)
	}
	if _, err := os.Stat(s.killSwitchMarkerPath()); err != nil {
		t.Fatalf("the seeded marker should exist: %v", err)
	}
}

// recoverKillSwitch must do nothing at all when no marker is present: it would
// otherwise spawn netsh on every single start for the majority of users, who
// never enable the Kill Switch.
func TestRecoverKillSwitchIsNoOpWithoutMarker(t *testing.T) {
	s := newTestService(t)

	// Must not panic, must not create anything.
	s.recoverKillSwitch()

	entries, err := os.ReadDir(s.userDataDir)
	if err != nil {
		t.Fatalf("failed to list the data dir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("recoverKillSwitch touched the data directory: %v", entries)
	}
}

// The marker path must live inside the user data directory, next to the other
// recovery state, rather than anywhere global.
func TestKillSwitchMarkerPathIsInDataDir(t *testing.T) {
	s := newTestService(t)

	got := s.killSwitchMarkerPath()
	if want := s.userDataDir; len(got) <= len(want) || got[:len(want)] != want {
		t.Errorf("marker path %q is not inside the data dir %q", got, want)
	}
}

// Состояние Kill Switch, каким его видит интерфейс.
//
// Оно существует затем, чтобы «интернета нет» не выглядело как поломка
// провайдера: правила брандмауэра переживают процесс, который их поставил, и до
// сих пор единственным их следом был файл-маркер, о котором пользователь не
// знает.
func TestGetKillSwitchStateFollowsMarker(t *testing.T) {
	s := newTestService(t)

	state := s.GetKillSwitchState()
	if state["active"] != false {
		t.Errorf("без маркера active должно быть false, получено %v", state["active"])
	}
	if state["stuck"] != false {
		t.Errorf("на свежем запуске stuck должно быть false, получено %v", state["stuck"])
	}

	if err := os.WriteFile(s.killSwitchMarkerPath(), []byte("2026-08-13T00:00:00Z"), 0600); err != nil {
		t.Fatalf("не удалось создать маркер: %v", err)
	}
	if state := s.GetKillSwitchState(); state["active"] != true {
		t.Errorf("с маркером active должно быть true, получено %v", state["active"])
	}
}

// Застрявшие правила — худший сценарий продукта: машина без сети, приложение
// ещё даже не подключено, а причина до этой правки оставалась только в
// crash-логе. Флаг должен доезжать до интерфейса.
func TestGetKillSwitchStateReportsStuck(t *testing.T) {
	s := newTestService(t)

	s.vpn.stateMu.Lock()
	s.vpn.killSwitchStuck = true
	s.vpn.stateMu.Unlock()

	state := s.GetKillSwitchState()
	if state["stuck"] != true {
		t.Errorf("stuck не доехало до состояния: %v", state)
	}
}

type mockKSFirewall struct {
	enableErr  error
	disableErr error
	recoverErr error
	enabled    []string
	disabled   int
	recovered  []string
}

func (m *mockKSFirewall) EnableKillSwitch(host string) error {
	m.enabled = append(m.enabled, host)
	return m.enableErr
}
func (m *mockKSFirewall) DisableKillSwitch() error {
	m.disabled++
	return m.disableErr
}
func (m *mockKSFirewall) RecoverKillSwitch(dir string) error {
	m.recovered = append(m.recovered, dir)
	return m.recoverErr
}
func (m *mockKSFirewall) RulesPresent() bool { return false }

type mockKSPlatform struct {
	fw platform.FirewallManager
}

func (m *mockKSPlatform) Paths() platform.PathManager           { return nil }
func (m *mockKSPlatform) Firewall() platform.FirewallManager     { return m.fw }
func (m *mockKSPlatform) Proxy() platform.ProxyManager           { return nil }
func (m *mockKSPlatform) Privileges() platform.PrivilegeManager { return nil }
func (m *mockKSPlatform) Prober() platform.NetworkProber         { return nil }
func (m *mockKSPlatform) Lifecycle() platform.LifecycleManager   { return nil }
func (m *mockKSPlatform) DNS() platform.DNSManager               { return nil }
func (m *mockKSPlatform) Processes() platform.ProcessManager     { return nil }

func TestKillSwitchRoutesThroughPlatformFirewall(t *testing.T) {
	origPlat := platform.Current()
	t.Cleanup(func() { platform.SetCurrent(origPlat) })

	fw := &mockKSFirewall{}
	platform.SetCurrent(&mockKSPlatform{fw: fw})

	s := newTestService(t)
	if err := s.enableKillSwitch("203.0.113.10"); err != nil {
		t.Fatalf("enableKillSwitch failed: %v", err)
	}
	if len(fw.enabled) != 1 || fw.enabled[0] != "203.0.113.10" {
		t.Fatalf("expected EnableKillSwitch via platform, got %v", fw.enabled)
	}

	s.disableKillSwitch()
	if fw.disabled != 1 {
		t.Fatalf("expected DisableKillSwitch via platform, got %d", fw.disabled)
	}

	// RecoverKillSwitch failure must set stuck=true and preserve marker
	if err := os.WriteFile(s.killSwitchMarkerPath(), []byte("active"), 0600); err != nil {
		t.Fatal(err)
	}
	fw.recoverErr = errors.New("recover failed")
	s.recoverKillSwitch()
	if len(fw.recovered) != 1 || fw.recovered[0] != s.userDataDir {
		t.Fatalf("expected RecoverKillSwitch(%q), got %v", s.userDataDir, fw.recovered)
	}
	if state := s.GetKillSwitchState(); state["stuck"] != true {
		t.Fatalf("expected stuck=true after failed recovery, got %v", state)
	}

	// RecoverKillSwitch success clears marker
	fw.recoverErr = nil
	s.recoverKillSwitch()
	if _, err := os.Stat(s.killSwitchMarkerPath()); !os.IsNotExist(err) {
		t.Fatalf("expected marker removed after successful recovery")
	}
}
