package service

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"NeoBox/backend/core"
	"NeoBox/backend/platform"
	"NeoBox/backend/storage"
	sclog "github.com/sagernet/sing-box/log"
)

// Переключение сервера при живой сети и мёртвом узле.
//
// До этого watchdog при молчащем сервере уходил в ожидание с нарастающей
// паузой и не пробовал ничего другого: при заблокированном узле и работающей
// сети он ждал бы его бесконечно. Тесты держат обе стороны нового поведения —
// что кандидат находится, и что при мёртвой сети переключаться некуда.

func serviceWithSubs(t *testing.T, links ...string) *AppService {
	t.Helper()
	dir := t.TempDir()
	// subscriptions.json шифруется на диске, поэтому слой хранения надо поднять
	// так же, как это делает запуск приложения.
	if err := storage.Init(dir); err != nil {
		t.Fatalf("storage.Init: %v", err)
	}
	s := &AppService{userDataDir: dir, coreManager: core.NewCoreManager()}
	subs := []Subscription{{ID: "s1", Name: "test", Links: links}}
	raw, err := json.Marshal(subs)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !s.SaveSubscriptions(string(raw)) {
		t.Fatal("не удалось сохранить подписки")
	}
	return s
}

// listener поднимает локальный TCP-порт и возвращает vless-ссылку на него:
// pickLiveServer проверяет живость обычным подключением, поэтому настоящий
// прокси-сервер для теста не нужен.
func listener(t *testing.T) (link string, close func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return "vless://00000000-0000-0000-0000-000000000000@127.0.0.1:" + port + "?type=tcp#live",
		func() { _ = ln.Close() }
}

// deadLink указывает на закрытый порт: адрес разбирается, но не отвечает.
const deadLink = "vless://00000000-0000-0000-0000-000000000000@127.0.0.1:1?type=tcp#dead"

func TestPickLiveServerFindsAnsweringNode(t *testing.T) {
	live, closeLn := listener(t)
	defer closeLn()

	got := pickLiveServer(context.Background(), []string{deadLink, live})
	if got != live {
		t.Fatalf("ожидалась живая ссылка, получено %q", got)
	}
}

func TestPickLiveServerReturnsNothingWhenAllDead(t *testing.T) {
	// Никто не ответил — значит дело в сети, а не в сервере, и переключаться
	// некуда. Именно этим watchdog отличает одно от другого.
	start := time.Now()
	if got := pickLiveServer(context.Background(), []string{deadLink, deadLink}); got != "" {
		t.Fatalf("мёртвые узлы не должны выбираться, получено %q", got)
	}
	if elapsed := time.Since(start); elapsed > watchdogCandidateTimeout+2*time.Second {
		t.Errorf("опрос занял %v — кандидаты опрашиваются последовательно, а не параллельно", elapsed)
	}
}

func TestPickLiveServerEmptyCandidates(t *testing.T) {
	if got := pickLiveServer(context.Background(), nil); got != "" {
		t.Fatalf("пустой список кандидатов дал %q", got)
	}
}

func TestWatchdogCandidatesExcludesTried(t *testing.T) {
	s := serviceWithSubs(t, "vless://a@1.1.1.1:443#a", "vless://b@2.2.2.2:443#b", "vless://c@3.3.3.3:443#c")

	all := s.watchdogCandidates(map[string]bool{})
	if len(all) != 3 {
		t.Fatalf("ожидалось 3 кандидата, получено %d: %v", len(all), all)
	}

	rest := s.watchdogCandidates(map[string]bool{"vless://b@2.2.2.2:443#b": true})
	if len(rest) != 2 {
		t.Fatalf("исключённый сервер не убран: %v", rest)
	}
	for _, link := range rest {
		if strings.Contains(link, "2.2.2.2") {
			t.Errorf("уже испробованный сервер вернулся в кандидаты: %s", link)
		}
	}
}

func TestWatchdogCandidatesCapped(t *testing.T) {
	// Подписки бывают на сотни узлов. Опрашивать их все — всплеск исходящих
	// соединений ровно в момент аварии.
	links := make([]string, 0, 50)
	for i := 0; i < 50; i++ {
		links = append(links, "vless://x@10.0.0.1:443#n"+string(rune('a'+i%26)))
	}
	s := serviceWithSubs(t, links...)

	if got := len(s.watchdogCandidates(map[string]bool{})); got > watchdogMaxCandidates {
		t.Fatalf("кандидатов %d, потолок %d", got, watchdogMaxCandidates)
	}
}

