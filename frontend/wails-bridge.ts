// Wails RPC bridge between the TypeScript frontend and Go AppService bindings.
import {
  BringToFront,
  CheckAdmin,
  CheckUpdates,
  CheckTunStatus,
  CloseConnection,
  DNSResolverOwners,
  DownloadAndInstallUpdate,
  ExportSettings,
  FetchSubscription,
  FetchSubscriptionWithInfo,
  GenerateQRCodePNG,
  GetAppVersion,
  GetAutoSelectedNode,
  GetConnections,
  GetHistory,
  GetKillSwitchState,
  GetLanIPs,
  GetRunningProcesses,
  GetSettings,
  GetSubscriptions,
  ImportClipboard,
  ImportSettings,
  NotifyWindowHidden,
  NotifyWindowShown,
  OpenLogsFolder,
  PingServer,
  RebuildTrayProfiles,
  RequestAdmin,
  RestartXray,
  SanitizeLogText,
  SaveHistory,
  SaveLogs,
  SaveSettings,
  SaveSubscriptions,
  SessionTraffic,
  SetGlobalHotkeys,
  StartXray,
  StopXray,
  SwitchServer,
  TestServerSpeed,
  UpdateSubscriptionNow,
  ValidateDNS,
} from './wailsjs/go/service/AppService';

import { service } from './wailsjs/go/models';
import { EventsOn } from './wailsjs/runtime/runtime';

import type {
  AppSettings,
  AutoSelectedNodeResult,
  ConnectionRow,
  ConnectionsSnapshot,
  CustomRule,
  HistoryEntry,
  KillSwitchState,
  NeoBoxApi,
  PingResult,
  Profile,
  ProfileSettings,
  ServerSpeedResult,
  StoredSettings,
  Subscription,
  SubscriptionFetchResult,
  SwitchServerResult,
  UpdateInfo,
  XrayResult,
} from './modules/api';
import { parseTheme } from './modules/theme';

const pingListeners = new Set<(result: PingResult) => void>();
const subResultListeners = new Set<(links: string[]) => void>();

// ── Runtime Validation Helpers ──────────────────────────────────────────────

function isPlainRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function asString(value: unknown, fallback = ''): string {
  return typeof value === 'string' ? value : fallback;
}

function asNumber(value: unknown, fallback = 0): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

function asBoolean(value: unknown, fallback = false): boolean {
  return typeof value === 'boolean' ? value : fallback;
}

function asStringArray(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  return value.filter((item): item is string => typeof item === 'string');
}

const VALID_RULE_ACTIONS = new Set<CustomRule['action']>(['direct', 'proxy', 'block']);
const VALID_RULE_TYPES = new Set<CustomRule['type']>([
  'domain',
  'domain_suffix',
  'domain_keyword',
  'ip_cidr',
  'process',
]);

function parseCustomRules(raw: unknown): CustomRule[] {
  if (!Array.isArray(raw)) return [];
  const rules: CustomRule[] = [];
  for (const item of raw) {
    if (!isPlainRecord(item)) continue;
    const action = item['action'];
    const type = item['type'];
    const value = item['value'];
    if (
      typeof action === 'string' &&
      VALID_RULE_ACTIONS.has(action as CustomRule['action']) &&
      typeof type === 'string' &&
      VALID_RULE_TYPES.has(type as CustomRule['type']) &&
      typeof value === 'string'
    ) {
      rules.push({
        action: action as CustomRule['action'],
        type: type as CustomRule['type'],
        value,
      });
    }
  }
  return rules;
}

