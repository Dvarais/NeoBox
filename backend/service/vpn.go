package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"NeoBox/backend/core"
	"NeoBox/backend/platform"
	"NeoBox/backend/i18n"

	sclog "github.com/sagernet/sing-box/log"
)

// VPN session lifecycle: starting, stopping and monitoring the sing-box core.

// StartXray parses the selected proxy URL and runs sing-box.
// NOTE: settingsJSON is kept for API compatibility but is intentionally ignored —
// settings are always read fresh from disk to prevent stale/empty frontend state
// (e.g., after a DPAPI key change) from launching VPN with wrong configuration.
//
// This is the connection a person asked for, so it opens a new session: the
// traffic totals start from zero. The watchdog reconnects through startCore
// instead — see there.
func (s *AppService) StartXray(link string, settingsJSON string, useSystemProxy bool) map[string]interface{} {
	// Atomic CAS transition Disconnected -> Connecting.
	// Reject concurrent attempts or re-entrancy from rapid UI clicks.
	if !s.casVPNState(VPNStateDisconnected, VPNStateConnecting) {
		current := s.getVPNState()
		return map[string]interface{}{
			"success": false,
			"error":   fmt.Sprintf("cannot start VPN: already %s", current),
		}
	}

	s.acquireLifecycle()
	defer s.releaseLifecycle()

	if s.getVPNState() != VPNStateConnecting {
		return map[string]interface{}{
			"success": false,
			"error":   "connection aborted: disconnect requested during startup",
		}
	}

	res := s.startCore(link, settingsJSON, useSystemProxy, true)
	if success, _ := res["success"].(bool); success {
		// Only transition to Connected if we were not cancelled/disconnected while startCore was running.
		if !s.casVPNState(VPNStateConnecting, VPNStateConnected) {
			// A disconnect was requested concurrently while startCore was finishing. Clean up all resources immediately.
			if err := s.teardownVpnCore(true, true); err != nil {
				s.logWarn("vpn", "teardown after aborted start failed: %v", err)
			}
			return map[string]interface{}{
				"success": false,
				"error":   "connection aborted: disconnect requested during startup",
			}
		}
		// Start watchdog only after session transitions to Connected.
		s.startWatchdog(link, useSystemProxy)
	} else {
		// Startup failed: transition back to Disconnected so the user can retry.
		s.casVPNState(VPNStateConnecting, VPNStateDisconnected)
	}
	return res
}

func (s *AppService) core() coreController {
	if s.testCore != nil {
		return s.testCore
	}
	if s.coreManager != nil {
		return s.coreManager
	}
	return nil
}

