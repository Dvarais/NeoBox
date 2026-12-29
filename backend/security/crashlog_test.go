package security

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRotateCrashLogIfNeeded(t *testing.T) {
	dir := t.TempDir()
	logPath := CrashLogPath(dir)
	if err := os.MkdirAll(filepath.Dir(logPath), 0755); err != nil {
		t.Fatal(err)
	}

	// Below limit: must not rotate.
	if err := os.WriteFile(logPath, make([]byte, 128), 0600); err != nil {
		t.Fatal(err)
	}
	rotateCrashLogIfNeeded(logPath)
	if _, err := os.Stat(logPath + ".old"); !os.IsNotExist(err) {
		t.Fatal("small log should not be rotated")
	}

	// Above maxCrashLogSize: must rotate to .old.
	if err := os.WriteFile(logPath, make([]byte, maxCrashLogSize+1), 0600); err != nil {
		t.Fatal(err)
	}
	rotateCrashLogIfNeeded(logPath)
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatal("oversized log should have been moved to .old")
	}
	info, err := os.Stat(logPath + ".old")
	if err != nil {
		t.Fatalf("expected rotated .old file: %v", err)
	}
	if info.Size() != maxCrashLogSize+1 {
		t.Fatalf("rotated file size = %d, want %d", info.Size(), maxCrashLogSize+1)
	}
}
