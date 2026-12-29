//go:build !windows

package security

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// getMachineSecret gathers unique host and user credentials on Linux/POSIX:
// /etc/machine-id, /var/lib/dbus/machine-id, UID, home directory, and persisted
// per-user vault entropy.
func getMachineSecret() (string, error) {
	var parts []string

	// 1. System machine ID (systemd / D-Bus)
	hasMachineID := false
	for _, idPath := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if content, err := os.ReadFile(idPath); err == nil {
			id := strings.TrimSpace(string(content))
			if len(id) > 0 {
				parts = append(parts, id)
				hasMachineID = true
				break
			}
		}
	}

	// 2. Hostname fallback: only used if neither /etc/machine-id nor dbus machine-id
	// is present, so DHCP hostname changes on mobile devices cannot break existing keys.
	if !hasMachineID {
		if host, err := os.Hostname(); err == nil && host != "" {
			parts = append(parts, host)
		}
	}

	// 3. User identification (UID + Home directory)
	parts = append(parts, fmt.Sprintf("uid:%d", os.Getuid()))
	home, _ := os.UserHomeDir()
	if home != "" {
		parts = append(parts, home)
	}

	// 4. Per-user private entropy salt with strict 0600 permissions,
	// respecting dataDir and XDG_CONFIG_HOME.
	saltDir := resolveVaultSaltDir(getVaultDataDir(), os.Getenv("XDG_CONFIG_HOME"), home)
	if saltDir != "" {
		salt, err := loadOrCreateVaultEntropy(saltDir)
		if err != nil {
			return "", err
		}
		parts = append(parts, string(salt))
	}

	// Domain separation constant
	parts = append(parts, "NeoBox-Linux-Credential-Storage-v1")

	return strings.Join(parts, "::"), nil
}

// dpapiProtect encrypts data on Linux/POSIX using host/user-bound AES-256-GCM.
func dpapiProtect(data []byte) ([]byte, error) {
	secret, err := getMachineSecret()
	if err != nil {
		return nil, err
	}
	return machineProtectWithSecret(data, secret)
}

// dpapiUnprotect decrypts data on Linux/POSIX using host/user-bound AES-256-GCM.
func dpapiUnprotect(data []byte) ([]byte, error) {
	secret, err := getMachineSecret()
	if err != nil {
		return nil, err
	}
	return machineUnprotectWithSecret(data, secret)
}

// LockMemory pins data in RAM using mlock(2) to prevent swapping to disk on POSIX.
func LockMemory(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if err := unix.Mlock(data); err != nil {
		return fmt.Errorf("mlock failed: %w", err)
	}
	return nil
}

// UnlockMemory releases a region pinned by LockMemory.
func UnlockMemory(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if err := unix.Munlock(data); err != nil {
		return fmt.Errorf("munlock failed: %w", err)
	}
	return nil
}
