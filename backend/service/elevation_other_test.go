//go:build !windows

package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSingleInstanceLockReleaseAllowsReacquire(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Cleanup(ReleaseSingleInstanceMutex)

	h1, already1 := AcquireSingleInstanceMutex()
	if already1 || !IsValidInstanceHandle(h1) {
		t.Fatalf("initial AcquireSingleInstanceMutex failed: h=%d already=%v", h1, already1)
	}

	ReleaseSingleInstanceMutex()

	h2, already2 := AcquireSingleInstanceMutex()
	if already2 || !IsValidInstanceHandle(h2) {
		t.Fatalf("re-acquire after ReleaseSingleInstanceMutex failed: h=%d already=%v", h2, already2)
	}
}

func TestIsValidInstanceHandleAllowsFDZero(t *testing.T) {
	if !IsValidInstanceHandle(0) {
		t.Fatal("fd 0 must be treated as a valid POSIX instance handle")
	}
	if IsValidInstanceHandle(InvalidInstanceHandle) {
		t.Fatal("InvalidInstanceHandle must not be treated as valid")
	}
}

func TestSingleInstanceLockPathTempFallbackIncludesUID(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("HOME", "")

	lockPath, err := singleInstanceLockPath()
	if err != nil {
		t.Fatalf("singleInstanceLockPath failed: %v", err)
	}
	wantSuffix := fmt.Sprintf("neobox-%d.lock", os.Getuid())
	if filepath.Base(lockPath) != wantSuffix {
		t.Fatalf("expected temp lock file %q, got %q", wantSuffix, lockPath)
	}
}

func TestGrantCapabilitiesDoesNotFallbackToSudoAfterPkexecCancel(t *testing.T) {
	var ran []string
	err := grantCapabilitiesWith(
		"/usr/bin/neobox",
		func(name string) (string, error) { return "/usr/bin/" + name, nil },
		func(name string, args ...string) error {
			ran = append(ran, name+" "+strings.Join(args, " "))
			return errors.New("user cancelled pkexec")
		},
	)
	if err == nil {
		t.Fatal("expected error when pkexec fails")
	}
	if len(ran) != 1 || !strings.HasPrefix(ran[0], "/usr/bin/pkexec ") {
		t.Fatalf("expected only pkexec to run (no sudo fallback after cancel), ran=%v", ran)
	}

	// When pkexec is not installed, fallback must be non-interactive sudo -n.
	ran = nil
	err = grantCapabilitiesWith(
		"/usr/bin/neobox",
		func(name string) (string, error) {
			if name == "sudo" {
				return "/usr/bin/sudo", nil
			}
			return "", errors.New("not found")
		},
		func(name string, args ...string) error {
			ran = append(ran, name+" "+strings.Join(args, " "))
			return nil
		},
	)
	if err != nil {
		t.Fatalf("expected sudo -n fallback to succeed when pkexec absent, got %v", err)
	}
	if len(ran) != 1 || !strings.Contains(ran[0], " -n setcap ") {
		t.Fatalf("expected non-interactive sudo -n setcap, ran=%v", ran)
	}
}

func TestSetGlobalHotkeysOtherReportsUnsupportedWhenEnabled(t *testing.T) {
	s := newTestService(t)
	if msg := s.SetGlobalHotkeys(false, "Ctrl+Shift+V", "Ctrl+Shift+B"); msg != "" {
		t.Fatalf("disabling hotkeys on non-Windows should return empty string, got %q", msg)
	}
	if msg := s.SetGlobalHotkeys(true, "Ctrl+Shift+V", "Ctrl+Shift+B"); msg == "" {
		t.Fatal("enabling hotkeys on non-Windows must return an explicit reason string")
	}
}