function parseProfileSettings(raw: unknown): ProfileSettings | null {
  if (!isPlainRecord(raw)) return null;
  const result: ProfileSettings = {
    dns: asString(raw['dns'], '1.1.1.1'),
    bypassRu: asBoolean(raw['bypassRu']),
    tunMode: asBoolean(raw['tunMode']),
    systemProxy: raw['systemProxy'] !== undefined ? asBoolean(raw['systemProxy'], true) : true,
    processMode: raw['processMode'] === 'whitelist' ? 'whitelist' : 'blacklist',
    processListBlacklist: asStringArray(raw['processListBlacklist']),
    processListWhitelist: asStringArray(raw['processListWhitelist']),
    customRules: parseCustomRules(raw['customRules']),
    killSwitch: asBoolean(raw['killSwitch']),
    dnsLeak: raw['dnsLeak'] !== undefined ? asBoolean(raw['dnsLeak'], true) : true,
    ipv6Leak: raw['ipv6Leak'] !== undefined ? asBoolean(raw['ipv6Leak'], true) : true,
    fakeDns: raw['fakeDns'] !== undefined ? asBoolean(raw['fakeDns'], true) : true,
  };
  if (typeof raw['blockQuic'] === 'boolean') result.blockQuic = raw['blockQuic'];
  if (typeof raw['blockTorrent'] === 'boolean') result.blockTorrent = raw['blockTorrent'];
  if (typeof raw['tlsFragment'] === 'boolean') result.tlsFragment = raw['tlsFragment'];
  if (typeof raw['allowLan'] === 'boolean') result.allowLan = raw['allowLan'];
  return result;
}

function parseProfiles(raw: unknown): Profile[] {
  if (!Array.isArray(raw)) return [];
  const out: Profile[] = [];
  for (const item of raw) {
    if (!isPlainRecord(item)) continue;
    const id = item['id'];
    const name = item['name'];
    if (typeof id !== 'string' || typeof name !== 'string') continue;
    const settings = parseProfileSettings(item['settings']);
    if (!settings) continue;
    out.push({
      id,
      name,
      server: typeof item['server'] === 'string' ? item['server'] : null,
      settings,
    });
  }
  return out;
}

function parseUserInfo(raw: unknown): Subscription['userInfo'] {
  if (!isPlainRecord(raw)) return undefined;
  return {
    upload: asNumber(raw['upload']),
    download: asNumber(raw['download']),
    total: asNumber(raw['total']),
    expire: asNumber(raw['expire']),
  };
}

