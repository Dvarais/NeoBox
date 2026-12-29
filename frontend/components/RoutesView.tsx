import type { JSX } from 'preact';
import { Icon } from './Icon';
import { activeTabSignal, tSignal } from '../modules/store';

export function RoutesView(): JSX.Element {
  const t = tSignal.value;
  const active = activeTabSignal.value === 'view-routes';

  return (
    <section
      id="view-routes"
      class={`view${active ? ' active' : ''}`}
      role="tabpanel"
      aria-labelledby="tab-view-routes"
    >
      <div class="section-toolbar section-toolbar--loose">
        <h2 id="routeSettingsTitle">{t.routeSettings}</h2>
      </div>

      <div class="routes-card" id="routesCardGeo">
        <div class="routes-card-head">
          <div class="routes-card-title-row">
            <Icon name="globeAlt" size={18} className="routes-card-icon" />
            <h3 class="routes-card-title">{t.routesRegionalTitle}</h3>
          </div>
          <p class="routes-card-desc">{t.routesRegionalDesc}</p>
        </div>
        <div class="routes-card-body">
          <div class="routes-instrument-box">
            <label class="check-row check-row--flush" for="bypassRuCheckbox">
              <input type="checkbox" id="bypassRuCheckbox" />
              <span id="bypassRuLabel" class="routes-toggle-label">
                {t.bypassRuLabel}
              </span>
            </label>
            <p class="routes-instrument-hint">{t.routesBypassRuHint}</p>
          </div>
          <div class="routes-instrument-box">
            <label class="check-row check-row--flush" for="blockTorrentCheckbox">
              <input type="checkbox" id="blockTorrentCheckbox" />
              <span id="blockTorrentLabel" class="routes-toggle-label">
                {t.blockTorrentLabel}
              </span>
            </label>
            <p id="blockTorrentDesc" class="routes-instrument-hint">
              {t.blockTorrentDesc}
            </p>
          </div>
          <div class="routes-instrument-box">
            <label class="check-row check-row--flush" for="blockQuicCheckbox">
              <input type="checkbox" id="blockQuicCheckbox" />
              <span id="blockQuicLabel" class="routes-toggle-label">
                {t.blockQuicLabel}
              </span>
            </label>
            <p id="blockQuicDesc" class="routes-instrument-hint">
              {t.blockQuicDesc}
            </p>
          </div>
        </div>
      </div>

      <div class="routes-card" id="routesCardSplit">
        <div class="routes-card-head">
          <div class="routes-card-title-row">
            <Icon name="monitor" size={18} className="routes-card-icon" />
            <h3 class="routes-card-title" id="splitTunnelingTitle">
              {t.splitTunnelingTitle}
            </h3>
            <span class="routes-mode-pill">{t.tunOnlyBadge}</span>
          </div>
          <p class="routes-card-desc" id="splitTunnelingDesc">
            {t.splitTunnelingDesc}
          </p>
        </div>
        <div class="routes-card-body">
          <div id="processTabsGroup" class="process-mode-tabs" role="group" aria-label={t.processModeLabel}>
            <button type="button" class="process-tab active" data-mode="blacklist" aria-pressed="true">
              {t.blacklistTab}
            </button>
            <button type="button" class="process-tab" data-mode="whitelist" aria-pressed="false">
              {t.whitelistTab}
            </button>
          </div>
          <input type="hidden" id="processModeHidden" defaultValue="blacklist" />

          <div class="routes-editor-wrap">
            <textarea
              id="processListBlacklist"
              rows={5}
              placeholder={t.blacklistPlaceholder}
              aria-label={t.blacklistTab}
              spellcheck={false}
            />
            <textarea
              id="processListWhitelist"
              rows={5}
              placeholder={t.whitelistPlaceholder}
              aria-label={t.whitelistTab}
              spellcheck={false}
            />
          </div>

          <div class="routes-save-row">
            <button
              id="saveAppsBtn"
              class="btn-glass"
              type="button"
            >
              {t.saveAppsBtn}
            </button>
            <button id="openProcessPickerBtn" class="btn-glass" type="button">
              <Icon name="search" size={14} className="btn-inline-icon" />
              <span id="openProcessPickerBtnText">{t.openProcessPickerBtn}</span>
            </button>
            <span id="appsStatus" class="routes-status-indicator">
              {t.statusDone}
            </span>
          </div>
        </div>
      </div>

      <div class="routes-card" id="routesCardCustom">
        <div class="routes-card-head">
          <div class="routes-card-title-row">
            <Icon name="shuffle" size={18} className="routes-card-icon" />
            <h3 class="routes-card-title" id="customRoutesTitle">
              {t.customRoutesTitle}
            </h3>
          </div>
          <p class="routes-card-desc" id="customRoutesDesc">
            {t.customRoutesDesc}
          </p>
        </div>
        <div class="routes-card-body">
          <div id="rulesPendingRoutes" class="rules-pending-bar">
            <div class="rules-pending-left">
              <Icon name="alertCircle" size={15} />
              <span class="rules-pending-text" />
            </div>
            <button class="btn-glass rules-pending-apply" type="button">
              {t.rulesApplyNow}
            </button>
          </div>

          <div id="customRulesList" class="custom-rules-list" />

          <div class="rule-builder-panel">
            <div class="rule-builder-row">
              <select id="newRuleAction" aria-label={t.ruleActionLabel}>
                <option id="optActionDirect" value="direct">
                  {t.actionDirectOption}
                </option>
                <option id="optActionProxy" value="proxy">
                  {t.actionProxyOption}
                </option>
                <option id="optActionBlock" value="block">
                  {t.actionBlockOption}
                </option>
              </select>
              <select id="newRuleType" aria-label={t.ruleTypeLabel}>
                <option id="optTypeSuffix" value="domain_suffix">
                  {t.typeSuffixOption}
                </option>
                <option id="optTypeDomain" value="domain">
                  {t.typeDomainOption}
                </option>
                <option id="optTypeKeyword" value="domain_keyword">
                  {t.typeKeywordOption}
                </option>
                <option id="optTypeIp" value="ip_cidr">
                  {t.typeIpOption}
                </option>
                <option id="optTypeProcess" value="process">
                  {t.typeProcessOption}
                </option>
              </select>
              <input
                type="text"
                id="newRuleValue"
                placeholder={t.ruleValuePlaceholder}
                aria-label={t.ruleValuePlaceholder}
                spellcheck={false}
              />
              <button id="addCustomRuleBtn" class="btn-glass" type="button">
                {t.addCustomRuleBtn}
              </button>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
