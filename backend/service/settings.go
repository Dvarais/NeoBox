package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"NeoBox/backend/core"
	"NeoBox/backend/security"
	"NeoBox/backend/storage"
)

// Application settings. They live in two files:
//
//	settings.json  plain, user-editable JSON — routing rules, DNS, toggles
//	state.json     encrypted, the fields that carry proxy credentials
//
// The split exists because those two kinds of data have opposite requirements
// and used to share one file. settings.json held lastSelectedServer and
// favoriteLinks — full vless:// / trojan:// / ss:// links, complete with UUIDs
// and passwords. That was a plaintext copy of exactly what subscriptions.json is
// encrypted to protect, so encrypting the subscriptions bought very little.
//
// The two halves are merged back together by GetSettings, so every caller —
// including the frontend — still sees one flat settings object and none of them
// needed changing.

// secretSettingKeys are the settings fields whose values are proxy links. These
// are the fields that move to the encrypted file; everything else in settings
// (toggles, DNS choice, domain and process lists) carries no credentials and is
// deliberately left readable so users can edit it by hand.
//
// "profiles" сидит здесь по той же причине, хотя учётные данные в нём не
// обязательны: профиль МОЖЕТ хранить ссылку на сервер, а разбирать содержимое
// поля, чтобы решать про каждый профиль отдельно, — это способ однажды
// ошибиться и записать чужой UUID открытым текстом. Поле целиком относится к
// секретным, и вопрос закрыт.
var secretSettingKeys = []string{"lastSelectedServer", "favoriteLinks", "profiles"}

// settingsPath returns the location of the plaintext settings file.
func (s *AppService) settingsPath() string {
	return filepath.Join(s.userDataDir, "settings.json")
}

// statePath returns the location of the encrypted settings file.
func (s *AppService) statePath() string {
	return filepath.Join(s.userDataDir, "state.json")
}

// readPlainSettingsLocked parses settings.json. A missing, unreadable or
// malformed file yields an empty map so the app falls back to defaults rather
// than refusing to start. Callers must already hold fileMu.
func (s *AppService) readPlainSettingsLocked() map[string]interface{} {
	data, err := os.ReadFile(s.settingsPath())
	if err != nil {
		if !os.IsNotExist(err) {
			s.logWarn("settings", "read error: %v", err)
		}
		return map[string]interface{}{}
	}

	var settings map[string]interface{}
	// Unmarshalling into a map rather than calling json.Valid also rejects a file
	// that parses but is not an object — an array or a bare string would other-
	// wise pass validation and then break every consumer downstream.
	if err := json.Unmarshal(data, &settings); err != nil || settings == nil {
		s.logWarn("settings", "settings.json contains invalid JSON — returning defaults")
		return map[string]interface{}{}
	}
	return settings
}

// writePlainSettingsLocked writes settings.json pretty-printed, so the file stays
// something a user can open in a text editor. The write goes through
// storage.WriteFile to make it atomic: settings.json is rewritten on every
// toggle, and a crash midway through would otherwise leave a truncated file that
// reads as "no settings at all". Callers must already hold fileMu.
func (s *AppService) writePlainSettingsLocked(settings map[string]interface{}) error {
	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode settings: %w", err)
	}
	return storage.WriteFile(s.settingsPath(), out)
}

// readSecretSettingsLocked decrypts state.json. A missing file is the normal
// state on a fresh install — it is only written once the user picks a server or
// stars one. A file that fails to decrypt has already been quarantined by
// ReadSecret; returning an empty map then costs the user their selection and
// favourites but leaves the rest of their settings intact.
// Callers must already hold fileMu.
func (s *AppService) readSecretSettingsLocked() map[string]interface{} {
	data, found, err := storage.ReadSecret(s.statePath())
	if err != nil {
		s.logWarn("settings", "state.json read error: %v", err)
		return map[string]interface{}{}
	}
	if !found {
		return map[string]interface{}{}
	}

	var secrets map[string]interface{}
	if err := json.Unmarshal(data, &secrets); err != nil || secrets == nil {
		s.logWarn("settings", "state.json contains invalid JSON — treating as empty")
		return map[string]interface{}{}
	}
	return secrets
}

// writeSecretSettingsLocked encrypts secrets into state.json. An empty set is
// still written out as "{}" rather than skipped: leaving the previous file in
// place would resurrect credentials the user has just cleared.
// Callers must already hold fileMu.
func (s *AppService) writeSecretSettingsLocked(secrets map[string]interface{}) error {
	data, err := json.Marshal(secrets)
	if err != nil {
		return fmt.Errorf("failed to encode secret settings: %w", err)
	}
	return storage.WriteSecret(s.statePath(), data)
}

// splitSecretSettings removes the credential-bearing fields from settings and
// returns them, leaving settings with only what is safe to store in the clear.
func splitSecretSettings(settings map[string]interface{}) map[string]interface{} {
	secrets := make(map[string]interface{}, len(secretSettingKeys))
	for _, key := range secretSettingKeys {
		if value, ok := settings[key]; ok {
			secrets[key] = value
			delete(settings, key)
		}
	}
	return secrets
}