function parseStoredSettings(rawJSON: string): StoredSettings {
  const parsed: unknown = JSON.parse(rawJSON);
  if (!isPlainRecord(parsed)) {
    throw new Error('GetSettings returned non-object JSON');
  }
  const result: StoredSettings = {};

  if (parsed['language'] === 'RU' || parsed['language'] === 'EN') {
    result.language = parsed['language'];
  }
  if (typeof parsed['dns'] === 'string') result.dns = parsed['dns'];
  if (typeof parsed['bypassRu'] === 'boolean') result.bypassRu = parsed['bypassRu'];
  if (typeof parsed['tunMode'] === 'boolean') result.tunMode = parsed['tunMode'];
  if (typeof parsed['systemProxy'] === 'boolean') result.systemProxy = parsed['systemProxy'];
  if (typeof parsed['autoConnect'] === 'boolean') result.autoConnect = parsed['autoConnect'];
  if (typeof parsed['autoUpdateSubs'] === 'boolean') result.autoUpdateSubs = parsed['autoUpdateSubs'];
  if (typeof parsed['rememberServer'] === 'boolean') result.rememberServer = parsed['rememberServer'];
  if (typeof parsed['openAtLogin'] === 'boolean') result.openAtLogin = parsed['openAtLogin'];
  if (typeof parsed['startMinimized'] === 'boolean') result.startMinimized = parsed['startMinimized'];
  if (typeof parsed['globalHotkeys'] === 'boolean') result.globalHotkeys = parsed['globalHotkeys'];
  if (typeof parsed['hotkeyToggle'] === 'string') result.hotkeyToggle = parsed['hotkeyToggle'];
  if (typeof parsed['hotkeyShow'] === 'string') result.hotkeyShow = parsed['hotkeyShow'];
  if (typeof parsed['killSwitch'] === 'boolean') result.killSwitch = parsed['killSwitch'];
  if (typeof parsed['dnsLeak'] === 'boolean') result.dnsLeak = parsed['dnsLeak'];
  if (typeof parsed['ipv6Leak'] === 'boolean') result.ipv6Leak = parsed['ipv6Leak'];
  if (typeof parsed['fakeDns'] === 'boolean') result.fakeDns = parsed['fakeDns'];
  if (typeof parsed['verboseLogging'] === 'boolean') result.verboseLogging = parsed['verboseLogging'];
  if (typeof parsed['tlsFragment'] === 'boolean') result.tlsFragment = parsed['tlsFragment'];
  if (typeof parsed['allowLan'] === 'boolean') result.allowLan = parsed['allowLan'];
  if (typeof parsed['allowInsecureHttp'] === 'boolean') {
    result.allowInsecureHttp = parsed['allowInsecureHttp'];
  }
  if (typeof parsed['blockTorrent'] === 'boolean') result.blockTorrent = parsed['blockTorrent'];
  if (typeof parsed['blockQuic'] === 'boolean') result.blockQuic = parsed['blockQuic'];
  if (typeof parsed['lastSelectedServer'] === 'string' || parsed['lastSelectedServer'] === null) {
    result.lastSelectedServer = parsed['lastSelectedServer'];
  }
  if (parsed['processMode'] === 'blacklist' || parsed['processMode'] === 'whitelist') {
    result.processMode = parsed['processMode'];
  }
  if (Array.isArray(parsed['processListBlacklist'])) {
    result.processListBlacklist = asStringArray(parsed['processListBlacklist']);
  }
  if (Array.isArray(parsed['processListWhitelist'])) {
    result.processListWhitelist = asStringArray(parsed['processListWhitelist']);
  }
  if (Array.isArray(parsed['favoriteLinks'])) {
    result.favoriteLinks = asStringArray(parsed['favoriteLinks']);
  }
  if (Array.isArray(parsed['customRules'])) {
    result.customRules = parseCustomRules(parsed['customRules']);
  }
  if (parsed['connectionsView'] === 'grouped' || parsed['connectionsView'] === 'flat') {
    result.connectionsView = parsed['connectionsView'];
  }
  if (Array.isArray(parsed['profiles'])) {
    result.profiles = parseProfiles(parsed['profiles']);
  }
  const parsedTheme = parseTheme(parsed['theme']);
  if (parsedTheme) {
    result.theme = parsedTheme;
  }
  return result;
}

function parseSubscriptions(rawJSON: string): Subscription[] {
  const parsed: unknown = JSON.parse(rawJSON);
  if (!Array.isArray(parsed)) {
    throw new Error('GetSubscriptions returned non-array JSON');
  }
  const out: Subscription[] = [];
  for (const item of parsed) {
    if (!isPlainRecord(item)) continue;
    const id = asString(item['id']);
    const url = asString(item['url']);
    if (!id && !url) continue;
    const sub: Subscription = {
      id,
      name: asString(item['name']),
      url,
      links: asStringArray(item['links']),
    };
    if (typeof item['loading'] === 'boolean') sub.loading = item['loading'];
    if (typeof item['updatedAt'] === 'number') sub.updatedAt = item['updatedAt'];
    if (typeof item['lastError'] === 'string') sub.lastError = item['lastError'];
    if (typeof item['intervalHours'] === 'number') sub.intervalHours = item['intervalHours'];
    if (typeof item['isCached'] === 'boolean') sub.isCached = item['isCached'];
    const info = parseUserInfo(item['userInfo']);
    if (info) sub.userInfo = info;
    out.push(sub);
  }
  return out;
}

function parseHistory(rawJSON: string): HistoryEntry[] {
  const parsed: unknown = JSON.parse(rawJSON);
  if (!Array.isArray(parsed)) {
    throw new Error('GetHistory returned non-array JSON');
  }
  const out: HistoryEntry[] = [];
  for (const item of parsed) {
    if (!isPlainRecord(item)) continue;
    const id = asString(item['id']);
    if (!id) continue;
    out.push({
      id,
      server: asString(item['server']),
      protocol: asString(item['protocol']),
      address: asString(item['address']),
      link: typeof item['link'] === 'string' ? item['link'] : null,
      connectedAt: asNumber(item['connectedAt']),
      disconnectedAt: asNumber(item['disconnectedAt']),
      durationSec: asNumber(item['durationSec']),
      bytesDown: asNumber(item['bytesDown']),
      bytesUp: asNumber(item['bytesUp']),
    });
  }
  return out;
}

