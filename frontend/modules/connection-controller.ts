import { el, optionalEl } from './dom';
import { translations } from './translations';
import type { SessionTraffic } from './api';
import { fetchIP, showConfirm, showAlert, errorText } from './ui-utils';
import { AUTO_SERVER_LINK, parseBasicInfo, pingData, pingDisplay, updateCardsSelection } from './server-manager';
import {
  refreshKillSwitchBadge,
  isKillSwitchArmed,
} from '../views/kill-switch.view';
import { updateCards } from '../views/servers.view';
import { clearRulesPending, renderRulesPending } from '../views/routing.view';
import { setAppliedDns, currentDnsSetting } from '../views/settings.view';
import { addSessionHistory } from '../views/history.view';
import { syncConnectionsPolling, flashConnectionsStatus } from '../views/connections.view';
import { setSpeedMeterVisible } from '../views/traffic.view';
import {
  activeServerLinkSignal,
  appStateSignal,
  isRestartingSignal,
  languageSignal,
  powerArrivedSignal,
  selectTabById,
  uiActiveSignal,
} from './store';
import type { AppState } from './store';

let tunStatusInterval: ReturnType<typeof setInterval> | null = null;
let sessionTimerInterval: ReturnType<typeof setInterval> | null = null;
let sessionTimerStart = 0;
let sessionConnectedAt: number | null = null;
let autoNodePollTimer: ReturnType<typeof setInterval> | null = null;
let ipAbortController: AbortController | null = null;
let ipDelayTimer: ReturnType<typeof setTimeout> | null = null;

let saveSettingsFn: (showFeedback?: boolean) => Promise<boolean> = async () => false;

export function bindSettingsSaver(fn: (showFeedback?: boolean) => Promise<boolean>): void {
  saveSettingsFn = fn;
}

export function abortFetchIP(): void {
  if (ipDelayTimer !== null) {
    clearTimeout(ipDelayTimer);
    ipDelayTimer = null;
  }
  if (ipAbortController) {
    ipAbortController.abort();
    ipAbortController = null;
  }
}

export function scheduleFetchIP(delayMs: number): void {
  abortFetchIP();
  const controller = new AbortController();
  ipAbortController = controller;
  const run = () => {
    ipDelayTimer = null;
    if (controller.signal.aborted) return;
    const currentIpEl = el('currentIp');
    void fetchIP(currentIpEl, translations[languageSignal.value], 5, controller.signal);
  };
  if (delayMs > 0) {
    ipDelayTimer = setTimeout(run, delayMs);
  } else {
    run();
  }
}

export function updateActiveServerPing(): void {
  const pingEl = optionalEl('activeServerPing');
  if (!pingEl) return;
  const activeLink = activeServerLinkSignal.value;
  if (!activeLink) {
    pingEl.style.display = 'none';
    return;
  }
  const pingVal = pingData[activeLink];
  if (pingVal === undefined || pingVal === null) {
    pingEl.style.display = 'none';
    return;
  }
  const { text, color } = pingDisplay(pingVal);
  pingEl.style.display = 'inline-flex';
  pingEl.textContent = text;
  pingEl.style.color = color;
}

export function resetSpeedTestBtn(): void {
  const speedBtn = optionalEl<HTMLButtonElement>('activeServerSpeedBtn');
  if (speedBtn) {
    speedBtn.classList.remove('has-result', 'testing');
    const t = translations[languageSignal.value];
    speedBtn.textContent = t.speedtestBtn;
    speedBtn.title = t.speedtestBtn;
  }
}

export async function runActiveServerSpeedTest(): Promise<void> {
  const activeLink = activeServerLinkSignal.value;
  const activeServerSpeedBtn = optionalEl<HTMLButtonElement>('activeServerSpeedBtn');
  if (!activeLink || !activeServerSpeedBtn) return;

  const t = translations[languageSignal.value];
  activeServerSpeedBtn.classList.remove('has-result');
  activeServerSpeedBtn.classList.add('testing');
  activeServerSpeedBtn.textContent = `⏳ ${t.speedtestTesting}`;
  try {
    const res = await window.api.testServerSpeed(activeLink);
    activeServerSpeedBtn.classList.remove('testing');
    if (res && res.success && res.mbps !== undefined) {
      activeServerSpeedBtn.classList.add('has-result');
      activeServerSpeedBtn.textContent = `⚡ ${res.mbps} Mbps`;
      return;
    }
  } catch (e) {
    console.warn('Speedtest failed:', e);
  }
  activeServerSpeedBtn.classList.remove('testing');
  activeServerSpeedBtn.textContent = translations[languageSignal.value].speedtestFailed;
  setTimeout(() => {
    if (
      !activeServerSpeedBtn.classList.contains('testing') &&
      !activeServerSpeedBtn.classList.contains('has-result')
    ) {
      const label = translations[languageSignal.value].speedtestBtn;
      activeServerSpeedBtn.textContent = label;
      activeServerSpeedBtn.title = label;
    }
  }, 3000);
}

