//go:build windows

package windows

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsProxyManagerBackupLifecycle(t *testing.T) {
	dir := t.TempDir()
	pm := &ProxyManager{}
	pm.SetUserDataDir(dir)

	if _, ok := pm.HasBackup(); ok {
		t.Fatal("expected no backup initially")
	}

	// Seed valid backup and reload
	bp := filepath.Join(dir, "proxy-backup.json")
	if err := os.WriteFile(bp, []byte(`{"server":"10.0.0.1:8080","enable":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	pm.LoadBackup()
	b, ok := pm.HasBackup()
	if !ok || b.Server != "10.0.0.1:8080" || b.Enable != 1 {
		t.Fatalf("unexpected loaded backup: %+v ok=%v", b, ok)
	}

	// Corrupt backup should be discarded
	if err := os.WriteFile(bp, []byte(`{corrupt`), 0600); err != nil {
		t.Fatal(err)
	}
	pm2 := &ProxyManager{}
	pm2.SetUserDataDir(dir)
	if _, ok := pm2.HasBackup(); ok {
		t.Fatal("expected corrupt backup to be discarded")
	}
	if _, err := os.Stat(bp); !os.IsNotExist(err) {
		t.Fatal("expected corrupt backup file to be removed")
	}

	// Self-referential backup pointing to NeoBox's own proxy must be rejected and removed
	if err := os.WriteFile(bp, []byte(`{"server":"`+SystemProxyAddr+`","enable":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	pm.LoadBackup()
	if _, ok := pm.HasBackup(); ok {
		t.Fatal("expected self-referential backup to be rejected")
	}
	if _, err := os.Stat(bp); !os.IsNotExist(err) {
		t.Fatal("expected self-referential backup file to be removed")
	}

	// Empty server backup must also be rejected
	if err := os.WriteFile(bp, []byte(`{"server":"","enable":0}`), 0600); err != nil {
		t.Fatal(err)
	}
	pm.LoadBackup()
	if _, ok := pm.HasBackup(); ok {
		t.Fatal("expected empty-server backup to be rejected")
	}
}

func TestWindowsProberICMPLoopbackAndUnreachable(t *testing.T) {
	p := &Prober{}
	rtt := p.Ping("127.0.0.1", 2*time.Second)
	if rtt < 0 || rtt > 1000 {
		t.Fatalf("Prober.Ping(127.0.0.1) = %d, want 0..1000", rtt)
	}
	if got := p.Ping("240.0.0.1", 500*time.Millisecond); got != -1 {
		t.Fatalf("Prober.Ping(240.0.0.1) = %d, want -1", got)
	}
}
