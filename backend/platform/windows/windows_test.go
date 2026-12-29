//go:build windows

package windows_test

import (
	"strings"
	"testing"

	"NeoBox/backend/platform"
	_ "NeoBox/backend/platform"
	winplatform "NeoBox/backend/platform/windows"
)

func TestWindowsPlatformInitialized(t *testing.T) {
	p := platform.Current()
	if p == nil {
		t.Fatalf("expected platform.Current() to be initialized on Windows")
	}
	userData := p.Paths().UserDataDir()
	if !strings.Contains(userData, "AppData") || !strings.Contains(userData, "NeoBox") {
		t.Fatalf("unexpected Windows UserDataDir: %s", userData)
	}
	if err := p.DNS().FlushCache(); err != nil {
		t.Errorf("expected DnsFlushResolverCache to succeed on Windows, got: %v", err)
	}
}

func TestExitNowRunsBeforeExitHook(t *testing.T) {
	t.Cleanup(func() { winplatform.RegisterBeforeExitHook(nil) })

	var order []string
	winplatform.RegisterBeforeExitHook(func() {
		order = append(order, "hook")
	})

	winplatform.ExitNowWith(7, func(code int) {
		order = append(order, "terminate")
		if code != 7 {
			t.Fatalf("expected exit code 7, got %d", code)
		}
	})

	if len(order) != 2 || order[0] != "hook" || order[1] != "terminate" {
		t.Fatalf("expected [hook terminate], got %v", order)
	}
}
