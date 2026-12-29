import { el, optionalEl, setText, setAria, setLabel, makeSelectCustom, syncCustomSelectLabels } from './dom';
import { translations } from './translations';
import type { Translations } from './translations';
import type { AppSettings } from './api';
import { showAlert, showConfirm } from './ui-utils';
import { DEFAULT_THEME, parseTheme } from './theme';
import { allSubscriptions } from './subscription-manager';
import { AUTO_SERVER_LINK, parseBasicInfo } from './server-manager';
import { initScrollWidget } from './scroll-widget';
import { initHotkeys, applyGlobalHotkeys, syncHotkeysDisabled } from './hotkeys';
import { checkForUpdates } from './updater';
import {
  initKillSwitchView,
  refreshKillSwitchStatus,
  refreshKillSwitchBadge,
  updateInterceptionGuidance,
} from '../views/kill-switch.view';
import {
  initServersView,
  updateCards,
  applyServersLanguage,
  getFavoriteLinks,
  setFavoriteLinks,
  handlePingResult,
} from '../views/servers.view';
import {
  initSubscriptionsView,
  loadSubscriptions,
  applySubscriptionsLanguage,
} from '../views/subscriptions.view';
import { initHistory, initHistoryView, renderHistoryTab, applyHistoryLanguage } from '../views/history.view';
import { initLogsView, applyLogsLanguage } from '../views/logs.view';
import {
  initRoutingView,
  getProcessMode,
  setProcessMode,
  getProcessListBlacklist,
  setProcessListBlacklist,
  getProcessListWhitelist,
  setProcessListWhitelist,
  getCustomRules,
  setCustomRules,
  upsertCustomRule,
  markRulesPending,
  renderRulesPending,
  applyRoutingLanguage,
} from '../views/routing.view';
import { initDnsLeakView, applyDnsLeakLanguage } from '../views/dns-leak.view';
import {
  initSettingsView,
  applySettingsLanguage,
  setDnsSetting,
  currentDnsSetting,
  setAppliedDns,
  getAppliedDns,
  getCurrentTheme,
  setTheme,
} from '../views/settings.view';
import {
  initProfilesView,
  getProfiles,
  setProfiles,
  applyProfilesLanguage,
} from '../views/profiles.view';
import { initTrafficView, applyTrafficLanguage } from '../views/traffic.view';
import {
  initConnectionsView,
  applyConnectionsLanguage,
  setConnectionsView,
  getConnectionsView,
  syncConnectionsPolling,
} from '../views/connections.view';
import {
  activeServerLinkSignal,
  appStateSignal,
  backendThinksHiddenSignal,
  connectionsViewActiveSignal,
  languageSignal,
  selectTabById,
  TAB_ORDER,
  uiActiveSignal,
  versionSignal,
} from './store';
import {
  bindSettingsSaver,
  checkAndUpdateTunStatus,
  registerBackendConnectionEvents,
  resetSpeedTestBtn,
  restartCore,
  selectAndConnectServer,
  startAutoNodePolling,
  startConnection,
  startLiveTimers,
  stopAutoNodePolling,
  stopLiveTimers,
  toggleConnection,
  updateActiveServerInfo,
  updateActiveServerPing,
  updateAppInterface,
} from './connection-controller';

let settingsSavedTimer: ReturnType<typeof setTimeout> | null = null;

function flashSettingsSaved(): void {
  const badge = optionalEl('settingsAutoSaveBadge');
  if (!badge) return;
  badge.classList.add('visible');
  if (settingsSavedTimer !== null) clearTimeout(settingsSavedTimer);
  settingsSavedTimer = setTimeout(() => {
    badge.classList.remove('visible');
    settingsSavedTimer = null;
  }, 1800);
}