function parseXrayResult(raw: unknown): XrayResult {
  if (!isPlainRecord(raw)) {
    return { success: false, error: 'invalid backend response' };
  }
  return {
    success: asBoolean(raw['success']),
    error: typeof raw['error'] === 'string' ? raw['error'] : undefined,
  };
}

function parseSwitchServerResult(raw: unknown): SwitchServerResult {
  if (!isPlainRecord(raw)) {
    return { success: false, hotSwitched: false, error: 'invalid backend response' };
  }
  return {
    success: asBoolean(raw['success']),
    hotSwitched: asBoolean(raw['hotSwitched']),
    alreadyActive: typeof raw['alreadyActive'] === 'boolean' ? raw['alreadyActive'] : undefined,
    fallbackRequired:
      typeof raw['fallbackRequired'] === 'boolean' ? raw['fallbackRequired'] : undefined,
    error: typeof raw['error'] === 'string' ? raw['error'] : undefined,
  };
}

function parseAutoSelectedNodeResult(raw: unknown): AutoSelectedNodeResult {
  if (!isPlainRecord(raw)) {
    return { node: '', running: false };
  }
  return {
    node: asString(raw['node']),
    running: asBoolean(raw['running']),
    isAuto: typeof raw['isAuto'] === 'boolean' ? raw['isAuto'] : undefined,
    error: typeof raw['error'] === 'string' ? raw['error'] : undefined,
  };
}

function parseKillSwitchState(raw: unknown): KillSwitchState {
  if (!isPlainRecord(raw)) {
    return { active: false, stuck: false };
  }
  return {
    active: asBoolean(raw['active']),
    stuck: asBoolean(raw['stuck']),
  };
}

function parseUpdateInfo(raw: unknown): UpdateInfo {
  if (!isPlainRecord(raw)) {
    return { available: false };
  }
  return {
    available: asBoolean(raw['available']),
    version: typeof raw['version'] === 'string' ? raw['version'] : undefined,
    url: typeof raw['url'] === 'string' ? raw['url'] : undefined,
    body: typeof raw['body'] === 'string' ? raw['body'] : undefined,
    downloadUrl: typeof raw['downloadUrl'] === 'string' ? raw['downloadUrl'] : undefined,
    assetName: typeof raw['assetName'] === 'string' ? raw['assetName'] : undefined,
    signatureHex: typeof raw['signatureHex'] === 'string' ? raw['signatureHex'] : undefined,
    signatureMissing:
      typeof raw['signatureMissing'] === 'boolean' ? raw['signatureMissing'] : undefined,
  };
}

function normalizeConnectionsPayload(payload: service.ConnectionsPayload): ConnectionsSnapshot {
  const rows: ConnectionRow[] = (payload.connections || []).map((row) => ({
    id: row.id,
    host: row.host,
    destIP: row.destIP,
    destPort: row.destPort,
    network: row.network,
    process: row.process,
    rule: row.rule,
    outbound: row.outbound,
    upload: row.upload,
    download: row.download,
    startMs: row.startMs,
    ruleType: VALID_RULE_TYPES.has(row.ruleType as CustomRule['type'])
      ? (row.ruleType as CustomRule['type'])
      : '',
    ruleValue: row.ruleValue,
  }));
  return {
    running: Boolean(payload.running),
    connections: rows,
    total: Number(payload.total) || 0,
    error: payload.error,
  };
}

function normalizeFetchWithInfo(res: service.SubscriptionFetchResult): SubscriptionFetchResult {
  const out: SubscriptionFetchResult = {
    links: Array.isArray(res.links) ? res.links : [],
  };
  if (res.userInfo) {
    out.userInfo = {
      upload: res.userInfo.upload,
      download: res.userInfo.download,
      total: res.userInfo.total,
      expire: res.userInfo.expire,
    };
  }
  return out;
}

