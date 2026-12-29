package security

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// maxCrashLogSize caps the log at 1 MiB. On overflow the current file is rotated
// to <name>.old, so a crash loop can never fill up the user's disk while the
// previous session's trace still survives one rotation.
const maxCrashLogSize = 1 << 20

func rotateCrashLogIfNeeded(path string) {
	if info, err := os.Stat(path); err == nil && info.Size() > maxCrashLogSize {
		_ = os.Remove(path + ".old")
		_ = os.Rename(path, path+".old")
	}
}

// CrashLogPath returns the standard location of the crash log inside the user
// data directory, so callers do not have to agree on the layout separately.
func CrashLogPath(userDataDir string) string {
	return filepath.Join(userDataDir, "logs", "crash.log")
}

// MarkCleanExit records that the process is terminating on purpose. Its absence
// at the end of a session block is precisely what identifies a crash: a session
// that starts and never reports an exit died from a panic (or was killed), and
// any stack trace between the two markers belongs to that session.
func MarkCleanExit(reason string) {
	if crashLogFile == nil {
		return
	}
	fmt.Fprintf(crashLogFile, "=== NeoBox exited cleanly (%s) %s ===\n",
		reason, time.Now().Format("2006-01-02 15:04:05"))
	_ = crashLogFile.Sync()
}