export function collectAndSaveSettings(showFeedback = true): Promise<boolean> {
  if (showFeedback) flashSettingsSaved();
  const settings: AppSettings = {
    language: languageSignal.value,
    dns: currentDnsSetting(),
    bypassRu: el<HTMLInputElement>('bypassRuCheckbox').checked,
    blockTorrent: optionalEl<HTMLInputElement>('blockTorrentCheckbox')?.checked ?? false,
    blockQuic: optionalEl<HTMLInputElement>('blockQuicCheckbox')?.checked ?? false,
    tunMode: el<HTMLInputElement>('tunModeCheckbox').checked,
    systemProxy: el<HTMLInputElement>('systemProxyCheckbox').checked,
    autoConnect: el<HTMLInputElement>('autoConnectCheckbox').checked,
    autoUpdateSubs: el<HTMLInputElement>('autoUpdateSubsCheckbox').checked,
    rememberServer: el<HTMLInputElement>('rememberServerCheckbox').checked,
    openAtLogin: el<HTMLInputElement>('openAtLoginCheckbox').checked,
    startMinimized: el<HTMLInputElement>('startMinimizedCheckbox').checked,
    globalHotkeys: el<HTMLInputElement>('globalHotkeysCheckbox').checked,
    hotkeyToggle: el<HTMLInputElement>('hotkeyToggleInput').value,
    hotkeyShow: el<HTMLInputElement>('hotkeyShowInput').value,
    killSwitch: el<HTMLInputElement>('killSwitchCheckbox').checked,
    dnsLeak: el<HTMLInputElement>('dnsLeakCheckbox').checked,
    ipv6Leak: el<HTMLInputElement>('ipv6LeakCheckbox').checked,
    fakeDns: el<HTMLInputElement>('fakeDnsCheckbox').checked,
    verboseLogging: el<HTMLInputElement>('verboseLoggingCheckbox').checked,
    tlsFragment: el<HTMLInputElement>('tlsFragmentCheckbox').checked,
    allowLan: el<HTMLInputElement>('allowLanCheckbox').checked,
    allowInsecureHttp: optionalEl<HTMLInputElement>('allowInsecureHttpCheckbox')?.checked ?? false,
    lastSelectedServer: activeServerLinkSignal.value,
    processMode: getProcessMode(),
    processListBlacklist: getProcessListBlacklist(),
    processListWhitelist: getProcessListWhitelist(),
    favoriteLinks: getFavoriteLinks(),
    profiles: getProfiles(),
    customRules: getCustomRules(),
    connectionsView: getConnectionsView(),
    theme: getCurrentTheme(),
  };
  return window.api.saveSettings(settings);
}

export function applyLanguage(): void {
  const lang = languageSignal.value;
  const t = translations[lang];
  document.documentElement.lang = lang.toLowerCase();

  setLabel('langToggle', t.langToggleLabel);
  setLabel('minimizeBtn', t.minimizeBtnTitle);
  setLabel('closeBtn', t.closeBtnTitle);
  setLabel('scrollUpBtn', t.scrollUpTitle);
  setLabel('scrollDownBtn', t.scrollDownTitle);

  setText('homeViewHeading', t.homeViewHeading);
  setAria('serversGrid', t.serverListLabel);
  setAria('sortMenu', t.sortMenuLabel);
  const processTabsGroup = optionalEl('processTabsGroup');
  if (processTabsGroup) processTabsGroup.setAttribute('aria-label', t.processModeLabel);

  updateAppInterface(appStateSignal.value);

  const showsPlaceholder = (node: HTMLElement, key: keyof Translations) =>
    node.textContent === translations.RU[key] || node.textContent === translations.EN[key];

  const currentIp = el('currentIp');
  const activeServerName = el('activeServerName');
  const activeServerDetails = el('activeServerDetails');
  if (showsPlaceholder(currentIp, 'ipDetermining')) currentIp.textContent = t.ipDetermining;
  if (showsPlaceholder(currentIp, 'ipError')) currentIp.textContent = t.ipError;
  if (showsPlaceholder(activeServerName, 'noServerSelected')) activeServerName.textContent = t.noServerSelected;
  if (showsPlaceholder(activeServerDetails, 'selectLocation')) activeServerDetails.textContent = t.selectLocation;

  el('restartBtnText').textContent = t.restartBtn;

  applySubscriptionsLanguage(t);
  applyServersLanguage(t);
  applyRoutingLanguage(t);
  applyConnectionsLanguage(t);
  applyLogsLanguage(t);
  applyTrafficLanguage(t);
  applySettingsLanguage(t);
  applyDnsLeakLanguage(t);
  applyProfilesLanguage(t);
  applyHistoryLanguage(t);

  void refreshKillSwitchBadge();
  renderRulesPending();
  updateInterceptionGuidance();
  void refreshKillSwitchStatus();

  const updateModalTitleEl = optionalEl('updateModalTitle');
  if (updateModalTitleEl) updateModalTitleEl.textContent = t.updateModalTitle;
  const updateModalChangelogTitleEl = document.querySelector<HTMLElement>('.update-changelog-title');
  if (updateModalChangelogTitleEl) updateModalChangelogTitleEl.textContent = t.updateModalChangelogTitle;
  const updateModalCancelEl = optionalEl('updateModalCancel');
  if (updateModalCancelEl) updateModalCancelEl.textContent = t.updateModalCancel;
  const updateModalConfirmEl = optionalEl('updateModalConfirm');
  if (updateModalConfirmEl) updateModalConfirmEl.textContent = t.updateModalConfirm;

  const tunStatusTitle = optionalEl('tunStatusTitle');
  if (tunStatusTitle) tunStatusTitle.textContent = t.tunStatusTitle;
  const restoreTunBtnText = optionalEl('restoreTunBtnText');
  if (restoreTunBtnText) restoreTunBtnText.textContent = t.tunStatusRestoreBtn;
  setText('tunStatusText', t.tunStatusChecking);
  void checkAndUpdateTunStatus();

  syncCustomSelectLabels('newRuleAction');
  syncCustomSelectLabels('newRuleType');
  syncCustomSelectLabels('dnsSelect');

  updateCards();
  updateActiveServerInfo(activeServerLinkSignal.value);

  setText('modalCancel', t.modalCancel);
  setText('modalConfirm', t.modalConfirm);
}

