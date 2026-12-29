import { computed, signal } from '@preact/signals';
import { translations } from './translations';
import type { Language } from './translations';
import { updateCustomScroll } from './scroll-widget';
import { onLogsTabActivated } from '../views/logs.view';
import { syncConnectionsPolling } from '../views/connections.view';

export type AppState = 'off' | 'connecting' | 'on';

export type TabId =
  | 'view-home'
  | 'view-servers'
  | 'view-history'
  | 'view-routes'
  | 'view-connections'
  | 'view-settings'
  | 'view-logs';

export const TAB_ORDER: readonly TabId[] = [
  'view-home',
  'view-servers',
  'view-history',
  'view-routes',
  'view-connections',
  'view-settings',
  'view-logs',
] as const;

export const languageSignal = signal<Language>('RU');
export const tSignal = computed(() => translations[languageSignal.value]);

export const appStateSignal = signal<AppState>('off');
export const activeTabSignal = signal<TabId>('view-home');
export const activeServerLinkSignal = signal<string | null>(null);
export const isRestartingSignal = signal<boolean>(false);
export const powerArrivedSignal = signal<boolean>(false);
export const uiActiveSignal = signal<boolean>(true);
export const backendThinksHiddenSignal = signal<boolean>(!document.hasFocus());
export const versionSignal = signal<string>('v1.9.5');

export const connectionsViewActiveSignal = computed(
  () => activeTabSignal.value === 'view-connections',
);

export function selectTabById(targetId: TabId, moveFocus = false): void {
  activeTabSignal.value = targetId;
  document.body.setAttribute('data-active-tab', targetId);

  if (moveFocus) {
    document.getElementById(`tab-${targetId}`)?.focus();
  }
  if (targetId === 'view-servers') {
    setTimeout(updateCustomScroll, 50);
  }
  if (targetId === 'view-logs') {
    onLogsTabActivated();
  }
  syncConnectionsPolling();
}
