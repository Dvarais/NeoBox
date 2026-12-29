package service

import (
	"context"
	"sync"
	"sync/atomic"

	"fyne.io/systray"
)

// VPNController owns the core session state machine, watchdog lifecycle,
// Clash API credentials, selector mapping, and session traffic counters.
type VPNController struct {
	stateMu             sync.Mutex
	vpnState            atomic.Int32
	lifecycleOnce       sync.Once
	lifecycleCh         chan struct{}
	cancelMonitor       context.CancelFunc
	clashSecret         string
	clashAddr           string
	serverLinkToTag     map[string]string
	activeServerLink    string
	killSwitchStuck     bool
	logStream           *logStreamer
	sessionUp           atomic.Int64
	sessionDown         atomic.Int64
	trafficStreamOpened atomic.Bool

	watchdogMu     sync.Mutex
	cancelWatchdog context.CancelFunc
	watchdogDone   chan struct{}
	watchdogLink   string
	watchdogProxy  bool
}

// TrayController owns the system tray icon, menu handles, window visibility,
// and the single dynamic menu event dispatcher.
type TrayController struct {
	mu               sync.Mutex
	windowVisible    bool
	mainHWND         uintptr
	mStatusItem      *systray.MenuItem
	mToggleItem      *systray.MenuItem
	mServersItem     *systray.MenuItem
	mProfilesItem    *systray.MenuItem
	mKillSwitchItem  *systray.MenuItem
	mTunItem         *systray.MenuItem
	mSysProxyItem    *systray.MenuItem
	mRestartItem     *systray.MenuItem
	mDisconnectItem  *systray.MenuItem
	mQuitItem        *systray.MenuItem
	trayServerItems  []*systray.MenuItem
	trayProfileItems []*systray.MenuItem
	trayStarted      bool
	trayIconOn       []byte
	trayIconOff      []byte
	trayConnected    bool
	trayServerName   string
	trayStatusID     string
	trayStatusArgs   []interface{}

	dynOnce   sync.Once
	dynSyncCh chan dynMenuSyncReq
	buildMu   sync.Mutex
}

// SettingsStore serialises encrypted/plaintext settings and history disk access
// and abstracts OS autostart registration for test isolation.
type SettingsStore struct {
	fileMu    sync.Mutex
	autostart autostartDriver
}

// SubscriptionManager owns background subscription auto-update scheduling.
type SubscriptionManager struct {
	mu               sync.Mutex
	cancelAutoUpdate context.CancelFunc
}

// UpdateManager guards in-app update checks and prevents concurrent downloads.
type UpdateManager struct {
	updating atomic.Bool
}

// ConnectionMonitor encapsulates Clash API connection snapshot queries.
type ConnectionMonitor struct{}

// RuntimeHost exposes Go-only process/lifecycle operations for main.go without
// polluting the Wails JS binding surface on AppService.
type RuntimeHost struct {
	svc *AppService
}

// NewRuntimeHost returns a Go-only lifecycle facade wrapping svc.
func NewRuntimeHost(svc *AppService) *RuntimeHost {
	return &RuntimeHost{svc: svc}
}

func (h *RuntimeHost) SetContext(ctx context.Context)  { h.svc.setContext(ctx) }
func (h *RuntimeHost) SetMutexHandle(handle uintptr)   { h.svc.setMutexHandle(handle) }
func (h *RuntimeHost) MutexHandle() uintptr            { return h.svc.mutexHandleValue() }
func (h *RuntimeHost) SetWindowVisible(visible bool)   { h.svc.setWindowVisible(visible) }
func (h *RuntimeHost) InitTray(iconOn, iconOff []byte) { h.svc.initTray(iconOn, iconOff) }
func (h *RuntimeHost) StartAutoUpdateScheduler()       { h.svc.startAutoUpdateScheduler() }
func (h *RuntimeHost) StopAutoUpdateScheduler()        { h.svc.stopAutoUpdateScheduler() }
func (h *RuntimeHost) IsQuitting() bool                { return h.svc.isQuitting() }
func (h *RuntimeHost) SetQuitting(quitting bool)       { h.svc.setQuitting(quitting) }
func (h *RuntimeHost) SetSystemProxy(enable bool)      { h.svc.setSystemProxy(enable) }
func (h *RuntimeHost) Quit()                           { h.svc.quit() }
func (h *RuntimeHost) GetAppCodename() string          { return h.svc.getAppCodename() }