// Browser dev-mode fallback synced with frontend/wailsjs/go/service/AppService.d.ts.
if (typeof window !== 'undefined') {
  if (!window.runtime) {
    window.runtime = {
      EventsOn: () => () => {},
      EventsOnMultiple: () => () => {},
      WindowMinimise: () => {},
      WindowHide: () => {},
      LogPrint: () => {},
      LogTrace: () => {},
      LogDebug: () => {},
      LogInfo: () => {},
      LogWarning: () => {},
      LogError: () => {},
      LogFatal: () => {},
    };
  }

  if (!window.go) {
    const mockSettingsKey = 'neobox_dev_settings';
    const mockSubsKey = 'neobox_dev_subs';
    const mockHistoryKey = 'neobox_dev_history';

    window.go = {
      service: {
        AppService: {
          BringToFront: async () => {},
          CheckAdmin: async () => true,
          CheckTunStatus: async () => false,
          CheckUpdates: async () => ({ available: false }),
          CloseConnection: async () => true,
          DNSResolverOwners: async () => ({}),
          DownloadAndInstallUpdate: async () => {},
          ExportSettings: async () => 'C:/Users/User/Desktop/neobox-settings.json',
          FetchSubscription: async () => [],
          FetchSubscriptionWithInfo: async () => service.SubscriptionFetchResult.createFrom({ links: [] }),
          GenerateQRCodePNG: async () =>
            'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
          GetAppVersion: async () => '1.9.5',
          GetAutoSelectedNode: async () => ({ node: '', running: false, isAuto: false }),
          GetConnections: async () =>
            service.ConnectionsPayload.createFrom({ running: false, connections: [], total: 0 }),
          GetHistory: async () => localStorage.getItem(mockHistoryKey) ?? '[]',
          GetKillSwitchState: async () => ({ active: false, stuck: false }),
          GetLanIPs: async () => [service.LanIPInfo.createFrom({ name: 'Wi-Fi', ip: '192.168.1.100' })],
          GetRunningProcesses: async () => [],
          GetSettings: async () =>
            localStorage.getItem(mockSettingsKey) ??
            JSON.stringify({
              language: 'RU',
              dns: '1.1.1.1',
              systemProxy: true,
              tunMode: false,
              killSwitch: false,
              dnsLeak: true,
              ipv6Leak: true,
              fakeDns: true,
            }),
          GetSubscriptions: async () => localStorage.getItem(mockSubsKey) ?? '[]',
          ImportClipboard: async () => [],
          ImportSettings: async () => '',
          NotifyWindowHidden: async () => {},
          NotifyWindowShown: async () => {},
          OpenLogsFolder: async () => {},
          PingServer: async () => -1,
          RebuildTrayProfiles: async () => {},
          RequestAdmin: async () => {},
          RestartXray: async () => ({ success: true }),
          SanitizeLogText: async (text: string) => text,
          SaveHistory: async (jsonStr: string) => {
            localStorage.setItem(mockHistoryKey, jsonStr);
            return true;
          },
          SaveLogs: async () => 'C:/Users/User/Desktop/neobox.log',
          SaveLogsSanitized: async () => 'C:/Users/User/Desktop/neobox.log',
          SaveSettings: async (jsonStr: string) => {
            localStorage.setItem(mockSettingsKey, jsonStr);
            return true;
          },
          SaveSubscriptions: async (jsonStr: string) => {
            localStorage.setItem(mockSubsKey, jsonStr);
            return true;
          },
          SessionTraffic: async () => ({ up: 0, down: 0 }),
          SetGlobalHotkeys: async () => '',
          StartXray: async () => ({ success: true }),
          StopXray: async () => ({ success: true }),
          SwitchServer: async () => ({ success: true, hotSwitched: true }),
          TestServerSpeed: async () => service.ServerSpeedPayload.createFrom({ success: false, error: 'mock' }),
          UpdateSubscriptionNow: async () => {},
          ValidateDNS: async () => '',
        },
      },
    };
  }
}