export function updateActiveServerInfo(link: string | null, activeNode?: string): void {
  const t = translations[languageSignal.value];
  const speedBtn = optionalEl<HTMLButtonElement>('activeServerSpeedBtn');
  const activeServerName = el('activeServerName');
  const activeServerDetails = el('activeServerDetails');

  if (!link) {
    activeServerName.textContent = t.noServerSelected;
    activeServerDetails.textContent = t.selectLocation;
    if (speedBtn) speedBtn.style.display = 'none';
    return;
  }

  const info = parseBasicInfo(link);
  if (link === AUTO_SERVER_LINK) {
    activeServerName.textContent = t.autoBestServerName;
    activeServerDetails.textContent = activeNode
      ? t.autoViaNode.replace('{node}', activeNode)
      : t.autoBestServerDesc;
  } else {
    activeServerName.textContent = info.name || info.address || t.proxyFallbackName;
    activeServerDetails.textContent = `${info.type.toUpperCase()} • ${info.address}`;
  }

  if (speedBtn) {
    speedBtn.style.display = 'inline-flex';
    if (!speedBtn.classList.contains('testing') && !speedBtn.classList.contains('has-result')) {
      speedBtn.textContent = t.speedtestBtn;
      speedBtn.title = t.speedtestBtn;
    }
  }
}

export async function refreshAutoNode(): Promise<void> {
  if (activeServerLinkSignal.value !== AUTO_SERVER_LINK || appStateSignal.value !== 'on') return;
  try {
    const res = await window.api.getAutoSelectedNode();
    if (res && res.running && res.node) {
      const t = translations[languageSignal.value];
      el('activeServerDetails').textContent = t.autoViaNode.replace('{node}', res.node);
    }
  } catch (e) {
    console.debug('Auto-node poll failed:', e);
  }
}

export function startAutoNodePolling(): void {
  stopAutoNodePolling();
  if (activeServerLinkSignal.value === AUTO_SERVER_LINK) {
    void refreshAutoNode();
    autoNodePollTimer = setInterval(() => {
      if (appStateSignal.value !== 'on' || activeServerLinkSignal.value !== AUTO_SERVER_LINK) {
        stopAutoNodePolling();
        return;
      }
      void refreshAutoNode();
    }, 5000);
  }
}

export function stopAutoNodePolling(): void {
  if (autoNodePollTimer !== null) {
    clearInterval(autoNodePollTimer);
    autoNodePollTimer = null;
  }
}

export function renderSessionTimer(): void {
  const timerText = optionalEl('sessionTimerText');
  if (!timerText || !sessionTimerStart) return;
  const elapsed = Math.floor((Date.now() - sessionTimerStart) / 1000);
  const h = String(Math.floor(elapsed / 3600)).padStart(2, '0');
  const m = String(Math.floor((elapsed % 3600) / 60)).padStart(2, '0');
  const s = String(elapsed % 60).padStart(2, '0');
  timerText.textContent = `${h}:${m}:${s}`;
}