// migrateSecretSettings moves credential fields left in settings.json by a build
// from before the split into the encrypted file, and strips them from the
// plaintext one.
//
// It runs once at startup rather than lazily on the next save, for the same
// reason storage.Init migrates eagerly: waiting for the user to happen to change
// a setting would leave their proxy credentials sitting in a world-readable file
// indefinitely, and a user who never touches the settings page would never
// trigger it at all.
//
// Failures are logged, not returned. A migration that could not complete leaves
// settings.json exactly as it was, so the app keeps working off the plaintext
// copy; the next save rewrites the file without those fields anyway.
func (s *AppService) migrateSecretSettings() {
	s.settings.fileMu.Lock()
	defer s.settings.fileMu.Unlock()

	settings := s.readPlainSettingsLocked()
	legacy := splitSecretSettings(settings)
	if len(legacy) == 0 {
		return
	}

	secrets := s.readSecretSettingsLocked()
	for key, value := range legacy {
		// state.json wins where both files carry a field: it is what every save
		// since the split has been writing to, so the plaintext copy is the stale
		// one.
		if _, exists := secrets[key]; !exists {
			secrets[key] = value
		}
	}

	if err := s.writeSecretSettingsLocked(secrets); err != nil {
		s.logWarn("settings", "could not encrypt credentials from settings.json: %v", err)
		return
	}
	// Only now is it safe to drop the plaintext copy — the encrypted file is on
	// disk and readable.
	if err := s.writePlainSettingsLocked(settings); err != nil {
		s.logWarn("settings", "could not strip credentials from settings.json: %v", err)
		return
	}
	s.logInfo("settings", "moved %d credential field(s) from settings.json into encrypted state.json", len(legacy))
}

// foldCustomDirect переносит снятое поле «домены для прямого доступа» в
// кастомные правила и возвращает, нашлось ли что переносить.
//
// Поле разворачивалось ровно в domain_suffix → direct, то есть в одно из
// сочетаний, которые и так даёт таблица правил; ради него в интерфейсе жили
// вторая текстареа и вторая кнопка «Сохранить». Домены при этом не
// выбрасываются: трафик, который ходил мимо туннеля, иначе молча пошёл бы в
// него.
//
// Перенесённые правила встают ПЕРЕД существующими, потому что в конфиге
// customDirect попадал в route.rules раньше customRules и перебивал их. Порядок
// должен пережить переезд, иначе у того, кто завёл и домен в поле, и правило
// «заблокировать» на него же, маршрут поменяется молча.
func foldCustomDirect(settings map[string]interface{}) bool {
	raw, present := settings["customDirect"]
	if !present {
		return false
	}
	delete(settings, "customDirect")

	domains, _ := raw.([]interface{})
	folded := make([]interface{}, 0, len(domains))
	for _, entry := range domains {
		domain, _ := entry.(string)
		if domain = strings.TrimSpace(domain); domain == "" {
			continue
		}
		folded = append(folded, map[string]interface{}{
			"action": "direct",
			"type":   "domain_suffix",
			"value":  domain,
		})
	}

	existing, _ := settings["customRules"].([]interface{})
	settings["customRules"] = append(folded, existing...)
	return true
}

// migrateCustomDirect прогоняет foldCustomDirect по сохранённым настройкам и по
// каждому профилю, один раз при старте.
//
// Профили — отдельно и в другом файле: у каждого свой набор маршрутов, лежат они
// в зашифрованной половине, и миграция одного верхнего уровня потеряла бы домены
// у всех, кто развёл настройки по профилям. Повторного прогона поле не
// переживает — foldCustomDirect его удаляет, — так что запуск идемпотентен.
func (s *AppService) migrateCustomDirect() {
	s.settings.fileMu.Lock()
	defer s.settings.fileMu.Unlock()

	if settings := s.readPlainSettingsLocked(); foldCustomDirect(settings) {
		if err := s.writePlainSettingsLocked(settings); err != nil {
			s.logWarn("settings", "could not fold customDirect into custom rules: %v", err)
		}
	}

	secrets := s.readSecretSettingsLocked()
	profiles, _ := secrets["profiles"].([]interface{})
	folded := false
	for _, entry := range profiles {
		profile, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		if nested, ok := profile["settings"].(map[string]interface{}); ok && foldCustomDirect(nested) {
			folded = true
		}
	}
	if folded {
		if err := s.writeSecretSettingsLocked(secrets); err != nil {
			s.logWarn("settings", "could not fold customDirect in profiles: %v", err)
		}
	}
}

type autostartDriver interface {
	target(name string) string
	setup(name, exePath string) error
	remove(name string) error
}

type securityAutostartDriver struct{}

func (securityAutostartDriver) target(name string) string         { return security.AutostartTarget(name) }
func (securityAutostartDriver) setup(name, exePath string) error { return security.SetupAutostart(name, exePath) }
func (securityAutostartDriver) remove(name string) error         { return security.RemoveAutostart(name) }

func (s *AppService) autostart() autostartDriver {
	if s.settings.autostart != nil {
		return s.settings.autostart
	}
	return securityAutostartDriver{}
}

