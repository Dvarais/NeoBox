package service

import (
	"context"
	"encoding/json"
	"net"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"NeoBox/backend/core"
)

// Watchdog: detects a dropped tunnel and reconnects, with backoff.

// Watchdog tuning.
//
// The cooldown starts at watchdogInitialBackoff and doubles up to
// watchdogMaxBackoff after every recovery attempt that could not succeed, so a
// machine left without upstream (router down after a power cut, cable pulled)
// is not subjected to an endless 45-second cycle of core teardowns and rebuilds.
const (
	watchdogProbeInterval   = 15 * time.Second
	watchdogFailThreshold   = 3
	watchdogInitialBackoff  = 30 * time.Second
	watchdogMaxBackoff      = 5 * time.Minute
	watchdogUpstreamTimeout = 5 * time.Second

	// Сколько запасных серверов опрашивать за одну попытку и сколько ждать
	// ответа. Опрос идёт параллельно, поэтому цена попытки — один таймаут, а не
	// двенадцать. Потолок нужен из-за подписок на сотни узлов: опрашивать их
	// все значило бы устроить всплеск исходящих соединений ровно в тот момент,
	// когда со связью и так плохо.
	watchdogMaxCandidates    = 12
	watchdogCandidateTimeout = 4 * time.Second

	// Сколько перезапусков ядра подряд считать доказательством того, что дело в
	// сервере, а не в связи.
	//
	// Проверка выше спрашивает у сервера только одно: принимает ли он
	// TCP-соединение. Этого достаточно, чтобы отличить мёртвую сеть от мёртвого
	// узла, но не достаточно, чтобы считать узел рабочим. Сервер, до которого
	// доходит рукопожатие, но через который не идёт трафик, — это не выдуманный
	// случай, а самый частый способ, которым узел перестаёт работать: истёк
	// оплаченный период, DPI научился резать именно этот отпечаток, ключ
	// отозвали. Порт при этом продолжает отвечать.
	//
	// В таком состоянии проверка живости проходит, watchdog доходит до
	// перезапуска, ядро поднимается «успешно» — и через 45 секунд всё
	// повторяется. Переключения не наступало никогда: до него доходило только
	// молчание сервера. Счётчик закрывает эту дыру: два перезапуска подряд, ни
	// один из которых не вернул локальный прокси к жизни, — повод спросить
	// остальные узлы, даже если этот отвечает.
	watchdogFutileRestarts = 2
)

var (
	watchdogInitDelay   = 20 * time.Second
	watchdogProbeTick   = watchdogProbeInterval
	watchdogDialTimeout = 3 * time.Second
	watchdogProxyAddr   = core.ProxyListenAddr
)

func (s *AppService) clearSessionState() {
	s.vpn.stateMu.Lock()
	s.vpn.serverLinkToTag = nil
	s.vpn.activeServerLink = ""
	if s.vpn.cancelMonitor != nil {
		s.vpn.cancelMonitor()
		s.vpn.cancelMonitor = nil
	}
	s.vpn.stateMu.Unlock()
}

