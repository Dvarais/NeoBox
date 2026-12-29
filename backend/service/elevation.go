//go:build windows

package service

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"NeoBox/backend/platform"
	winplatform "NeoBox/backend/platform/windows"
	"NeoBox/backend/security"

	"golang.org/x/sys/windows"
)

// InvalidInstanceHandle is the sentinel handle returned when mutex acquisition fails on Windows.
const InvalidInstanceHandle uintptr = 0

// IsValidInstanceHandle reports whether h represents an acquired single-instance handle.
func IsValidInstanceHandle(h uintptr) bool {
	return h != InvalidInstanceHandle
}

func init() {
	winplatform.RegisterBeforeExitHook(terminateWebViewChildren)
}

// Windows process concerns: elevation and the single-instance mutex.

// ExitNow ends this process without going through ExitProcess.
//
// Returning from main, or calling os.Exit, ends up in runtime.exit →
// ExitProcess — and on the way out Windows calls back into this process.
// WebView2 and the systray each register callbacks through syscall.NewCallback,
// and ExitProcess runs window destruction and DLL detach handlers that reach
// them. By then the Go runtime has torn down the state those callbacks need, so
// the call lands in a runtime that cannot service it:
//
//	fatal error: exitsyscall: syscall frame is no longer valid
//	runtime.exitsyscall() / runtime.cgocallbackg() / runtime.stdcall() / runtime.exit()
//
// The throw happens inside a runtime that is already half gone, so it does not
// end the process either — it wedges it. What is left is a process with no
// windows and a single thread, alive indefinitely, holding its handles and its
// slot in the notification area. Every shutdown in the user's crash log ended
// this way, five out of five, and one of those corpses was still resident an
// hour later.
//
// TerminateProcess takes none of that path: no detach handlers, no window
// destruction, nothing calls back into Go. Callers are responsible for having
// already done everything that has to outlive the process — clearing the system
// proxy, removing the Kill Switch, wiping the keys — because none of it will
// happen after this returns. Nothing does.
func ExitNow(code uint32) {
	if p := platform.Current(); p != nil && p.Lifecycle() != nil {
		p.Lifecycle().TerminateProcess(int(code))
		return
	}

	// WebView2's process tree does not go away on its own, and least of all on
	// this path: TerminateProcess runs no cleanup at all, so the browser process
	// and the GPU process under it would be orphaned every single time. They
	// have to go first, while there is still a process to walk down from.
	terminateWebViewChildren()

	_ = windows.TerminateProcess(windows.CurrentProcess(), code)
	// Not reached: TerminateProcess does not return for the calling process.
	// Present so the compiler sees a terminating path, and as a last resort if
	// the call somehow fails.
	os.Exit(int(code))
}

// IsElevated reports whether this process runs with administrative privileges.
func IsElevated() bool {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}

// CheckAdmin checks if the application runs with administrative/elevated privileges.
func (s *AppService) CheckAdmin() bool {
	return IsElevated()
}

// RelaunchElevated re-launches this executable through the UAC prompt.
//
// The caller must have released the single-instance mutex first: the elevated
// process starts while this one is still alive, and would find the mutex held
// and exit immediately.
//
// A returned error means the elevated process was not started — a declined UAC
// prompt is the ordinary case — and the caller stays responsible for continuing
// unelevated. On success the caller must exit, promptly: two instances are
// running until it does.
func RelaunchElevated() error {
	exePath, err := os.Executable()
	if err != nil {
		return err
	}

	verbPtr, _ := windows.UTF16PtrFromString("runas")
	exePtr, _ := windows.UTF16PtrFromString(exePath)
	dirPtr, _ := windows.UTF16PtrFromString(filepath.Dir(exePath))
	argsPtr, _ := windows.UTF16PtrFromString("")

	return windows.ShellExecute(0, verbPtr, exePtr, argsPtr, dirPtr, windows.SW_SHOWNORMAL)
}

