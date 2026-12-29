package service

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"NeoBox/backend/core"
	"NeoBox/backend/storage"
)

// Расписание обновления подписок и запись его исхода.
//
// До этих полей обновление было немым: провалившуюся загрузку код пропускал
// молча, а срок отсчитывался от запуска приложения, а не от последней удачной
// загрузки. Тесты держат обе половины исправления.

func newSubService(t *testing.T) *AppService {
	t.Helper()
	dir := t.TempDir()
	if err := storage.Init(dir); err != nil {
		t.Fatalf("storage.Init: %v", err)
	}
	return &AppService{userDataDir: dir, coreManager: core.NewCoreManager()}
}

func TestUpdateIntervalFallsBackAndClamps(t *testing.T) {
	cases := map[string]struct {
		hours int
		want  time.Duration
	}{
		"ноль — значение по умолчанию":      {0, defaultUpdateIntervalHours * time.Hour},
		"отрицательное — тоже по умолчанию": {-5, defaultUpdateIntervalHours * time.Hour},
		"своё значение":                     {6, 6 * time.Hour},
		"слишком большое подрезается":       {10000, maxUpdateIntervalHours * time.Hour},
		"нижняя граница":                    {minUpdateIntervalHours, minUpdateIntervalHours * time.Hour},
	}
	for name, c := range cases {
		if got := (Subscription{IntervalHours: c.hours}).updateInterval(); got != c.want {
			t.Errorf("%s: интервал %v, ожидался %v", name, got, c.want)
		}
	}
}

func TestDueForUpdate(t *testing.T) {
	now := time.Now()

	// Никогда не обновлявшаяся просрочена всегда — включая подписки из сборок,
	// где отметки времени ещё не было.
	if !(Subscription{URL: "https://example.com"}).dueForUpdate(now) {
		t.Error("подписка без отметки времени не считается просроченной")
	}

	// Из буфера обмена обновлять неоткуда, сколько бы времени ни прошло.
	if (Subscription{URL: "", UpdatedAt: 1}).dueForUpdate(now) {
		t.Error("подписка без URL попала в очередь обновления")
	}

	fresh := Subscription{
		URL:           "https://example.com",
		IntervalHours: 6,
		UpdatedAt:     now.Add(-1 * time.Hour).UnixMilli(),
	}
	if fresh.dueForUpdate(now) {
		t.Error("час назад при периоде 6 часов — ещё не срок")
	}

	stale := fresh
	stale.UpdatedAt = now.Add(-7 * time.Hour).UnixMilli()
	if !stale.dueForUpdate(now) {
		t.Error("семь часов назад при периоде 6 часов — уже срок")
	}

	// Период по умолчанию применяется и когда своего нет.
	byDefault := Subscription{
		URL:       "https://example.com",
		UpdatedAt: now.Add(-(defaultUpdateIntervalHours + 1) * time.Hour).UnixMilli(),
	}
	if !byDefault.dueForUpdate(now) {
		t.Error("подписка без своего периода не обновляется по умолчанию")
	}
}

