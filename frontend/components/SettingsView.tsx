import type { JSX } from 'preact';
import { useRef } from 'preact/hooks';
import { Icon } from './Icon';
import { activeTabSignal, tSignal } from '../modules/store';

export function SettingsView(): JSX.Element {
  const t = tSignal.value;
  const initialT = useRef(tSignal.peek()).current;
  const active = activeTabSignal.value === 'view-settings';

  return (
    <section
      id="view-settings"
      class={`view${active ? ' active' : ''}`}
      role="tabpanel"
      aria-labelledby="tab-view-settings"
    >
      <div class="section-toolbar">
        <h2 id="appSettingsTitle">{t.appSettingsTitle}</h2>
        <span id="settingsAutoSaveBadge" class="settings-save-pill" role="status" aria-live="polite">
          <Icon name="check" size={12} strokeWidth={2.5} />
          <span id="settingsAutoSaveText">{t.statusSaved}</span>
        </span>
      </div>

      <div class="settings-card" id="settingsCardNetwork">
        <div class="settings-card-head">
          <h3 class="settings-card-title" id="networkSectionTitle">
            {t.networkSectionTitle}
          </h3>
          <p class="settings-card-desc" id="networkSectionDesc">
            {t.networkSectionDesc}
          </p>
        </div>
        <div class="settings-card-body">
          <div class="form-group form-group--flush">
            <label id="dnsServerLabel" htmlFor="dnsSelect">
              {t.dnsServerLabel}
            </label>
            <select id="dnsSelect">
              <option value="1.1.1.1">Cloudflare (1.1.1.1)</option>
              <option value="8.8.8.8">Google (8.8.8.8)</option>
              <option value="9.9.9.9">Quad9 (9.9.9.9)</option>
              <option value="custom">{t.placeholderDns}</option>
            </select>
            <input
              type="text"
              id="customDnsInput"
              placeholder={t.dnsCustomPlaceholder}
              aria-label={t.customDnsLabel}
            />
            <p id="customDnsHint" class="field-hint">
              {t.dnsCustomHint}
            </p>
            <div id="dnsPendingBar" class="rules-pending-bar">
              <span class="rules-pending-text" />
              <button class="btn-glass rules-pending-apply" type="button">
                {t.rulesApplyNow}
              </button>
            </div>
          </div>

          <div class="settings-subgroup">
            <label class="check-row">
              <input type="checkbox" id="tunModeCheckbox" />
              <span id="tunModeLabel">{t.tunModeLabel}</span>{' '}
              <span id="tunModeDesc" class="check-desc">
                {t.tunModeDesc}
              </span>
            </label>
            <label class="check-row">
              <input type="checkbox" id="systemProxyCheckbox" defaultChecked />{' '}
              <span id="systemProxyLabel">{t.systemProxyLabel}</span>
            </label>
            <div class="lan-sharing-row">
              <label class="check-row">
                <input type="checkbox" id="allowLanCheckbox" />
                <span id="allowLanLabel">{t.allowLanLabel}</span>{' '}
                <span id="allowLanDesc" class="check-desc">
                  {t.allowLanDesc}
                </span>
              </label>
              <button type="button" id="openLanSharingBtn" class="btn-glass lan-sharing-btn">
                <Icon name="smartphone" size={14} className="btn-inline-icon" />
                <span id="openLanSharingBtnText">{t.openLanSharingBtn}</span>
              </button>
            </div>
            <div id="networkInterceptionHint" class="settings-interception-banner" role="status">
              <Icon name="info" size={14} />
              <span id="networkInterceptionText">{initialT.interceptionBoth}</span>
            </div>
          </div>
        </div>
      </div>

      <div class="settings-card" id="settingsCardSecurity">
        <div class="settings-card-head">
          <h3 class="settings-card-title" id="securityTitle">
            {t.securityTitle}
          </h3>
          <p class="settings-card-desc" id="securityDesc">
            {t.securityDesc}
          </p>
        </div>
        <div class="settings-card-body">
          <div class="settings-instrument-box" id="killSwitchWidget">
            <div class="settings-instrument-header">
              <label class="check-row check-row--flush" htmlFor="killSwitchCheckbox">
                <input type="checkbox" id="killSwitchCheckbox" />
                <span id="killSwitchLabel" class="settings-instrument-label">
                  {t.killSwitchLabel}
                </span>
              </label>
              <div
                id="killSwitchStatusBadge"
                class="security-status-pill security-status-pill--off"
                role="status"
                aria-live="polite"
              >
                <span class="security-status-dot" aria-hidden="true" />
                <span id="killSwitchStatusText">{initialT.killSwitchStatusOff}</span>
              </div>
            </div>
            <p id="killSwitchDesc" class="settings-instrument-desc">
              {t.killSwitchDesc}
            </p>
            <div class="settings-failsafe-note">
              <Icon name="shieldCheck" size={14} />
              <span id="killSwitchFailsafeNotice">{t.killSwitchFailsafeNotice}</span>
            </div>
          </div>

          <div class="settings-grid settings-grid--2col">
            <label class="check-row">
              <input type="checkbox" id="dnsLeakCheckbox" defaultChecked />{' '}
              <span id="dnsLeakLabel">{t.dnsLeakLabel}</span>
            </label>
            <label class="check-row">
              <input type="checkbox" id="ipv6LeakCheckbox" defaultChecked />{' '}
              <span id="ipv6LeakLabel">{t.ipv6LeakLabel}</span>
            </label>
            <label class="check-row">
              <input type="checkbox" id="fakeDnsCheckbox" defaultChecked />{' '}
              <span id="fakeDnsLabel">{t.fakeDnsLabel}</span>{' '}
              <span id="fakeDnsDesc" class="check-desc">
                {t.fakeDnsDesc}
              </span>
            </label>
            <label class="check-row">
              <input type="checkbox" id="verboseLoggingCheckbox" />{' '}
              <span id="verboseLoggingLabel">{t.verboseLoggingLabel}</span>{' '}
              <span id="verboseLoggingDesc" class="check-desc">
                {t.verboseLoggingDesc}
              </span>
            </label>
            <label class="check-row">
              <input type="checkbox" id="tlsFragmentCheckbox" />{' '}
              <span id="tlsFragmentLabel">{t.tlsFragmentLabel}</span>{' '}
              <span id="tlsFragmentDesc" class="check-desc">
                {t.tlsFragmentDesc}
              </span>
            </label>
            <label class="check-row">
              <input type="checkbox" id="allowInsecureHttpCheckbox" />{' '}
              <span id="allowInsecureHttpLabel">{t.allowInsecureHttpLabel}</span>{' '}
              <span id="allowInsecureHttpDesc" class="check-desc">
                {t.allowInsecureHttpDesc}
              </span>
            </label>
          </div>
        </div>
      </div>

      <div class="settings-card" id="settingsCardSystem">
        <div class="settings-card-head">
          <h3 class="settings-card-title" id="systemIntegrationTitle">
            {t.systemIntegrationTitle}
          </h3>
          <p class="settings-card-desc" id="systemIntegrationDesc">
            {t.systemIntegrationDesc}
          </p>
        </div>
        <div class="settings-card-body">
          <div class="settings-grid settings-grid--2col">
            <label class="check-row">
              <input type="checkbox" id="openAtLoginCheckbox" />{' '}
              <span id="openAtLoginLabel">{t.openAtLoginLabel}</span>
            </label>
            <label class="check-row">
              <input type="checkbox" id="startMinimizedCheckbox" />{' '}
              <span id="startMinimizedLabel">{t.startMinimizedLabel}</span>
            </label>
            <label class="check-row">
              <input type="checkbox" id="autoConnectCheckbox" />{' '}
              <span id="autoConnectLabel">{t.autoConnectLabel}</span>
            </label>
            <label class="check-row">
              <input type="checkbox" id="rememberServerCheckbox" defaultChecked />{' '}
              <span id="rememberServerLabel">{t.rememberServerLabel}</span>
            </label>
            <label class="check-row">
              <input type="checkbox" id="autoUpdateSubsCheckbox" />{' '}
              <span id="autoUpdateSubsLabel">{t.autoUpdateSubsLabel}</span>
            </label>
          </div>

          <div class="settings-hotkeys-block">
            <label class="check-row">
              <input type="checkbox" id="globalHotkeysCheckbox" />{' '}
              <span id="globalHotkeysLabel">{t.globalHotkeysLabel}</span>{' '}
              <span id="globalHotkeysDesc" class="check-desc">
                {t.globalHotkeysDesc}
              </span>
            </label>
            <div class="hotkey-row">
              <label id="hotkeyToggleLabel" htmlFor="hotkeyToggleInput">
                {t.hotkeyToggleLabel}
              </label>
              <input
                type="text"
                id="hotkeyToggleInput"
                readOnly
                defaultValue="Ctrl+Shift+V"
                aria-label={t.hotkeyToggleLabel}
              />
              <label id="hotkeyShowLabel" htmlFor="hotkeyShowInput">
                {t.hotkeyShowLabel}
              </label>
              <input
                type="text"
                id="hotkeyShowInput"
                readOnly
                defaultValue="Ctrl+Shift+B"
                aria-label={t.hotkeyShowLabel}
              />
            </div>
            <p id="hotkeyHint" class="field-hint">
              {t.hotkeyHint}
            </p>
          </div>
        </div>
      </div>

      <div class="settings-card" id="settingsCardAppearance">
        <div class="settings-card-head">
          <h3 class="settings-card-title" id="appearanceTitle">
            {t.appearanceTitle}
          </h3>
          <p class="settings-card-desc" id="appearanceDesc">
            {t.appearanceDesc}
          </p>
        </div>
        <div class="settings-card-body">
          <div class="theme-presets" id="themePresets" role="radiogroup" aria-labelledby="appearanceTitle" />

          <div class="theme-fields">
            <div class="theme-field">
              <span class="theme-field-label" id="themeSchemeLabel">
                {t.themeSchemeLabel}
              </span>
              <div class="theme-field-body">
                <div class="theme-modes" role="radiogroup" aria-labelledby="themeSchemeLabel">
                  <button
                    type="button"
                    class="theme-mode"
                    data-scheme="dark"
                    role="radio"
                    aria-checked="true"
                    id="themeSchemeDark"
                  >
                    {t.themeSchemeDark}
                  </button>
                  <button
                    type="button"
                    class="theme-mode"
                    data-scheme="light"
                    role="radio"
                    aria-checked="false"
                    id="themeSchemeLight"
                  >
                    {t.themeSchemeLight}
                  </button>
                </div>
              </div>
            </div>

            <div class="theme-field">
              <span class="theme-field-label" id="themeAccentLabel">
                {t.themeAccentLabel}
              </span>
              <div class="theme-field-body">
                <input
                  type="color"
                  id="themeAccentInput"
                  class="color-well"
                  aria-labelledby="themeAccentLabel"
                />
                <input
                  type="text"
                  id="themeAccentHex"
                  class="color-hex"
                  spellcheck={false}
                  maxLength={7}
                  aria-label={t.themeAccentHexAria}
                />
              </div>
            </div>

            <div class="theme-field">
              <span class="theme-field-label" id="themeBgLabel">
                {t.themeBgLabel}
              </span>
              <div class="theme-field-body">
                <div class="theme-modes" role="radiogroup" aria-labelledby="themeBgLabel">
                  <button
                    type="button"
                    class="theme-mode"
                    data-mode="solid"
                    role="radio"
                    aria-checked="false"
                    id="themeModeSolid"
                  >
                    {t.themeModeSolid}
                  </button>
                  <button
                    type="button"
                    class="theme-mode"
                    data-mode="linear"
                    role="radio"
                    aria-checked="true"
                    id="themeModeLinear"
                  >
                    {t.themeModeLinear}
                  </button>
                  <button
                    type="button"
                    class="theme-mode"
                    data-mode="radial"
                    role="radio"
                    aria-checked="false"
                    id="themeModeRadial"
                  >
                    {t.themeModeRadial}
                  </button>
                </div>
              </div>
            </div>

            <div class="theme-field">
              <span class="theme-field-label" id="themeStopsLabel">
                {t.themeStopsLabel}
              </span>
              <div class="theme-field-body">
                <div class="theme-stops" id="themeStops" />
                <button type="button" id="themeStopAdd" class="btn-glass btn-compact">
                  {t.themeStopAdd}
                </button>
                <button type="button" id="themeStopRemove" class="btn-glass btn-compact">
                  {t.themeStopRemove}
                </button>
              </div>
            </div>

            <div class="theme-field" id="themeAngleField">
              <label class="theme-field-label" id="themeAngleLabel" htmlFor="themeAngle">
                {t.themeAngleLabel}
              </label>
              <div class="theme-field-body">
                <input type="range" id="themeAngle" min={0} max={360} step={15} defaultValue="90" />
                <span class="theme-angle" id="themeAngleValue">
                  90°
                </span>
              </div>
            </div>
          </div>

          <p class="theme-contrast" id="themeContrast" role="status" />

          <button id="themeResetBtn" class="btn-glass" type="button">
            <Icon name="rotateHalf" size={14} />
            <span id="themeResetBtnText">{t.themeReset}</span>
          </button>
        </div>
      </div>

      <div class="settings-card" id="settingsCardProfiles">
        <div class="settings-card-head">
          <h3 class="settings-card-title" id="profilesTitle">
            {t.profilesTitle}
          </h3>
          <p class="settings-card-desc" id="profilesDesc">
            {t.profilesDesc}
          </p>
        </div>
        <div class="settings-card-body">
          <div id="profilesList" class="profiles-list" />
          <p id="profilesEmpty" class="profiles-empty">
            {t.profilesEmpty}
          </p>
          <div class="sub-actions-row sub-actions-row--flush">
            <button id="saveProfileBtn" class="btn-glass" type="button">
              <Icon name="save" size={14} />
              <span id="saveProfileBtnText">{t.saveProfileBtn}</span>
            </button>
            <label class="check-row check-row--inline">
              <input type="checkbox" id="profileIncludeServerCheckbox" />{' '}
              <span id="profileIncludeServerLabel">{t.profileIncludeServerLabel}</span>
            </label>
          </div>

          <div class="settings-card-subblock">
            <h4 class="settings-card-subtitle" id="transferTitle">
              {t.transferTitle}
            </h4>
            <p class="settings-card-desc" id="transferDesc">
              {t.transferDesc}
            </p>
            <div class="sub-actions-row sub-actions-row--flush">
              <button id="exportSettingsBtn" class="btn-glass" type="button">
                <Icon name="downloadBox" size={14} />
                <span id="exportSettingsBtnText">{t.exportSettingsBtn}</span>
              </button>
              <button id="importSettingsBtn" class="btn-glass" type="button">
                <Icon name="uploadBox" size={14} />
                <span id="importSettingsBtnText">{t.importSettingsBtn}</span>
              </button>
            </div>
            <div class="settings-transfer-note">
              <Icon name="lock" size={14} />
              <span id="transferSafeNotice">{t.transferSafeNotice}</span>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
