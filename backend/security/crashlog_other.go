//go:build !windows

package security

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

var crashLogFile *os.File

func isAttachedToTerminal() bool {
	_, err := unix.IoctlGetWinsize(int(os.Stderr.Fd()), unix.TIOCGWINSZ)
	return err == nil
}

func InitCrashLog(path string) error {
	if isAttachedToTerminal() {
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

	fd := int(f.Fd())
	if err := unix.Dup2(fd, 2); err != nil {
		_ = f.Close()
		return fmt.Errorf("failed to redirect stderr: %w", err)
	}
	// Best-effort for stdout: diagnostics printed with fmt.Print* are useful
	// context around a crash, but losing them is not worth failing startup over.
	if err := unix.Dup2(fd, 1); err != nil {
		fmt.Fprintf(f, "[crashlog] warning: failed to redirect stdout: %v\n", err)
	}

	crashLogFile = f
	os.Stderr = f
	os.Stdout = f
	fmt.Fprintf(f, "\n=== NeoBox session started %s (pid %d) ===\n",
		time.Now().Format("2006-01-02 15:04:05"), os.Getpid())
	return nil
}