export function toggleLanguage(): void {
  languageSignal.value = languageSignal.value === 'RU' ? 'EN' : 'RU';
  applyLanguage();
  void collectAndSaveSettings();
}

export function findServerLink(_name: string, address: string, protocol: string): string | null {
  if (!allSubscriptions) return null;
  for (const sub of allSubscriptions) {
    if (sub.links) {
      for (const link of sub.links) {
        const info = parseBasicInfo(link);
        if (info && info.address === address && info.type.toLowerCase() === protocol.toLowerCase()) {
          return link;
        }
      }
    }
  }
  return null;
}

export function setUiActive(active: boolean): void {
  if (uiActiveSignal.value === active) return;
  uiActiveSignal.value = active;
  document.body.classList.toggle('app-idle', !active);
  if (active) {
    startLiveTimers();
  } else {
    stopLiveTimers();
  }
  syncConnectionsPolling();
}

function onWindowBackOnScreen(): void {
  document.body.classList.remove('window-hidden');
  setUiActive(true);
  if (!backendThinksHiddenSignal.value) return;
  void window.api.notifyWindowShown();
}

export async function animateAndAction(action: () => void): Promise<void> {
  document.body.classList.add('window-hidden');
  await new Promise((res) => setTimeout(res, 250));
  action();
  setUiActive(false);
  document.body.classList.remove('window-hidden');
}