export async function checkAndUpdateTunStatus(): Promise<void> {
  const isTunChecked = optionalEl<HTMLInputElement>('tunModeCheckbox')?.checked ?? false;
  const tunStatusContainer = optionalEl('tunStatusContainer');
  if (!tunStatusContainer) return;

  if (appStateSignal.value === 'on' && isTunChecked) {
    tunStatusContainer.style.display = 'flex';
    try {
      const isActive = await window.api.checkTunStatus();
      const t = translations[languageSignal.value];
      const statusTextEl = optionalEl('tunStatusText');
      const statusIconEl = optionalEl('tunStatusIcon');

      if (statusTextEl && statusIconEl) {
        statusTextEl.textContent = isActive ? t.tunStatusActive : t.tunStatusError;
        statusTextEl.style.color = isActive ? 'var(--success)' : 'var(--danger)';
        statusIconEl.classList.toggle('server-icon--ok', isActive);
        statusIconEl.classList.toggle('server-icon--bad', !isActive);
      }
    } catch (e) {
      console.error('Failed to check TUN status:', e);
    }
  } else {
    tunStatusContainer.style.display = 'none';
  }
}

export function startLiveTimers(): void {
  stopLiveTimers();
  if (!uiActiveSignal.value || appStateSignal.value !== 'on') return;

  renderSessionTimer();
  sessionTimerInterval = setInterval(renderSessionTimer, 1000);

  void checkAndUpdateTunStatus();
  tunStatusInterval = setInterval(() => void checkAndUpdateTunStatus(), 3000);
}

export function stopLiveTimers(): void {
  clearInterval(sessionTimerInterval ?? undefined);
  sessionTimerInterval = null;
  clearInterval(tunStatusInterval ?? undefined);
  tunStatusInterval = null;
}

export function updateAppInterface(state: AppState): void {
  const entered = appStateSignal.value !== state;
  appStateSignal.value = state;

  const t = translations[languageSignal.value];
  const powerBtn = el('powerBtn');
  const restartBtn = el('restartBtn');
  const statusDot = el('statusDot');
  const statusText = el('statusText');
  const currentIp = el('currentIp');
  const timerBadge = el('sessionTimerBadge');
  const timerText = el('sessionTimerText');

  const powerName =
    state === 'on' ? t.powerDisconnect : state === 'connecting' ? t.powerConnecting : t.powerConnect;
  powerBtn.setAttribute('aria-label', powerName);
  powerBtn.title = `${powerName} (Ctrl+Enter)`;

  if (state === 'on') {
    powerBtn.classList.add('on');
    powerBtn.classList.remove('connecting');
    if (entered) powerArrivedSignal.value = true;
    powerBtn.classList.toggle('arrived', powerArrivedSignal.value);

    statusDot.className = 'status-dot on';
    statusText.textContent = t.statusOn;
    statusText.style.color = 'var(--success)';
    restartBtn.style.display = 'flex';
    if (entered) {
      isRestartingSignal.value = false;
      scheduleFetchIP(2000);
      startSessionTracking();
      sessionTimerStart = Date.now();
    }
    timerBadge.style.display = 'flex';
    setSpeedMeterVisible(true);
    startLiveTimers();
  } else if (state === 'connecting') {
    abortFetchIP();
    powerArrivedSignal.value = false;
    powerBtn.classList.add('on', 'connecting');
    powerBtn.classList.remove('arrived');
    setSpeedMeterVisible(false);

    statusDot.className = 'status-dot connecting';
    statusText.textContent = t.statusConnecting;
    statusText.style.color = 'var(--accent-color)';
    currentIp.textContent = t.ipDetermining;
    restartBtn.style.display = 'none';

    clearInterval(tunStatusInterval ?? undefined);
    tunStatusInterval = null;
    const tunStatusContainer = optionalEl('tunStatusContainer');
    if (tunStatusContainer) tunStatusContainer.style.display = 'none';
  } else {
    abortFetchIP();
    powerArrivedSignal.value = false;
    powerBtn.classList.remove('on', 'connecting', 'arrived');
    statusDot.className = 'status-dot';
    statusText.textContent = t.statusOff;
    statusText.style.color = 'var(--text-dim)';
    restartBtn.style.display = 'none';
    currentIp.textContent = '—';

    isRestartingSignal.value = false;
    stopLiveTimers();
    sessionTimerStart = 0;
    timerBadge.style.display = 'none';
    setSpeedMeterVisible(false);
    timerText.textContent = '00:00:00';

    const tunStatusContainer = optionalEl('tunStatusContainer');
    if (tunStatusContainer) tunStatusContainer.style.display = 'none';
  }

  const hintEl = optionalEl('powerStatusHint');
  if (hintEl) {
    hintEl.textContent =
      state === 'on' ? t.hintConnected : state === 'connecting' ? t.hintConnecting : t.hintDisconnected;
  }
  updateActiveServerPing();
  syncConnectionsPolling();
  renderRulesPending();
}

