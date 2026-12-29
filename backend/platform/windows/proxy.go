//go:build windows

package windows

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	internetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	// SystemProxyAddr is NeoBox's local HTTP/mixed proxy endpoint.
	SystemProxyAddr = "127.0.0.1:10808"
)

// ProxyBackup stores the user's original Windows proxy settings prior to NeoBox
// pointing WinINET at itself.
type ProxyBackup struct {
	Server string `json:"server"`
	Enable uint32 `json:"enable"`
}

type ProxyManager struct {
	mu          sync.Mutex
	userDataDir string
	hasBackup   bool
	backup      ProxyBackup
}

func (m *ProxyManager) SetUserDataDir(dir string) {
	m.mu.Lock()
	m.userDataDir = dir
	m.mu.Unlock()
	m.LoadBackup()
}

func (m *ProxyManager) backupPath() string {
	if m.userDataDir == "" {
		return ""
	}
	return filepath.Join(m.userDataDir, "proxy-backup.json")
}

// LoadBackup reads a persisted proxy-backup.json into memory, discarding corrupt
// or self-referential backups.
func (m *ProxyManager) LoadBackup() {
	m.mu.Lock()
	m.hasBackup = false
	m.backup = ProxyBackup{}
	bp := m.backupPath()
	m.mu.Unlock()
	if bp == "" {
		return
	}
	data, err := os.ReadFile(bp)
	if err != nil {
		return
	}
	var b ProxyBackup
	if err := json.Unmarshal(data, &b); err != nil || b.Server == "" || b.Server == SystemProxyAddr {
		_ = os.Remove(bp)
		return
	}

	m.mu.Lock()
	m.backup = b
	m.hasBackup = true
	m.mu.Unlock()
}

func (m *ProxyManager) HasBackup() (ProxyBackup, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.backup, m.hasBackup
}

func (m *ProxyManager) SetSystemProxy(addr string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open internet settings key: %w", err)
	}
	defer k.Close()

	m.captureBackup(k, addr)
	if err := k.SetDWordValue("ProxyEnable", 1); err != nil {
		return err
	}
	if err := k.SetStringValue("ProxyServer", addr); err != nil {
		return err
	}
	notifyInternetSettingsChanged()
	return nil
}

func (m *ProxyManager) RestoreSystemProxy() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open internet settings key: %w", err)
	}
	defer k.Close()

	m.mu.Lock()
	hasBackup := m.hasBackup
	backup := m.backup
	bp := m.backupPath()
	m.hasBackup = false
	m.backup = ProxyBackup{}
	m.mu.Unlock()

	if hasBackup {
		if err := k.SetStringValue("ProxyServer", backup.Server); err != nil {
			return err
		}
		if err := k.SetDWordValue("ProxyEnable", backup.Enable); err != nil {
			return err
		}
		if bp != "" {
			_ = os.Remove(bp)
		}
		notifyInternetSettingsChanged()
		return nil
	}

	currentServer, _, err := k.GetStringValue("ProxyServer")
	if err == nil && currentServer == SystemProxyAddr {
		if err := k.SetDWordValue("ProxyEnable", 0); err != nil {
			return err
		}
		if err := k.SetStringValue("ProxyServer", ""); err != nil {
			return err
		}
		notifyInternetSettingsChanged()
	}
	return nil
}

func (m *ProxyManager) RecoverSystemProxy(userDataDir string) error {
	if userDataDir != "" {
		m.SetUserDataDir(userDataDir)
	}
	if _, ok := m.HasBackup(); ok {
		return m.RestoreSystemProxy()
	}
	return nil
}

func (m *ProxyManager) captureBackup(k registry.Key, neoboxAddr string) {
	currentServer, _, err := k.GetStringValue("ProxyServer")
	if err != nil || currentServer == "" || currentServer == neoboxAddr {
		return
	}
	currentEnable, _, err := k.GetIntegerValue("ProxyEnable")
	if err != nil {
		return
	}

	m.mu.Lock()
	if m.hasBackup {
		m.mu.Unlock()
		return
	}
	b := ProxyBackup{Server: currentServer, Enable: uint32(currentEnable)}
	m.backup = b
	m.hasBackup = true
	bp := m.backupPath()
	m.mu.Unlock()

	if bp == "" {
		return
	}
	data, err := json.Marshal(b)
	if err != nil {
		return
	}
	_ = writeAtomicProxyFile(bp, data)
}

func writeAtomicProxyFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func notifyInternetSettingsChanged() {
	dllWinInet := windows.NewLazySystemDLL("wininet.dll")
	procInternetSetOption := dllWinInet.NewProc("InternetSetOptionW")
	if procInternetSetOption.Find() == nil {
		_, _, _ = procInternetSetOption.Call(0, 39, 0, 0)
		_, _, _ = procInternetSetOption.Call(0, 37, 0, 0)
	}
}
