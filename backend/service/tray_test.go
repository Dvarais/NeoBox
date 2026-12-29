package service

import (
	"encoding/base64"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"NeoBox/backend/core"
	"unicode/utf16"
	"unicode/utf8"
)

// The tray toggle offers "hide" or "show" purely from windowVisible, so that
// flag has to follow the window from whichever side moved it. It used not to:
// only the frontend's own hide/show calls updated it, while BringToFront — the
// path the global hotkey and a server picked from the tray both take — showed
// the window and said nothing. The menu was then left offering to hide a window
// that was already on screen, or to show one that was already gone, and the
// first click on it did nothing visible.
func TestWindowVisibilityFollowsBothDirections(t *testing.T) {
	s := &AppService{}

	s.setWindowVisible(true)
	s.NotifyWindowHidden()
	if s.isWindowVisible() {
		t.Fatal("window still marked visible after NotifyWindowHidden")
	}

	// What BringToFront does once the window is actually back; the runtime half
	// needs a live Wails context, this half does not.
	s.markWindowShown()
	if !s.isWindowVisible() {
		t.Fatal("window still marked hidden after it was brought to the front")
	}
}

// Лимит szTip Windows считается в единицах UTF-16. Имена узлов в подписках
// сплошь и рядом несут флаговые эмодзи по две единицы каждое, и обрезка по
// рунам выпускала строку вдвое длиннее лимита — systray копирует её в
// [128]uint16, и переполнение оставляет массив без завершающего нуля.
func TestClipTrayNameBudgetsUTF16Units(t *testing.T) {
	units := func(s string) int {
		n := 0
		for _, r := range s {
			n += utf16.RuneLen(r)
		}
		return n
	}

	cases := map[string]string{
		"ascii":      strings.Repeat("a", 200),
		"cyrillic":   strings.Repeat("я", 200),
		"flags":      strings.Repeat("🇳🇱", 100),
		"mixed":      strings.Repeat("NL 🇳🇱 ", 40),
		"emoji-tail": strings.Repeat("a", 59) + strings.Repeat("😀", 10),
	}
	for name, input := range cases {
		got := clipTrayName(input)
		// 60 единиц бюджета плюс сам многоточие-символ.
		if units(got) > 61 {
			t.Errorf("%s: clipped name is %d UTF-16 units (%q), over the budget", name, units(got), got)
		}
		if !utf8.ValidString(got) {
			t.Errorf("%s: clipping split a rune: %q", name, got)
		}
	}

	// Короткое имя возвращается как есть, без многоточия.
	if got := clipTrayName("Amsterdam 01"); got != "Amsterdam 01" {
		t.Errorf("short name was altered: %q", got)
	}
}

// Страница судит о видимости по событию focus, а оно опаздывает: закрытие окна
// крестиком идёт с задержкой на анимацию, и focus от того же нажатия приходит
// уже после сокрытия. Принятое на слово, такое уведомление снова помечало окно
// видимым — и в трее над спрятанным окном оставалось «Скрыть интерфейс».
func TestNotifyWindowShownIgnoresAStaleFocus(t *testing.T) {
	s := &AppService{}

	s.setWindowVisible(true)
	s.NotifyWindowHidden()

	// Запоздалый focus от того же нажатия, что закрыло окно.
	s.NotifyWindowShown()

	if s.isWindowVisible() {
		t.Fatal("спурьёзное уведомление снова пометило спрятанное окно видимым")
	}
}

// Обратную сторону ломать нельзя: настоящий показ окна обязан доходить, иначе
// Go до конца сессии считает окно скрытым и перестаёт слать события в страницу
// — так замирал счётчик трафика.
func TestNotifyWindowShownStillAcceptsARealShow(t *testing.T) {
	// coreManager нужен потому, что принятое уведомление доходит до
	// onWindowRestored, а тот спрашивает у ядра, идёт ли сессия.
	s := &AppService{coreManager: core.NewCoreManager()}

	s.setWindowVisible(true)
	s.NotifyWindowHidden()

	// Что делает BringToFront, когда окно действительно вернулось на экран:
	// системная половина требует живого контекста Wails, эта — нет.
	s.markWindowShown()
	if !s.isWindowVisible() {
		t.Fatal("окно не помечено видимым после настоящего показа")
	}

	// И уведомление от страницы теперь проходит, а не отбрасывается.
	s.NotifyWindowShown()
	if !s.isWindowVisible() {
		t.Fatal("уведомление о настоящем показе было отброшено")
	}
}

