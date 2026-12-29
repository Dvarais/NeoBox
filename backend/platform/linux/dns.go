//go:build linux

package linux

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type DNSManager struct{}

var (
	lookDNSPath = exec.LookPath
	runDNSCmd   = func(name string, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}
)

func isNoResolvedDaemonOutput(out []byte) bool {
	s := strings.ToLower(string(out))
	return strings.Contains(s, "unit dbus-org.freedesktop.resolve1.service not found") ||
		strings.Contains(s, "unit systemd-resolved.service not found") ||
		strings.Contains(s, "not activated") ||
		strings.Contains(s, "could not activate remote peer") ||
		strings.Contains(s, "system has not been booted with systemd") ||
		strings.Contains(s, "failed to connect to bus")
}

// FlushCache flushes the local DNS resolver cache on Linux via resolvectl or systemd-resolve.
func (d *DNSManager) FlushCache() error {
	attempts := []struct {
		bin  string
		args []string
	}{
		{bin: "resolvectl", args: []string{"flush-caches"}},
		{bin: "systemd-resolve", args: []string{"--flush-caches"}},
	}

	for _, attempt := range attempts {
		if _, err := lookDNSPath(attempt.bin); err != nil {
			continue
		}
		out, err := runDNSCmd(attempt.bin, attempt.args...)
		if err == nil {
			return nil
		}
		if isNoResolvedDaemonOutput(out) {
			return nil
		}
		return fmt.Errorf("%s %s failed: %w (output: %s)", attempt.bin, strings.Join(attempt.args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
