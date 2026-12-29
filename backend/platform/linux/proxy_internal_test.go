package linux

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProxyCapturesAndRestoresKDE(t *testing.T) {
	origLook := lookProxyPath
	origRun := runProxyCmd
	t.Cleanup(func() {
		lookProxyPath = origLook
		runProxyCmd = origRun
	})

	lookProxyPath = func(file string) (string, error) {
		if file == "kreadconfig5" || file == "kwriteconfig5" {
			return "/usr/bin/" + file, nil
		}
		return "", errors.New("not found")
	}

	var calls []string
	runProxyCmd = func(name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if name == "kreadconfig5" {
			key := args[len(args)-1]
			switch key {
			case "ProxyType":
				return []byte("1\n"), nil
			case "httpProxy":
				return []byte("http://old-http:3128\n"), nil
			case "httpsProxy":
				return []byte("http://old-https:3129\n"), nil
			case "socksProxy":
				return []byte("socks://old-socks:1080\n"), nil
			}
		}
		return nil, nil
	}

	dir := t.TempDir()
	pm := &ProxyManager{}
	pm.SetUserDataDir(dir)

	if err := pm.SetSystemProxy("127.0.0.1:10808"); err != nil {
		t.Fatalf("SetSystemProxy failed: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "proxy-backup.json"))
	if err != nil {
		t.Fatalf("expected backup file to be written: %v", err)
	}
	var backup proxyBackup
	if err := json.Unmarshal(raw, &backup); err != nil {
		t.Fatalf("unmarshal backup: %v", err)
	}
	if backup.KdeType != "1" || backup.KdeProxy != "http://old-http:3128" ||
		backup.KdeHttpsProxy != "http://old-https:3129" || backup.KdeSocksProxy != "socks://old-socks:1080" {
		t.Fatalf("unexpected KDE backup captured: %+v", backup)
	}

	calls = nil
	if err := pm.RestoreSystemProxy(); err != nil {
		t.Fatalf("RestoreSystemProxy failed: %v", err)
	}

	joined := strings.Join(calls, "\n")
	for _, want := range []string{
		"--key ProxyType 1",
		"--key httpProxy http://old-http:3128",
		"--key httpsProxy http://old-https:3129",
		"--key socksProxy socks://old-socks:1080",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected KDE restore call containing %q, got:\n%s", want, joined)
		}
	}
}

func TestProxyBackupWriteErrorSurfaced(t *testing.T) {
	origLook := lookProxyPath
	t.Cleanup(func() { lookProxyPath = origLook })
	lookProxyPath = func(string) (string, error) { return "", errors.New("not found") }

	// Point userDataDir at an existing regular file so MkdirAll fails.
	fileAsDir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(fileAsDir, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}

	pm := &ProxyManager{}
	pm.SetUserDataDir(fileAsDir)
	if err := pm.captureBackup("127.0.0.1:10808"); err == nil {
		t.Fatal("expected captureBackup to return error when backup directory cannot be created")
	}
}
