import type { JSX } from 'preact';
import { Icon } from './Icon';
import { activeTabSignal, tSignal } from '../modules/store';

export function ConnectionsView(): JSX.Element {
  const t = tSignal.value;
  const active = activeTabSignal.value === 'view-connections';

  return (
    <section
      id="view-connections"
      class={`view${active ? ' active' : ''}`}
      role="tabpanel"
      aria-labelledby="tab-view-connections"
    >
      <div class="section-toolbar section-toolbar--tight">
        <h2 id="connectionsTitle">{t.connections}</h2>
        <div class="section-toolbar-actions">
          <span id="connectionsFlash" />
          <span id="connectionsCount" />
          <div id="connViewSwitch" class="conn-view-switch" role="group" aria-label={t.connViewLabel}>
            <button
              type="button"
              id="connViewGrouped"
              class="conn-view-btn active"
              data-view="grouped"
              aria-pressed="true"
            >
              {t.connViewGrouped}
            </button>
            <button
              type="button"
              id="connViewFlat"
              class="conn-view-btn"
              data-view="flat"
              aria-pressed="false"
            >
              {t.connViewFlat}
            </button>
          </div>
          <div id="connSortSwitch" class="conn-view-switch" role="group" aria-label={t.connSortLabel}>
            <button
              type="button"
              id="connSortName"
              class="conn-view-btn active"
              data-sort="name"
              aria-pressed="true"
            >
              {t.connSortName}
            </button>
            <button
              type="button"
              id="connSortTraffic"
              class="conn-view-btn"
              data-sort="traffic"
              aria-pressed="false"
            >
              {t.connSortTraffic}
            </button>
          </div>
        </div>
      </div>
      <p id="connectionsDesc">{t.connectionsDesc}</p>
      <div class="conn-panel">
        <div id="connectionsEmpty" class="conn-empty">
          {t.connectionsEmpty}
        </div>
        <div class="conn-scroll conn-groups" id="connectionsGrouped">
          <section class="conn-section" aria-labelledby="connGroupSitesTitle">
            <h3 class="conn-section-title" id="connGroupSitesTitle">
              {t.connGroupSites}
            </h3>
            <div id="connSitesList" />
            <p class="conn-section-empty" id="connSitesEmpty">
              {t.connGroupSitesEmpty}
            </p>
          </section>
          <section class="conn-section" aria-labelledby="connGroupProgramsTitle">
            <h3 class="conn-section-title" id="connGroupProgramsTitle">
              {t.connGroupPrograms}
            </h3>
            <div id="connProgramsList" />
            <p class="conn-section-empty" id="connProgramsEmpty">
              {t.connGroupProgramsEmpty}
            </p>
          </section>
        </div>

        <div class="conn-scroll" id="connectionsFlatWrap">
          <table class="conn-table" aria-label={t.connTableLabel} id="connTable">
            <thead>
              <tr>
                <th scope="col" id="connColHost">
                  {t.connColHost}
                </th>
                <th scope="col" id="connColDest">
                  {t.connColDest}
                </th>
                <th scope="col" id="connColProcess">
                  {t.connColProcess}
                </th>
                <th scope="col" id="connColRule">
                  {t.connColRule}
                </th>
                <th scope="col" id="connColTraffic">
                  {t.connColTraffic}
                </th>
                <th scope="col" id="connColAge">
                  {t.connColAge}
                </th>
                <th scope="col" id="connColActions">
                  {t.connColActions}
                </th>
              </tr>
            </thead>
            <tbody id="connectionsBody" />
          </table>
        </div>
      </div>
      <div id="rulesPendingConnections" class="rules-pending-bar">
        <div class="rules-pending-left">
          <Icon name="alertCircle" size={15} />
          <span class="rules-pending-text" />
        </div>
        <button class="btn-glass rules-pending-apply" type="button">
          {t.rulesApplyNow}
        </button>
      </div>
    </section>
  );
}
