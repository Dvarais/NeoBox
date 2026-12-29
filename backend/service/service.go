package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"NeoBox/backend/core"
	"NeoBox/backend/i18n"

	"fyne.io/systray"
	sclog "github.com/sagernet/sing-box/log"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type coreController interface {
	Start(configJSON string, logWriter sclog.PlatformWriter) error
	Stop() error
	IsRunning() bool
}

// AppService is the thin Wails binding facade: every exported method on it is
// callable from the frontend. Domain state is partitioned into focused
// sub-services (vpn, tray, settings, subs, updates, conns, logger).
type AppService struct {
	coreManager *core.CoreManager
	userDataDir string

	wailsCtx   context.Context
	wailsCtxMu sync.RWMutex

	stateMu     sync.Mutex
	quitting    bool
	mutexHandle uintptr
	quitOnce    sync.Once

	logger   AppLogger
	vpn      VPNController
	tray     TrayController
	settings SettingsStore
	subs     SubscriptionManager
	updates  UpdateManager
	conns    ConnectionMonitor

	testCore      coreController
	watchdogEpoch uint64
}

func (s *AppService) initLifecycle() {
	s.vpn.lifecycleOnce.Do(func() {
		s.vpn.lifecycleCh = make(chan struct{}, 1)
	})
}

func (s *AppService) acquireLifecycle() {
	s.initLifecycle()
	s.vpn.lifecycleCh <- struct{}{}
}

func (s *AppService) acquireLifecycleCtx(ctx context.Context) bool {
	s.initLifecycle()
	select {
	case s.vpn.lifecycleCh <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *AppService) releaseLifecycle() {
	<-s.vpn.lifecycleCh
}

// NewAppService creates a new AppService instance.
func NewAppService(cm *core.CoreManager, userDataDir string) *AppService {
	svc := &AppService{}
	svc.init(cm, userDataDir)
	return svc
}

var (
	defaultLoggerMu sync.RWMutex
	defaultLogger   *AppLogger
)

func setDefaultLogger(l *AppLogger) {
	defaultLoggerMu.Lock()
	defaultLogger = l
	defaultLoggerMu.Unlock()
}

func logPackage(userDataDir, level, component, format string, args ...interface{}) {
	defaultLoggerMu.RLock()
	l := defaultLogger
	defaultLoggerMu.RUnlock()
	if l != nil {
		l.logf(level, component, format, args...)
		return
	}
	if userDataDir != "" {
		var tmp AppLogger
		tmp.configure(userDataDir, false)
		tmp.logf(level, component, format, args...)
	}
}

func (svc *AppService) init(cm *core.CoreManager, userDataDir string) {
	svc.coreManager = cm
	svc.userDataDir = userDataDir
	svc.logger.configure(userDataDir, false)
	setDefaultLogger(&svc.logger)
	if cm != nil {
		cm.SetWarnLogger(func(format string, args ...interface{}) {
			svc.logWarn("core", format, args...)
		})
	}

	if err := os.MkdirAll(userDataDir, 0755); err != nil {
		svc.logError("init", "Error creating user data dir: %v", err)
	}

	svc.migrateSecretSettings()
	svc.migrateCustomDirect()

	var settings map[string]interface{}
	if err := json.Unmarshal([]byte(svc.GetSettings()), &settings); err == nil {
		if lang, ok := settings["language"].(string); ok {
			i18n.SetLanguage(lang)
		}
		openAtLogin, _ := settings["openAtLogin"].(bool)
		svc.applyAutostart(openAtLogin)
	}

	svc.loadProxyBackup()
	svc.recoverKillSwitch()
}

func (s *AppService) clashAddress() string {
	s.vpn.stateMu.Lock()
	addr := s.vpn.clashAddr
	s.vpn.stateMu.Unlock()
	if addr != "" {
		return addr
	}
	return core.ClashAPIAddr
}

func (s *AppService) setContext(ctx context.Context) {
	s.wailsCtxMu.Lock()
	s.wailsCtx = ctx
	s.wailsCtxMu.Unlock()
	InitNotifications(s.userDataDir)
}

func (s *AppService) context() context.Context {
	s.wailsCtxMu.RLock()
	defer s.wailsCtxMu.RUnlock()
	return s.wailsCtx
}

func (s *AppService) emitSafe(event string, data ...interface{}) {
	if ctx := s.context(); ctx != nil {
		wailsruntime.EventsEmit(ctx, event, data...)
	}
}

func releaseIdleMemory() {
	debug.FreeOSMemory()
}

func (s *AppService) stopLogStream() {
	s.vpn.stateMu.Lock()
	ls := s.vpn.logStream
	s.vpn.logStream = nil
	s.vpn.stateMu.Unlock()
	if ls != nil {
		ls.stopStreaming()
	}
}

func (s *AppService) flushLogStream() {
	s.vpn.stateMu.Lock()
	ls := s.vpn.logStream
	s.vpn.stateMu.Unlock()
	if ls != nil {
		ls.flush()
	}
}

func (s *AppService) logNotice(level, format string, args ...interface{}) {
	s.vpn.stateMu.Lock()
	ls := s.vpn.logStream
	s.vpn.stateMu.Unlock()
	if ls == nil {
		return
	}
	ls.WriteMessage(0, level+" [NeoBox] "+fmt.Sprintf(format, args...))
}

// TrafficStatsPayload represents real-time network throughput and accumulated session bandwidth.
type TrafficStatsPayload struct {
	Up        int64 `json:"up"`
	Down      int64 `json:"down"`
	TotalUp   int64 `json:"totalUp"`
	TotalDown int64 `json:"totalDown"`
}

func (s *AppService) resetSessionTraffic() {
	s.vpn.sessionUp.Store(0)
	s.vpn.sessionDown.Store(0)
}

func (s *AppService) addSessionTraffic(up, down int64) (totalUp, totalDown int64) {
	return s.vpn.sessionUp.Add(up), s.vpn.sessionDown.Add(down)
}

// SessionTraffic reports the running session totals, in bytes, to the frontend.
func (s *AppService) SessionTraffic() map[string]int64 {
	up, down := s.sessionTraffic()
	return map[string]int64{"up": up, "down": down}
}

func (s *AppService) sessionTraffic() (totalUp, totalDown int64) {
	return s.vpn.sessionUp.Load(), s.vpn.sessionDown.Load()
}

// SaveLogsSanitized writes the log text with sensitive IP and credential masks (NBX-192-SEC).
func (s *AppService) SaveLogsSanitized(content string) string {
	return s.SaveLogs(SanitizeLogText(content))
}

// SanitizeLogText masks external IP addresses and credentials for safe export.
func (s *AppService) SanitizeLogText(raw string) string {
	return SanitizeLogText(raw)
}

// SaveLogs writes the provided log text to a timestamped file in the logs directory.
func (s *AppService) SaveLogs(content string) string {
	logsDir := filepath.Join(s.userDataDir, "logs")
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		s.logWarn("logs", "failed to create logs directory: %v", err)
		return ""
	}
	fileName := time.Now().Format("2006-01-02_15-04-05") + ".log"
	filePath := filepath.Join(logsDir, fileName)
	if err := os.WriteFile(filePath, []byte(content), 0600); err != nil {
		s.logWarn("logs", "failed to write log file %s: %v", filePath, err)
		return ""
	}
	return filePath
}

