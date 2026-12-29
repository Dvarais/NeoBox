//go:build !windows

package security

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxAutostartTargetAndRemove(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("HOME", cfgHome)

	exePath := "/usr/bin/neobox"
	if err := SetupAutostart("NeoBox", exePath); err != nil {
		t.Fatalf("SetupAutostart failed: %v", err)
	}

	got := AutostartTarget("NeoBox")
	want := `"` + exePath + `"`
	if got != want {
		t.Fatalf("AutostartTarget = %q, want %q", got, want)
	}

	if err := RemoveAutostart("NeoBox"); err != nil {
		t.Fatalf("RemoveAutostart failed: %v", err)
	}
	if got := AutostartTarget("NeoBox"); got != "" {
		t.Fatalf("expected empty AutostartTarget after removal, got %q", got)
	}
	// Removing again when file does not exist must succeed.
	if err := RemoveAutostart("NeoBox"); err != nil {
		t.Fatalf("RemoveAutostart on missing file failed: %v", err)
	}

	// Verify real removal error (e.g. target is a non-empty directory) is surfaced.
	desktopPath, err := linuxAutostartFilePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(desktopPath, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := RemoveAutostart("NeoBox"); err == nil {
		t.Fatal("expected error when desktop path is a non-empty directory")
	}
}
