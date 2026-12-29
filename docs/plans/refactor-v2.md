# NeoBox-Go Refactoring Plan v2 (Вариант C)

**Дата:** 2026-12-12  
**Цель:** Глубокий рефакторинг и архитектурное оздоровление `NeoBox-Go`: гигиена репозитория и CI, устранение критических багов безопасности/гонок/потери данных (strict TDD RED → GREEN), декомпозиция бэкенда (`core`, `service`, `platform`) и реальные тесты, архитектурный перезапуск фронтенда на декларативный компонентный стек при 100% сохранении UX/дизайна/контраста тем.

## Базовая линия (проверено перед началом)
- `go vet -tags "with_utls,with_clash_api,with_quic,with_wireguard,with_gvisor" ./...` → `EXIT=0`
- `go test -tags "with_utls,with_clash_api,with_quic,with_wireguard,with_gvisor" ./...` → `EXIT=0` (все 8 пакетов ok)
- `cd frontend && npm run check:theme` → `EXIT=0` (4013 тем, худший контраст `4.50:1 >= 4.5`)
- `cd frontend && npm run build` → `EXIT=0` (есть предупреждение Vite: `<script src="lib/jsQR.js"> in "/index.html" can't be bundled without type="module" attribute`)

## Подтверждённые архитектурные решения
1. **UI-стек (Фаза 3):** `Preact` + `@preact/signals` (минимальный бандл, JSX с `jsxImportSource: "preact"`, 100% сохранение дизайна, CSS-токенов и контраста тем).
2. **Артефакты и `wintun.dll` (Фаза 0):** удалить локальный мусор (`mydatabase.db`, `NeoBox_Setup_v1.9.5.exe*`, `build/bin/*`, `Баги и изменения.txt`), отвязать worktree `.claude/worktrees/linux-port`; `wintun.dll` убрать из git-индекса (`git rm --cached wintun.dll`), добавить в `.gitignore`, а в `build_installer.bat` / CI проверять SHA-256 существующего `wintun.dll` и скачивать официальный архив только при отсутствии файла (поддерживает и чистый git, и локальную оффлайн-сборку NSIS).
3. **Wails JS-биндинги (Фаза 2):** вынести внутренние методы (`SetContext`, `SetMutexHandle`, `MutexHandle`, `SetQuitting`, `IsQuitting`, `InitTray`) из публичного фасада `AppService` в неэкспортируемый/внутренний слой и синхронизировать `frontend/wailsjs/` + `wails-bridge.ts`.

## Инварианты на каждом шаге
1. После каждого завершённого этапа зелёными должны быть:
   - `go vet -tags "with_utls,with_clash_api,with_quic,with_wireguard,with_gvisor" ./...`
   - `go test -tags "with_utls,with_clash_api,with_quic,with_wireguard,with_gvisor" ./...`
   - `cd frontend && npm run check:theme && npm run build`
2. Запрещены: заглушки, пустые `catch {}`, молчаливое проглатывание критичных ошибок (`_ = ...`), `as any` на границах RPC, инлайн-`style=` в HTML, хранение ключей в открытом виде.
3. Фронтенд и бэкенд не смешиваются в одном слайсе/коммите.
4. Для каждого критического бага в Фазе 1: сначала воспроизводящий падающий тест (**RED**), затем минимальное исправление (**GREEN**).

---

## Фаза 0: Гигиена репозитория и CI
**Владение файлами:** `.gitignore`, `.github/workflows/ci.yml`, `build/linux/build_linux.sh`, `build/windows/installer/project.nsi`, корневые артефакты (`mydatabase.db`, `NeoBox_Setup_v1.9.5.exe*`, `build/bin/*`, `Баги и изменения.txt`, `wintun.dll`, `.claude/worktrees/linux-port`).

### Чеклист задач
- [x] **0.1 Git & CI синхронизация:**
  - Убрать `.github/workflows/` из `.gitignore`, чтобы CI отслеживался в git.
  - В `.github/workflows/ci.yml`:
    - Выровнять версию Wails CLI с `go.mod` (`v2.17.0`) и `build/linux/build_linux.sh` (убрать `v2.12.0`).
    - Читать версию `.deb`-артефакта динамически из `wails.json` (`productVersion`), убрав захардкоженную `1.9.1` (используя `neobox_${{ steps.meta.outputs.version }}_amd64.deb`).
- [x] **0.2 Очистка мусора и бинарников:**
  - Удалить локальные устаревшие артефакты: `mydatabase.db`, `NeoBox_Setup_v1.9.5.exe`, `NeoBox_Setup_v1.9.5.exe.sig`, `Баги и изменения.txt`, содержимое `build/bin/*` (оставив `.gitkeep` при необходимости).
  - Проверить статус `.claude/worktrees/linux-port` (ветка `linux-port`, чистый worktree) и удалить/отвязать worktree после согласования.
  - Перевести `wintun.dll` из git-трекинга в шаг сборки/скачивания (PowerShell/batch + CI) с проверкой официального SHA-256 (после подтверждения решения пользователем).