// OpenLogsFolder opens the logs directory using the OS file manager.
func (s *AppService) OpenLogsFolder() error {
	logsDir := filepath.Join(s.userDataDir, "logs")
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		s.logWarn("logs", "failed to create logs directory: %v", err)
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", logsDir)
	case "darwin":
		cmd = exec.Command("open", logsDir)
	default:
		cmd = exec.Command("xdg-open", logsDir)
	}
	if err := cmd.Start(); err != nil {
		s.logWarn("logs", "failed to open logs folder: %v", err)
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}

func generateClashSecret() (string, error) {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("crypto/rand is unavailable: %w", err)
	}
	return hex.EncodeToString(bytes), nil
}

func (s *AppService) setQuitting(quitting bool) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.quitting = quitting
}

func (s *AppService) isQuitting() bool {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.quitting
}

func (s *AppService) quit() {
	s.quitOnce.Do(func() {
		s.setQuitting(true)
		s.setVPNState(VPNStateDisconnecting)
		defer s.setVPNState(VPNStateDisconnected)
		s.stopWatchdog()
		s.vpn.stateMu.Lock()
		if s.vpn.cancelMonitor != nil {
			s.vpn.cancelMonitor()
			s.vpn.cancelMonitor = nil
		}
		s.vpn.stateMu.Unlock()
		s.stopLogStream()
		s.stopGlobalHotkeys()
		s.stopAutoUpdateScheduler()
		if c := s.core(); c != nil {
			if err := c.Stop(); err != nil {
				s.logWarn("service", "core stop on quit failed: %v", err)
			}
		}
		s.setSystemProxy(false)
		s.disableKillSwitch()
		s.tray.mu.Lock()
		started := s.tray.trayStarted
		s.tray.mu.Unlock()
		if started {
			systray.Quit()
		}
	})
}