// Главное изменение: неудача обязана оставить след на диске. Раньше её не
// сохраняли вовсе, и провал выглядел как «список серверов почему-то старый».
func TestRefreshRecordsFailureAndKeepsLinks(t *testing.T) {
	s := newSubService(t)

	existing := []string{"vless://a@1.1.1.1:443#a"}
	subs := []Subscription{{
		ID: "s1", Name: "test",
		// Порт, на котором заведомо никто не слушает: загрузка провалится.
		URL:   "http://127.0.0.1:1/subscription",
		Links: existing,
	}}
	raw, err := json.Marshal(subs)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !s.SaveSubscriptions(string(raw)) {
		t.Fatal("SaveSubscriptions вернул false")
	}

	s.refreshSubscriptions(context.Background(), func(Subscription) bool { return true })

	var got []Subscription
	if err := json.Unmarshal([]byte(s.GetSubscriptions()), &got); err != nil {
		t.Fatalf("GetSubscriptions: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("подписок стало %d", len(got))
	}
	if got[0].LastError == "" {
		t.Error("причина неудачи не записана — обновление снова немое")
	}
	if got[0].UpdatedAt != 0 {
		t.Error("неудачная загрузка проставила отметку успешного обновления")
	}
	// Список серверов при неудаче не трогается: вчерашние узлы, скорее всего,
	// ещё работают, и стирать их из-за чужого сбоя нельзя.
	if len(got[0].Links) != 1 || got[0].Links[0] != existing[0] {
		t.Errorf("прежние серверы потеряны при неудачном обновлении: %v", got[0].Links)
	}
}

// Отменённый контекст обязан остановить обход, не записав половину состояния.
func TestRefreshStopsOnCancelledContext(t *testing.T) {
	s := newSubService(t)

	subs := []Subscription{{ID: "s1", Name: "test", URL: "http://127.0.0.1:1/sub"}}
	raw, _ := json.Marshal(subs)
	if !s.SaveSubscriptions(string(raw)) {
		t.Fatal("SaveSubscriptions вернул false")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.refreshSubscriptions(ctx, func(Subscription) bool { return true })

	var got []Subscription
	if err := json.Unmarshal([]byte(s.GetSubscriptions()), &got); err != nil {
		t.Fatalf("GetSubscriptions: %v", err)
	}
	if got[0].LastError != "" {
		t.Error("отменённый обход всё-таки сходил в сеть и записал результат")
	}
}

// Подписка без URL не должна даже попадать в обход: обновлять её неоткуда.
func TestRefreshSkipsClipboardSubscriptions(t *testing.T) {
	s := newSubService(t)

	subs := []Subscription{{ID: "clip", Name: "clipboard", URL: "", Links: []string{"vless://a@1.1.1.1:443#a"}}}
	raw, _ := json.Marshal(subs)
	if !s.SaveSubscriptions(string(raw)) {
		t.Fatal("SaveSubscriptions вернул false")
	}

	s.refreshSubscriptions(context.Background(), func(Subscription) bool { return true })

	var got []Subscription
	if err := json.Unmarshal([]byte(s.GetSubscriptions()), &got); err != nil {
		t.Fatalf("GetSubscriptions: %v", err)
	}
	if got[0].LastError != "" {
		t.Errorf("подписке из буфера приписали ошибку загрузки: %q", got[0].LastError)
	}
}

func TestDueForUpdate_LocalAndNonRemoteURLs(t *testing.T) {
	now := time.Now()
	nonRemote := []string{
		"",
		"   ",
		"clipboard",
		"qrcode",
		"ftp://example.com/sub",
		"file:///etc/hosts",
		"not-a-url",
		"http://",
		"https://:443/sub",
	}
	for _, rawURL := range nonRemote {
		sub := Subscription{URL: rawURL, UpdatedAt: 0}
		if sub.dueForUpdate(now) {
			t.Errorf("dueForUpdate(%q) = true, want false", rawURL)
		}
	}

	remote := []string{
		"http://example.com/sub",
		"https://example.com/sub",
		"HTTPS://EXAMPLE.COM/sub",
	}
	for _, rawURL := range remote {
		sub := Subscription{URL: rawURL, UpdatedAt: 0}
		if !sub.dueForUpdate(now) {
			t.Errorf("dueForUpdate(%q) = false, want true", rawURL)
		}
	}
}

func TestRefreshSubscriptions_SkipsLocalAndNonRemoteURLs(t *testing.T) {
	s := newSubService(t)

	subs := []Subscription{
		{ID: "empty", Name: "Empty", URL: "", Links: []string{"vless://a@1.1.1.1:443#a"}},
		{ID: "clip", Name: "Clipboard", URL: "clipboard", Links: []string{"vless://b@1.1.1.1:443#b"}},
		{ID: "qr", Name: "QR", URL: "qrcode", Links: []string{"vless://c@1.1.1.1:443#c"}},
		{ID: "ftp", Name: "FTP", URL: "ftp://example.com/sub", Links: []string{"vless://d@1.1.1.1:443#d"}},
		{ID: "file", Name: "File", URL: "file:///etc/hosts", Links: []string{"vless://e@1.1.1.1:443#e"}},
		{ID: "bad", Name: "Bad", URL: "not-a-url", Links: []string{"vless://f@1.1.1.1:443#f"}},
		{ID: "http", Name: "HTTP", URL: "http://example.com/sub"},
		{ID: "https", Name: "HTTPS", URL: "https://example.com/sub"},
	}
	raw, err := json.Marshal(subs)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !s.SaveSubscriptions(string(raw)) {
		t.Fatal("SaveSubscriptions failed")
	}

	origFetch := fetchSubscriptionPayload
	t.Cleanup(func() { fetchSubscriptionPayload = origFetch })

	var mu sync.Mutex
	var fetched []string
	fetchSubscriptionPayload = func(_ context.Context, subURL string) (*core.SubscriptionPayload, error) {
		mu.Lock()
		fetched = append(fetched, subURL)
		mu.Unlock()
		return &core.SubscriptionPayload{Links: []string{"vless://fresh@2.2.2.2:443#fresh"}}, nil
	}

	s.refreshSubscriptions(context.Background(), func(Subscription) bool { return true })

	if len(fetched) != 2 {
		t.Fatalf("fetched URLs = %v, want only http and https remote URLs", fetched)
	}

	var got []Subscription
	if err := json.Unmarshal([]byte(s.GetSubscriptions()), &got); err != nil {
		t.Fatalf("GetSubscriptions: %v", err)
	}
	byID := make(map[string]Subscription, len(got))
	for _, sub := range got {
		byID[sub.ID] = sub
	}
	for _, id := range []string{"empty", "clip", "qr", "ftp", "file", "bad"} {
		sub := byID[id]
		if sub.LastError != "" {
			t.Errorf("local/invalid sub %q got LastError=%q, want empty", id, sub.LastError)
		}
		if sub.IsCached {
			t.Errorf("local/invalid sub %q got IsCached=true, want false", id)
		}
		if sub.UpdatedAt != 0 {
			t.Errorf("local/invalid sub %q got UpdatedAt=%d, want 0", id, sub.UpdatedAt)
		}
	}
	for _, id := range []string{"http", "https"} {
		sub := byID[id]
		if sub.UpdatedAt == 0 || len(sub.Links) != 1 || sub.LastError != "" {
			t.Errorf("remote sub %q was not updated properly: %+v", id, sub)
		}
	}
}

// Поля расписания обязаны переживать круг через хранилище: на них опирается
// решение, обновлять ли подписку после перезапуска приложения.
func TestSchedulingFieldsSurviveStorage(t *testing.T) {
	s := newSubService(t)

	when := time.Now().UnixMilli()
	subs := []Subscription{{
		ID: "s1", Name: "test", URL: "https://example.com",
		UpdatedAt: when, IntervalHours: 6, LastError: "боль",
	}}
	raw, _ := json.Marshal(subs)
	if !s.SaveSubscriptions(string(raw)) {
		t.Fatal("SaveSubscriptions вернул false")
	}

	var got []Subscription
	if err := json.Unmarshal([]byte(s.GetSubscriptions()), &got); err != nil {
		t.Fatalf("GetSubscriptions: %v", err)
	}
	if got[0].UpdatedAt != when || got[0].IntervalHours != 6 || got[0].LastError != "боль" {
		t.Errorf("поля расписания не пережили круг: %+v", got[0])
	}
}

// Подписки шифруются целиком, и новые поля ничего в этом не меняют — но
// проверить стоит: они добавились в ту же структуру.
func TestSubscriptionLinksStayEncrypted(t *testing.T) {
	s := newSubService(t)

	const secret = "vless://11111111-2222-3333-4444-555555555555@node.example.com:443#s"
	subs := []Subscription{{ID: "s1", Name: "test", URL: "https://example.com", Links: []string{secret}}}
	raw, _ := json.Marshal(subs)
	if !s.SaveSubscriptions(string(raw)) {
		t.Fatal("SaveSubscriptions вернул false")
	}

	if onDisk := readRaw(t, s.subscriptionsPath()); strings.Contains(string(onDisk), secret) {
		t.Error("ссылка лежит в subscriptions.json открытым текстом")
	}
}

// Между чтением списка и записью результата проходит вся сетевая работа, и за
// это время человек успевает править подписки в окне. Прежняя версия писала
// поверх его правки свой устаревший снимок: удалённая подписка возвращалась,
// добавленная исчезала. Наложение идёт по ID на то, что лежит на диске сейчас.
func TestMergeFetchedSubscriptionsRespectsConcurrentEdits(t *testing.T) {
	s := newSubService(t)

	// Состояние диска на момент, когда загрузка уже закончилась: "gone" удалили,
	// "fresh" добавили, а "keep" переименовали.
	onDisk := []Subscription{
		{ID: "keep", Name: "Переименована", URL: "https://example.com/keep", Links: []string{"old://node"}},
		{ID: "fresh", Name: "Добавлена во время загрузки", URL: "https://example.com/fresh"},
	}
	payload, _ := json.Marshal(onDisk)
	if !s.SaveSubscriptions(string(payload)) {
		t.Fatal("SaveSubscriptions вернул false")
	}

	// Результаты загрузки, начатой до правки: они знают про "keep" и про уже
	// удалённую "gone", и ничего не знают про "fresh".
	ok := s.mergeFetchedSubscriptions(map[string]subFetch{
		"keep": {Links: []string{"new://node"}},
		"gone": {Links: []string{"resurrected://node"}},
	})
	if !ok {
		t.Fatal("mergeFetchedSubscriptions вернул false")
	}

	var got []Subscription
	if err := json.Unmarshal([]byte(s.GetSubscriptions()), &got); err != nil {
		t.Fatalf("разбор сохранённого списка: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("на диске %d подписок, ожидалось 2: %+v", len(got), got)
	}
	if got[0].ID != "keep" || got[1].ID != "fresh" {
		t.Fatalf("состав списка изменился: %+v", got)
	}
	if got[0].Name != "Переименована" {
		t.Errorf("переименование затёрто: %q", got[0].Name)
	}
	if len(got[0].Links) != 1 || got[0].Links[0] != "new://node" {
		t.Errorf("узлы не обновились: %+v", got[0].Links)
	}
	if got[0].UpdatedAt == 0 {
		t.Error("отметка времени не проставлена")
	}
}

// Неудачная загрузка оставляет узлы на месте и записывает причину: подписка,
// которая сегодня отвечает страницей оплаты, — это не подписка без серверов.
func TestMergeFetchedSubscriptionsKeepsLinksOnFailure(t *testing.T) {
	s := newSubService(t)
	payload, _ := json.Marshal([]Subscription{
		{ID: "one", URL: "https://example.com", Links: []string{"vless://node"}, UpdatedAt: 42},
	})
	if !s.SaveSubscriptions(string(payload)) {
		t.Fatal("SaveSubscriptions вернул false")
	}

	if !s.mergeFetchedSubscriptions(map[string]subFetch{"one": {Err: "402 Payment Required"}}) {
		t.Fatal("mergeFetchedSubscriptions вернул false")
	}

	var got []Subscription
	if err := json.Unmarshal([]byte(s.GetSubscriptions()), &got); err != nil {
		t.Fatalf("разбор: %v", err)
	}
	if len(got[0].Links) != 1 {
		t.Errorf("узлы стёрты при неудачной загрузке: %+v", got[0].Links)
	}
	if got[0].LastError != "402 Payment Required" {
		t.Errorf("причина неудачи не записана: %q", got[0].LastError)
	}
	if got[0].UpdatedAt != 42 {
		t.Errorf("отметка времени сдвинулась при неудаче: %d", got[0].UpdatedAt)
	}
}

func TestMergeFetchedSubscriptions_UpdatesUserInfo(t *testing.T) {
	s := newSubService(t)
	payload, _ := json.Marshal([]Subscription{
		{ID: "sub-1", URL: "https://example.com/sub", Links: []string{"vless://old"}},
	})
	if !s.SaveSubscriptions(string(payload)) {
		t.Fatal("SaveSubscriptions failed")
	}

	userInfo := &core.SubscriptionUserInfo{
		Upload:   1000,
		Download: 5000,
		Total:    50000,
		Expire:   1735689600,
	}

	if !s.mergeFetchedSubscriptions(map[string]subFetch{
		"sub-1": {
			Links:    []string{"vless://fresh"},
			UserInfo: userInfo,
		},
	}) {
		t.Fatal("mergeFetchedSubscriptions failed")
	}

	var got []Subscription
	if err := json.Unmarshal([]byte(s.GetSubscriptions()), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 sub, got %d", len(got))
	}
	if got[0].UserInfo == nil {
		t.Fatal("expected UserInfo to be non-nil")
	}
	if got[0].UserInfo.Total != 50000 || got[0].UserInfo.Expire != 1735689600 {
		t.Errorf("unexpected UserInfo: %+v", got[0].UserInfo)
	}
}

func TestFallbackCacheSnapshotAndRecovery(t *testing.T) {
	s := newSubService(t)

	initialJSON := `[
		{
			"id": "sub-test",
			"name": "Reliable Sub",
			"url": "https://example.com/sub",
			"links": ["vless://node1", "vless://node2"]
		}
	]`

	if !s.SaveSubscriptions(initialJSON) {
		t.Fatal("SaveSubscriptions failed")
	}

	// Verify fallback cache file exists and is encrypted
	cacheData, found, err := storage.ReadSecret(s.subscriptionsCachePath())
	if err != nil || !found {
		t.Fatalf("expected fallback cache file to exist: found=%v, err=%v", found, err)
	}
	var cached []Subscription
	if err := json.Unmarshal(cacheData, &cached); err != nil || len(cached) != 1 {
		t.Fatalf("fallback cache unmarshal failed or empty: %v", err)
	}
	if len(cached[0].Links) != 2 {
		t.Errorf("expected 2 cached links, got %d", len(cached[0].Links))
	}

	// Corrupt primary subscriptions.json with invalid bytes
	if err := storage.WriteFile(s.subscriptionsPath(), []byte("CORRUPTED-JUNK-DATA")); err != nil {
		t.Fatalf("failed to write corrupted data: %v", err)
	}

	// GetSubscriptions must detect the corrupt primary and recover from fallback cache
	recoveredJSON := s.GetSubscriptions()
	var recovered []Subscription
	if err := json.Unmarshal([]byte(recoveredJSON), &recovered); err != nil {
		t.Fatalf("failed to parse recovered subscriptions: %v", err)
	}
	if len(recovered) != 1 || len(recovered[0].Links) != 2 {
		t.Fatalf("recovery failed: got %+v", recovered)
	}

	// Verify primary file was healed on disk
	primaryData, pFound, pErr := storage.ReadSecret(s.subscriptionsPath())
	if pErr != nil || !pFound || !json.Valid(primaryData) {
		t.Fatalf("expected primary file to be healed: %v", pErr)
	}
}

func TestMergeFetchedSubscriptionsMarksCachedWhenFailed(t *testing.T) {
	s := newSubService(t)

	initialJSON := `[
		{
			"id": "sub-1",
			"name": "Sub 1",
			"url": "https://example.com/sub1",
			"links": ["vless://existing-node"]
		}
	]`

	if !s.SaveSubscriptions(initialJSON) {
		t.Fatal("SaveSubscriptions failed")
	}

	// Simulate a failed fetch
	if !s.mergeFetchedSubscriptions(map[string]subFetch{
		"sub-1": {
			Err: "502 Bad Gateway",
		},
	}) {
		t.Fatal("mergeFetchedSubscriptions failed")
	}

	var got []Subscription
	if err := json.Unmarshal([]byte(s.GetSubscriptions()), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 sub, got %d", len(got))
	}
	if !got[0].IsCached {
		t.Errorf("expected IsCached to be true on failed update")
	}
	if len(got[0].Links) != 1 || got[0].Links[0] != "vless://existing-node" {
		t.Errorf("expected existing nodes to be preserved: %+v", got[0].Links)
	}
	if got[0].LastError != "502 Bad Gateway" {
		t.Errorf("expected LastError to be recorded: %q", got[0].LastError)
	}
}

func TestRefreshSubscriptionsCancelNoDeadlock(t *testing.T) {
	s := newSubService(t)

	// > maxConcurrent (3) targets so the fourth blocks on sem while ctx is cancelled.
	subs := make([]Subscription, 6)
	for i := range subs {
		subs[i] = Subscription{
			ID:  string(rune('a' + i)),
			URL: "https://example.com/sub",
		}
	}
	raw, err := json.Marshal(subs)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !s.SaveSubscriptions(string(raw)) {
		t.Fatal("SaveSubscriptions failed")
	}

	origFetch := fetchSubscriptionPayload
	t.Cleanup(func() { fetchSubscriptionPayload = origFetch })

	started := make(chan struct{}, 6)
	release := make(chan struct{})
	fetchSubscriptionPayload = func(ctx context.Context, _ string) (*core.SubscriptionPayload, error) {
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return &core.SubscriptionPayload{Links: []string{"vless://a@1.1.1.1:443#a"}}, nil
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.refreshSubscriptions(ctx, func(Subscription) bool { return true })
	}()

	// Wait until all 3 concurrent workers have acquired sem and are inside fetch.
	for i := 0; i < 3; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			cancel()
			close(release)
			t.Fatal("timed out waiting for concurrent workers to start")
		}
	}

	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("refreshSubscriptions deadlocked on context cancellation")
	}
}

