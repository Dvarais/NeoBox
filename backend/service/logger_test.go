package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppLogger_WritesRotatesAndCapsRing(t *testing.T) {
	dir := t.TempDir()
	var logger AppLogger
	logger.configure(dir, false)

	// Populate more than appLogRingLimit entries to verify ring eviction.
	for i := 0; i < appLogRingLimit+10; i++ {
		logger.logf("INFO", "test", "entry-%04d", i)
	}

	recent := logger.recent()
	if len(recent) != appLogRingLimit {
		t.Fatalf("ring length = %d, want %d", len(recent), appLogRingLimit)
	}
	if !strings.Contains(recent[0], "entry-0010") {
		t.Errorf("oldest kept entry = %q, want entry-0010", recent[0])
	}
	if !strings.Contains(recent[len(recent)-1], "entry-0521") {
		t.Errorf("newest entry = %q, want entry-0521", recent[len(recent)-1])
	}

	logPath := filepath.Join(dir, "logs", "app.log")
	// Force size past appLogMaxBytes and verify rotation to app.log.old.
	oversize := make([]byte, appLogMaxBytes+64)
	for i := range oversize {
		oversize[i] = 'A'
	}
	if err := os.WriteFile(logPath, oversize, 0600); err != nil {
		t.Fatalf("seed oversized log: %v", err)
	}

	logger.logf("WARN", "test", "after-rotation")

	oldPath := logPath + ".old"
	if info, err := os.Stat(oldPath); err != nil || info.Size() <= appLogMaxBytes {
		t.Fatalf("expected rotated %s > %d bytes, err=%v", oldPath, appLogMaxBytes, err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read new log: %v", err)
	}
	if !strings.Contains(string(data), "after-rotation") {
		t.Errorf("new log after rotation missing line: %q", string(data))
	}
}