// startWatchdog synchronously registers the watchdog context and done channel,
// cancelling and waiting for any prior watchdog before spawning runWatchdog.
func (s *AppService) startWatchdog(link string, useSystemProxy bool) {
	s.vpn.watchdogMu.Lock()
	for s.vpn.cancelWatchdog != nil {
		prevCancel := s.vpn.cancelWatchdog
		prevDone := s.vpn.watchdogDone
		s.vpn.cancelWatchdog = nil
		s.vpn.watchdogDone = nil
		s.vpn.watchdogMu.Unlock()

		prevCancel()
		if prevDone != nil {
			<-prevDone
		}
		s.vpn.watchdogMu.Lock()
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.vpn.cancelWatchdog = cancel
	s.vpn.watchdogDone = done
	s.vpn.watchdogLink = link
	s.vpn.watchdogProxy = useSystemProxy
	s.watchdogEpoch++
	s.vpn.watchdogMu.Unlock()

	go s.runWatchdog(ctx, done, link, useSystemProxy)
}

func (s *AppService) runWatchdog(ctx context.Context, done chan struct{}, link string, useSystemProxy bool) {
	defer close(done)
	// This goroutine drives core restarts, so a panic in it would take the whole
	// application down (the sing-box core shares this process). Record it rather
	// than letting the window disappear silently.
	defer func() {
		if r := recover(); r != nil {
			s.logError("watchdog", "recovered from panic: %v\n%s", r, debug.Stack())
		}
	}()

	// Address of the VPN server itself. It is the only meaningful upstream probe
	// available here: the Kill Switch explicitly allows it, and sing-box keeps it
	// routed outside the tunnel, so it answers exactly when real connectivity is
	// back. A generic probe (8.8.8.8 and friends) would be useless — in TUN mode
	// it goes through the dead tunnel, and under the Kill Switch it is blocked
	// outright.
	upstream := upstreamProbeAddr(link)

	// Give the VPN core time to fully initialise before probing
	initTimer := time.NewTimer(watchdogInitDelay)
	defer initTimer.Stop()
	select {
	case <-initTimer.C:
	case <-ctx.Done():
		return
	}

	failCount := 0
	backoff := watchdogInitialBackoff
	var retryAfter time.Time // zero value == no cooldown in effect
	// Перезапуски ядра подряд, ни один из которых не вернул локальный прокси.
	// Обнуляется, как только прокси ответил, — см. watchdogFutileRestarts.
	futileRestarts := 0
	// Серверы, уже не ответившие в этом цикле. Без этого переключение ходило бы
	// по кругу между мёртвыми узлами. Сбрасывается на успешном подключении:
	// сервер, лежавший час назад, мог подняться.
	tried := map[string]bool{}
	ticker := time.NewTicker(watchdogProbeTick)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			var dialer net.Dialer
			dialCtx, dialCancel := context.WithTimeout(ctx, watchdogDialTimeout)
			conn, err := dialer.DialContext(dialCtx, "tcp", watchdogProxyAddr)
			dialCancel()
			if err == nil {
				_ = conn.Close()
				failCount = 0
				backoff = watchdogInitialBackoff
				retryAfter = time.Time{}
				// Прокси отвечает — значит предыдущий перезапуск (если он был)
				// своё дело сделал, и обвинять текущий сервер не в чем.
				futileRestarts = 0
				// Здесь же забываются прежние неудачи других серверов: с тех пор
				// прошло время, и они могли подняться.
				//
				// Раньше сброс стоял на успехе startCore — то есть на факте
				// «процесс запустился». Это не то же самое, что работающее
				// соединение: на мёртвом узле ядро поднимается прекрасно, и
				// список испробованных обнулялся ровно тогда, когда он нужнее
				// всего. Единственное честное доказательство, что связь есть, —
				// вот эта проба, и сброс принадлежит ей.
				tried = map[string]bool{}
				continue
			}
			failCount++
			if failCount >= watchdogFailThreshold {
				// A previous attempt failed recently — stay quiet until it cools
				// down instead of retrying on every tick.
				if time.Now().Before(retryAfter) {
					continue
				}

				// Do not tear down and rebuild the core while the machine has no
				// upstream at all. Recreating sing-box (TUN adapter, interface
				// monitor, DNS transports) against a dead network cannot succeed,
				// and repeating it is what turns a brief outage into a crash loop.
				s.vpn.watchdogMu.Lock()
				currentLink := s.vpn.watchdogLink
				probeEpoch := s.watchdogEpoch
				s.vpn.watchdogMu.Unlock()
				upstream = upstreamProbeAddr(currentLink)
				serverAnswers := upstream == "" || probeUpstream(ctx, currentLink, upstream)

				// Сменили ли мы узел на этом такте. От этого зависит, считается
				// ли перезапуск ниже началом новой сессии.
				var switchCandidate string
				switched := false

				switch {
				case !serverAnswers:
					// Сервер молчит. Теперь молчание сервера — повод спросить остальных.
					if alt := s.findLiveServer(ctx, currentLink, tried); alt != "" {
						switchCandidate = alt
						switched = true
					} else {
						// Не ответил никто: это отсутствие сети, а не смерть
						// сервера. Переключаться некуда, ждём.
						s.emitSafe("watchdog-waiting")
						retryAfter = time.Now().Add(backoff)
						backoff = nextWatchdogBackoff(backoff)
						continue
					}

				case futileRestarts >= watchdogFutileRestarts:
					// Сервер отвечает на TCP, но перезапуски ядра прокси не
					// вернули. Значит проблема не в связи и не в ядре, а в самом
					// узле — он принимает соединение и ничего через себя не
					// пропускает. Ещё один перезапуск ничего не изменит.
					if alt := s.findLiveServer(ctx, currentLink, tried); alt != "" {
						switchCandidate = alt
						switched = true
					} else {
						s.emitSafe("watchdog-server-dead")
						retryAfter = time.Now().Add(backoff)
						backoff = nextWatchdogBackoff(backoff)
						futileRestarts = 0
						continue
					}
				}

				if !s.acquireLifecycleCtx(ctx) {
					return
				}

				if ctx.Err() != nil || s.getVPNState() == VPNStateDisconnecting || s.getVPNState() == VPNStateDisconnected {
					s.releaseLifecycle()
					return
				}

				// If SwitchServer or startWatchdog updated the active link while we were
				// probing, do not overwrite the user's choice or restart the old server.
				s.vpn.watchdogMu.Lock()
				epochChanged := s.watchdogEpoch != probeEpoch
				savedLink := s.vpn.watchdogLink
				savedProxy := s.vpn.watchdogProxy
				s.vpn.watchdogMu.Unlock()
				if epochChanged {
					failCount = 0
					futileRestarts = 0
					backoff = watchdogInitialBackoff
					retryAfter = time.Time{}
					tried = map[string]bool{}
					s.releaseLifecycle()
					continue
				}

				// Transition to Reconnecting state; refuse to steal state from another lifecycle op.
				if !s.casVPNState(VPNStateConnected, VPNStateReconnecting) {
					state := s.getVPNState()
					s.releaseLifecycle()
					if state == VPNStateDisconnecting || state == VPNStateDisconnected {
						return
					}
					continue
				}

				if switched {
					s.vpn.watchdogMu.Lock()
					s.vpn.watchdogLink = switchCandidate
					s.watchdogEpoch++
					s.vpn.watchdogMu.Unlock()
					savedLink = switchCandidate
					upstream = upstreamProbeAddr(switchCandidate)
					backoff = watchdogInitialBackoff
					futileRestarts = 0
					up, down := s.sessionTraffic()
					s.emitSafe("watchdog-switched", switchCandidate, map[string]int64{"up": up, "down": down})
				}

				failCount = 0
				// Считается здесь, до перезапуска, а не по его итогу: успех
				// startCore говорит лишь о том, что процесс поднялся, а работает
				// ли через него трафик, покажет только проба прокси на следующем
				// такте. Она же счётчик и обнулит.
				futileRestarts++
				s.emitSafe("watchdog-reconnecting")

				// Restart without touching system proxy backup or kill switch
				if c := s.core(); c != nil {
					if stopErr := c.Stop(); stopErr != nil {
						s.logWarn("watchdog", "core stop before reconnect failed: %v", stopErr)
					}
				}
				s.clearSessionState()

				// Verify we haven't been cancelled (disconnected by user) while stopping the core
				if ctx.Err() != nil || s.getVPNState() == VPNStateDisconnecting || s.getVPNState() == VPNStateDisconnected {
					s.clearWatchdogSelf(done)
					s.casVPNState(VPNStateReconnecting, VPNStateDisconnected)
					s.releaseLifecycle()
					return
				}

				// Переподключение к тому же серверу сессию не прерывает: «За
				// сессию» продолжает считать с того же места. А вот переход на
				// другой узел — прерывает.
				res := s.startCore(savedLink, "", savedProxy, switched)
				if ok, _ := res["success"].(bool); ok {
					// Ensure we only transition to Connected if disconnect was not triggered concurrently
					if s.casVPNState(VPNStateReconnecting, VPNStateConnected) {
						s.emitSafe("watchdog-reconnected")
						backoff = watchdogInitialBackoff
						retryAfter = time.Time{}
						s.releaseLifecycle()
					} else {
						// Disconnect was requested while startCore was running: clean up immediately
						s.clearWatchdogSelf(done)
						s.clearSessionState()
						s.setSystemProxy(false)
						s.disableKillSwitch()
						if c := s.core(); c != nil {
							if stopErr := c.Stop(); stopErr != nil {
								s.logWarn("watchdog", "core stop after aborted reconnect failed: %v", stopErr)
							}
						}
						s.stopLogStream()
						s.setTrayConnected(false, "")
						s.releaseLifecycle()
						return
					}
				} else {
					errMsg, _ := res["error"].(string)
					s.emitSafe("watchdog-failed", errMsg)
					s.clearWatchdogSelf(done)
					s.clearSessionState()
					s.setSystemProxy(false)
					s.disableKillSwitch()
					s.setTrayConnected(false, "")
					s.stopLogStream()
					s.casVPNState(VPNStateReconnecting, VPNStateDisconnected)
					s.releaseLifecycle()
					return
				}
			}
		}
	}
}

