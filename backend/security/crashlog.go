//go:build windows

package security

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// crashLogFile keeps the crash log open for the lifetime of the process.
// It must stay reachable: *os.File carries a finalizer that closes the
// underlying Windows handle once the value becomes unreachable, which would
// silently break the redirection installed by InitCrashLog.
var crashLogFile *os.File

// InitCrashLog redirects the process's standard error and standard output into
// path, so that a Go runtime panic leaves a stack trace on disk.
func InitCrashLog(path string) error {
	if consoleProcessCount() >= 2 {
		// Launched from an existing terminal — keep the output in front of the
		// developer instead of hiding it in a file.
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("failed to create crash log directory: %w", err)
	}

	rotateCrashLogIfNeeded(path)

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return fmt.Errorf("failed to open crash log: %w", err)
	}

	handle := windows.Handle(f.Fd())
	if err := windows.SetStdHandle(windows.STD_ERROR_HANDLE, handle); err != nil {
		_ = f.Close()
		return fmt.Errorf("failed to redirect stderr: %w", err)
	}
	// Best-effort for stdout: diagnostics printed with fmt.Print* are useful
	// context around a crash, but losing them is not worth failing startup over.
	_ = windows.SetStdHandle(windows.STD_OUTPUT_HANDLE, handle)

	os.Stderr = f
	os.Stdout = f
	crashLogFile = f

	fmt.Fprintf(f, "\n=== NeoBox session started %s (pid %d) ===\n",
		time.Now().Format("2006-01-02 15:04:05"), os.Getpid())
	return nil
}
