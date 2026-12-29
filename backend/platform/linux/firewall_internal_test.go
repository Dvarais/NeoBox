package linux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDisableFirewallAggregatesErrorsAndKeepsMarker(t *testing.T) {
	origLook := lookFirewallPath
	origRun := execFirewallCmd
	origRunIn := execFirewallCmdInput
	t.Cleanup(func() {
		lookFirewallPath = origLook
		execFirewallCmd = origRun
		execFirewallCmdInput = origRunIn
	})

	lookFirewallPath = func(name string) (string, error) {
		if name == "nft" {
			return "/usr/sbin/nft", nil
		}
		return "", errors.New("not found")
	}
	execFirewallCmdInput = func(input []byte, name string, args ...string) ([]byte, error) {
		return []byte("Operation not permitted"), errors.New("exit status 1")
	}
	execFirewallCmd = func(name string, args ...string) ([]byte, error) {
		return nil, errors.New("unexpected")
	}

	dir := t.TempDir()
	marker := filepath.Join(dir, "killswitch.active")
	if err := os.WriteFile(marker, []byte("active"), 0600); err != nil {
		t.Fatal(err)
	}

	fw := &FirewallManager{}
	fw.SetUserDataDir(dir)

	if err := fw.DisableIPv6LeakProtection(); err == nil {
		t.Fatal("expected DisableIPv6LeakProtection to return nft error")
	}
	if err := fw.DisableKillSwitch(); err == nil {
		t.Fatal("expected DisableKillSwitch to return nft error")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("marker should remain when DisableKillSwitch fails, got: %v", err)
	}
}

func TestRulesPresentFailsSafeOnTimeoutWithMarker(t *testing.T) {
	origLook := lookFirewallPath
	origRun := execFirewallCmd
	t.Cleanup(func() {
		lookFirewallPath = origLook
		execFirewallCmd = origRun
	})

	lookFirewallPath = func(name string) (string, error) {
		if name == "nft" {
			return "/usr/sbin/nft", nil
		}
		return "", errors.New("not found")
	}
	calls := 0
	execFirewallCmd = func(name string, args ...string) ([]byte, error) {
		calls++
		return nil, context.DeadlineExceeded
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "killswitch.active"), []byte("active"), 0600); err != nil {
		t.Fatal(err)
	}
	fw := &FirewallManager{}
	fw.SetUserDataDir(dir)

	if !fw.RulesPresent() {
		t.Fatal("expected RulesPresent to return true on transient timeout when marker is active")
	}
	if calls < 2 {
		t.Fatalf("expected RulesPresent to retry on transient timeout, got %d calls", calls)
	}
}
