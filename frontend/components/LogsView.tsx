import type { JSX } from 'preact';
import { Icon } from './Icon';
import { activeTabSignal, tSignal } from '../modules/store';

export function LogsView(): JSX.Element {
  const t = tSignal.value;
  const active = activeTabSignal.value === 'view-logs';

  return (
    <section
      id="view-logs"
      class={`view${active ? ' active' : ''}`}
      role="tabpanel"
      aria-labelledby="tab-view-logs"
    >
      <div class="section-toolbar">
        <h2 id="logsTitle">{t.logsTitle}</h2>
        <div class="section-toolbar-actions">
          <div class="log-search">
            <Icon name="search" size={14} />
            <input
              type="search"
              id="logSearchInput"
              placeholder={t.logSearchPlaceholder}
              aria-label={t.logSearchPlaceholder}
            />
          </div>
          <button id="saveLogsBtn" class="btn-glass" type="button" title={t.saveLogsBtnTitle}>
            <Icon name="downloadBox" size={13} />
            <span id="saveLogsBtnText">{t.saveLogsBtn}</span>
          </button>
          <button id="clearLogsBtn" class="btn-glass" type="button">
            {t.logsClearBtn}
          </button>
        </div>
      </div>
      <div class="log-viewer">
        <div id="logTabs" class="log-tabs" role="group" aria-label={t.logFilterLabel}>
          <button type="button" class="log-tab active" data-filter="ALL" aria-pressed="true">
            {t.logAll}
          </button>
          <button type="button" class="log-tab" data-filter="DEBUG" aria-pressed="false">
            {t.logDebug}
          </button>
          <button type="button" class="log-tab" data-filter="INFO" aria-pressed="false">
            {t.logInfo}
          </button>
          <button type="button" class="log-tab" data-filter="WARN" aria-pressed="false">
            {t.logWarn}
          </button>
          <button type="button" class="log-tab" data-filter="ERROR" aria-pressed="false">
            {t.logError}
          </button>
        </div>
        <div class="log-output" id="fullLogOutput" tabIndex={0} role="log" aria-label={t.logsTitle} />
        <p class="log-empty" id="logsEmpty">
          {t.logsEmptyText}
        </p>
      </div>
    </section>
  );
}