func (s *AppService) findLiveServer(ctx context.Context, currentLink string, exclude map[string]bool) string {
	exclude[currentLink] = true
	return pickLiveServer(ctx, s.watchdogCandidates(exclude))
}

// switchToLiveServer подбирает работающий сервер взамен текущего и делает его
// текущим. Возвращает выбранную ссылку либо пустую строку, если менять не на
// что.
//
// Текущий сервер попадает в exclude здесь, а не у вызывающего: обе причины
// переключения — молчащий узел и узел, который отвечает, но не пропускает
// трафик, — одинаково означают «на этот возвращаться незачем», и забыть об
// этом в одной из двух веток было бы слишком легко.
func (s *AppService) switchToLiveServer(ctx context.Context, exclude map[string]bool) string {
	s.vpn.watchdogMu.Lock()
	current := s.vpn.watchdogLink
	epoch := s.watchdogEpoch
	s.vpn.watchdogMu.Unlock()

	alt := s.findLiveServer(ctx, current, exclude)
	if alt == "" {
		return ""
	}

	s.vpn.watchdogMu.Lock()
	if s.watchdogEpoch != epoch {
		s.vpn.watchdogMu.Unlock()
		return ""
	}
	s.vpn.watchdogLink = alt
	s.watchdogEpoch++
	s.vpn.watchdogMu.Unlock()

	// Фронтенд закрывает прежнюю сессию в истории, открывает новую и показывает
	// уведомление: подмена сервера обязана быть событием, а не тихой заменой
	// под пользователем.
	//
	// Итоги закрываемой сессии уезжают вместе с событием, а не спрашиваются
	// потом отдельным вызовом: перезапуск ниже обнулит счётчики как раз между
	// событием и таким вопросом, и запись в «Историю» получила бы нули вместо
	// трафика того сервера, на котором он был набран.
	up, down := s.sessionTraffic()
	s.emitSafe("watchdog-switched", alt, map[string]int64{"up": up, "down": down})
	return alt
}