// startCore is StartXray with the one decision the watchdog needs to make
// differently: whether this is a new session or the continuation of one.
//
// «За сессию» is the user's session, not the core process's. The watchdog
// restarts the core whenever the link drops, and folding that into StartXray
// meant every automatic recovery silently reset the volume to zero — the tunnel
// had a new process, but for the person watching nothing had ended. So the
// reset moved to the paths a person actually initiates: connecting, and the
// explicit Restart button.
func (s *AppService) startCore(link string, _ string, useSystemProxy bool, newSession bool) map[string]interface{} {
	response := map[string]interface{}{"success": false}

	// 1. Read settings directly from disk (authoritative source)
	var settings core.Settings
	if err := json.Unmarshal([]byte(s.GetSettings()), &settings); err != nil {
		response["error"] = i18n.T(i18n.ErrParseSettings, err)
		return response
	}

	// 1b. Check for admin privileges. TUN mode needs them for the adapter, and the
	// Kill Switch needs them to write Windows Firewall rules. Checking up front
	// means the user gets the existing UAC prompt instead of a connection that
	// silently comes up without the protection they asked for.
	if (settings.TunMode || settings.KillSwitch) && !s.CheckAdmin() {
		response["error"] = "admin_required"
		return response
	}

	// The proxy port is deliberately NOT probed before starting: checking
	// availability and then releasing it leaves a window for another process to
	// take the port. sing-box binds it directly and the bind error is handled
	// below, which makes the check and the acquisition atomic.

	// 2. Parse proxy URL and build candidate list for Clash API selector
	var outbound map[string]interface{}
	var candidates []map[string]interface{}
	var linkToTag map[string]string

	if link == core.AutoServerLink {
		candidates, linkToTag = s.buildCandidates(link, nil)
		if len(candidates) < 2 {
			response["error"] = i18n.T(i18n.ErrNoAutoNodes)
			return response
		}
		// Use the first candidate as the primary template for DNS/direct routing, but instruct
		// GenerateConfigWithCandidates to set selector default to OutboundAutoTag
		outbound = make(map[string]interface{}, len(candidates[0]))
		for k, v := range candidates[0] {
			outbound[k] = v
		}
		outbound["_selector_default"] = core.OutboundAutoTag
	} else {
		var err error
		outbound, err = core.ParseProxyLink(link)
		if err != nil {
			response["error"] = i18n.T(i18n.ErrParseLink, err)
			return response
		}
		// 2b. Build candidate list and link-to-tag mapping for Clash API selector
		candidates, linkToTag = s.buildCandidates(link, outbound)
	}

	// 3. Generate configuration
	// Generate a fresh per-session Clash API secret to prevent other local
	// processes from controlling the VPN core via the unauthenticated API.
	secret, err := generateClashSecret()
	if err != nil {
		// Connecting anyway would expose the Clash API to every local process.
		response["error"] = i18n.T(i18n.ErrSecretGeneration, err)
		return response
	}
	s.vpn.stateMu.Lock()
	s.vpn.clashSecret = secret
	s.vpn.stateMu.Unlock()

	cachePath := filepath.Join(s.userDataDir, "cache.db")
	config, err := core.GenerateConfigWithCandidates(candidates, outbound, settings, useSystemProxy, cachePath, secret)
	if err != nil {
		response["error"] = i18n.T(i18n.ErrGenerateConfig, err)
		return response
	}

	configBytes, err := json.Marshal(config)
	if err != nil {
		response["error"] = i18n.T(i18n.ErrSerializeConfig, err)
		return response
	}

	// 4. Start core manager
	// Read wailsCtx under its lock: SetContext may write it concurrently.
	var logWriter sclog.PlatformWriter
	wCtx := s.context()
	if wCtx != nil {
		// A previous session's streamer may still be running — the watchdog
		// reconnects by calling StartXray again — and overwriting the field
		// would strand its goroutine.
		s.stopLogStream()
		// emitSafe re-reads wailsCtx under its own lock on every send, so the
		// streamer never captures a context that SetContext may replace.
		ls := newLogStreamer(s.emitSafe, s.isWindowVisible)
		s.vpn.stateMu.Lock()
		s.vpn.logStream = ls
		s.vpn.stateMu.Unlock()
		logWriter = ls
	}

	// A new session starts its traffic counters from zero. A watchdog recovery
	// is not a new session and keeps them running.
	if newSession {
		s.resetSessionTraffic()
	}

	coreCtrl := s.core()
	if coreCtrl == nil {
		s.stopLogStream()
		response["error"] = i18n.T(i18n.ErrStartCore, fmt.Errorf("core manager is not initialized"))
		return response
	}
	if err := coreCtrl.Start(string(configBytes), logWriter); err != nil {
		// The streamer was already running to catch startup output; wind it
		// down so a failed attempt does not leave its goroutine behind.
		s.stopLogStream()
		errMsg := err.Error()
		// Provide a user-friendly message if the proxy port is already in use.
		// This replaces the TOCTOU check with atomic error detection from sing-box itself.
		if strings.Contains(errMsg, "address already in use") || strings.Contains(errMsg, "bind") {
			response["error"] = i18n.T(i18n.ErrPortBusy, core.ProxyListenPort)
		} else {
			response["error"] = i18n.T(i18n.ErrStartCore, err)
		}
		return response
	}

	// 4b. Enable Firewall Kill Switch if requested in settings.
	//
	// A kill switch that silently failed to arm is worse than none at all: the UI
	// says leaks are impossible while nothing is actually blocking them. So a
	// failure here aborts the connection instead of being discarded.
	if settings.KillSwitch {
		serverHosts := killSwitchTargetHosts(link, outbound, candidates)
		if err := s.enableKillSwitch(serverHosts); err != nil {
			s.logError("killswitch", "failed to arm: %v", err)
			if stopErr := coreCtrl.Stop(); stopErr != nil {
				s.logWarn("vpn", "core stop after killswitch failure failed: %v", stopErr)
			}
			s.stopLogStream()
			s.disableKillSwitch()
			response["error"] = i18n.T(i18n.ErrKillSwitchFailed, err)
			return response
		}
	}

	// 5. Update system proxy registry settings if requested (and not in TUN mode)
	if useSystemProxy && !settings.TunMode {
		s.setSystemProxy(true)
	} else {
		s.setSystemProxy(false)
	}

	// Start background traffic monitoring and record active selector mappings
	s.vpn.stateMu.Lock()
	s.vpn.serverLinkToTag = linkToTag
	s.vpn.activeServerLink = link
	if s.vpn.cancelMonitor != nil {
		s.vpn.cancelMonitor()
	}
	monitorCtx, cancel := context.WithCancel(context.Background())
	s.vpn.cancelMonitor = cancel
	s.vpn.stateMu.Unlock()
	// Каждый монитор подключается к своему ядру впервые — иначе он объявил бы
	// «поток восстановлен» на обычном первом подключении.
	s.vpn.trafficStreamOpened.Store(false)
	go s.startTrafficMonitor(monitorCtx)

	s.setTrayConnected(true, parseServerNameFromLink(link))
	// Notify user via Windows toast when connected (window may be hidden in tray)
	go sendToast(i18n.T(i18n.ToastConnectedTitle), i18n.T(i18n.ToastConnectedBody, parseServerNameFromLink(link)))

	// Tell the UI the session is up. It used to infer this by matching
	// "sing-box started" in the log stream, which tied the connected state to
	// the core's log level — and to the UI receiving a line it does not
	// otherwise need. Every start path (including the watchdog's reconnect)
	// comes through here, so this is both the earlier and the surer signal.
	if err := platform.Current().DNS().FlushCache(); err != nil {
		s.logWarn("dns", "flush cache after start failed: %v", err)
	}
	s.emitSafe("xray-started", nil)

	response["success"] = true
	return response
}