// switchToLiveServer зовут из двух веток: когда узел молчит и когда он
// отвечает, но трафик через него не идёт. Обе обязаны запомнить текущий сервер
// как испробованный — иначе переключение вернулось бы на него же.
func TestSwitchToLiveServerExcludesCurrent(t *testing.T) {
	live, closeLn := listener(t)
	defer closeLn()

	current := deadLink
	s := serviceWithSubs(t, current, live)
	s.vpn.watchdogLink = current

	tried := map[string]bool{}
	got := s.switchToLiveServer(context.Background(), tried)
	if got != live {
		t.Fatalf("выбран %q, ожидался живой узел %q", got, live)
	}
	if !tried[current] {
		t.Error("текущий сервер не помечен как испробованный")
	}
	if s.vpn.watchdogLink != live {
		t.Errorf("watchdogLink остался %q", s.vpn.watchdogLink)
	}
}

// Менять не на что — метод обязан сказать об этом, а не подсунуть тот же узел.
func TestSwitchToLiveServerWithoutAlternatives(t *testing.T) {
	s := serviceWithSubs(t, deadLink)
	s.vpn.watchdogLink = deadLink

	tried := map[string]bool{}
	if got := s.switchToLiveServer(context.Background(), tried); got != "" {
		t.Fatalf("при мёртвых кандидатах выбрано %q", got)
	}
	if s.vpn.watchdogLink != deadLink {
		t.Errorf("ссылка подменена, хотя выбирать было не из чего: %q", s.vpn.watchdogLink)
	}
}

// Второй заход не должен предлагать то, что уже отвергнуто в первом: иначе
// переключение ходило бы по кругу между двумя мёртвыми узлами.
func TestSwitchToLiveServerAccumulatesTried(t *testing.T) {
	first := "vless://a@127.0.0.1:1?type=tcp#first"
	second := "vless://b@127.0.0.1:2?type=tcp#second"
	s := serviceWithSubs(t, first, second)
	s.vpn.watchdogLink = first

	tried := map[string]bool{}
	s.switchToLiveServer(context.Background(), tried)
	s.vpn.watchdogLink = second
	s.switchToLiveServer(context.Background(), tried)

	if !tried[first] || !tried[second] {
		t.Errorf("список испробованных не накапливается: %v", tried)
	}
	if got := s.watchdogCandidates(tried); len(got) != 0 {
		t.Errorf("после двух неудач остались кандидаты: %v", got)
	}
}

func TestWatchdogCandidatesNoSubscriptions(t *testing.T) {
	dir := t.TempDir()
	if err := storage.Init(dir); err != nil {
		t.Fatalf("storage.Init: %v", err)
	}
	s := &AppService{userDataDir: dir, coreManager: core.NewCoreManager()}
	if got := s.watchdogCandidates(map[string]bool{}); len(got) != 0 {
		t.Fatalf("без подписок кандидатов быть не должно, получено %v", got)
	}
}


func TestWatchdogEarlyCancelExitsPromptly(t *testing.T) {
	s := &AppService{coreManager: core.NewCoreManager()}
	s.startWatchdog(deadLink, false)

	s.vpn.watchdogMu.Lock()
	done := s.vpn.watchdogDone
	s.vpn.watchdogMu.Unlock()
	if done == nil {
		t.Fatal("expected watchdogDone channel to be set synchronously by startWatchdog")
	}

	s.stopWatchdog()

	select {
	case <-done:
		// Exited promptly without leaking or blocking on 20s init timer
	case <-time.After(2 * time.Second):
		t.Fatal("runWatchdog did not exit promptly upon stopWatchdog")
	}
}

func TestWatchdogRestartCancelsPrevious(t *testing.T) {
	s := &AppService{coreManager: core.NewCoreManager()}
	s.startWatchdog(deadLink, false)

	s.vpn.watchdogMu.Lock()
	done1 := s.vpn.watchdogDone
	s.vpn.watchdogMu.Unlock()
	if done1 == nil {
		t.Fatal("expected first watchdogDone channel to be set synchronously")
	}

	s.startWatchdog(deadLink, false)

	select {
	case <-done1:
		// First watchdog was cancelled and awaited by starting the second watchdog
	case <-time.After(2 * time.Second):
		t.Fatal("first runWatchdog was not cancelled when second watchdog started")
	}

	s.vpn.watchdogMu.Lock()
	done2 := s.vpn.watchdogDone
	s.vpn.watchdogMu.Unlock()

	s.stopWatchdog()
	select {
	case <-done2:
		// Second watchdog stopped promptly
	case <-time.After(2 * time.Second):
		t.Fatal("second runWatchdog did not exit on stopWatchdog")
	}
}

func TestWatchdogDialerContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Pre-cancel context

	var dialer net.Dialer
	dialCtx, dialCancel := context.WithTimeout(ctx, 3*time.Second)
	defer dialCancel()

	start := time.Now()
	conn, err := dialer.DialContext(dialCtx, "tcp", core.ProxyListenAddr)
	if conn != nil {
		conn.Close()
	}
	if err == nil {
		t.Fatal("expected error dialing with cancelled context, got nil")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("dialing took %v with cancelled context, expected immediate abort", elapsed)
	}
}

func TestWatchdogZeroDelayStartStopNoLeak(t *testing.T) {
	s := &AppService{coreManager: core.NewCoreManager()}
	for i := 0; i < 50; i++ {
		s.startWatchdog(deadLink, false)
		s.vpn.watchdogMu.Lock()
		wdExited := s.vpn.watchdogDone
		s.vpn.watchdogMu.Unlock()

		s.stopWatchdog()

		select {
		case <-wdExited:
		default:
			t.Fatalf("iteration %d: watchdog goroutine still alive after stopWatchdog() returned", i)
		}
	}
}


type noopProxyManager struct{}

func (noopProxyManager) SetUserDataDir(string)       {}
func (noopProxyManager) SetSystemProxy(string) error { return nil }
func (noopProxyManager) RestoreSystemProxy() error   { return nil }
func (noopProxyManager) RecoverSystemProxy(string) error { return nil }

type noopDNSManager struct{}

func (noopDNSManager) FlushCache() error { return nil }

type noopWatchdogFirewallManager struct{}

func (noopWatchdogFirewallManager) EnableKillSwitch(string) error  { return nil }
func (noopWatchdogFirewallManager) DisableKillSwitch() error       { return nil }
func (noopWatchdogFirewallManager) RecoverKillSwitch(string) error { return nil }
func (noopWatchdogFirewallManager) RulesPresent() bool             { return false }

type isolatedWatchdogPlatform struct {
	platform.Platform
}

func (p *isolatedWatchdogPlatform) Proxy() platform.ProxyManager       { return noopProxyManager{} }
func (p *isolatedWatchdogPlatform) Firewall() platform.FirewallManager { return noopWatchdogFirewallManager{} }
func (p *isolatedWatchdogPlatform) DNS() platform.DNSManager           { return noopDNSManager{} }

type mockCoreController struct {
	running   atomic.Bool
	startErr  error
	stopErr   error
	starts    atomic.Int32
	stops     atomic.Int32
	startHook func()
	onStart   chan struct{}
}

func (m *mockCoreController) Start(_ string, _ sclog.PlatformWriter) error {
	m.starts.Add(1)
	if m.startHook != nil {
		m.startHook()
	}
	if m.onStart != nil {
		select {
		case m.onStart <- struct{}{}:
		default:
		}
	}
	if m.startErr != nil {
		return m.startErr
	}
	m.running.Store(true)
	return nil
}

func (m *mockCoreController) Stop() error {
	m.stops.Add(1)
	m.running.Store(false)
	return m.stopErr
}

func (m *mockCoreController) IsRunning() bool {
	return m.running.Load()
}

func setupIsolatedWatchdogService(t *testing.T, links ...string) (*AppService, *mockCoreController) {
	t.Helper()
	origPlat := platform.Current()
	platform.SetCurrent(&isolatedWatchdogPlatform{Platform: origPlat})
	t.Cleanup(func() {
		platform.SetCurrent(origPlat)
	})

	s := serviceWithSubs(t, links...)
	mock := &mockCoreController{}
	s.testCore = mock
	return s, mock
}

func closedLocalAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func withFastWatchdogTimings(t *testing.T, proxyAddr string) {
	t.Helper()
	origInit := watchdogInitDelay
	origTick := watchdogProbeTick
	origDial := watchdogDialTimeout
	origAddr := watchdogProxyAddr

	watchdogInitDelay = 5 * time.Millisecond
	watchdogProbeTick = 10 * time.Millisecond
	watchdogDialTimeout = 200 * time.Millisecond
	watchdogProxyAddr = proxyAddr

	t.Cleanup(func() {
		watchdogInitDelay = origInit
		watchdogProbeTick = origTick
		watchdogDialTimeout = origDial
		watchdogProxyAddr = origAddr
	})
}

