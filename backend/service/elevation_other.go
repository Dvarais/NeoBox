//go:build !windows

package service

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"

	"NeoBox/backend/platform"
	"NeoBox/backend/security"
)


// InvalidInstanceHandle is the sentinel handle returned when POSIX lock acquisition fails
// (distinct from valid fd 0 when stdin is closed).
const InvalidInstanceHandle = ^uintptr(0)

// IsValidInstanceHandle reports whether h represents an acquired single-instance lock handle.
func IsValidInstanceHandle(h uintptr) bool {
	return h != InvalidInstanceHandle
}

func ExitNow(code uint32) {
	if p := platform.Current(); p != nil && p.Lifecycle() != nil {
		p.Lifecycle().TerminateProcess(int(code))
		return
	}
	os.Exit(int(code))
}

func IsElevated() bool {
	if p := platform.Current(); p != nil && p.Privileges() != nil {
		return p.Privileges().CanRunTUN()
	}
	return os.Geteuid() == 0
}

func (s *AppService) CheckAdmin() bool {
	return IsElevated()
}

func (s *AppService) RequestAdmin() {
	if IsElevated() {
		return
	}

	s.stateMu.Lock()
	hadMutex := IsValidInstanceHandle(s.mutexHandle)
	if hadMutex {
		s.mutexHandle = InvalidInstanceHandle
	}
	s.stateMu.Unlock()
	ReleaseSingleInstanceMutex()

	if err := RelaunchElevated(); err != nil {
		if hadMutex {
			h, already := AcquireSingleInstanceMutex()
			if already {
				s.logInfo("elevation", "another instance acquired the single-instance lock during elevation; exiting")
				s.quit()
				security.MarkCleanExit("another instance is running")
				ExitNow(0)
			}
			s.setMutexHandle(h)
		}
		return
	}

	s.setQuitting(true)
	s.stopWatchdog()
	if s.coreManager != nil {
		_ = s.coreManager.Stop()
	}
	s.setSystemProxy(false)
	s.disableKillSwitch()
	security.MarkCleanExit("relaunch as administrator")
	ExitNow(0)
}

func grantCapabilitiesWith(
	exe string,
	lookPath func(string) (string, error),
	runCmd func(string, ...string) error,
) error {
	if pkexecPath, err := lookPath("pkexec"); err == nil {
		if runErr := runCmd(pkexecPath, "setcap", "cap_net_admin,cap_net_bind_service+eip", exe); runErr != nil {
			return fmt.Errorf("pkexec setcap failed: %w", runErr)
		}
		return nil
	}
	if sudoPath, err := lookPath("sudo"); err == nil {
		if runErr := runCmd(sudoPath, "-n", "setcap", "cap_net_admin,cap_net_bind_service+eip", exe); runErr != nil {
			return fmt.Errorf("sudo -n setcap failed: %w", runErr)
		}
		return nil
	}
	return fmt.Errorf("neither pkexec nor sudo found to grant capabilities")
}

func RelaunchElevated() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	// Persist root permissions ("сохранение root прав") on the binary via setcap.
	// This requires only a single authentication prompt and permanently grants network
	// capabilities so future runs require zero password prompts.
	if err := grantCapabilitiesWith(exe, exec.LookPath, func(name string, args ...string) error {
		return exec.Command(name, args...).Run()
	}); err != nil {
		return fmt.Errorf("failed to grant capabilities: %w", err)
	}

	// Release the flock lockfile before starting the child process so the new
	// instance can acquire the single-instance lock instead of exiting immediately.
	ReleaseSingleInstanceMutex()

	return exec.Command(exe, os.Args[1:]...).Start()
}

func (s *AppService) setMutexHandle(handle uintptr) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.mutexHandle = handle
}

func (s *AppService) mutexHandleValue() uintptr {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.mutexHandle
}

var (
	activeLockMu   sync.Mutex
	activeLockFile *os.File
)

func singleInstanceLockPath() (string, error) {
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	lockName := "neobox.lock"
	if runtimeDir == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			runtimeDir = filepath.Join(home, ".config", "neobox")
		} else {
			runtimeDir = os.TempDir()
			lockName = fmt.Sprintf("neobox-%d.lock", os.Getuid())
		}
	}
	if err := os.MkdirAll(runtimeDir, 0700); err != nil {
		return "", fmt.Errorf("create lock directory %s: %w", runtimeDir, err)
	}
	return filepath.Join(runtimeDir, lockName), nil
}

// ReleaseSingleInstanceMutex unlocks and closes the POSIX lockfile if held.
func ReleaseSingleInstanceMutex() {
	activeLockMu.Lock()
	defer activeLockMu.Unlock()
	if activeLockFile != nil {
		_ = unix.Flock(int(activeLockFile.Fd()), unix.LOCK_UN)
		_ = activeLockFile.Close()
		activeLockFile = nil
	}
}

// AcquireSingleInstanceMutex ensures only one instance runs per user session on Linux/POSIX
// using an exclusive non-blocking lock on a runtime lockfile.
func AcquireSingleInstanceMutex() (uintptr, bool) {
	activeLockMu.Lock()
	defer activeLockMu.Unlock()

	if activeLockFile != nil {
		return activeLockFile.Fd(), false
	}

	lockPath, err := singleInstanceLockPath()
	if err != nil {
		return InvalidInstanceHandle, false
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return InvalidInstanceHandle, false
	}

	err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err != nil {
		_ = f.Close()
		return InvalidInstanceHandle, true // already running
	}
	activeLockFile = f
	return f.Fd(), false
}

