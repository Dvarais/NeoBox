package linux_test

import (
	"path/filepath"
	"testing"

	"NeoBox/backend/platform/linux"
)

func TestLinuxPathsCreation(t *testing.T) {
	paths := &linux.PathManager{}
	userData := paths.UserDataDir()
	if userData == "" {
		t.Fatalf("UserDataDir must not be empty")
	}
	resolved := paths.ResolvePath("test.json")
	if filepath.Base(resolved) != "test.json" {
		t.Fatalf("unexpected resolved path: %s", resolved)
	}
}