// watchdogCandidates возвращает ссылки, которые имеет смысл попробовать вместо
// переставшего отвечать сервера.
//
// Порядок — тот, в котором серверы лежат в подписках; выбор между ними делает
// не порядок, а опрос: отвечает первый — значит он и ближайший. Замеры пинга
// сюда не годятся, они живут во фронтенде и на момент аварии всё равно
// устарели.
//
// exclude — уже испробованные и не ответившие в этом же цикле, чтобы
// переключение не ходило по кругу между мёртвыми узлами.
func (s *AppService) watchdogCandidates(exclude map[string]bool) []string {
	var subs []Subscription
	if err := json.Unmarshal([]byte(s.GetSubscriptions()), &subs); err != nil {
		return nil
	}

	seen := make(map[string]bool, len(exclude))
	for link := range exclude {
		seen[link] = true
	}

	var out []string
	for _, sub := range subs {
		for _, link := range sub.Links {
			link = strings.TrimSpace(link)
			if link == "" || seen[link] {
				continue
			}
			seen[link] = true
			out = append(out, link)
			if len(out) >= watchdogMaxCandidates {
				return out
			}
		}
	}
	return out
}

// pickLiveServer опрашивает кандидатов параллельно и возвращает ссылку на
// первого ответившего.
//
// Здесь же решается вопрос, который иначе потребовал бы отдельной эвристики:
// умерла сеть или умер сервер. Если не отвечает никто — сеть, и переключаться
// некуда; если ответил хоть кто-то — дело в сервере. Различать по чему-то
// внешнему (пинг до 8.8.8.8) нельзя: в TUN-режиме такой запрос уходит в
// мёртвый туннель, а под Kill Switch блокируется.
func pickLiveServer(ctx context.Context, candidates []string) string {
	if len(candidates) == 0 {
		return ""
	}

	probeCtx, cancel := context.WithTimeout(ctx, watchdogCandidateTimeout)
	defer cancel()

	found := make(chan string, len(candidates))
	var wg sync.WaitGroup

	for _, link := range candidates {
		addr := upstreamProbeAddr(link)
		if addr == "" {
			continue
		}
		wg.Add(1)
		go func(link, addr string) {
			defer wg.Done()
			if core.IsUDPOnly(core.ProtocolOf(link)) {
				host, _, _ := net.SplitHostPort(addr)
				if host == "" {
					host = addr
				}
				if icmpEchoLatency(probeCtx, host, watchdogCandidateTimeout) >= 0 {
					select {
					case found <- link:
					default:
					}
				}
				return
			}
			var dialer net.Dialer
			conn, err := dialer.DialContext(probeCtx, "tcp", addr)
			if err != nil {
				return
			}
			_ = conn.Close()
			// Буфер рассчитан на всех, поэтому отправка не заблокируется даже
			// если победитель уже определён и читать никто не будет.
			select {
			case found <- link:
			default:
			}
		}(link, addr)
	}

	go func() {
		wg.Wait()
		close(found)
	}()

	// Первый ответивший и есть выбор: он же и самый быстрый из доступных.
	for link := range found {
		cancel()
		return link
	}
	return ""
}

