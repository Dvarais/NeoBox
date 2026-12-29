import type { JSX } from 'preact';
import { useRef } from 'preact/hooks';
import { Icon } from './Icon';
import { activeTabSignal, selectTabById, tSignal } from '../modules/store';
import {
  restartCore,
  restoreTunAction,
  runActiveServerSpeedTest,
  toggleConnection,
} from '../modules/connection-controller';

export function HomeView(): JSX.Element {
  const t = tSignal.value;
  const initialT = useRef(tSignal.peek()).current;
  const active = activeTabSignal.value === 'view-home';

  return (
    <section
      id="view-home"
      class={`view${active ? ' active' : ''}`}
      role="tabpanel"
      aria-labelledby="tab-view-home"
    >
      <h2 id="homeViewHeading" class="sr-only">
        {t.homeViewHeading}
      </h2>
      <div class="status-header">
        <div class="status-header-group status-header-left">
          <div class="status-badge" role="status">
            <div id="statusDot" class="status-dot" aria-hidden="true" />
            <span id="statusText">{initialT.statusOff}</span>
          </div>

          <div id="sessionTimerBadge" class="status-badge">
            <Icon name="clock" size={13} />
            <span id="sessionTimerText">00:00:00</span>
          </div>
        </div>

        <div class="status-header-group status-header-right">
          <div class="status-badge status-badge--accent">
            <span>IP: </span>
            <span id="currentIp">{initialT.ipDetermining}</span>
          </div>

          <div id="killSwitchBadge" class="status-badge status-badge--warning" role="status">
            <Icon name="shieldAlert" size={13} />
            <span id="killSwitchBadgeText">{t.killSwitchBadge}</span>
          </div>
        </div>
      </div>

      <div class="power-container">
        <button
          type="button"
          id="powerBtn"
          class="power-btn"
          aria-label={initialT.powerConnect}
          onClick={toggleConnection}
        >
          <Icon name="power" strokeWidth={2.5} />
        </button>
        <div id="powerStatusHint" class="power-status-hint">
          {initialT.hintDisconnected}
        </div>

        <div
          class="current-server-card current-server-card--interactive"
          id="activeServerCard"
          role="button"
          tabIndex={0}
          aria-label={t.servers}
          onClick={() => selectTabById('view-servers')}
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault();
              selectTabById('view-servers');
            }
          }}
        >
          <div class="server-icon" aria-hidden="true">
            <Icon name="globe" size={22} />
          </div>
          <div class="server-info">
            <div class="server-title-row">
              <h3 id="activeServerName">{initialT.noServerSelected}</h3>
              <span id="activeServerPing" class="active-server-ping">
                —
              </span>
              <button
                type="button"
                id="activeServerSpeedBtn"
                class="active-server-speed-btn"
                title={initialT.speedtestBtn}
                onClick={(e) => {
                  e.stopPropagation();
                  void runActiveServerSpeedTest();
                }}
              >
                {initialT.speedtestBtn}
              </button>
            </div>
            <p id="activeServerDetails">{initialT.selectLocation}</p>
          </div>
          <div class="server-card-action" aria-hidden="true">
            <Icon name="chevronRight" size={18} strokeWidth={2.5} />
          </div>
        </div>

        <div id="trafficCard" class="current-server-card card--stack">
          <div class="card-head">
            <div class="server-icon" aria-hidden="true">
              <Icon name="trafficFlow" size={20} />
            </div>
            <h3 id="trafficCardTitle">{t.speedMeterLabel}</h3>
          </div>
          <table class="traffic-meter traffic-meter--dashboard" aria-labelledby="trafficCardTitle">
            <thead>
              <tr>
                <td />
                <th scope="col">
                  <div class="traffic-col-head">
                    <Icon name="arrowDown" strokeWidth={2.5} className="traffic-arrow traffic-arrow--down" />
                    <span class="sr-only" id="trafficColDown">
                      {t.speedDownLabel}
                    </span>
                  </div>
                </th>
                <th scope="col">
                  <div class="traffic-col-head">
                    <Icon name="arrowUp" strokeWidth={2.5} className="traffic-arrow traffic-arrow--up" />
                    <span class="sr-only" id="trafficColUp">
                      {t.speedUpLabel}
                    </span>
                  </div>
                </th>
              </tr>
            </thead>
            <tbody>
              <tr class="traffic-row traffic-row--rate">
                <th scope="row" id="trafficRowNow">
                  {t.trafficRowNow}
                </th>
                <td>
                  <span class="traffic-value" id="speedDownValue">
                    0
                  </span>{' '}
                  <span class="traffic-unit" id="speedDownUnit">
                    KB/s
                  </span>
                </td>
                <td>
                  <span class="traffic-value" id="speedUpValue">
                    0
                  </span>{' '}
                  <span class="traffic-unit" id="speedUpUnit">
                    KB/s
                  </span>
                </td>
              </tr>
              <tr class="traffic-row traffic-row--total">
                <th scope="row" id="trafficRowSession">
                  {t.trafficRowSession}
                </th>
                <td>
                  <span class="traffic-value" id="totalDownValue">
                    0
                  </span>{' '}
                  <span class="traffic-unit" id="totalDownUnit">
                    B
                  </span>
                </td>
                <td>
                  <span class="traffic-value" id="totalUpValue">
                    0
                  </span>{' '}
                  <span class="traffic-unit" id="totalUpUnit">
                    B
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div id="tunStatusContainer" class="current-server-card">
          <div class="server-icon" id="tunStatusIcon" aria-hidden="true">
            <Icon name="shield" size={20} />
          </div>
          <div class="tun-status-row">
            <div class="server-info">
              <h3 id="tunStatusTitle">{t.tunStatusTitle}</h3>
              <p id="tunStatusText">{initialT.tunStatusChecking}</p>
            </div>
            <button id="restoreTunBtn" class="btn-glass" type="button" onClick={restoreTunAction}>
              <span id="restoreTunBtnText">{t.tunStatusRestoreBtn}</span>
            </button>
          </div>
        </div>

        <div class="controls">
          <button id="restartBtn" class="btn-glass" type="button" onClick={restartCore}>
            <Icon name="refresh" size={16} />
            <span id="restartBtnText">{t.restartBtn}</span>
          </button>
        </div>
      </div>
    </section>
  );
}
