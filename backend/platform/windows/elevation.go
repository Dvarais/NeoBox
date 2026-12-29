//go:build windows

package windows

import (
	"os"
	"sync"

	"golang.org/x/sys/windows"
)

var (
	beforeExitMu   sync.Mutex
	beforeExitHook func()
)

// RegisterBeforeExitHook registers a cleanup callback (such as terminating
// WebView2 child processes) to run immediately before ExitNow terminates the process.
func RegisterBeforeExitHook(fn func()) {
	beforeExitMu.Lock()
	beforeExitHook = fn
	beforeExitMu.Unlock()
}

// IsElevated checks whether the current process has Windows administrator privileges.
func IsElevated() bool {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer token.Close()

	return token.IsElevated()
}

// ExitNow terminates the current process immediately without invoking exiting runtime handlers.
func ExitNow(code int) {
	ExitNowWith(code, func(c int) {
		_ = windows.TerminateProcess(windows.CurrentProcess(), uint32(c))
		os.Exit(c)
	})
}

// ExitNowWith executes the registered before-exit hook and then invokes terminate.
func ExitNowWith(code int, terminate func(int)) {
	beforeExitMu.Lock()
	hook := beforeExitHook
	beforeExitMu.Unlock()
	if hook != nil {
		hook()
	}
	if terminate != nil {
		terminate(code)
	}
}