// upstreamProbeAddr extracts the VPN server's host:port from a proxy link.
// Returns "" when the link yields no usable address, in which case the watchdog
// falls back to restarting unconditionally (the previous behaviour).
func upstreamProbeAddr(link string) string {
	outbound, err := core.ParseProxyLink(link)
	if err != nil {
		return ""
	}
	// ServerEndpoint, not outbound["server"]: a WireGuard endpoint keeps its
	// address in the first peer, so the direct read yielded nothing for it and
	// the watchdog silently lost its upstream check on every WireGuard node.
	host, port := core.ServerEndpoint(outbound)
	if host == "" || port <= 0 || port > 65535 {
		return ""
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// probeUpstream reports whether the VPN server accepts a direct connection,
// which is the signal that the machine has real connectivity again.
// For TCP protocols, it dials TCP; for UDP-only protocols (WireGuard, TUIC, Hysteria),
// it performs an ICMP echo check.
func probeUpstream(ctx context.Context, link, addr string) bool {
	if link != "" && core.IsUDPOnly(core.ProtocolOf(link)) {
		host, _, _ := net.SplitHostPort(addr)
		if host == "" {
			host = addr
		}
		return icmpEchoLatency(ctx, host, watchdogUpstreamTimeout) >= 0
	}

	dialCtx, cancel := context.WithTimeout(ctx, watchdogUpstreamTimeout)
	defer cancel()

	var dialer net.Dialer
	conn, err := dialer.DialContext(dialCtx, "tcp", addr)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// nextWatchdogBackoff doubles the cooldown up to watchdogMaxBackoff.
func nextWatchdogBackoff(current time.Duration) time.Duration {
	next := current * 2
	if next > watchdogMaxBackoff {
		return watchdogMaxBackoff
	}
	return next
}

// clearWatchdogSelf clears watchdog tracking when runWatchdog exits on its own
// failure path, avoiding a self-wait on its own done channel.
func (s *AppService) clearWatchdogSelf(selfDone chan struct{}) {
	s.vpn.watchdogMu.Lock()
	var cancel context.CancelFunc
	if s.vpn.watchdogDone == selfDone {
		cancel = s.vpn.cancelWatchdog
		s.vpn.cancelWatchdog = nil
		s.vpn.watchdogDone = nil
	}
	s.vpn.watchdogMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// stopWatchdog cancels the running watchdog goroutine and waits for it to exit.
func (s *AppService) stopWatchdog() {
	s.vpn.watchdogMu.Lock()
	cancel := s.vpn.cancelWatchdog
	done := s.vpn.watchdogDone
	s.vpn.cancelWatchdog = nil
	s.vpn.watchdogDone = nil
	s.vpn.watchdogMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}