export function startSessionTracking(): void {
  sessionConnectedAt = Date.now();
}

export async function finishSessionHistory(switchTraffic?: SessionTraffic): Promise<void> {
  if (!sessionConnectedAt) return;
  const now = Date.now();
  const connectedAt = sessionConnectedAt;
  const link = activeServerLinkSignal.value;
  sessionConnectedAt = null;

  const durationSec = Math.round((now - connectedAt) / 1000);
  if (durationSec < 2) return;

  let traffic: SessionTraffic = { up: 0, down: 0 };
  if (switchTraffic) {
    traffic = switchTraffic;
  } else {
    try {
      traffic = await window.api.sessionTraffic();
    } catch (e) {
      console.warn('sessionTraffic failed:', e);
    }
  }
  const t = translations[languageSignal.value];
  const parsedInfo = link ? parseBasicInfo(link) : { name: '?', type: '?', address: '?' };
  const serverName =
    link === AUTO_SERVER_LINK
      ? parsedInfo.name || t.autoBestServerName
      : parsedInfo.name;
  const serverAddr =
    link === AUTO_SERVER_LINK
      ? parsedInfo.address || t.autoSelectionLabel
      : parsedInfo.address;
  addSessionHistory({
    id: now.toString(),
    server: serverName,
    protocol: parsedInfo.type,
    address: serverAddr,
    link,
    connectedAt,
    disconnectedAt: now,
    durationSec,
    bytesDown: traffic.down,
    bytesUp: traffic.up,
  });
}

function connectErrorText(error: string | undefined): string {
  const t = translations[languageSignal.value];
  if (error === 'admin_required') return t.adminRequiredError;
  return error || t.unknownError;
}

export function handleConnectFailure(error: string | undefined, userInitiated: boolean): void {
  const t = translations[languageSignal.value];
  if (error === 'admin_required' && userInitiated) {
    void window.api.requestAdmin();
    return;
  }
  void showAlert(t.errorDialogTitle, connectErrorText(error), true, t);
}

export function startConnection(userInitiated: boolean): void {
  const activeLink = activeServerLinkSignal.value;
  const t = translations[languageSignal.value];
  if (!activeLink) {
    void showAlert(t.alertDialogTitle, t.selectServerAlert, false, t);
    return;
  }
  const info = parseBasicInfo(activeLink);
  const isHttp = (info?.type || '').toUpperCase() === 'HTTP' || /^http:\/\//i.test(activeLink);
  if (isHttp) {
    const allowInsecureBox = optionalEl<HTMLInputElement>('allowInsecureHttpCheckbox');
    if (allowInsecureBox && !allowInsecureBox.checked) {
      if (!userInitiated) return;
      void (async () => {
        const confirmed = await showConfirm(translations[languageSignal.value].httpWarningMessage);
        if (!confirmed) return;
        allowInsecureBox.checked = true;
        await saveSettingsFn();
        startConnection(true);
      })();
      return;
    }
  }

  updateAppInterface('connecting');
  void (async () => {
    try {
      const useProxy = el<HTMLInputElement>('systemProxyCheckbox').checked;
      const res = await window.api.startXray(activeLink, useProxy);
      if (res && !res.success) {
        handleConnectFailure(res.error, userInitiated);
        updateAppInterface('off');
      }
    } catch (e) {
      const currT = translations[languageSignal.value];
      void showAlert(currT.errorDialogTitle, errorText(e), true, currT);
      updateAppInterface('off');
    }
  })();
}

export function disconnect(): void {
  void finishSessionHistory();
  updateAppInterface('off');
  void window.api.stopXray().catch((e) => {
    console.error('stopXray failed:', e);
  });
}

export function toggleConnection(): void {
  if (appStateSignal.value === 'off') {
    startConnection(true);
  } else {
    disconnect();
  }
}

export function restartCore(): void {
  const activeLink = activeServerLinkSignal.value;
  if (!activeLink) return;
  isRestartingSignal.value = true;
  updateAppInterface('connecting');
  void (async () => {
    try {
      const useProxy = el<HTMLInputElement>('systemProxyCheckbox').checked;
      const res = await window.api.restartXray(activeLink, useProxy);
      if (res && !res.success) {
        handleConnectFailure(res.error, true);
        updateAppInterface('off');
      }
    } catch (e) {
      const currT = translations[languageSignal.value];
      void showAlert(currT.errorDialogTitle, errorText(e), true, currT);
      updateAppInterface('off');
    }
  })();
}

