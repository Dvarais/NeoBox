package service

import (
	"NeoBox/backend/core"
	"NeoBox/backend/i18n"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"

	"fyne.io/systray"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// System tray: the icon, its menus and the window-visibility state they reflect.

const shellTrayWaitTimeout = 30 * time.Second

// trayServerLimit caps how many server entries the menu will hold.
const trayServerLimit = 300

type dynMenuKind uint8

const (
	dynMenuServer dynMenuKind = iota + 1
	dynMenuProfile
)

type dynMenuTarget struct {
	item  *systray.MenuItem
	ch    chan struct{}
	kind  dynMenuKind
	value string
}

type dynMenuSyncReq struct {
	kind        dynMenuKind
	removeItems []*systray.MenuItem
	targets     []dynMenuTarget
	ack         chan struct{}
}

// initTray starts the system tray loop in a background goroutine. iconOn is the
// brand icon shown while a session is up; iconOff is its greyed twin.
func (s *AppService) initTray(iconOn, iconOff []byte) {
	s.tray.mu.Lock()
	s.tray.trayIconOn, s.tray.trayIconOff = iconOn, iconOff
	s.tray.mu.Unlock()

	s.ensureDynamicMenuDispatcher()

	go func() {
		iconPath := filepath.Join(s.userDataDir, "icon.ico")
		if _, err := os.Stat(iconPath); os.IsNotExist(err) {
			_ = os.WriteFile(iconPath, iconOn, 0644)
		}

		runtime.LockOSThread()
		waitForShellTrayReady()
		s.tray.mu.Lock()
		s.tray.trayStarted = true
		s.tray.mu.Unlock()

		systray.Run(func() {
			systray.SetIcon(iconOff)
			systray.SetTitle("NeoBox")
			systray.SetTooltip(i18n.T(i18n.TrayTipDisconnected))

			systray.SetOnTapped(func() {
				if s.isWindowVisible() {
					s.hideWindow()
				} else {
					s.BringToFront()
					s.emitSafe("window-restored", nil)
					s.onWindowRestored()
				}
			})

			s.tray.mu.Lock()
			mStatus := systray.AddMenuItem(i18n.T(i18n.TrayStatusDisconnected), i18n.T(i18n.TrayStatusTooltip))
			mStatus.Disable()
			s.tray.mStatusItem = mStatus
			systray.AddSeparator()

			toggleText := i18n.T(i18n.TrayShowWindow)
			if s.tray.windowVisible {
				toggleText = i18n.T(i18n.TrayHideWindow)
			}
			mToggle := systray.AddMenuItem(toggleText, i18n.T(i18n.TrayToggleTooltip))
			s.tray.mToggleItem = mToggle

			mServers := systray.AddMenuItem(i18n.T(i18n.TraySelectServer), i18n.T(i18n.TraySelectTooltip))
			s.tray.mServersItem = mServers

			mProfiles := systray.AddMenuItem(i18n.T(i18n.TrayProfiles), i18n.T(i18n.TrayProfilesTooltip))
			mProfiles.Hide()
			s.tray.mProfilesItem = mProfiles
			s.tray.mu.Unlock()

			systray.AddSeparator()

			mKillSwitch := systray.AddMenuItemCheckbox(i18n.T(i18n.TrayKillSwitch), i18n.T(i18n.TrayKillSwitchTooltip), false)
			mTun := systray.AddMenuItemCheckbox(i18n.T(i18n.TrayTunMode), i18n.T(i18n.TrayTunModeTooltip), false)
			mSysProxy := systray.AddMenuItemCheckbox(i18n.T(i18n.TraySystemProxy), i18n.T(i18n.TraySystemProxyTooltip), true)

			systray.AddSeparator()

			mRestart := systray.AddMenuItem(i18n.T(i18n.TrayRestart), i18n.T(i18n.TrayRestartTooltip))
			mDisconnect := systray.AddMenuItem(i18n.T(i18n.TrayDisconnect), i18n.T(i18n.TrayDisconnectTooltip))

			systray.AddSeparator()
			mQuit := systray.AddMenuItem(i18n.T(i18n.TrayQuit), i18n.T(i18n.TrayQuitTooltip))

			s.tray.mu.Lock()
			s.tray.mKillSwitchItem = mKillSwitch
			s.tray.mTunItem = mTun
			s.tray.mSysProxyItem = mSysProxy
			s.tray.mRestartItem = mRestart
			s.tray.mDisconnectItem = mDisconnect
			s.tray.mQuitItem = mQuit
			s.tray.mu.Unlock()

			go func() {
				s.rebuildTrayServers()
				s.RebuildTrayProfiles()
				s.rebuildTrayToggles()
			}()

			go func() {
				for {
					select {
					case _, ok := <-mToggle.ClickedCh:
						if !ok {
							return
						}
						if s.isWindowVisible() {
							s.hideWindow()
						} else {
							s.BringToFront()
							s.emitSafe("window-restored", nil)
							s.onWindowRestored()
						}

					case _, ok := <-mKillSwitch.ClickedCh:
						if !ok {
							return
						}
						s.emitSafe("tray-toggle-setting", "killSwitch")

					case _, ok := <-mTun.ClickedCh:
						if !ok {
							return
						}
						s.emitSafe("tray-toggle-setting", "tunMode")

					case _, ok := <-mSysProxy.ClickedCh:
						if !ok {
							return
						}
						s.emitSafe("tray-toggle-setting", "systemProxy")

					case _, ok := <-mRestart.ClickedCh:
						if !ok {
							return
						}
						s.emitSafe("tray-restart", nil)

					case _, ok := <-mDisconnect.ClickedCh:
						if !ok {
							return
						}
						s.emitSafe("tray-toggle-connection", nil)

					case _, ok := <-mQuit.ClickedCh:
						if !ok {
							return
						}
						s.quit()
						wCtxQuit := s.context()
						if wCtxQuit != nil {
							wailsruntime.Quit(wCtxQuit)
						}
						return
					}
				}
			}()
		}, func() {})
	}()
}

// ── Dynamic Menu Dispatcher ──────────────────────────────────────────────────

func (s *AppService) ensureDynamicMenuDispatcher() {
	s.tray.dynOnce.Do(func() {
		s.tray.dynSyncCh = make(chan dynMenuSyncReq, 8)
		clickCh := make(chan dynMenuTarget, 16)
		go s.runDynamicMenuDispatcher(s.tray.dynSyncCh, clickCh)
		go s.runDynamicMenuClicks(clickCh)
	})
}

// runDynamicMenuDispatcher multiplexes clicks across all dynamic server and
// profile menu items in one goroutine via reflect.Select, and owns MenuItem.Remove()
// calls so channel closure never races active receivers.
func (s *AppService) runDynamicMenuDispatcher(syncCh <-chan dynMenuSyncReq, clickCh chan<- dynMenuTarget) {
	var serverTargets []dynMenuTarget
	var profileTargets []dynMenuTarget

	for {
		cases := make([]reflect.SelectCase, 1, 1+len(serverTargets)+len(profileTargets))
		cases[0] = reflect.SelectCase{
			Dir:  reflect.SelectRecv,
			Chan: reflect.ValueOf(syncCh),
		}
		active := make([]dynMenuTarget, 0, len(serverTargets)+len(profileTargets))
		for _, tgt := range serverTargets {
			if tgt.ch == nil {
				continue
			}
			cases = append(cases, reflect.SelectCase{
				Dir:  reflect.SelectRecv,
				Chan: reflect.ValueOf(tgt.ch),
			})
			active = append(active, tgt)
		}
		for _, tgt := range profileTargets {
			if tgt.ch == nil {
				continue
			}
			cases = append(cases, reflect.SelectCase{
				Dir:  reflect.SelectRecv,
				Chan: reflect.ValueOf(tgt.ch),
			})
			active = append(active, tgt)
		}

		chosen, val, recvOK := reflect.Select(cases)
		if chosen == 0 {
			if !recvOK {
				return
			}
			req := val.Interface().(dynMenuSyncReq)
			for _, it := range req.removeItems {
				if it != nil {
					it.Remove()
				}
			}
			switch req.kind {
			case dynMenuServer:
				serverTargets = append([]dynMenuTarget(nil), req.targets...)
			case dynMenuProfile:
				profileTargets = append([]dynMenuTarget(nil), req.targets...)
			}
			if req.ack != nil {
				close(req.ack)
			}
			continue
		}

		target := active[chosen-1]
		if !recvOK {
			if target.kind == dynMenuServer {
				serverTargets = removeTargetByChan(serverTargets, target.ch)
			} else {
				profileTargets = removeTargetByChan(profileTargets, target.ch)
			}
			continue
		}

		select {
		case clickCh <- target:
		default:
		}
	}
}

func (s *AppService) runDynamicMenuClicks(clickCh <-chan dynMenuTarget) {
	for target := range clickCh {
		switch target.kind {
		case dynMenuServer:
			s.selectAndConnectServer(target.value)
		case dynMenuProfile:
			s.emitSafe("tray-profile-selected", target.value)
		}
	}
}

func (s *AppService) syncDynamicMenu(kind dynMenuKind, removeItems []*systray.MenuItem, targets []dynMenuTarget) {
	s.ensureDynamicMenuDispatcher()
	ack := make(chan struct{})
	s.tray.dynSyncCh <- dynMenuSyncReq{
		kind:        kind,
		removeItems: removeItems,
		targets:     targets,
		ack:         ack,
	}
	<-ack
}

func removeTargetByChan(list []dynMenuTarget, ch chan struct{}) []dynMenuTarget {
	out := make([]dynMenuTarget, 0, len(list))
	for _, tgt := range list {
		if tgt.ch != ch {
			out = append(out, tgt)
		}
	}
	return out
}

// ── Window Visibility ────────────────────────────────────────────────────────

// windowHandleLocked caches the main window handle. Callers must hold tray.mu.
func (s *AppService) windowHandleLocked() uintptr {
	if s.tray.mainHWND == 0 {
		s.tray.mainHWND = FindMainWindow()
	}
	return s.tray.mainHWND
}

func (s *AppService) setWindowVisible(visible bool) {
	s.tray.mu.Lock()
	defer s.tray.mu.Unlock()
	s.tray.windowVisible = visible
}

func (s *AppService) isWindowVisible() bool {
	s.tray.mu.Lock()
	defer s.tray.mu.Unlock()

	hwnd := s.windowHandleLocked()
	if hwnd == 0 {
		return s.tray.windowVisible
	}
	return checkWindowVisibleOS(hwnd)
}

func (s *AppService) hideWindow() {
	wCtx := s.context()
	if wCtx == nil {
		return
	}
	wailsruntime.WindowHide(wCtx)
	s.markWindowHidden()
	s.onWindowHidden()
}

func (s *AppService) markWindowShown() {
	s.tray.mu.Lock()
	defer s.tray.mu.Unlock()
	s.tray.windowVisible = true
	if s.tray.mToggleItem != nil {
		s.tray.mToggleItem.SetTitle(i18n.T(i18n.TrayHideWindow))
	}
}

func (s *AppService) markWindowHidden() {
	s.tray.mu.Lock()
	defer s.tray.mu.Unlock()
	s.tray.windowVisible = false
	if s.tray.mToggleItem != nil {
		s.tray.mToggleItem.SetTitle(i18n.T(i18n.TrayShowWindow))
	}
}

func (s *AppService) onWindowRestored() {
	s.flushLogStream()

	if !s.coreManager.IsRunning() {
		return
	}
	totalUp, totalDown := s.sessionTraffic()
	s.emitSafe("traffic-stats", TrafficStatsPayload{
		Up:        0,
		Down:      0,
		TotalUp:   totalUp,
		TotalDown: totalDown,
	})
}

// NotifyWindowHidden is called from the frontend when the window is hidden.
func (s *AppService) NotifyWindowHidden() {
	s.markWindowHidden()
	s.onWindowHidden()
}

func (s *AppService) onWindowHidden() {
	s.emitSafe("window-hidden", nil)
	releaseIdleMemory()
}

// NotifyWindowShown is called from the frontend when the window is shown.
func (s *AppService) NotifyWindowShown() {
	if !s.isWindowVisible() {
		return
	}
	s.markWindowShown()
	s.emitSafe("window-restored", nil)
	s.onWindowRestored()
}

// BringToFront forces the application window to the foreground and focuses it.
func (s *AppService) BringToFront() {
	wCtx := s.context()
	if wCtx == nil {
		return
	}
	wailsruntime.WindowShow(wCtx)
	wailsruntime.WindowUnminimise(wCtx)
	wailsruntime.WindowSetAlwaysOnTop(wCtx, true)
	wailsruntime.WindowSetAlwaysOnTop(wCtx, false)
	s.markWindowShown()
}

// ── Connection Presentation ──────────────────────────────────────────────────

func (s *AppService) setTrayConnected(connected bool, serverName string) {
	if connected {
		s.setTrayStatus(i18n.TrayStatusConnected, serverName)
	} else {
		s.setTrayStatus(i18n.TrayStatusDisconnected)
	}

	s.tray.mu.Lock()
	s.tray.trayConnected = connected
	s.tray.trayServerName = serverName
	icon := s.tray.trayIconOff
	if connected {
		icon = s.tray.trayIconOn
	}
	started := s.tray.trayStarted
	s.tray.mu.Unlock()

	if started && icon != nil {
		systray.SetIcon(icon)
	}
	s.refreshTrayTooltip()
}

func (s *AppService) refreshTrayTooltip() {
	s.tray.mu.Lock()
	connected := s.tray.trayConnected
	name := s.tray.trayServerName
	started := s.tray.trayStarted
	s.tray.mu.Unlock()

	if !started {
		return
	}
	if !connected {
		systray.SetTooltip(i18n.T(i18n.TrayTipDisconnected))
		return
	}
	up, down := s.sessionTraffic()
	systray.SetTooltip(i18n.T(i18n.TrayTipConnected, clipTrayName(name), formatTrayBytes(up), formatTrayBytes(down)))
}

func clipTrayName(name string) string {
	const maxUnits = 60
	units := 0
	for i, r := range name {
		size := utf16.RuneLen(r)
		if size < 0 {
			size = 1
		}
		if units+size > maxUnits {
			return name[:i] + "…"
		}
		units += size
	}
	return name
}

func formatTrayBytes(n int64) string {
	const unit = 1024
	if n < 0 {
		n = 0
	}
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	units := [...]string{"KB", "MB", "GB", "TB", "PB", "EB"}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < len(units)-1; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %s", float64(n)/float64(div), units[exp])
}

func (s *AppService) setTrayStatus(id string, args ...interface{}) {
	s.tray.mu.Lock()
	defer s.tray.mu.Unlock()
	s.tray.trayStatusID = id
	s.tray.trayStatusArgs = args
	if s.tray.mStatusItem != nil {
		s.tray.mStatusItem.SetTitle(i18n.T(id, args...))
	}
}

func (s *AppService) applyLanguage(code string) {
	if i18n.Language() == i18n.Lang(strings.ToUpper(strings.TrimSpace(code))) {
		return
	}
	i18n.SetLanguage(code)
	s.retranslateTray()
}

func (s *AppService) retranslateTray() {
	s.tray.mu.Lock()
	items := []struct {
		item *systray.MenuItem
		id   string
	}{
		{s.tray.mServersItem, i18n.TraySelectServer},
		{s.tray.mProfilesItem, i18n.TrayProfiles},
		{s.tray.mKillSwitchItem, i18n.TrayKillSwitch},
		{s.tray.mTunItem, i18n.TrayTunMode},
		{s.tray.mSysProxyItem, i18n.TraySystemProxy},
		{s.tray.mRestartItem, i18n.TrayRestart},
		{s.tray.mDisconnectItem, i18n.TrayDisconnect},
		{s.tray.mQuitItem, i18n.TrayQuit},
	}
	for _, it := range items {
		if it.item != nil {
			it.item.SetTitle(i18n.T(it.id))
		}
	}

	if s.tray.mToggleItem != nil {
		if s.tray.windowVisible {
			s.tray.mToggleItem.SetTitle(i18n.T(i18n.TrayHideWindow))
		} else {
			s.tray.mToggleItem.SetTitle(i18n.T(i18n.TrayShowWindow))
		}
	}

	if s.tray.mStatusItem != nil && s.tray.trayStatusID != "" {
		s.tray.mStatusItem.SetTitle(i18n.T(s.tray.trayStatusID, s.tray.trayStatusArgs...))
	}
	s.tray.mu.Unlock()

	s.refreshTrayTooltip()
	s.rebuildTrayServers()
}

func (s *AppService) selectAndConnectServer(link string) {
	wCtx := s.context()
	if wCtx == nil {
		return
	}

	s.BringToFront()
	s.NotifyWindowShown()

	settingsJSON := s.GetSettings()
	var settings map[string]interface{}
	_ = json.Unmarshal([]byte(settingsJSON), &settings)

	useSystemProxy, _ := settings["systemProxy"].(bool)

	wailsruntime.EventsEmit(wCtx, "tray-start-reconnect", map[string]interface{}{
		"link":           link,
		"useSystemProxy": useSystemProxy,
	})
}

// ── Dynamic Servers Menu ─────────────────────────────────────────────────────

type traySubscription struct {
	Name    string
	Servers []trayServer
}

type trayServer struct {
	Name string
	Link string
}

var trayProtocolLabels = map[string]string{
	"vless":     "vless:",
	"vmess":     "vmess:",
	"ss":        "ss:",
	"trojan":    "trojan:",
	"tuic":      "tuic:",
	"hysteria2": "hy2:",
	"hysteria":  "hy1:",
	"anytls":    "anytls:",
	"socks":     "socks:",
	"http":      "http:",
	"wireguard": "wg:",
}

func (s *AppService) rebuildTrayServers() {
	s.applyTrayServers(s.loadTrayServers())
}

func (s *AppService) loadTrayServers() []traySubscription {
	s.settings.fileMu.Lock()
	data := s.readSubscriptionsLocked()
	s.settings.fileMu.Unlock()

	if data == nil {
		return nil
	}

	var subs []Subscription
	if err := json.Unmarshal(data, &subs); err != nil {
		return nil
	}

	var grouped []traySubscription
	for _, sub := range subs {
		entry := traySubscription{Name: sub.Name}
		for _, link := range sub.Links {
			label := trayProtocolLabels[core.ProtocolOf(link)]
			entry.Servers = append(entry.Servers, trayServer{
				Name: strings.TrimSpace(label + " " + core.ParseServerName(link)),
				Link: link,
			})
		}
		if len(entry.Servers) > 0 {
			grouped = append(grouped, entry)
		}
	}
	return grouped
}

func (s *AppService) applyTrayServers(subs []traySubscription) {
	s.tray.buildMu.Lock()
	defer s.tray.buildMu.Unlock()

	s.tray.mu.Lock()
	mServers := s.tray.mServersItem
	oldItems := s.tray.trayServerItems
	s.tray.trayServerItems = nil
	s.tray.mu.Unlock()

	if mServers == nil {
		return
	}

	if len(oldItems) > 0 {
		s.syncDynamicMenu(dynMenuServer, oldItems, nil)
	}

	total := 0
	for _, sub := range subs {
		total += len(sub.Servers)
	}

	grouped := len(subs) > 1
	shown := 0
	var newItems []*systray.MenuItem
	var targets []dynMenuTarget

	if total >= 2 {
		autoItem := mServers.AddSubMenuItem("⚡ Auto", core.AutoServerLink)
		newItems = append(newItems, autoItem)
		targets = append(targets, dynMenuTarget{
			item:  autoItem,
			ch:    autoItem.ClickedCh,
			kind:  dynMenuServer,
			value: core.AutoServerLink,
		})
	}
	for _, sub := range subs {
		if shown >= trayServerLimit {
			break
		}
		parent := mServers
		if grouped {
			group := mServers.AddSubMenuItem(sub.Name, sub.Name)
			newItems = append(newItems, group)
			parent = group
		}
		for _, srv := range sub.Servers {
			if shown >= trayServerLimit {
				break
			}
			item := parent.AddSubMenuItem(srv.Name, srv.Link)
			if !grouped {
				newItems = append(newItems, item)
			}
			targets = append(targets, dynMenuTarget{
				item:  item,
				ch:    item.ClickedCh,
				kind:  dynMenuServer,
				value: srv.Link,
			})
			shown++
		}
	}

	if total > shown {
		more := mServers.AddSubMenuItem(i18n.T(i18n.TrayMoreServers, total-shown), "")
		more.Disable()
		newItems = append(newItems, more)
	}

	s.tray.mu.Lock()
	s.tray.trayServerItems = newItems
	s.tray.mu.Unlock()

	s.syncDynamicMenu(dynMenuServer, nil, targets)
}

// ── Dynamic Profiles Menu ────────────────────────────────────────────────────

type trayProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RebuildTrayProfiles re-reads saved profiles and updates the tray submenu.
func (s *AppService) RebuildTrayProfiles() {
	s.applyTrayProfiles(s.loadTrayProfiles())
}

func (s *AppService) loadTrayProfiles() []trayProfile {
	s.settings.fileMu.Lock()
	secrets := s.readSecretSettingsLocked()
	s.settings.fileMu.Unlock()

	raw, ok := secrets["profiles"]
	if !ok {
		return nil
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var profiles []trayProfile
	if err := json.Unmarshal(data, &profiles); err != nil {
		return nil
	}
	return profiles
}

func (s *AppService) applyTrayProfiles(profiles []trayProfile) {
	s.tray.buildMu.Lock()
	defer s.tray.buildMu.Unlock()

	s.tray.mu.Lock()
	mProfiles := s.tray.mProfilesItem
	oldItems := s.tray.trayProfileItems
	s.tray.trayProfileItems = nil
	s.tray.mu.Unlock()

	if mProfiles == nil {
		return
	}

	if len(oldItems) > 0 {
		s.syncDynamicMenu(dynMenuProfile, oldItems, nil)
	}

	if len(profiles) == 0 {
		mProfiles.Hide()
		return
	}
	mProfiles.Show()

	var newItems []*systray.MenuItem
	var targets []dynMenuTarget
	for _, profile := range profiles {
		item := mProfiles.AddSubMenuItem(profile.Name, profile.Name)
		newItems = append(newItems, item)
		targets = append(targets, dynMenuTarget{
			item:  item,
			ch:    item.ClickedCh,
			kind:  dynMenuProfile,
			value: profile.ID,
		})
	}

	s.tray.mu.Lock()
	s.tray.trayProfileItems = newItems
	s.tray.mu.Unlock()

	s.syncDynamicMenu(dynMenuProfile, nil, targets)
}

// ── Quick Toggles ────────────────────────────────────────────────────────────

type trayToggles struct {
	KillSwitch  bool
	TunMode     bool
	SystemProxy bool
}

func (s *AppService) rebuildTrayToggles() {
	s.settings.fileMu.Lock()
	settings := s.readPlainSettingsLocked()
	s.settings.fileMu.Unlock()
	s.applyTrayToggles(trayTogglesFrom(settings))
}

func trayTogglesFrom(settings map[string]interface{}) trayToggles {
	value := func(key string, fallback bool) bool {
		if v, ok := settings[key].(bool); ok {
			return v
		}
		return fallback
	}
	return trayToggles{
		KillSwitch:  value("killSwitch", false),
		TunMode:     value("tunMode", false),
		SystemProxy: value("systemProxy", true),
	}
}

func (s *AppService) applyTrayToggles(t trayToggles) {
	s.tray.mu.Lock()
	defer s.tray.mu.Unlock()

	for _, pair := range []struct {
		item *systray.MenuItem
		on   bool
	}{
		{s.tray.mKillSwitchItem, t.KillSwitch},
		{s.tray.mTunItem, t.TunMode},
		{s.tray.mSysProxyItem, t.SystemProxy},
	} {
		if pair.item == nil {
			continue
		}
		if pair.on {
			pair.item.Check()
		} else {
			pair.item.Uncheck()
		}
	}
}

func parseServerNameFromLink(link string) string {
	return core.ParseServerName(link)
}
