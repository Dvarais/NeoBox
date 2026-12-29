import type { JSX } from 'preact';
import { Icon } from './Icon';
import type { IconName } from '../modules/icons';
import {
  activeTabSignal,
  languageSignal,
  selectTabById,
  TAB_ORDER,
  tSignal,
} from '../modules/store';
import type { TabId } from '../modules/store';
import { toggleLanguage } from '../modules/settings-controller';
import type { Translations } from '../modules/translations';

interface TabMeta {
  id: TabId;
  icon: IconName;
  labelKey: keyof Pick<
    Translations,
    'home' | 'servers' | 'history' | 'routes' | 'connections' | 'settings' | 'logs'
  >;
}

const TABS: readonly TabMeta[] = [
  { id: 'view-home', icon: 'home', labelKey: 'home' },
  { id: 'view-servers', icon: 'globe', labelKey: 'servers' },
  { id: 'view-history', icon: 'clock', labelKey: 'history' },
  { id: 'view-routes', icon: 'gitBranch', labelKey: 'routes' },
  { id: 'view-connections', icon: 'link', labelKey: 'connections' },
  { id: 'view-settings', icon: 'settings', labelKey: 'settings' },
  { id: 'view-logs', icon: 'fileText', labelKey: 'logs' },
];

export function Sidebar(): JSX.Element {
  const t = tSignal.value;
  const activeTab = activeTabSignal.value;
  const lang = languageSignal.value;

  const onTabKeyDown = (e: KeyboardEvent, index: number) => {
    let next: number | null = null;
    if (e.key === 'ArrowDown' || e.key === 'ArrowRight') next = (index + 1) % TAB_ORDER.length;
    else if (e.key === 'ArrowUp' || e.key === 'ArrowLeft')
      next = (index - 1 + TAB_ORDER.length) % TAB_ORDER.length;
    else if (e.key === 'Home') next = 0;
    else if (e.key === 'End') next = TAB_ORDER.length - 1;
    if (next === null) return;
    e.preventDefault();
    const targetId = TAB_ORDER[next];
    if (targetId) selectTabById(targetId, true);
  };

  return (
    <aside>
      <nav class="nav-rail" aria-label={t.navLandmark}>
        <div class="nav-tabs" role="tablist" aria-orientation="vertical">
          {TABS.map((tab, index) => {
            const label = t[tab.labelKey];
            const active = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                class={`nav-item${active ? ' active' : ''}`}
                id={`tab-${tab.id}`}
                role="tab"
                aria-selected={active ? 'true' : 'false'}
                aria-controls={tab.id}
                data-target={tab.id}
                title={`${label} (Ctrl+${index + 1})`}
                aria-label={label}
                tabIndex={active ? 0 : -1}
                onClick={() => selectTabById(tab.id)}
                onKeyDown={(e) => onTabKeyDown(e, index)}
              >
                <Icon name={tab.icon} />
              </button>
            );
          })}
        </div>
      </nav>

      <div class="nav-spacer" />

      <button
        type="button"
        id="langToggle"
        class="nav-item"
        title={t.langToggleLabel}
        aria-label={t.langToggleLabel}
        onClick={toggleLanguage}
      >
        {lang}
      </button>
    </aside>
  );
}