// teardownVpnCore stops the running core, monitoring goroutines, and log streams,
// optionally clearing system proxy and kill switch settings.
func (s *AppService) teardownVpnCore(clearSystemProxy, clearKillSwitch bool) error {
	s.stopWatchdog()
	if clearSystemProxy {
		s.setSystemProxy(false)
	}
	if clearKillSwitch {
		s.disableKillSwitch()
	}
	s.clearSessionState()

	var err error
	if c := s.core(); c != nil {
		err = c.Stop()
	}
	s.stopLogStream()
	if dnsErr := platform.Current().DNS().FlushCache(); dnsErr != nil {
		s.logWarn("dns", "flush cache after teardown failed: %v", dnsErr)
	}
	if clearSystemProxy && clearKillSwitch {
		s.setTrayConnected(false, "")
	}
	s.emitSafe("xray-stopped", nil)
	releaseIdleMemory()
	return err
}

// StopXray stops sing-box and disables system proxy settings.
func (s *AppService) StopXray() map[string]interface{} {
	response := map[string]interface{}{"success": false}

	// [INTERNET SEARCH PATTERN]:
	// Atomic CAS loop guarantees thread-safe transition to Disconnecting
	// and idempotency across rapid repeated clicks or concurrent stop triggers.
	for {
		current := s.getVPNState()
		switch current {
		case VPNStateDisconnected:
			// Already disconnected: return idempotent success without redundant teardown.
			response["success"] = true
			return response
		case VPNStateDisconnecting:
			response["error"] = "vpn is already disconnecting"
			return response
		case VPNStateConnecting, VPNStateConnected, VPNStateReconnecting:
			if s.casVPNState(current, VPNStateDisconnecting) {
				goto executeTeardown
			}
			// If CAS failed due to an interleaved state change, loop and re-evaluate.
		default:
			response["error"] = fmt.Sprintf("invalid vpn state: %s", current)
			return response
		}
	}

executeTeardown:
	s.acquireLifecycle()
	defer s.releaseLifecycle()
	defer s.setVPNState(VPNStateDisconnected)

	if err := s.teardownVpnCore(true, true); err != nil {
		response["error"] = err.Error()
		return response
	}

	// Notify user via Windows toast on disconnect
	go sendToast(i18n.T(i18n.ToastDisconnectedTitle), i18n.T(i18n.ToastDisconnectedBody))

	response["success"] = true
	return response
}

