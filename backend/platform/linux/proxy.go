package linux

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type ProxyManager struct {
	userDataDir string
}

type proxyBackup struct {
	Server        string `json:"server"`
	GnomeMode     string `json:"gnomeMode,omitempty"`
	GnomeHost     string `json:"gnomeHost,omitempty"`
	GnomePort     string `json:"gnomePort,omitempty"`
	KdeType       string `json:"kdeType,omitempty"`
	KdeProxy      string `json:"kdeProxy,omitempty"`
	KdeHttpsProxy string `json:"kdeHttpsProxy,omitempty"`
	KdeSocksProxy string `json:"kdeSocksProxy,omitempty"`
}

var runProxyCmd = func(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

var lookProxyPath = exec.LookPath

func (m *ProxyManager) SetUserDataDir(dir string) {
	m.userDataDir = dir
}

func (m *ProxyManager) backupPath() string {
	if m.userDataDir == "" {
		return ""
	}
	return filepath.Join(m.userDataDir, "proxy-backup.json")
}

func (m *ProxyManager) SetSystemProxy(addr string) error {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid proxy address %q: %w", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid proxy port %q", portStr)
	}

	if err := m.captureBackup(addr); err != nil {
		return fmt.Errorf("backup system proxy before update: %w", err)
	}

	var errs []error

	// GNOME desktop proxy
	if _, err := lookProxyPath("gsettings"); err == nil {
		cmds := [][]string{
			{"set", "org.gnome.system.proxy", "mode", "manual"},
			{"set", "org.gnome.system.proxy.http", "host", host},
			{"set", "org.gnome.system.proxy.http", "port", strconv.Itoa(port)},
			{"set", "org.gnome.system.proxy.https", "host", host},
			{"set", "org.gnome.system.proxy.https", "port", strconv.Itoa(port)},
		}
		for _, args := range cmds {
			if out, err := runProxyCmd("gsettings", args...); err != nil {
				errs = append(errs, fmt.Errorf("gsettings %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(string(out))))
			}
		}
	}

	// KDE Plasma desktop proxy
	kdeTool := ""
	if _, err := lookProxyPath("kwriteconfig5"); err == nil {
		kdeTool = "kwriteconfig5"
	} else if _, err := lookProxyPath("kwriteconfig6"); err == nil {
		kdeTool = "kwriteconfig6"
	}
	if kdeTool != "" {
		if out, err := runProxyCmd(kdeTool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "ProxyType", "1"); err != nil {
			errs = append(errs, fmt.Errorf("%s ProxyType: %w (%s)", kdeTool, err, strings.TrimSpace(string(out))))
		}
		if out, err := runProxyCmd(kdeTool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "httpProxy", "http://"+addr); err != nil {
			errs = append(errs, fmt.Errorf("%s httpProxy: %w (%s)", kdeTool, err, strings.TrimSpace(string(out))))
		}
	}

	return errors.Join(errs...)
}

func (m *ProxyManager) RestoreSystemProxy() error {
	var backup *proxyBackup
	bp := m.backupPath()
	if bp != "" {
		if data, err := os.ReadFile(bp); err == nil {
			var b proxyBackup
			if json.Unmarshal(data, &b) == nil {
				backup = &b
			}
		}
	}

	var errs []error

	if _, err := lookProxyPath("gsettings"); err == nil {
		mode := "none"
		if backup != nil && backup.GnomeMode != "" && backup.GnomeMode != "manual" {
			mode = backup.GnomeMode
		} else if backup != nil && backup.GnomeMode == "manual" && backup.GnomeHost != "" {
			mode = "manual"
			if out, err := runProxyCmd("gsettings", "set", "org.gnome.system.proxy.http", "host", backup.GnomeHost); err != nil {
				errs = append(errs, fmt.Errorf("gsettings restore http host: %w (%s)", err, strings.TrimSpace(string(out))))
			}
			if backup.GnomePort != "" {
				if out, err := runProxyCmd("gsettings", "set", "org.gnome.system.proxy.http", "port", backup.GnomePort); err != nil {
					errs = append(errs, fmt.Errorf("gsettings restore http port: %w (%s)", err, strings.TrimSpace(string(out))))
				}
			}
		}
		if out, err := runProxyCmd("gsettings", "set", "org.gnome.system.proxy", "mode", mode); err != nil {
			errs = append(errs, fmt.Errorf("gsettings restore mode: %w (%s)", err, strings.TrimSpace(string(out))))
		}
	}

	kdeTool := ""
	if _, err := lookProxyPath("kwriteconfig5"); err == nil {
		kdeTool = "kwriteconfig5"
	} else if _, err := lookProxyPath("kwriteconfig6"); err == nil {
		kdeTool = "kwriteconfig6"
	}
	if kdeTool != "" {
		proxyType := "0"
		if backup != nil && backup.KdeType != "" {
			proxyType = backup.KdeType
		}
		if out, err := runProxyCmd(kdeTool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "ProxyType", proxyType); err != nil {
			errs = append(errs, fmt.Errorf("%s restore ProxyType: %w (%s)", kdeTool, err, strings.TrimSpace(string(out))))
		}
		restoreKDEKey := func(key, val string) {
			if out, err := runProxyCmd(kdeTool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", key, val); err != nil {
				errs = append(errs, fmt.Errorf("%s restore %s: %w (%s)", kdeTool, key, err, strings.TrimSpace(string(out))))
			}
		}
		if backup != nil {
			restoreKDEKey("httpProxy", backup.KdeProxy)
			restoreKDEKey("httpsProxy", backup.KdeHttpsProxy)
			restoreKDEKey("socksProxy", backup.KdeSocksProxy)
		} else {
			restoreKDEKey("httpProxy", "")
		}
	}

	if bp != "" && len(errs) == 0 {
		_ = os.Remove(bp)
	}
	return errors.Join(errs...)
}

func (m *ProxyManager) RecoverSystemProxy(userDataDir string) error {
	if userDataDir != "" {
		m.userDataDir = userDataDir
	}
	bp := m.backupPath()
	if bp == "" {
		return nil
	}
	data, err := os.ReadFile(bp)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read proxy backup: %w", err)
	}
	var b proxyBackup
	if err := json.Unmarshal(data, &b); err != nil {
		_ = os.Remove(bp)
		return fmt.Errorf("corrupt proxy backup removed: %w", err)
	}
	if b.Server != "" {
		if err := m.RestoreSystemProxy(); err != nil {
			return fmt.Errorf("recover system proxy: %w", err)
		}
	}
	if err := os.Remove(bp); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove proxy backup: %w", err)
	}
	return nil
}