const autostartName = "NeoBox"

func (s *AppService) applyAutostart(want bool) {
	exePath, err := os.Executable()
	if err != nil {
		s.logWarn("settings", "applyAutostart could not resolve executable path: %v", err)
		return
	}
	s.applyAutostartWith(s.autostart(), want, exePath)
}

func (s *AppService) applyAutostartWith(drv autostartDriver, want bool, exePath string) {
	wanted := "\"" + exePath + "\""
	current := drv.target(autostartName)

	switch {
	case want && current != wanted:
		if err := drv.setup(autostartName, exePath); err != nil {
			s.logWarn("settings", "autostart setup failed: %v", err)
		}
	case !want && current != "":
		if err := drv.remove(autostartName); err != nil {
			s.logWarn("settings", "autostart remove failed: %v", err)
		}
	}
}

// ValidateDNS проверяет значение поля «свой DNS» и возвращает пустую строку,
// если оно годится. Интерфейс зовёт её при вводе, чтобы непригодный адрес
// вскрывался на месте, а не при сборке конфига по нажатию «Подключиться».
//
// Проверяет тот же код, что и генерация: своя копия правил во фронтенде
// разошлась бы с этой при первой же правке.
func (s *AppService) ValidateDNS(setting string) string {
	return core.ValidateDNSSetting(setting)
}

// DNSResolverOwners отдаёт проверке утечки карту «адрес резолвера — владелец
// сети», ту же самую, по которой собирается конфиг. Своя копия во фронтенде
// разошлась бы с ней при первом добавленном провайдере — см. комментарий у
// core.DNSResolverOwners.
func (s *AppService) DNSResolverOwners() map[string]string {
	return core.DNSResolverOwners()
}

// GetSettings returns the user's settings as a JSON string, merging the
// plaintext half with the decrypted half. It is a pure read — it never writes to
// disk; moving credentials out of settings.json is migrateSecretSettings' job
// and happens once at startup.
func (s *AppService) GetSettings() string {
	s.settings.fileMu.Lock()
	defer s.settings.fileMu.Unlock()

	settings := s.readPlainSettingsLocked()

	for key, value := range s.readSecretSettingsLocked() {
		settings[key] = value
	}

	out, err := json.Marshal(settings)
	if err != nil {
		s.logError("settings", "GetSettings encode error: %v", err)
		return "{}"
	}
	return string(out)
}

const maxSettingsPayloadSize = 1024 * 1024 // 1 MB

func (s *AppService) SaveSettings(settingsJSON string) bool {
	if len(settingsJSON) > maxSettingsPayloadSize {
		s.logWarn("settings", "SaveSettings payload size %d exceeds limit of %d bytes", len(settingsJSON), maxSettingsPayloadSize)
		return false
	}

	var settings map[string]interface{}
	if err := json.Unmarshal([]byte(settingsJSON), &settings); err != nil || settings == nil {
		s.logWarn("settings", "SaveSettings refusing to write invalid JSON")
		return false
	}

	if dnsVal, ok := settings["customDns"].(string); ok && strings.TrimSpace(dnsVal) != "" {
		if reason := s.ValidateDNS(dnsVal); reason != "" {
			s.logWarn("settings", "SaveSettings invalid customDns %q: %s", dnsVal, reason)
			return false
		}
	}

	if mp, ok := settings["mixedPort"]; ok {
		switch v := mp.(type) {
		case float64:
			if v < 1 || v > 65535 {
				s.logWarn("settings", "SaveSettings invalid mixedPort: %v", v)
				return false
			}
		case string:
			p, err := strconv.Atoi(v)
			if err != nil || p < 1 || p > 65535 {
				s.logWarn("settings", "SaveSettings invalid mixedPort string: %v", v)
				return false
			}
		}
	}

	openAtLogin, _ := settings["openAtLogin"].(bool)
	s.applyAutostart(openAtLogin)

	lang, hasLang := settings["language"].(string)
	secrets := splitSecretSettings(settings)

	if err := func() error {
		s.settings.fileMu.Lock()
		defer s.settings.fileMu.Unlock()
		if err := s.writeSecretSettingsLocked(secrets); err != nil {
			return fmt.Errorf("failed to write encrypted state: %w", err)
		}
		if err := s.writePlainSettingsLocked(settings); err != nil {
			return fmt.Errorf("failed to write settings.json: %w", err)
		}
		return nil
	}(); err != nil {
		s.logError("settings", "SaveSettings: %v", err)
		return false
	}

	if hasLang {
		s.applyLanguage(lang)
	}

	// Галки в трее — второй экземпляр тех же трёх переключателей, и расходиться
	// им нельзя. Сюда приходит каждое их изменение, откуда бы оно ни пришло, —
	// включая клик по самой галке в трее, который возвращается сюда через
	// фронтенд.
	//
	// Из уже разобранного объекта, а не перечитыванием файла: fileMu только что
	// отпущен, и повторное чтение было бы гонкой с чужим сохранением.
	s.applyTrayToggles(trayTogglesFrom(settings))
	return true
}