export function restoreTunAction(): void {
  if (appStateSignal.value === 'on') {
    restartCore();
  }
}

export async function selectAndConnectServer(link: string): Promise<void> {
  if (!link) return;
  const info = parseBasicInfo(link);
  if (!info) return;

  const isHttp = (info.type || '').toUpperCase() === 'HTTP' || /^http:\/\//i.test(link);
  if (isHttp) {
    const allowInsecureBox = optionalEl<HTMLInputElement>('allowInsecureHttpCheckbox');
    if (allowInsecureBox && !allowInsecureBox.checked) {
      const confirmed = await showConfirm(translations[languageSignal.value].httpWarningMessage);
      if (!confirmed) return;
      allowInsecureBox.checked = true;
      await saveSettingsFn();
    }
  }

  resetSpeedTestBtn();
  activeServerLinkSignal.value = link;
  updateActiveServerInfo(link);

  if (link === AUTO_SERVER_LINK && appStateSignal.value === 'on') {
    startAutoNodePolling();
  } else {
    stopAutoNodePolling();
  }

  const serversGrid = optionalEl('serversGrid');
  if (serversGrid) {
    updateCardsSelection(serversGrid, link);
  } else {
    updateCards();
  }
  await saveSettingsFn();

  if (appStateSignal.value === 'off') {
    updateAppInterface('connecting');
    try {
      const useProxy = el<HTMLInputElement>('systemProxyCheckbox').checked;
      const res = await window.api.startXray(link, useProxy);
      if (res && !res.success) {
        const currT = translations[languageSignal.value];
        void showAlert(currT.errorDialogTitle, res.error || currT.unknownError, true, currT);
        updateAppInterface('off');
      }
    } catch (e) {
      const currT = translations[languageSignal.value];
      void showAlert(currT.errorDialogTitle, errorText(e), true, currT);
      updateAppInterface('off');
    }
  } else if (appStateSignal.value === 'on') {
    try {
      const res = await window.api.switchServer(link);
      if (res && res.hotSwitched) {
        scheduleFetchIP(800);
        selectTabById('view-home');
        return;
      }
    } catch (e) {
      console.warn('Hot switch failed, falling back to restart:', e);
    }
    restartCore();
  } else {
    restartCore();
  }

  selectTabById('view-home');
}