- [x] **0.3 Верификация Фазы 0:** `git status`, `go vet`, `go test`, `npm run check:theme && npm run build`.

---

## Фаза 1: Критические баги безопасности, гонок и потери данных (Strict TDD)
Каждый слайс выполняется строго **RED → GREEN** с отдельным фокусом на независимые файлы.

### Слайс 1.1 — `subscriptions.go`: дедлок отмены контекста
- **Файлы:** `backend/service/subscriptions.go`, `backend/service/subscriptions_test.go`
- [x] **RED:** Написать тест в `subscriptions_test.go`, запускающий `refreshSubscriptions` с `len(targets) > maxConcurrent` и отменой `ctx` во время работы — тест должен ловить таймаут/дедлок (или падать по watchdog-таймеру).
- [x] **GREEN:** Исправить `select { case <-ctx.Done(): break }` внутри `for` на выход из цикла (`return` / labelled `break loop`), чтобы горутины без получения слота `sem` не запускались и не вызывали `<-sem` в `defer`.

### Слайс 1.2 — `vpn.go` и `watchdog.go`: сериализация жизненного цикла и гонки watchdog/SwitchServer
- **Файлы:** `backend/service/vpn.go`, `backend/service/watchdog.go`, `backend/service/vpn_state_test.go`, `backend/service/vpn_switch_test.go`, `backend/service/watchdog_test.go`
- [x] **RED:** Написать конкурентные тесты (с `-race` где применимо и синхронизацией каналов):
  - параллельный вызов `StartXray`/`StopXray`/`RestartXray`/`SwitchServer`;
  - быстрый `startWatchdog()` → `stopWatchdog()` до старта горутины (гонка чтения/записи `watchdogCancel`);
  - `SwitchServer` + Kill Switch при активном `AutoServerLink`.
- [x] **GREEN:**
  - Добавить `lifecycleMu` (или actor-очередь) для сериализации `StartXray`, `StopXray`, `RestartXray`, `SwitchServer`, исключив пересечение `StopXray` со `startCore`/`teardownVpnCore`.
  - В `watchdog.go`: создавать `ctx, cancel` синхронно **до** `go runWatchdog(...)` и ждать завершения через `done` channel в `stopWatchdog()`.
  - Устранить TOCTOU в `SwitchServer` и обеспечить корректное переключение/сохранение Kill Switch при `AutoServerLink` и смене нод.

### Слайс 1.3 — `wfp_windows.go`: транзакционность WFP Kill Switch и IPv6 Permit
- **Файлы:** `backend/security/wfp_windows.go`, `backend/security/killswitch_test.go`
- [x] **RED:** Тест в `killswitch_test.go` на контракт: ошибка `addPermitAppFilter` / `addPermitServerIP4Filter` / `addPermitServerIP6Filter` обязана прерывать транзакцию (`abortAndCloseWFP`), не оставляя `addBlockAllFilter` активным; тест на формирование IPv6 `FWP_BYTE_ARRAY16_TYPE` фильтра для IPv6-сервера.
- [x] **GREEN:** Обрабатывать ошибки всех `addPermit*Filter` через `abortAndCloseWFP`, реализовать `addPermitServerIP6Filter` (`FWP_BYTE_ARRAY16_TYPE`).

### Слайс 1.4 — Криптография и очистка памяти (`dpapi_other.go`, `encryption.go`, `main.go`)
- **Файлы:** `backend/security/dpapi_other.go`, `backend/security/encryption.go`, `backend/security/machine_crypto_test.go`, `main.go`
- [x] **RED:** Тесты на:
  - ошибку записи `.vault_entropy` в `dpapi_other.go` (не подмешивает несохранённую соль, возвращает ошибку) и уважение `XDG_CONFIG_HOME` / `dataDir`;
  - конкурентный `Encrypt`/`Decrypt` и `SecureWipe()` без data race / use-after-wipe на `cachedKey`.
- [x] **GREEN:**
  - В `dpapi_other.go`: проверять ошибки `MkdirAll`/`WriteFile`, использовать `XDG_CONFIG_HOME` / переданный `dataDir`.
  - В `encryption.go`: атомарная запись `key.bin`; копирование ключа или удержание `RLock` внутри `Encrypt`/`Decrypt` до завершения операции.
  - В `main.go`: перенести `security.SecureWipe()` **после** завершения `appService.Quit()`.

