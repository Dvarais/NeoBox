package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestNeedsElevationFromSettings(t *testing.T) {
	dir := t.TempDir()
	if needsElevationFromSettings(dir) {
		t.Fatal("missing settings.json should not require elevation")
	}

	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"tunMode":false,"killSwitch":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	if needsElevationFromSettings(dir) {
		t.Fatal("both false should not require elevation")
	}

	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"tunMode":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if !needsElevationFromSettings(dir) {
		t.Fatal("tunMode=true should require elevation")
	}

	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"killSwitch":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if !needsElevationFromSettings(dir) {
		t.Fatal("killSwitch=true should require elevation")
	}
}

func TestRelaunchElevatedWith_ReacquiresMutexOnFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"tunMode":true}`), 0600); err != nil {
		t.Fatal(err)
	}

	var closed, reacquired bool
	h, relaunched, alreadyRunning := relaunchElevatedWith(
		dir,
		101,
		func() bool { return false },
		func(got uintptr) {
			if got == 101 {
				closed = true
			}
		},
		func() error { return errors.New("declined") },
		func() (uintptr, bool) {
			reacquired = true
			return 202, false
		},
	)

	if relaunched {
		t.Fatal("expected relaunched=false when relaunch fails")
	}
	if alreadyRunning {
		t.Fatal("expected alreadyRunning=false when re-acquire succeeds")
	}
	if !closed {
		t.Fatal("expected original mutex handle to be closed before relaunch")
	}
	if !reacquired {
		t.Fatal("expected single-instance mutex to be re-acquired when relaunch fails")
	}
	if h != 202 {
		t.Fatalf("expected re-acquired mutex handle 202, got %d", h)
	}
}

func TestRelaunchElevatedWith_ReportsAlreadyRunningOnReacquire(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"tunMode":true}`), 0600); err != nil {
		t.Fatal(err)
	}

	h, relaunched, alreadyRunning := relaunchElevatedWith(
		dir,
		101,
		func() bool { return false },
		func(uintptr) {},
		func() error { return errors.New("declined") },
		func() (uintptr, bool) { return 0, true },
	)

	if relaunched {
		t.Fatal("expected relaunched=false")
	}
	if !alreadyRunning {
		t.Fatal("expected alreadyRunning=true when another instance took the lock")
	}
	if h != 0 {
		t.Fatalf("expected handle 0, got %d", h)
	}
}