// RestartXray restarts the VPN core without disturbing the system proxy backup.
// Unlike calling StopXray + StartXray separately, this preserves the proxy backup
// state so the user's original proxy settings are correctly restored on final disconnect.
func (s *AppService) RestartXray(link string, settingsJSON string, useSystemProxy bool) map[string]interface{} {
	s.acquireLifecycle()
	defer s.releaseLifecycle()

	for {
		current := s.getVPNState()
		if current == VPNStateDisconnecting || current == VPNStateConnecting || current == VPNStateReconnecting {
			return map[string]interface{}{
				"success": false,
				"error":   fmt.Sprintf("cannot restart VPN: currently %s", current),
			}
		}
		if s.casVPNState(current, VPNStateReconnecting) {
			break
		}
	}

	if s.getVPNState() != VPNStateReconnecting {
		return map[string]interface{}{
			"success": false,
			"error":   "restart aborted: disconnect requested",
		}
	}

	// Stop watchdog, core and monitor without clearing system proxy or kill switch
	if err := s.teardownVpnCore(false, false); err != nil {
		s.logWarn("vpn", "teardown before restart failed: %v", err)
	}

	// Start fresh session directly while holding Reconnecting state
	res := s.startCore(link, settingsJSON, useSystemProxy, true)
	if ok, _ := res["success"].(bool); ok {
		if !s.casVPNState(VPNStateReconnecting, VPNStateConnected) {
			// Disconnect was requested during restart
			if err := s.teardownVpnCore(true, true); err != nil {
				s.logWarn("vpn", "teardown after aborted restart failed: %v", err)
			}
			return map[string]interface{}{
				"success": false,
				"error":   "restart aborted: disconnect requested",
			}
		}
		s.startWatchdog(link, useSystemProxy)
	} else {
		// Restart failed: transition back to Disconnected
		s.casVPNState(VPNStateReconnecting, VPNStateDisconnected)
	}
	return res
}

// CheckTunStatus checks if the "tun-neobox" network interface is active and up.
func (s *AppService) CheckTunStatus() bool {
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range ifaces {
		if iface.Name == "tun-neobox" {
			return (iface.Flags & net.FlagUp) != 0
		}
	}
	return false
}

// Пауза перед повторной попыткой подключиться к потоку трафика. Начинается с
// той же половины секунды, что раньше стояла одиноким Sleep'ом, и удваивается
// до пяти: поток восстанавливают, а не долбят.
const (
	trafficRetryMin = 500 * time.Millisecond
	trafficRetryMax = 5 * time.Second
)