export function registerBackendConnectionEvents(): void {
  window.api.onStarted(() => {
    if (appStateSignal.value !== 'on') updateAppInterface('on');
    setAppliedDns(currentDnsSetting());
    clearRulesPending();
    if (activeServerLinkSignal.value === AUTO_SERVER_LINK) {
      startAutoNodePolling();
    }
  });

  window.api.onStopped(() => {
    stopAutoNodePolling();
    if (!isRestartingSignal.value) {
      void finishSessionHistory();
      updateAppInterface('off');
    }
  });

  window.api.onTrayToggleConnection(() => toggleConnection());
  window.api.onTrayRestart(() => {
    if (appStateSignal.value === 'on') restartCore();
  });

  window.api.onTrayServerSelected((link: string) => {
    activeServerLinkSignal.value = link;
    resetSpeedTestBtn();
    updateActiveServerInfo(link);
    updateCards();
    void saveSettingsFn();
    if (link === AUTO_SERVER_LINK && appStateSignal.value === 'on') {
      startAutoNodePolling();
    } else {
      stopAutoNodePolling();
    }
  });

  window.api.onServerSwitched((data) => {
    if (!data?.link) return;
    activeServerLinkSignal.value = data.link;
    resetSpeedTestBtn();
    updateActiveServerInfo(data.link);
    const serversGrid = optionalEl('serversGrid');
    if (serversGrid) {
      updateCardsSelection(serversGrid, data.link);
    } else {
      updateCards();
    }
    if (appStateSignal.value === 'on') {
      scheduleFetchIP(800);
    }
    if (data.link === AUTO_SERVER_LINK && appStateSignal.value === 'on') {
      startAutoNodePolling();
    } else {
      stopAutoNodePolling();
    }
  });

  window.api.onTrayStartReconnect((data) => {
    activeServerLinkSignal.value = data.link;
    resetSpeedTestBtn();
    updateActiveServerInfo(data.link);
    updateCards();
    void saveSettingsFn();

    if (data.link === AUTO_SERVER_LINK && appStateSignal.value === 'on') {
      startAutoNodePolling();
    } else {
      stopAutoNodePolling();
    }

    if (appStateSignal.value === 'on') {
      void (async () => {
        try {
          const res = await window.api.switchServer(data.link);
          if (res && res.hotSwitched) {
            scheduleFetchIP(800);
            return;
          }
        } catch (e) {
          console.warn('Hot switch failed from tray, falling back to restart:', e);
        }
        restartCore();
      })();
      return;
    }

    updateAppInterface('connecting');
    void (async () => {
      try {
        const freshSettings = await window.api.getSettings();
        const useSystemProxy =
          freshSettings && freshSettings.systemProxy != null
            ? !!freshSettings.systemProxy
            : !!data.useSystemProxy;
        const res = await window.api.startXray(data.link, useSystemProxy);
        if (res && !res.success) {
          handleConnectFailure(res.error, true);
          updateAppInterface('off');
        }
      } catch (e) {
        const t = translations[languageSignal.value];
        void showAlert(t.errorDialogTitle, errorText(e), true, t);
        updateAppInterface('off');
      }
    })();
  });

  window.api.onWatchdogReconnecting(() => {
    const statusText = el('statusText');
    const statusDot = el('statusDot');
    statusText.textContent = translations[languageSignal.value].watchdogReconnecting;
    statusText.style.color = 'var(--accent-color)';
    statusDot.className = 'status-dot connecting';
  });

  window.api.onWatchdogReconnected(() => {
    const statusText = el('statusText');
    const statusDot = el('statusDot');
    statusText.textContent = translations[languageSignal.value].statusOn;
    statusText.style.color = 'var(--success)';
    statusDot.className = 'status-dot on';
  });

  window.api.onWatchdogWaiting(() => {
    const t = translations[languageSignal.value];
    const statusText = el('statusText');
    const statusDot = el('statusDot');
    statusText.textContent = isKillSwitchArmed() ? t.watchdogNoNetworkKillSwitch : t.watchdogNoNetwork;
    statusText.style.color = 'var(--accent-color)';
    statusDot.className = 'status-dot connecting';
    void refreshKillSwitchBadge();
  });

  let deadReported = false;
  window.api.onWatchdogServerDead(() => {
    const t = translations[languageSignal.value];
    const statusText = el('statusText');
    const statusDot = el('statusDot');
    statusText.textContent = t.watchdogServerDead;
    statusText.style.color = 'var(--warning)';
    statusDot.className = 'status-dot connecting';
    if (!deadReported) {
      deadReported = true;
      void showAlert(t.alertDialogTitle, t.watchdogServerDeadAlert, false, t);
    }
  });

  window.api.onWatchdogSwitched((link: string, traffic: SessionTraffic) => {
    const t = translations[languageSignal.value];
    void finishSessionHistory(traffic);

    activeServerLinkSignal.value = link;
    resetSpeedTestBtn();
    const info = parseBasicInfo(link);
    const name = info.name || info.address || t.proxyFallbackName;
    updateActiveServerInfo(link);
    updateCards();
    void saveSettingsFn();

    startSessionTracking();

    const statusText = el('statusText');
    const statusDot = el('statusDot');
    statusText.textContent = t.statusOn;
    statusText.style.color = 'var(--success)';
    statusDot.className = 'status-dot on';

    flashConnectionsStatus(t.watchdogSwitched.replace('{name}', name));
    void showAlert(t.alertDialogTitle, t.watchdogSwitchedAlert.replace('{name}', name), false, t);
  });

  window.api.onWatchdogFailed((err) => {
    const t = translations[languageSignal.value];
    const statusText = el('statusText');
    const statusDot = el('statusDot');
    statusText.textContent = t.watchdogFailed;
    statusText.style.color = 'var(--danger)';
    statusDot.className = 'status-dot error';
    void showAlert(t.errorDialogTitle, err || t.watchdogReconnectFailed, true, t);
  });
}