func findKDEReadTool() string {
	for _, tool := range []string{"kreadconfig5", "kreadconfig6"} {
		if _, err := lookProxyPath(tool); err == nil {
			return tool
		}
	}
	return ""
}

func (m *ProxyManager) captureBackup(addr string) error {
	bp := m.backupPath()
	if bp == "" {
		return nil
	}
	if _, err := os.Stat(bp); err == nil {
		return nil // already captured prior to NeoBox
	}
	b := proxyBackup{Server: addr}
	if _, err := lookProxyPath("gsettings"); err == nil {
		if out, err := runProxyCmd("gsettings", "get", "org.gnome.system.proxy", "mode"); err == nil {
			b.GnomeMode = strings.Trim(strings.TrimSpace(string(out)), "'\"")
		}
		if out, err := runProxyCmd("gsettings", "get", "org.gnome.system.proxy.http", "host"); err == nil {
			b.GnomeHost = strings.Trim(strings.TrimSpace(string(out)), "'\"")
		}
		if out, err := runProxyCmd("gsettings", "get", "org.gnome.system.proxy.http", "port"); err == nil {
			b.GnomePort = strings.TrimSpace(string(out))
		}
	}
	if kdeRead := findKDEReadTool(); kdeRead != "" {
		readKDE := func(key string) string {
			out, err := runProxyCmd(kdeRead, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", key)
			if err != nil {
				return ""
			}
			return strings.TrimSpace(string(out))
		}
		b.KdeType = readKDE("ProxyType")
		b.KdeProxy = readKDE("httpProxy")
		b.KdeHttpsProxy = readKDE("httpsProxy")
		b.KdeSocksProxy = readKDE("socksProxy")
	}
	data, err := json.Marshal(b)
	if err != nil {
		return fmt.Errorf("marshal proxy backup: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(bp), 0700); err != nil {
		return fmt.Errorf("create proxy backup dir: %w", err)
	}
	if err := os.WriteFile(bp, data, 0600); err != nil {
		return fmt.Errorf("write proxy backup: %w", err)
	}
	return nil
}