func TestRefreshSubscriptionsPanicRecovery(t *testing.T) {
	s := newSubService(t)
	subs := []Subscription{
		{ID: "panic-sub", Name: "Panic", URL: "https://example.com/1"},
		{ID: "ok-sub", Name: "OK", URL: "https://example.com/2"},
	}
	raw, err := json.Marshal(subs)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !s.SaveSubscriptions(string(raw)) {
		t.Fatal("SaveSubscriptions failed")
	}

	origFetch := fetchSubscriptionPayload
	t.Cleanup(func() { fetchSubscriptionPayload = origFetch })
	fetchSubscriptionPayload = func(_ context.Context, subURL string) (*core.SubscriptionPayload, error) {
		if strings.HasSuffix(subURL, "/1") {
			panic("boom inside fetch")
		}
		return &core.SubscriptionPayload{Links: []string{"vless://a@1.1.1.1:443#ok"}}, nil
	}

	s.refreshSubscriptions(context.Background(), func(Subscription) bool { return true })

	var got []Subscription
	if err := json.Unmarshal([]byte(s.GetSubscriptions()), &got); err != nil {
		t.Fatalf("GetSubscriptions: %v", err)
	}
	if len(got) != 2 || len(got[1].Links) != 1 {
		t.Fatalf("expected second subscription to complete after worker panic recovery, got %+v", got)
	}
}