const api: NeoBoxApi = {
  bringToFront: () => BringToFront(),
  checkTunStatus: () => CheckTunStatus(),
  getKillSwitchState: async () => parseKillSwitchState(await GetKillSwitchState()),
  startXray: async (link, useSystemProxy) => {
    const settings = await api.getSettings();
    return parseXrayResult(await StartXray(link, JSON.stringify(settings), useSystemProxy));
  },
  restartXray: async (link, useSystemProxy) => {
    const settings = await api.getSettings();
    return parseXrayResult(await RestartXray(link, JSON.stringify(settings), useSystemProxy));
  },
  switchServer: async (link) => parseSwitchServerResult(await SwitchServer(link)),
  getAutoSelectedNode: async () => parseAutoSelectedNodeResult(await GetAutoSelectedNode()),
  stopXray: async () => parseXrayResult(await StopXray()),
  pingServer: async (link) => {
    const latency = await PingServer(link);
    for (const listener of pingListeners) {
      listener({ link, latency });
    }
  },
  testServerSpeed: async (link) => {
    const res = await TestServerSpeed(link || '');
    const result: ServerSpeedResult = {
      success: Boolean(res.success),
    };
    if (typeof res.mbps === 'number') result.mbps = res.mbps;
    if (typeof res.error === 'string') result.error = res.error;
    return result;
  },

  getConnections: async () => normalizeConnectionsPayload(await GetConnections()),
  closeConnection: (id) => CloseConnection(id),

  getAppVersion: () => GetAppVersion(),

  getSettings: async () => {
    try {
      const raw = await GetSettings();
      return parseStoredSettings(raw);
    } catch (e) {
      console.error('getSettings parse error:', e);
      return {};
    }
  },
  saveSettings: (settings: AppSettings) => SaveSettings(JSON.stringify(settings)),
  exportSettings: () => ExportSettings(),
  importSettings: () => ImportSettings(),
  validateDns: (value) => ValidateDNS(value),
  dnsResolverOwners: () => DNSResolverOwners(),
  getRunningProcesses: async () => {
    const items = await GetRunningProcesses();
    return items.map((item) => ({
      name: item.name,
      path: item.path || undefined,
      count: item.count,
    }));
  },
  getLanIPs: async () => {
    const items = await GetLanIPs();
    return items.map((item) => ({ name: item.name, ip: item.ip }));
  },
  generateQRCodePNG: (text) => GenerateQRCodePNG(text),
  getSubscriptions: async () => {
    try {
      const raw = await GetSubscriptions();
      return parseSubscriptions(raw);
    } catch (e) {
      console.error('getSubscriptions parse error:', e);
      return [];
    }
  },
  saveSubscriptions: (subs) => SaveSubscriptions(JSON.stringify(subs)),
  getHistory: async () => {
    try {
      const raw = await GetHistory();
      return parseHistory(raw);
    } catch (e) {
      console.error('getHistory parse error:', e);
      return [];
    }
  },
  saveHistory: (history) => SaveHistory(JSON.stringify(history)),
  sessionTraffic: async () => {
    const raw = await SessionTraffic();
    return { up: raw['up'] ?? 0, down: raw['down'] ?? 0 };
  },
  fetchSubscription: (url) => FetchSubscription(url),
  fetchSubscriptionWithInfo: async (url) =>
    normalizeFetchWithInfo(await FetchSubscriptionWithInfo(url)),
  updateSubscriptionNow: (id) => UpdateSubscriptionNow(id),
  importClipboard: (text) => ImportClipboard(text),
  importFromClipboard: async () => {
    try {
      const text = await navigator.clipboard.readText();
      const links = await ImportClipboard(text);
      for (const listener of subResultListeners) {
        listener(links);
      }
    } catch (e) {
      console.error('Clipboard access failed:', e);
      throw e;
    }
  },

  decodeBase64: (str) => {
    try {
      const cleaned = str.replace(/\s/g, '').replace(/-/g, '+').replace(/_/g, '/');
      const pad = cleaned.length % 4;
      const padded = pad === 0 ? cleaned : cleaned + '='.repeat(4 - pad);
      const binary = atob(padded);
      const bytes = new Uint8Array(binary.length);
      for (let i = 0; i < binary.length; i++) {
        bytes[i] = binary.charCodeAt(i);
      }
      return new TextDecoder('utf-8', { fatal: false }).decode(bytes);
    } catch (e) {
      console.warn('decodeBase64 failed:', e);
      return '';
    }
  },

  onLog: (callback) => EventsOn('xray-log-batch', callback),
  onStarted: (callback) => EventsOn('xray-started', callback),
  onStopped: (callback) => EventsOn('xray-stopped', callback),
  onPingResult: (callback) => {
    pingListeners.add(callback);
    return () => {
      pingListeners.delete(callback);
    };
  },
  onSubscriptionResult: (callback) => {
    subResultListeners.add(callback);
    return () => {
      subResultListeners.delete(callback);
    };
  },
  onSubscriptionsUpdated: (callback) => EventsOn('subscriptions-updated', callback),
  onServerSwitched: (callback) => EventsOn('server-switched', callback),

  onTrayToggleConnection: (callback) => EventsOn('tray-toggle-connection', callback),
  onTrayRestart: (callback) => EventsOn('tray-restart', callback),
  onTrayServerSelected: (callback) => EventsOn('tray-server-selected', callback),
  onTrayStartReconnect: (callback) => EventsOn('tray-start-reconnect', callback),

  checkUpdates: async () => parseUpdateInfo(await CheckUpdates()),
  downloadAndInstallUpdate: (downloadURL, signatureHex) =>
    DownloadAndInstallUpdate(downloadURL, signatureHex),
  openUpdateLink: (url) => {
    if (!/^https?:\/\//i.test(url)) return;
    window.open(url, '_blank', 'noopener,noreferrer');
  },
  onUpdateProgress: (callback) => EventsOn('update-progress', callback),
  onUpdateComplete: (callback) => EventsOn('update-complete', callback),
  onUpdateError: (callback) => EventsOn('update-error', callback),

  saveLogs: (content) => SaveLogs(content),
  sanitizeLogText: (content) => SanitizeLogText(content),
  openLogsFolder: () => OpenLogsFolder(),

  onWatchdogReconnecting: (cb) => EventsOn('watchdog-reconnecting', cb),
  onWatchdogReconnected: (cb) => EventsOn('watchdog-reconnected', cb),
  onWatchdogFailed: (cb) => EventsOn('watchdog-failed', cb),
  onWatchdogWaiting: (cb) => EventsOn('watchdog-waiting', cb),
  onWatchdogSwitched: (cb) => EventsOn('watchdog-switched', cb),
  onWatchdogServerDead: (cb) => EventsOn('watchdog-server-dead', cb),

  setGlobalHotkeys: (enable, toggleCombo, showCombo) =>
    SetGlobalHotkeys(enable, toggleCombo, showCombo),
  onHotkeyToggleConnection: (cb) => EventsOn('hotkey-toggle-connection', cb),
  onHotkeyShowWindow: (cb) => EventsOn('hotkey-show-window', cb),

  onTrayToggleSetting: (cb) => EventsOn('tray-toggle-setting', cb),

  rebuildTrayProfiles: () => RebuildTrayProfiles(),
  onTrayProfileSelected: (cb) => EventsOn('tray-profile-selected', cb),
  onTraffic: (cb) => EventsOn('traffic-stats', cb),

  checkAdmin: () => CheckAdmin(),
  requestAdmin: () => RequestAdmin(),

  minimize: () => {
    if (window.runtime?.WindowMinimise) {
      window.runtime.WindowMinimise();
      void NotifyWindowHidden();
    }
  },
  close: () => {
    if (window.runtime?.WindowHide) {
      window.runtime.WindowHide();
      void NotifyWindowHidden();
    }
  },
  notifyWindowShown: () => NotifyWindowShown(),
  onWindowHidden: (callback) => EventsOn('window-hidden', callback),
  onWindowRestored: (callback) => EventsOn('window-restored', callback),
};

window.api = api;