func TestFormatTrayBytes_HandlesLargeAndBoundaryValues(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{-1, "0 B"},
		{0, "0 B"},
		{1023, "1023 B"},
		{1024, "1.0 KB"},
		{1 << 20, "1.0 MB"},
		{1 << 30, "1.0 GB"},
		{1 << 40, "1.0 TB"},
		{1 << 50, "1.0 PB"},
		{1 << 60, "1.0 EB"},
		{math.MaxInt64, "8.0 EB"},
	}
	for _, tc := range cases {
		if got := formatTrayBytes(tc.in); got != tc.want {
			t.Errorf("formatTrayBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDynamicMenuDispatcher_HandlesOver300TargetsAndSwap(t *testing.T) {
	s := &AppService{}
	syncCh := make(chan dynMenuSyncReq, 4)
	clickCh := make(chan dynMenuTarget, 8)
	go s.runDynamicMenuDispatcher(syncCh, clickCh)

	const n = 305
	chans := make([]chan struct{}, n)
	targets := make([]dynMenuTarget, n)
	for i := 0; i < n; i++ {
		chans[i] = make(chan struct{})
		targets[i] = dynMenuTarget{
			ch:    chans[i],
			kind:  dynMenuProfile,
			value: fmt.Sprintf("profile-%d", i),
		}
	}

	ack1 := make(chan struct{})
	syncCh <- dynMenuSyncReq{kind: dynMenuProfile, targets: targets, ack: ack1}
	<-ack1

	// Fire the last channel (> 300) to confirm reflect.Select covers the entire slice.
	chans[n-1] <- struct{}{}
	select {
	case got := <-clickCh:
		if got.value != fmt.Sprintf("profile-%d", n-1) {
			t.Fatalf("dispatched target = %q, want profile-%d", got.value, n-1)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for click dispatch on target 304")
	}

	// Replace targets with empty slice and ensure dispatcher continues serving cleanly.
	ack2 := make(chan struct{})
	syncCh <- dynMenuSyncReq{kind: dynMenuProfile, targets: nil, ack: ack2}
	<-ack2
	close(syncCh)
}

func TestParseServerNameFromLink_PreservesPercent(t *testing.T) {
	if got := parseServerNameFromLink("vless://uuid@example.com:443#100%"); got != "100%" {
		t.Errorf("parseServerNameFromLink with literal %% = %q, want %q", got, "100%")
	}
}

func TestParseServerNameFromLink_Cases(t *testing.T) {
	vmessWithPS := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"ps":"NL Node 01","add":"1.2.3.4","port":"443"}`))
	vmessWithAdd := "vmess://" + base64.RawURLEncoding.EncodeToString([]byte(`{"ps":"","add":"node.example.com","port":"443"}`)) + "/"
	legacySSv4 := "ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:secret@203.0.113.10:8388"))
	legacySSv6 := "ss://" + base64.StdEncoding.EncodeToString([]byte("chacha20-ietf-poly1305:secret@[2001:db8::1]:8388"))

	cases := []struct {
		name string
		link string
		want string
	}{
		{name: "auto", link: core.AutoServerLink, want: "⚡ Auto"},
		{name: "percent fragment", link: "vless://uuid@example.com:443#100%", want: "100%"},
		{name: "vmess ps no fragment", link: vmessWithPS, want: "NL Node 01"},
		{name: "vmess add fallback unpadded trailing slash", link: vmessWithAdd, want: "node.example.com"},
		{name: "legacy ss ipv4", link: legacySSv4, want: "203.0.113.10"},
		{name: "legacy ss ipv6", link: legacySSv6, want: "2001:db8::1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseServerNameFromLink(tc.link); got != tc.want {
				t.Errorf("parseServerNameFromLink(%q) = %q, want %q", tc.link, got, tc.want)
			}
			if got := core.ParseServerName(tc.link); got != tc.want {
				t.Errorf("core.ParseServerName(%q) = %q, want %q", tc.link, got, tc.want)
			}
		})
	}
}