// RequestAdmin triggers self-relaunch with administrative privileges.
//
// This is the runtime path — the user ticking TUN mode in a session that is not
// elevated. The launch-time path lives in main, which decides the same question
// from settings.json before any of this exists; see relaunchElevatedIfNeeded.
func (s *AppService) RequestAdmin() {
	// Release single-instance mutex BEFORE launching the elevated process.
	// This prevents a race condition where the elevated process starts up,
	// finds the mutex is still held by this process, and immediately exits.
	s.stateMu.Lock()
	hasMutex := s.mutexHandle != 0
	oldMutex := s.mutexHandle
	if hasMutex {
		_ = windows.CloseHandle(windows.Handle(oldMutex))
		s.mutexHandle = 0
	}
	s.stateMu.Unlock()

	if err := RelaunchElevated(); err != nil {
		// ShellExecute failed (e.g. user declined UAC). Since we already closed the mutex,
		// we must re-acquire it so this instance remains protected as the single instance.
		if hasMutex {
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

	// The elevated instance is launching. We must release the single-instance
	// mutex IMMEDIATELY so the elevated process can acquire it, and we cannot
	// afford to block: systray.Quit() / full Quit() enter message-loop teardown
	// that can hang (and previously left a zombie process holding the mutex,
	// which blocked the elevated relaunch entirely). So we do only the fast,
	// synchronous cleanup of persistent OS state here, then exit at once.
	s.setQuitting(true)
	s.stopWatchdog()
	if s.coreManager != nil {
		_ = s.coreManager.Stop()
	}
	s.setSystemProxy(false)
	s.disableKillSwitch()
	security.MarkCleanExit("relaunch as administrator")
	// Everything that outlives the process is done above; see ExitNow for why
	// this must not be os.Exit with the UI and the tray already up.
	ExitNow(0)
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

// createMutexSecurityAttributes returns a SECURITY_ATTRIBUTES structure granting
// access to Local System, Administrators, and Interactive Users (current desktop session).
// This eliminates the insecure Everyone (WD) grant while preserving cross-integrity
// (unelevated <-> elevated) mutex visibility for the user's session.
func createMutexSecurityAttributes() *windows.SecurityAttributes {
	sd, err := windows.SecurityDescriptorFromString("D:(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;IU)")
	if err != nil {
		return nil
	}
	sa := &windows.SecurityAttributes{
		SecurityDescriptor: sd,
		InheritHandle:      0,
	}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	return sa
}

func isMutexExisting(name string) bool {
	mutexName, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false
	}
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, mutexName)
	if err == nil {
		_ = windows.CloseHandle(h)
		return true
	}
	if err == windows.ERROR_ACCESS_DENIED {
		return true
	}
	return false
}

// AcquireSingleInstanceMutex creates a Windows named mutex to ensure only one
// instance of NeoBox runs at a time. It uses Global\ (or Local\ fallback) with
// atomic Win32 CreateMutex semantics.
func AcquireSingleInstanceMutex() (uintptr, bool) {
	const globalName = "Global\\NeoBox-SingleInstance-Mutex"
	const localName = "Local\\NeoBox-SingleInstance-Mutex"

	// 1. Try Global\ first (atomic creation or detection if already running)
	h, already := createSingleInstanceMutex(globalName)
	if already {
		return 0, true
	}
	if h != 0 {
		return uintptr(h), false
	}

	// 2. Fallback to Local\ if Global\ creation was denied (unelevated session)
	h, already = createSingleInstanceMutex(localName)
	return uintptr(h), already
}

func createSingleInstanceMutex(name string) (windows.Handle, bool) {
	mutexName, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, false
	}

	sa := createMutexSecurityAttributes()
	handle, err := windows.CreateMutex(sa, false, mutexName)
	if err != nil {
		if err == windows.ERROR_ALREADY_EXISTS {
			if handle != 0 {
				_ = windows.CloseHandle(handle)
			}
			return 0, true
		}
		if err == windows.ERROR_ACCESS_DENIED {
			if handle != 0 {
				_ = windows.CloseHandle(handle)
			}
			// If Global\ creation was denied due to lack of SeCreateGlobalPrivilege,
			// return false so caller can fall back to Local\.
			if strings.HasPrefix(name, "Global\\") {
				return 0, false
			}
			return 0, true
		}
		return 0, false
	}
	return handle, false
}
