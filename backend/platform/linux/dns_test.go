//go:build linux

package linux

import (
	"errors"
	"strings"
	"testing"
)

func TestDNSFlushCache(t *testing.T) {
	origLook := lookDNSPath
	origRun := runDNSCmd
	t.Cleanup(func() {
		lookDNSPath = origLook
		runDNSCmd = origRun
	})

	t.Run("no daemon binary installed returns nil", func(t *testing.T) {
		lookDNSPath = func(string) (string, error) { return "", errors.New("not found") }
		if err := (&DNSManager{}).FlushCache(); err != nil {
			t.Fatalf("expected nil when no flush tool installed, got %v", err)
		}
	})

	t.Run("resolvectl succeeds", func(t *testing.T) {
		lookDNSPath = func(name string) (string, error) {
			if name == "resolvectl" {
				return "/usr/bin/resolvectl", nil
			}
			return "", errors.New("not found")
		}
		var called string
		runDNSCmd = func(name string, args ...string) ([]byte, error) {
			called = name + " " + strings.Join(args, " ")
			return nil, nil
		}
		if err := (&DNSManager{}).FlushCache(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if called != "resolvectl flush-caches" {
			t.Fatalf("called %q, want %q", called, "resolvectl flush-caches")
		}
	})

	t.Run("fallback to systemd-resolve", func(t *testing.T) {
		lookDNSPath = func(name string) (string, error) {
			if name == "systemd-resolve" {
				return "/usr/bin/systemd-resolve", nil
			}
			return "", errors.New("not found")
		}
		var called string
		runDNSCmd = func(name string, args ...string) ([]byte, error) {
			called = name + " " + strings.Join(args, " ")
			return nil, nil
		}
		if err := (&DNSManager{}).FlushCache(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if called != "systemd-resolve --flush-caches" {
			t.Fatalf("called %q, want %q", called, "systemd-resolve --flush-caches")
		}
	})

	t.Run("inactive systemd-resolved daemon returns nil", func(t *testing.T) {
		lookDNSPath = func(name string) (string, error) {
			if name == "resolvectl" {
				return "/usr/bin/resolvectl", nil
			}
			return "", errors.New("not found")
		}
		runDNSCmd = func(name string, args ...string) ([]byte, error) {
			return []byte("Failed to flush caches: Unit dbus-org.freedesktop.resolve1.service not found."), errors.New("exit status 1")
		}
		if err := (&DNSManager{}).FlushCache(); err != nil {
			t.Fatalf("expected nil when systemd-resolved is not active, got %v", err)
		}
	})

	t.Run("unexpected failure returns error", func(t *testing.T) {
		lookDNSPath = func(name string) (string, error) {
			if name == "resolvectl" {
				return "/usr/bin/resolvectl", nil
			}
			return "", errors.New("not found")
		}
		runDNSCmd = func(name string, args ...string) ([]byte, error) {
			return []byte("permission denied"), errors.New("exit status 1")
		}
		if err := (&DNSManager{}).FlushCache(); err == nil {
			t.Fatal("expected error on unexpected resolvectl failure")
		}
	})
}