### Слайс 1.5 — Elevation и Single-Instance Lock (`elevation_other.go`, `instance_other.go`, `instance_windows.go`)
- **Файлы:** `backend/service/elevation_other.go`, `backend/service/elevation_test.go`, `instance_other.go`, `instance_windows.go`, общий хелпер `instance_common.go`
- [x] **RED:** Тест на освобождение `activeLockFile` перед перезапуском и перезахват single-instance lock при провале `RelaunchElevated()`.
- [x] **GREEN:**
  - Освобождать `activeLockFile` перед перезапуском в `elevation_other.go`.
  - Перезахватывать lock при ошибке `RelaunchElevated()` в `instance_other.go`.
  - Вынести общий код проверки настроек из `instance_windows.go` и `instance_other.go` в общий платформонезависимый хелпер.

### Слайс 1.6 — Инъекции, границы памяти и атомарность (`scheduler_windows.go`, `webview_children.go`, `storage.go`)
- **Файлы:** `backend/security/scheduler_windows.go`, `backend/service/webview_children.go`, `backend/service/webview_children_test.go`, `backend/storage/storage.go`, `backend/storage/storage_test.go`
- [x] **RED:** Тесты на:
  - передачу опасных символов в `tunName` (без интерполяции в `-Command` PowerShell);
  - усечённый/невалидный буфер и выход `us.Length` за пределы в `processCommandLine` (`webview_children.go`);
  - конкурентный `writeAtomic` одного пути и ошибку `ProtectFile` для секретов (`storage.go`).
- [x] **GREEN:**
  - В `scheduler_windows.go`: передавать `tunName` через `$env:` (или Win32 API), убрав интерполяцию в `-Command`.
  - В `webview_children.go`: проверять `len(buf) >= int(unsafe.Sizeof(*us))` и границы `us.Length` до чтения UTF-16.
  - В `storage.go`: использовать `os.CreateTemp` в целевой директории + per-path мьютекс в `writeAtomic`, не игнорировать ошибки `ProtectFile` для секретных файлов.

### Слайс 1.7 — Crashlog на Linux и удаление `platform/linux/encryption.go`
- **Файлы:** `backend/security/crashlog_other.go`, `backend/platform/linux/encryption.go`, `backend/platform/linux/encryption_test.go`
- [x] **RED:** Тест на ротацию логов и поведение `crashlog_other.go`.
- [x] **GREEN:**
  - Удалить `backend/platform/linux/encryption.go` (и `encryption_test.go`, если привязан только к нему — проверив все ссылки).
  - В `crashlog_other.go`: добавить `unix.Dup2` на fd 1/2 (с `//go:build !windows` или `linux`/`unix`) и ротацию логов аналогично `crashlog.go`.

- [x] **Верификация Фазы 1:** полный прогон `go vet` + `go test -race` (на поддерживаемых пакетах) + `npm run check:theme && npm run build`.

---

## Фаза 2: Декомпозиция Backend (`core`, `service`, `platform`) и реальные тесты

### Слайс 2.1 — Декомпозиция `backend/core/config.go` (2510 LOC)
- **Файлы:** `backend/core/config.go` → разбиение на:
  - `backend/core/links_parse.go` (единый builder TLS и транспортов для VLESS/Trojan/VMess без дублирования)
  - `backend/core/config_generate.go` (безопасные type assertions, единая константа `FakeIPPrefix`)
  - `backend/core/ssrf.go` (SSRF-защита и `safeDialControl`)
  - `backend/core/subscription_fetch.go` (применение `safeDialControl` и на proxy-транспорте, строгая обработка ошибок `ResolveHost`)
  - `backend/core/xray_ext.go` (переиспользование структуры `node` из `subscription_formats.go`)
  - `backend/core/protocol.go` & `backend/core/subscription_formats.go` (унификация `portOf` и `fieldInt`, отказ от молчаливого превращения битых портов в `0`/дефолты)
- [x] Вынести файлы с сохранением публичного API пакета `core` и полным покрытием существующих + новых unit-тестов.

### Слайс 2.2 — Декомпозиция `backend/service` и `backend/platform`
- **Файлы:** `backend/service/*`, `backend/platform/*`, `main.go`
- [x] Разделить `AppService` (37 полей) на узкие сервисы:
  - `VPNController`
  - `TrayController`
  - `SettingsStore`
  - `SubscriptionManager`
  - `UpdateManager`
  - `ConnectionMonitor`
  - Оставить `AppService` тонким Wails-фасадом, убрав внутренние методы (`SetContext`, `SetMutexHandle`, `MutexHandle`, и др.) из публичных JS-биндингов (перевод в неэкспортируемые методы или отдельный lifecycle-слой).
