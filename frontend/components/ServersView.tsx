import type { JSX } from 'preact';
import { useRef } from 'preact/hooks';
import { Icon } from './Icon';
import { activeTabSignal, tSignal } from '../modules/store';

export function ServersView(): JSX.Element {
  const t = tSignal.value;
  const initialT = useRef(tSignal.peek()).current;
  const active = activeTabSignal.value === 'view-servers';

  return (
    <section
      id="view-servers"
      class={`view${active ? ' active' : ''}`}
      role="tabpanel"
      aria-labelledby="tab-view-servers"
    >
      <div class="sub-manage-panel" id="subManagePanel">
        <div
          class="sub-manage-header"
          id="subManageHeader"
          role="button"
          tabIndex={0}
          aria-expanded="false"
          aria-controls="subManageBody"
        >
          <div class="sub-manage-title-wrap">
            <Icon name="bookOpen" size={16} className="sub-manage-icon" />
            <h2 id="subManagementTitle">{t.subManagement}</h2>
            <span class="sub-manage-badge" id="subManageBadge" />
          </div>
          <button
            type="button"
            id="toggleSubPanelBtn"
            class="btn-glass btn-icon-only sub-toggle-btn"
            aria-label={t.subManagement}
            tabIndex={-1}
          >
            <Icon name="chevronDown" size={14} className="sub-toggle-chevron" />
          </button>
        </div>
        <div class="sub-manage-body" id="subManageBody">
          <div class="sub-add-row">
            <input
              type="text"
              id="subName"
              placeholder={t.subNamePlaceholder}
              aria-label={t.subNamePlaceholder}
            />
            <input
              type="text"
              id="subUrl"
              placeholder={t.subUrlPlaceholder}
              aria-label={t.subUrlPlaceholder}
            />
            <button id="addSubBtn" class="btn-glass" type="button">
              {t.addBtn}
            </button>
          </div>
          <div class="sub-actions-row">
            <button id="updateSubBtn" class="btn-glass" type="button" title={t.updateCurrentBtnTitle}>
              {t.updateCurrentBtn}
            </button>
            <button id="importClipboardBtn" class="btn-glass" type="button">
              {t.importClipboardBtn}
            </button>
            <button id="importQrBtn" class="btn-glass" type="button">
              {t.importQrBtn}
            </button>
          </div>
        </div>
      </div>

      <div class="locations-section-header">
        <div class="locations-title-row">
          <h2 id="myLocationsTitle">{t.myLocations}</h2>
          <span class="servers-count-badge" id="serversCountBadge" />
        </div>
        <div id="subscription-tabs" class="subscription-tabs" role="tablist" aria-label={t.subTabsLabel} />
        <div id="subStatusLine" class="sub-status-line" role="status" />
      </div>

      <div class="servers-toolbar">
        <div class="search-field servers-search-field">
          <Icon name="search" size={15} className="search-field-icon" />
          <input
            id="serverSearchInput"
            type="text"
            placeholder={t.serverSearchPlaceholder}
            aria-label={t.serverSearchPlaceholder}
          />
          <kbd class="search-kbd" aria-hidden="true">
            Ctrl K
          </kbd>
        </div>
        <div class="servers-toolbar-actions">
          <button
            id="bestServerBtn"
            class="btn-glass btn-best-server"
            type="button"
            title={t.bestServerBtnTitle}
          >
            <Icon name="zap" size={14} />
            <span id="bestServerBtnText">{t.bestServerBtn}</span>
          </button>
          <div class="sort-dropdown">
            <button
              type="button"
              id="sortBtn"
              class="btn-glass"
              aria-haspopup="true"
              aria-expanded="false"
              aria-controls="sortMenu"
            >
              <Icon name="arrowUpDown" size={14} />
              <span id="sortBtnText">{t.sortBtn}</span>
            </button>
            <div class="sort-menu" id="sortMenu" role="menu" aria-label={t.sortMenuLabel}>
              <button
                type="button"
                class="sort-item active"
                role="menuitemradio"
                aria-checked="true"
                data-sort="default"
              >
                <Icon name="refresh" size={14} />
                <span>{t.sortDefault}</span>
              </button>
              <button
                type="button"
                class="sort-item"
                role="menuitemradio"
                aria-checked="false"
                data-sort="ping"
              >
                <Icon name="zap" size={14} />
                <span>{t.sortPing}</span>
              </button>
              <button
                type="button"
                class="sort-item"
                role="menuitemradio"
                aria-checked="false"
                data-sort="name"
              >
                <Icon name="type" size={14} />
                <span>{t.sortName}</span>
              </button>
              <button
                type="button"
                class="sort-item"
                role="menuitemradio"
                aria-checked="false"
                data-sort="protocol"
              >
                <Icon name="radio" size={14} />
                <span>{t.sortProtocol}</span>
              </button>
            </div>
          </div>
          <button id="pingAllBtn" class="btn-glass" type="button">
            <Icon name="signalBars" size={14} />
            <span id="pingAllBtnText">{t.pingAllBtn}</span>
          </button>
          <button id="dnsLeakBtn" class="btn-glass" type="button">
            <Icon name="shield" size={14} />
            <span id="dnsLeakBtnText">{t.dnsLeakBtn}</span>
          </button>
        </div>
      </div>

      <div id="serversGrid" class="server-grid" role="list" aria-label={t.serverListLabel} />

      <div id="serversEmpty" class="empty-state">
        <Icon name="globe" size={48} strokeWidth={1.5} className="empty-state-icon" />
        <p id="serversEmptyText">{initialT.noSubscriptions}</p>
      </div>
    </section>
  );
}
