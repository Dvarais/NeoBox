package service

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	appLogMaxBytes  = 2 << 20 // 2 MiB
	appLogRingLimit = 512
)

// AppLogger writes structured, timestamped service diagnostics to both a rotating
// file (<userDataDir>/logs/app.log, effective even in windowsgui builds without
// an attached console) and an in-memory ring buffer.
type AppLogger struct {
	mu      sync.Mutex
	logPath string
	ring    []string
	stderr  bool
}

func (l *AppLogger) configure(userDataDir string, alsoStderr bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if userDataDir != "" {
		l.logPath = filepath.Join(userDataDir, "logs", "app.log")
	}
	l.stderr = alsoStderr
}

func (l *AppLogger) logf(level, component, format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	line := fmt.Sprintf("[%s] [%s] [%s] %s",
		time.Now().Format("2006-01-02 15:04:05"), level, component, msg)

	l.mu.Lock()
	if len(l.ring) >= appLogRingLimit {
		copy(l.ring, l.ring[1:])
		l.ring[len(l.ring)-1] = line
	} else {
		l.ring = append(l.ring, line)
	}
	logPath := l.logPath
	useStderr := l.stderr
	l.mu.Unlock()

	if logPath != "" {
		l.appendFile(logPath, line)
	}
	if useStderr {
		_, _ = fmt.Fprintln(os.Stderr, line)
	}
}

func (l *AppLogger) appendFile(path, line string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	if info, err := os.Stat(path); err == nil && info.Size() > appLogMaxBytes {
		_ = os.Remove(path + ".old")
		_ = os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(f, line)
	_ = f.Close()
}

func (l *AppLogger) recent() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.ring))
	copy(out, l.ring)
	return out
}

func (s *AppService) logInfo(component, format string, args ...interface{}) {
	s.logger.logf("INFO", component, format, args...)
}

func (s *AppService) logWarn(component, format string, args ...interface{}) {
	s.logger.logf("WARN", component, format, args...)
}

func (s *AppService) logError(component, format string, args ...interface{}) {
	s.logger.logf("ERROR", component, format, args...)
}