- [x] Переработать `tray.go`: убрать спавн до 301 горутины и `recover()` вокруг гонок `systray`, исправить выход за границы среза в `formatTrayBytes` при `>= 1 PB`.
- [x] Вынести Windows-системную логику из `service/{proxy,killswitch,icmp}.go` в `backend/platform/windows`, убрать пустые заглушки в `platform/windows/windows.go`, починить `RecoverSystemProxy` и обработку ошибок в `platform/linux/{proxy,firewall}.go`, добавить `RulesPresent()` в интерфейс `FirewallManager`.
- [x] Заменить `fmt.Printf` на структурированный логгер (работающий и в `windowsgui`: кольцевой буфер + файл логов).
- [x] В `connections.go`: использовать `s.clashAddress()` и `io.LimitReader`, не глотать ошибки Clash API при работающем ядре.
- [x] В `updates.go`: добавить защиту от повторного/параллельного запуска `DownloadAndInstallUpdate` и явный статус ошибки в `CheckUpdates`.

### Слайс 2.3 — Оздоровление тестов бэкенда
- **Файлы:** `backend/service/speed_test.go`, `watchdog_test.go`, `vpn_state_test.go`, `webview_children_test.go`, `settings_test.go`
- [x] Заменить `time.Sleep`-зависимые и фейковые тесты на детерминированные тесты (каналы/барьеры/mock `httptest.Server`), изолировать `settings_test.go` от модификации реального реестра хоста (инжектируемый интерфейс автозапуска / registry adapter).
- [x] **Верификация Фазы 2:** `go vet`, `go test`, `wails` биндинги (при наличии Wails CLI) или сверка контракта с `AppService.d.ts`, `npm run check:theme && npm run build`.

---

## Фаза 3: Архитектурный перезапуск Frontend (Вариант C)

### Слайс 3.1 — Строгий TypeScript и единый RPC-контракт
- **Файлы:** `frontend/tsconfig.json`, `frontend/wails-bridge.ts`, `frontend/types/*`, `frontend/modules/api.ts`
- [x] Включить в `frontend/tsconfig.json`: `"noUnusedLocals": true`, `"noUnusedParameters": true`, `"noUncheckedIndexedAccess": true`, добавить `"views/**/*"` в `"include"`.
- [x] Убрать все `as any` и слепые `as` касты в `wails-bridge.ts`: типизировать `window.go`, добавить runtime-валидацию JSON для `GetSettings`/`GetSubscriptions`/`GetHistory`, синхронизировать dev-mock с `AppService.d.ts`, исправить `decodeBase64` через `TextDecoder`, перевести подписки (`onPingResult`, `onSubResult`, `onWindow*`) на единый `Unsubscribe`.

### Слайс 3.2 — Декларативный компонентный слой (без смены UX и дизайна)
- **Файлы:** `frontend/package.json`, `frontend/renderer.ts`, `frontend/modules/*`, `frontend/components/*`, `frontend/views/*`
- [x] Мигрировать UI на выбранный декларативный стек (Preact + `@preact/signals`) без `innerHTML`-шаблонов в компонентах и без программных `.click()` на навигации/кнопках.
- [x] Декомпозировать `renderer.ts` (1694 LOC → 9 LOC) на: центральный store состояния (`store.ts`), контроллер подключения/таймеров (`connection-controller.ts`), контроллер настроек (`settings-controller.ts`), компоненты вкладок и модалок (`components/*`). Вынести хардкод-строки в `translations.ts`.
- [x] Исправить:
  - модальную очередь в `ui-utils.ts` (исключить поломку Promise при параллельных вызовах);
  - утечку `EventsOn` при закрытии по `Escape` в `updater.ts`;
  - `AbortController` для 37-секундного `fetchIP`;
  - виртуальный скролл логов (`logs.view`) через CSSOM (`el.style.height`), без HTML-атрибута `style=`.

### Слайс 3.3 — Разделение HTML и CSS, бандлинг `jsQR`
- **Файлы:** `frontend/index.html`, `frontend/style.css` → `frontend/styles/*.css`, `frontend/modules/icons.ts`
- [x] Убрать оставшиеся 8 инлайн-`style=` из `index.html`, перевести иконки на единый компонент (`icons.ts` + `Icon.tsx`), убрав дублирование `<svg>` в HTML.
- [x] Разбить `style.css` на модульные файлы (`tokens.css`, `base.css`, `modals.css`, стили вкладок, `overrides.css`) через `@import` в Vite; удалить неиспользуемые классы/ID, объединить дубли селекторов, убрать `!important`-костыли (через модификаторы `.modal-content--rich`), заменить захардкоженные `rgb`/`rgba` на токены.
- [x] Исправить подключение `jsQR` (`jsqr` + `modules/jsqr.ts` вместо немодульного `<script src="lib/jsQR.js">`, чтобы `vite build` собирался без предупреждений при строгом CSP `script-src 'self'`).
- [x] **Верификация Фазы 3:** `npm run typecheck`, `npm run check:theme` (все 4013 тем >= 4.5:1), `npm run build` (0 ошибок и 0 предупреждений Vite).