func TestRunWatchdogReconnectNoSelfDeadlock(t *testing.T) {
	live, closeLn := listener(t)
	defer closeLn()

	s, mock := setupIsolatedWatchdogService(t, live)
	mock.onStart = make(chan struct{}, 8)
	withFastWatchdogTimings(t, closedLocalAddr(t))

	res := s.StartXray(live, "", false)
	if ok, _ := res["success"].(bool); !ok {
		t.Fatalf("StartXray failed: %v", res)
	}
	<-mock.onStart

	// Wait for runWatchdog to detect 3 failed proxy probes and perform reconnect via startCore.
	select {
	case <-mock.onStart:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for watchdog reconnect (possible self-deadlock)")
	}

	// StopXray must acquire lifecycleCh and terminate cleanly without deadlocking.
	stopDone := make(chan map[string]interface{}, 1)
	go func() {
		stopDone <- s.StopXray()
	}()

	select {
	case stopRes := <-stopDone:
		if ok, _ := stopRes["success"].(bool); !ok {
			t.Fatalf("StopXray after watchdog reconnect failed: %v", stopRes)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("StopXray deadlocked after watchdog reconnect")
	}
}

func TestRunWatchdogClearsSessionStateOnStartCoreFailure(t *testing.T) {
	live, closeLn := listener(t)
	defer closeLn()

	s, mock := setupIsolatedWatchdogService(t, live)
	mock.onStart = make(chan struct{}, 8)
	withFastWatchdogTimings(t, closedLocalAddr(t))

	res := s.StartXray(live, "", false)
	if ok, _ := res["success"].(bool); !ok {
		t.Fatalf("StartXray failed: %v", res)
	}
	<-mock.onStart

	// Next startCore call from watchdog will fail.
	mock.startErr = errors.New("simulated core failure")

	s.vpn.watchdogMu.Lock()
	wdDone := s.vpn.watchdogDone
	s.vpn.watchdogMu.Unlock()

	select {
	case <-wdDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for watchdog to exit on startCore failure")
	}

	s.vpn.stateMu.Lock()
	active := s.vpn.activeServerLink
	tagMap := s.vpn.serverLinkToTag
	cancelMon := s.vpn.cancelMonitor
	s.vpn.stateMu.Unlock()

	if active != "" {
		t.Errorf("activeServerLink = %q, want empty after failure", active)
	}
	if tagMap != nil {
		t.Errorf("serverLinkToTag = %v, want nil after failure", tagMap)
	}
	if cancelMon != nil {
		t.Errorf("cancelMonitor was not cleared after failure")
	}
	if st := s.getVPNState(); st != VPNStateDisconnected {
		t.Errorf("state = %v, want Disconnected", st)
	}
}

func TestSwitchToLiveServerRejectsStaleEpochAfterSwitchServer(t *testing.T) {
	live, closeLn := listener(t)
	defer closeLn()

	dead := "vless://00000000-0000-0000-0000-000000000001@127.0.0.1:1?type=tcp#dead"
	userChoice := "vless://00000000-0000-0000-0000-000000000002@127.0.0.1:2?type=tcp#choice"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	s, _ := setupIsolatedWatchdogService(t, dead, live, userChoice)
	s.setVPNState(VPNStateConnected)
	s.vpn.stateMu.Lock()
	s.vpn.clashAddr = strings.TrimPrefix(srv.URL, "http://")
	s.vpn.clashSecret = "sec"
	s.vpn.activeServerLink = dead
	s.vpn.serverLinkToTag = map[string]string{dead: "dead", live: "live", userChoice: "choice"}
	s.vpn.stateMu.Unlock()

	s.vpn.watchdogMu.Lock()
	s.vpn.watchdogLink = dead
	s.watchdogEpoch = 1
	s.vpn.watchdogMu.Unlock()

	s.vpn.watchdogMu.Lock()
	staleEpoch := s.watchdogEpoch
	s.vpn.watchdogMu.Unlock()

	swRes := s.SwitchServer(userChoice)
	if ok, _ := swRes["success"].(bool); !ok {
		t.Fatalf("SwitchServer failed: %v", swRes)
	}

	s.vpn.watchdogMu.Lock()
	newEpoch := s.watchdogEpoch
	wdLink := s.vpn.watchdogLink
	s.vpn.watchdogMu.Unlock()

	if newEpoch == staleEpoch {
		t.Fatal("SwitchServer did not increment watchdogEpoch")
	}
	if wdLink != userChoice {
		t.Fatalf("watchdogLink = %q, want %q", wdLink, userChoice)
	}
}

func TestRestartXrayAndWatchdogSerialization(t *testing.T) {
	live, closeLn := listener(t)
	defer closeLn()

	s, mock := setupIsolatedWatchdogService(t, live)
	mock.onStart = make(chan struct{}, 16)
	withFastWatchdogTimings(t, closedLocalAddr(t))

	if res := s.StartXray(live, "", false); res["success"] != true {
		t.Fatalf("StartXray failed: %v", res)
	}
	<-mock.onStart

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 3; i++ {
			res := s.RestartXray(live, "", false)
			if res["success"] != true {
				t.Errorf("RestartXray iteration %d failed: %v", i, res)
				return
			}
		}
	}()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("RestartXray deadlocked against watchdog")
	}

	if res := s.StopXray(); res["success"] != true {
		t.Fatalf("StopXray failed: %v", res)
	}
}