// startTrafficMonitor keeps the traffic counters fed for as long as the session
// lasts, reconnecting to the sing-box clash_api /traffic stream whenever it
// breaks. The per-session clashSecret goes out as a Bearer token so only NeoBox
// can consume the Clash API.
//
// Раньше это была одна попытка без права на ошибку. Любая осечка — clash_api не
// успел встать за отведённые ему полсекунды, оборвалось соединение, пришёл
// нечитаемый кадр — заканчивала горутину навсегда и молча. Счётчик замирал (а
// в случае стартовой гонки не оживал вовсе), и понять почему было нельзя: в
// журнал не попадало ничего.
//
// Теперь отказ — это пауза, а не конец, и о нём говорят вслух. Заодно исчезла
// сама стартовая гонка: фиксированный Sleep стал первой паузой цикла, а
// проигранная гонка — обычной неудачной попыткой, за которой следует ещё одна.
func (s *AppService) startTrafficMonitor(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			s.logError("vpn", "recovered panic in startTrafficMonitor: %v", r)
		}
	}()

	delay := trafficRetryMin
	attempts := 0
	timer := time.NewTimer(delay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		attempts++
		err := s.streamTraffic(ctx)
		if ctx.Err() != nil {
			// Сессия закончилась — это не отказ, а плановая остановка.
			return
		}

		// Первую неудачу не показываем: подключиться к clash_api раньше, чем
		// он успел открыть порт, — это норма запуска, и жаловаться на неё
		// значит пугать пользователя штатным ходом дел.
		if attempts == 2 {
			s.logNotice("WARN", "traffic stream unavailable, retrying: %v", err)
		}

		delay *= 2
		if delay > trafficRetryMax {
			delay = trafficRetryMax
		}
		timer.Reset(delay)
	}
}

// streamTraffic runs one connection to the /traffic endpoint and returns when
// it ends — because the session was cancelled, or because it broke.
func (s *AppService) streamTraffic(ctx context.Context) error {
	clashAddr := s.clashAddress()
	s.vpn.stateMu.Lock()
	secret := s.vpn.clashSecret
	s.vpn.stateMu.Unlock()

	client := &http.Client{Timeout: 0} // infinite timeout for stream
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+clashAddr+"/traffic", nil)
	if err != nil {
		return err
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("clash api answered %s", resp.Status)
	}

	// Сюда доходят только когда поток действительно открыт. Если это не первое
	// подключение за сессию, о восстановлении сообщаем: пользователь уже видел
	// предупреждение выше и вправе узнать, чем дело кончилось.
	if reconnected := s.vpn.trafficStreamOpened.Swap(true); reconnected {
		s.logNotice("INFO", "traffic stream restored")
	}

	dec := json.NewDecoder(resp.Body)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			var stats struct {
				Up   int64 `json:"up"`
				Down int64 `json:"down"`
			}
			if err := dec.Decode(&stats); err != nil {
				// Поток кончился или сломался — наружу, там решат, ждать ли.
				return err
			}

			// Keep draining the stream regardless of window state — stopping
			// would break the HTTP connection — but fold every sample into the
			// session totals here rather than in JS. The frontend used to sum
			// the per-second speeds itself, which cannot survive a period where
			// no events are delivered at all.
			totalUp, totalDown := s.addSessionTraffic(stats.Up, stats.Down)

			// Подсказка иконки обновляется до проверки видимости, а не после:
			// пока окно в трее, это единственное место, где цифры ещё видно.
			s.refreshTrayTooltip()

			// While the window is hidden nobody can see the speedometer, and
			// every event is a separate ExecuteScript into WebView2. Skip it;
			// onWindowRestored sends one catch-up sample with the totals.
			if !s.isWindowVisible() {
				continue
			}

			// Emit typed stats to the Wails frontend without heap boxing
			s.emitSafe("traffic-stats", TrafficStatsPayload{
				Up:        stats.Up,
				Down:      stats.Down,
				TotalUp:   totalUp,
				TotalDown: totalDown,
			})
		}
	}
}

// flushDNS flushes the OS-level local DNS resolver cache.
func (s *AppService) flushDNS() (bool, error) {
	if err := platform.Current().DNS().FlushCache(); err != nil {
		return false, err
	}
	return true, nil
}