export async function initApp(): Promise<void> {
  bindSettingsSaver(collectAndSaveSettings);
  document.body.setAttribute('data-active-tab', 'view-home');

  // Wire ping callback once for both server grid and home card.
  window.api.onPingResult((data) => {
    handlePingResult(data.link, data.latency);
    if (data.link === activeServerLinkSignal.value) {
      updateActiveServerPing();
    }
  });
  registerBackendConnectionEvents();

  window.api.onTrayToggleSetting(async (key) => {
    const boxes = {
      killSwitch: 'killSwitchCheckbox',
      tunMode: 'tunModeCheckbox',
      systemProxy: 'systemProxyCheckbox',
    } as const;
    const box = el<HTMLInputElement>(boxes[key]);
    box.checked = !box.checked;
    updateInterceptionGuidance();
    void refreshKillSwitchStatus();
    await collectAndSaveSettings();
    if (appStateSignal.value === 'on') {
      restartCore();
    }
  });

  window.api.onWindowHidden(() => {
    backendThinksHiddenSignal.value = true;
    setUiActive(false);
  });

  window.api.onWindowRestored(() => {
    backendThinksHiddenSignal.value = false;
    document.body.classList.remove('window-hidden');
    setUiActive(true);
  });

  window.addEventListener('focus', onWindowBackOnScreen);
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') onWindowBackOnScreen();
  });

  try {
    const version = await window.api.getAppVersion();
    if (version) versionSignal.value = `v${version}`;
  } catch (e) {
    console.error('Version lookup failed:', e);
  }

  await initHistory();

  initLogsView({
    getCurrentLanguage: () => languageSignal.value,
    showAlert,
    showConfirm,
  });

  initConnectionsView({
    getCurrentLanguage: () => languageSignal.value,
    getAppState: () => appStateSignal.value,
    isViewActive: () => connectionsViewActiveSignal.value,
    isUiActive: () => uiActiveSignal.value,
    upsertCustomRule: (rule) => upsertCustomRule(rule),
    onSaveView: () => {
      void collectAndSaveSettings();
    },
    initialView: 'grouped',
  });

  initRoutingView({
    getCurrentLanguage: () => languageSignal.value,
    isCoreActive: () => appStateSignal.value === 'on',
    restartCore: () => restartCore(),
    onSaveSettings: () => collectAndSaveSettings(),
  });

  initDnsLeakView({
    getCurrentLanguage: () => languageSignal.value,
    getCurrentDnsSetting: () => currentDnsSetting(),
    getAppliedDns: () => getAppliedDns(),
  });

  initHistoryView({
    getCurrentLanguage: () => languageSignal.value,
    onSelectServer: (link) => selectAndConnectServer(link),
    findServerLink: (name, addr, proto) => findServerLink(name, addr, proto),
    showAlert,
  });

  initProfilesView({
    getCurrentLanguage: () => languageSignal.value,
    isCoreActive: () => appStateSignal.value === 'on',
    restartCore: () => restartCore(),
    onSaveSettings: () => collectAndSaveSettings(),
    getActiveServerLink: () => activeServerLinkSignal.value ?? '',
    onSelectServer: (link) => {
      resetSpeedTestBtn();
      activeServerLinkSignal.value = link;
      updateActiveServerInfo(link);
      updateCards();
    },
    onRefreshKillSwitch: () => {
      void refreshKillSwitchStatus();
      void refreshKillSwitchBadge();
    },
    onUpdateInterceptionGuidance: () => updateInterceptionGuidance(),
    showAlert,
  });

  initSettingsView({
    getCurrentLanguage: () => languageSignal.value,
    isCoreActive: () => appStateSignal.value === 'on',
    onSaveSettings: () => collectAndSaveSettings(),
    onMarkRulesPending: () => markRulesPending(),
    onRefreshKillSwitch: () => {
      void refreshKillSwitchStatus();
      void refreshKillSwitchBadge();
    },
    onUpdateInterceptionGuidance: () => updateInterceptionGuidance(),
    showAlert,
    showConfirm,
  });

  initKillSwitchView({
    getCurrentLanguage: () => languageSignal.value,
    getAppState: () => appStateSignal.value,
    showAlert,
  });

  initServersView({
    getCurrentLanguage: () => languageSignal.value,
    getActiveServerLink: () => activeServerLinkSignal.value,
    setActiveServer: (link, _name, _type, _address) => {
      resetSpeedTestBtn();
      activeServerLinkSignal.value = link;
      updateActiveServerInfo(link);
      if (link === AUTO_SERVER_LINK && appStateSignal.value === 'on') {
        startAutoNodePolling();
      } else {
        stopAutoNodePolling();
      }
    },
    getAppState: () => appStateSignal.value,
    restartCore: () => restartCore(),
    startCore: async (link) => {
      await selectAndConnectServer(link);
    },
    onSaveSettings: () => collectAndSaveSettings(),
    showAlert,
    showConfirm,
    getAllowInsecureHttp: () =>
      optionalEl<HTMLInputElement>('allowInsecureHttpCheckbox')?.checked ?? false,
    setAllowInsecureHttp: async (allow: boolean) => {
      const box = optionalEl<HTMLInputElement>('allowInsecureHttpCheckbox');
      if (box) box.checked = allow;
      await collectAndSaveSettings();
    },
  });

  initTrafficView();

  initHotkeys({
    getCurrentLanguage: () => languageSignal.value,
    onSelectTab: (index) => {
      const tabId = TAB_ORDER[index];
      if (tabId) selectTabById(tabId);
    },
    onOpenServerSearch: () => {
      selectTabById('view-servers');
      const search = optionalEl<HTMLInputElement>('serverSearchInput');
      search?.focus();
      search?.select();
    },
    onToggleConnection: () => toggleConnection(),
    onSaveSettings: () => collectAndSaveSettings(),
    showAlert,
  });

  initSubscriptionsView({
    getCurrentLanguage: () => languageSignal.value,
    onUpdateCards: () => updateCards(),
    onSubscriptionsLoaded: () => renderHistoryTab(),
    showAlert,
    showConfirm,
    getAllowInsecureHttp: () =>
      optionalEl<HTMLInputElement>('allowInsecureHttpCheckbox')?.checked ?? false,
    setAllowInsecureHttp: async (allow: boolean) => {
      const box = optionalEl<HTMLInputElement>('allowInsecureHttpCheckbox');
      if (box) box.checked = allow;
      await collectAndSaveSettings();
    },
  });

  const settings = await window.api.getSettings();
  if (settings.language) languageSignal.value = settings.language;

  const storedTheme = parseTheme(settings.theme);
  setTheme(storedTheme ?? DEFAULT_THEME, { persist: false });

  applyLanguage();

  const rememberServer = settings.rememberServer !== undefined ? !!settings.rememberServer : true;
  if (rememberServer && settings.lastSelectedServer) {
    activeServerLinkSignal.value = settings.lastSelectedServer;
    updateActiveServerInfo(activeServerLinkSignal.value);
  }

  el<HTMLInputElement>('bypassRuCheckbox').checked = !!settings.bypassRu;
  const blockTorrentBox = optionalEl<HTMLInputElement>('blockTorrentCheckbox');
  if (blockTorrentBox) blockTorrentBox.checked = !!settings.blockTorrent;
  const blockQuicBox = optionalEl<HTMLInputElement>('blockQuicCheckbox');
  if (blockQuicBox) blockQuicBox.checked = !!settings.blockQuic;

  if (settings.dns) setDnsSetting(settings.dns);
  setAppliedDns(currentDnsSetting());

  el<HTMLInputElement>('tunModeCheckbox').checked = !!settings.tunMode;
  el<HTMLInputElement>('systemProxyCheckbox').checked =
    settings.systemProxy !== undefined ? !!settings.systemProxy : true;
  const allowLanChecked = !!settings.allowLan;
  el<HTMLInputElement>('allowLanCheckbox').checked = allowLanChecked;
  const openLanBtn = optionalEl('openLanSharingBtn');
  if (openLanBtn) openLanBtn.style.display = allowLanChecked ? 'inline-flex' : 'none';
  el<HTMLInputElement>('autoConnectCheckbox').checked = !!settings.autoConnect;
  el<HTMLInputElement>('autoUpdateSubsCheckbox').checked = !!settings.autoUpdateSubs;
  el<HTMLInputElement>('rememberServerCheckbox').checked = rememberServer;
  el<HTMLInputElement>('openAtLoginCheckbox').checked = !!settings.openAtLogin;
  el<HTMLInputElement>('startMinimizedCheckbox').checked = !!settings.startMinimized;
  el<HTMLInputElement>('globalHotkeysCheckbox').checked = !!settings.globalHotkeys;
  if (settings.hotkeyToggle) el<HTMLInputElement>('hotkeyToggleInput').value = settings.hotkeyToggle;
  if (settings.hotkeyShow) el<HTMLInputElement>('hotkeyShowInput').value = settings.hotkeyShow;
  if (settings.globalHotkeys) void applyGlobalHotkeys(true, false);
  syncHotkeysDisabled();

  el<HTMLInputElement>('killSwitchCheckbox').checked = !!settings.killSwitch;
  el<HTMLInputElement>('dnsLeakCheckbox').checked =
    settings.dnsLeak !== undefined ? !!settings.dnsLeak : true;
  el<HTMLInputElement>('ipv6LeakCheckbox').checked =
    settings.ipv6Leak !== undefined ? !!settings.ipv6Leak : true;
  el<HTMLInputElement>('fakeDnsCheckbox').checked =
    settings.fakeDns !== undefined ? !!settings.fakeDns : true;
  el<HTMLInputElement>('verboseLoggingCheckbox').checked = !!settings.verboseLogging;
  el<HTMLInputElement>('tlsFragmentCheckbox').checked = !!settings.tlsFragment;
  const allowInsecureHttpBox = optionalEl<HTMLInputElement>('allowInsecureHttpCheckbox');
  if (allowInsecureHttpBox) allowInsecureHttpBox.checked = !!settings.allowInsecureHttp;

  updateInterceptionGuidance();
  void refreshKillSwitchStatus();

  if (settings.processListBlacklist) setProcessListBlacklist(settings.processListBlacklist);
  if (settings.processListWhitelist) setProcessListWhitelist(settings.processListWhitelist);
  if (settings.processMode) setProcessMode(settings.processMode);

  if (settings.autoConnect && activeServerLinkSignal.value) {
    startConnection(false);
  }

  if (settings.favoriteLinks) setFavoriteLinks(settings.favoriteLinks);
  if (settings.profiles) setProfiles(settings.profiles);
  void window.api.rebuildTrayProfiles();
  setConnectionsView(settings.connectionsView === 'flat' ? 'flat' : 'grouped', false);

  if (settings.customRules) setCustomRules(settings.customRules);

  await loadSubscriptions();
  renderHistoryTab();
  initScrollWidget();

  makeSelectCustom('dnsSelect');
  makeSelectCustom('newRuleAction');
  makeSelectCustom('newRuleType');

  void checkForUpdates(translations[languageSignal.value]);
}
