import type { JSX } from 'preact';
import { useRef } from 'preact/hooks';
import { Icon } from './Icon';
import { activeTabSignal, tSignal } from '../modules/store';

export function HistoryView(): JSX.Element {
  const t = tSignal.value;
  const initialT = useRef(tSignal.peek()).current;
  const active = activeTabSignal.value === 'view-history';

  return (
    <section
      id="view-history"
      class={`view${active ? ' active' : ''}`}
      role="tabpanel"
      aria-labelledby="tab-view-history"
    >
      <div class="section-toolbar section-toolbar--loose">
        <h2 id="historyTitle">{t.historyTitle}</h2>
        <button id="clearHistoryBtn" class="btn-glass" type="button">
          <Icon name="trash" size={14} />
          <span id="clearHistoryBtnText">{t.historyClearBtn}</span>
        </button>
      </div>

      <div class="history-stats-row" id="historyStatsRow">
        <div class="history-stat-card">
          <div class="history-stat-icon-wrap" aria-hidden="true">
            <Icon name="link" size={18} className="history-stat-icon" />
          </div>
          <div class="history-stat-info">
            <span class="history-stat-value" id="historyStatSessions">
              0
            </span>
            <span class="history-stat-label" id="historyStatSessionsLabel">
              {t.historyStatSessionsLabel}
            </span>
          </div>
        </div>
        <div class="history-stat-card">
          <div class="history-stat-icon-wrap" aria-hidden="true">
            <Icon name="clock" size={18} className="history-stat-icon" />
          </div>
          <div class="history-stat-info">
            <span class="history-stat-value" id="historyStatTime">
              {`0${initialT.durationHour} 0${initialT.durationMin}`}
            </span>
            <span class="history-stat-label" id="historyStatTimeLabel">
              {t.historyStatTimeLabel}
            </span>
          </div>
        </div>
        <div class="history-stat-card">
          <div class="history-stat-icon-wrap" aria-hidden="true">
            <Icon name="downloadArrow" size={18} className="history-stat-icon" />
          </div>
          <div class="history-stat-info">
            <span class="history-stat-value" id="historyStatDown">
              0 B
            </span>
            <span class="history-stat-label" id="historyStatDownLabel">
              {t.historyStatDownLabel}
            </span>
          </div>
        </div>
        <div class="history-stat-card">
          <div class="history-stat-icon-wrap" aria-hidden="true">
            <Icon name="uploadArrow" size={18} className="history-stat-icon" />
          </div>
          <div class="history-stat-info">
            <span class="history-stat-value" id="historyStatUp">
              0 B
            </span>
            <span class="history-stat-label" id="historyStatUpLabel">
              {t.historyStatUpLabel}
            </span>
          </div>
        </div>
      </div>

      <div id="historyList" class="history-list" />

      <div id="historyEmpty" class="history-empty" role="status">
        <Icon name="clock" size={44} strokeWidth={1.5} className="empty-state-icon" />
        <p id="historyEmptyText">{t.historyEmptyText}</p>
      </div>
    </section>
  );
}
