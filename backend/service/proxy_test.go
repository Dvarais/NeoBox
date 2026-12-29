//go:build windows

package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"NeoBox/backend/platform"
	winplat "NeoBox/backend/platform/windows"
	"NeoBox/backend/storage"
)

type noopFirewallManager struct{}

func (noopFirewallManager) EnableKillSwitch(string) error  { return nil }
func (noopFirewallManager) DisableKillSwitch() error       { return nil }
func (noopFirewallManager) RecoverKillSwitch(string) error { return nil }
func (noopFirewallManager) RulesPresent() bool             { return false }

type testProxyPlatform struct {
	platform.Platform
	proxy    platform.ProxyManager
	firewall platform.FirewallManager
}

func (p *testProxyPlatform) Proxy() platform.ProxyManager       { return p.proxy }
func (p *testProxyPlatform) Firewall() platform.FirewallManager { return p.firewall }

// TestNewAppServiceLoadsPersistedBackup verifies that NewAppService delegates
// proxy backup loading to the platform proxy manager on startup without mutating
// global OS autostart, firewall, or platform singleton state.
func TestNewAppServiceLoadsPersistedBackup(t *testing.T) {
	dir := t.TempDir()
	if err := storage.Init(dir); err != nil {
		t.Fatalf("storage.Init: %v", err)
	}
	path := filepath.Join(dir, "proxy-backup.json")
	payload, err := json.Marshal(winplat.ProxyBackup{Server: "10.0.0.1:8080", Enable: 1})
	if err != nil {
		t.Fatalf("failed to marshal backup: %v", err)
	}
	if err := os.WriteFile(path, payload, 0600); err != nil {
		t.Fatalf("failed to seed backup file: %v", err)
	}

	origPlatform := platform.Current()
	isolatedPM := &winplat.ProxyManager{}
	platform.SetCurrent(&testProxyPlatform{
		Platform: origPlatform,
		proxy:    isolatedPM,
		firewall: noopFirewallManager{},
	})
	t.Cleanup(func() {
		platform.SetCurrent(origPlatform)
	})

	svc := &AppService{}
	svc.settings.autostart = &memoryAutostartDriver{}
	svc.init(nil, dir)

	b, has := isolatedPM.HasBackup()
	if !has {
		t.Fatal("AppService init did not load the persisted backup")
	}
	if b.Server != "10.0.0.1:8080" || b.Enable != 1 {
		t.Errorf("loaded backup = %+v, want {Server:10.0.0.1:8080 Enable:1}", b)
	}
}
