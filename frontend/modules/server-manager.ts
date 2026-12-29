import type { Translations } from './translations';

/**
 * Замер задержки до сервера: число миллисекунд, -1 если измерить не удалось,
 * либо 'pinging', пока замер идёт.
 */
export type PingValue = number | 'pinging';

/** Разобранная из ссылки карточка сервера. Пустые строки — если разобрать не вышло. */
export interface ServerInfo {
  type: string;
  name: string;
  address: string;
}

export let pingData: Record<string, PingValue> = {};
export let currentSortMode: SortMode = 'default';

/** Порядок карточек в списке серверов. */
export type SortMode = 'default' | 'ping' | 'name' | 'protocol';

// ── Country flag detection ────────────────────────────────────────────────────
// Maps common TLDs / hostname keywords to flag emojis.
// Falls back to 🌐 for anything unrecognised.
const COUNTRY_PATTERNS: Array<[RegExp, string]> = [
  [/\.ru$|russia|moscow/i, '🇷🇺'],
  [/\.us$|usa|united.?states|new.?york|los.?angeles|chicago|dallas|seattle/i, '🇺🇸'],
  [/\.de$|germany|berlin|frankfurt/i, '🇩🇪'],
  [/\.nl$|nether|amsterdam/i, '🇳🇱'],
  [/\.fr$|france|paris/i, '🇫🇷'],
  [/\.gb$|\.uk$|uk|britain|london/i, '🇬🇧'],
  [/\.jp$|japan|tokyo|osaka/i, '🇯🇵'],
  [/\.sg$|singapore/i, '🇸🇬'],
  [/\.hk$|hongkong|hong.?kong/i, '🇭🇰'],
  [/\.kr$|korea|seoul/i, '🇰🇷'],
  [/\.tw$|taiwan|taipei/i, '🇹🇼'],
  [/\.tr$|turkey|istanbul/i, '🇹🇷'],
  [/\.ua$|ukraine|kyiv/i, '🇺🇦'],
  [/\.fi$|finland/i, '🇫🇮'],
  [/\.se$|sweden|stockholm/i, '🇸🇪'],
  [/\.no$|norway|oslo/i, '🇳🇴'],
  [/\.ch$|swiss|zurich/i, '🇨🇭'],
  [/\.at$|austria|vienna/i, '🇦🇹'],
  [/\.pl$|poland|warsaw/i, '🇵🇱'],
  [/\.cz$|czech|prague/i, '🇨🇿'],
  [/\.ca$|canada|toronto|vancouver/i, '🇨🇦'],
  [/\.au$|australia|sydney|melbourne/i, '🇦🇺'],
  [/\.br$|brazil|sao.?paulo/i, '🇧🇷'],
  [/\.in$|india|mumbai|bangalore/i, '🇮🇳'],
  [/\.id$|indonesia|jakarta/i, '🇮🇩'],
  [/\.vn$|vietnam|hanoi/i, '🇻🇳'],
  [/\.th$|thailand|bangkok/i, '🇹🇭'],
  [/\.my$|malaysia|kuala/i, '🇲🇾'],
  [/\.cn$|china|beijing|shanghai/i, '🇨🇳'],
  [/\.az$|azerbai/i, '🇦🇿'],
  [/\.kz$|kazakh/i, '🇰🇿'],
  [/\.lt$|lithua/i, '🇱🇹'],
  [/\.lv$|latvia/i, '🇱🇻'],
  [/\.ee$|estonia/i, '🇪🇪'],
  [/\.ro$|romania|bucharest/i, '🇷🇴'],
  [/\.bg$|bulgar|sofia/i, '🇧🇬'],
  [/\.rs$|serbia|belgrade/i, '🇷🇸'],
  [/\.es$|spain|madrid|barcelona/i, '🇪🇸'],
  [/\.pt$|portug|lisbon/i, '🇵🇹'],
  [/\.it$|italy|milan|rome/i, '🇮🇹'],
  [/\.mx$|mexico/i, '🇲🇽'],
  [/\.za$|south.?afri/i, '🇿🇦'],
  [/\.ae$|dubai|emirates/i, '🇦🇪'],
  [/\.il$|israel|tel.?aviv/i, '🇮🇱'],
  [/\.ar$|argenti/i, '🇦🇷'],
];

function getCountryFlag(name: string, address: string): string {
  const haystack = `${name} ${address}`.toLowerCase();
  for (const [pattern, flag] of COUNTRY_PATTERNS) {
    if (pattern.test(haystack)) return flag;
  }
  return '🌐';
}

export const AUTO_SERVER_LINK = 'neobox://auto';

const PARSE_CACHE_MAX = 2000;
const parseInfoCache = new Map<string, ServerInfo>();

function extractHost(raw: string): string {
  let hostPort = raw;
  const atIdx = hostPort.lastIndexOf('@');
  if (atIdx !== -1) hostPort = hostPort.slice(atIdx + 1);
  const queryIdx = hostPort.indexOf('?');
  if (queryIdx !== -1) hostPort = hostPort.slice(0, queryIdx);
  const slashIdx = hostPort.indexOf('/');
  if (slashIdx !== -1) hostPort = hostPort.slice(0, slashIdx);
  hostPort = hostPort.trim();
  if (hostPort.startsWith('[')) {
    const closeIdx = hostPort.indexOf(']');
    if (closeIdx !== -1) {
      return hostPort.slice(0, closeIdx + 1);
    }
    return hostPort;
  }
  const colonIdx = hostPort.indexOf(':');
  return colonIdx !== -1 ? hostPort.slice(0, colonIdx) : hostPort;
}

function unescapeOrKeep(component: string): string {
  try {
    return decodeURIComponent(component);
  } catch {
    return component;
  }
}

function parseBasicInfoUncached(link: string): ServerInfo {
  try {
    let protocol = '';
    let rest = '';
    if (link.includes('://')) {
      const sep = link.indexOf('://');
      protocol = link.slice(0, sep).toLowerCase();
      rest = link.slice(sep + 3);
    }

    let name = '';
    let address = '';

    // Handle hash/fragment for name
    const hashIdx = rest.indexOf('#');
    if (hashIdx !== -1) {
      const rawName = rest.slice(hashIdx + 1);
      rest = rest.slice(0, hashIdx);
      try {
        name = decodeURIComponent(rawName) || '';
      } catch (e) {
        name = rawName;
      }
    }

    if (protocol === 'neobox' && (rest === 'auto' || rest.startsWith('auto'))) {
      return {
        type: 'Auto',
        name,
        address: '',
      };
    }

    if (protocol === 'vmess') {
      try {
        const payload = unescapeOrKeep(rest.trim().replace(/\/+$/, '').trim());
        const decoded = window.api.decodeBase64(payload);
        const vmessData: unknown = JSON.parse(decoded);
        if (vmessData && typeof vmessData === 'object') {
          const data = vmessData as { ps?: unknown; add?: unknown };
          if (!name && typeof data.ps === 'string') name = data.ps;
          if (typeof data.add === 'string') address = data.add;
        }
      } catch {
        address = '';
      }
    } else if (protocol === 'ss') {
      try {
        const url = new URL(link);
        name = name || decodeURIComponent(url.hash.replace('#', '')) || '';
        address = url.hostname || '';
        if (!url.username && url.hostname && !url.port) {
          const decoded = window.api.decodeBase64(url.hostname);
          if (decoded.includes('@')) {
            address = extractHost(decoded);
          }
        }
      } catch {
        if (rest.includes('@')) {
          address = extractHost(rest);
        } else {
          try {
            const decoded = window.api.decodeBase64(rest);
            if (decoded.includes('@')) {
              address = extractHost(decoded);
            }
          } catch (e2) {
            console.debug('ShadowSocks base64 decode fallback failed:', e2);
          }
        }
      }
    } else {
      try {
        const url = new URL(link);
        name = name || decodeURIComponent(url.hash.replace('#', '')) || '';
        address = url.hostname || '';
      } catch {
        address = extractHost(rest);
      }
    }

    return {
      type: protocol === 'ss' ? 'ShadowSocks' : protocol,
      name: name,
      address: address,
    };
  } catch (e) {
    // Left blank rather than filled with a placeholder: this module has no
    // language table, so the caller substitutes a localised label if it needs one.
    return { type: '', name: '', address: '' };
  }
}

export function parseBasicInfo(link: string): ServerInfo {
  const cached = parseInfoCache.get(link);
  if (cached) {
    parseInfoCache.delete(link);
    parseInfoCache.set(link, cached);
    return cached;
  }
  const info = Object.freeze(parseBasicInfoUncached(link));
  if (parseInfoCache.size >= PARSE_CACHE_MAX) {
    const oldestKey = parseInfoCache.keys().next().value;
    if (oldestKey !== undefined) parseInfoCache.delete(oldestKey);
  }
  parseInfoCache.set(link, info);
  return info;
}

/**
 * latencyRank превращает замер в число, по которому сортируется список.
 *
 * Не измеренный и неизмеримый сервер уезжают в конец, но по-разному: -1 — это
 * «пинг не прошёл», и такой узел должен стоять ниже того, который просто ещё не
 * проверяли. Раньше здесь стояло `pingData[a] || 9999`, из-за чего сервер с
 * задержкой 0 мс (локальный прокси) считался непроверенным.
 */
function latencyRank(value: PingValue | undefined): number {
  if (value === -1) return 20000;
  if (typeof value !== 'number') return 10000; // 'pinging' либо ещё не измеряли
  return value;
}

function sortServers(
  servers: string[],
  sortMode: SortMode,
  pings: Record<string, PingValue>,
): string[] {
  if (sortMode === 'ping') {
    return [...servers].sort((a, b) => latencyRank(pings[a]) - latencyRank(pings[b]));
  }
  if (sortMode === 'name' || sortMode === 'protocol') {
    const decorated = servers.map((link) => ({ link, info: parseBasicInfo(link) }));
    if (sortMode === 'name') {
      decorated.sort((a, b) =>
        (a.info.name || a.info.address).localeCompare(b.info.name || b.info.address),
      );
    } else {
      decorated.sort((a, b) => a.info.type.localeCompare(b.info.type));
    }
    return decorated.map((item) => item.link);
  }
  return [...servers];
}

// Ячейка задержки каждой отрисованной карточки, по ссылке сервера.
//
// Она существует ровно ради onPingResult. Замеры приходят по одному на сервер, и
// «перерисовать список» на каждый из них означает собрать список столько раз,
// сколько в нём карточек: на 360 серверах — 130 000 сборок карточки подряд,
// каждая с разбором ссылки и тремя десятками регулярных выражений на флаг
// страны. Интерфейс переставал отвечать до конца проверки. Со ссылкой на ячейку
// результат вписывается на место за постоянное время.
//
// Карта живёт ровно одну отрисовку: renderCards очищает её и заполняет заново,
// так что в ней никогда нет узлов, выброшенных из DOM.
const pingCells = new Map<string, HTMLElement>();

/**
 * pingDisplay — то, как замер выглядит в карточке. Общий для первой отрисовки и
 * для обновления на месте, иначе они разъедутся.
 */
export type PingTone = 'good' | 'warn' | 'bad' | 'muted';

export function pingTone(value: PingValue | undefined): PingTone {
  if (typeof value !== 'number' || value < 0) return 'muted';
  return value < 150 ? 'good' : value < 400 ? 'warn' : 'bad';
}

export function pingDisplay(value: PingValue | undefined): { text: string; color: string } {
  if (value === -1) return { text: 'Err', color: 'var(--text-dim)' };
  if (value === 'pinging') return { text: '...', color: 'var(--text-dim)' };
  if (typeof value !== 'number') return { text: '—', color: 'var(--text-dim)' };
  return {
    text: `${value}ms`,
    color: value < 150 ? 'var(--success)' : value < 400 ? 'var(--attention)' : 'var(--danger)',
  };
}

/**
 * updateCardPing вписывает свежий замер в уже отрисованную карточку.
 *
 * Возвращает false, если карточки на экране нет — сервер отфильтрован поиском
 * или лежит в другой подписке. Показывать тогда нечего: значение уже в pingData,
 * и ближайшая настоящая отрисовка возьмёт его оттуда.
 */
export function updateCardPing(link: string, value: PingValue): boolean {
  const cell = pingCells.get(link);
  if (!cell) return false;
  const { text } = pingDisplay(value);
  cell.textContent = text;
  cell.className = `ping ping--${pingTone(value)}`;
  return true;
}

/**
 * updateCardsSelection обновляет класс .selected и aria-current на существующих карточках
 * без полной перерисовки DOM, исключая прыжки интерфейса и сброс скролла.
 */
export function updateCardsSelection(container: HTMLElement | null, activeServerLink: string | null): void {
  if (!container) return;
  const cards = container.querySelectorAll<HTMLElement>('.server-card');
  cards.forEach((card) => {
    const isSelected = card.dataset.link === activeServerLink;
    card.classList.toggle('selected', isSelected);
    const mainBtn = card.querySelector<HTMLButtonElement>('.server-card-main');
    if (mainBtn) {
      if (isSelected) {
        mainBtn.setAttribute('aria-current', 'true');
      } else {
        mainBtn.removeAttribute('aria-current');
      }
    }
  });
}

export function renderCards(
  container: HTMLElement | null,
  servers: string[],
  activeServerLink: string | null,
  pings: Record<string, PingValue>,
  sortMode: SortMode,
  onServerSelect: (link: string, name: string, type: string, address: string) => void,
  searchQuery: string,
  favoriteLinks: Set<string>,
  onToggleFavorite: (link: string) => void,
  t: Translations,
): void {
  if (!container) return;
  const scrollContainer = container.closest('main') || container;
  const prevScrollTop = scrollContainer ? scrollContainer.scrollTop : 0;
  container.innerHTML = '';
  pingCells.clear();

  const uniqueServers = Array.from(new Set(servers));
  let displayServers = sortServers(uniqueServers, sortMode, pings);

  // Apply search filter
  const q = (searchQuery || '').trim().toLowerCase();
  if (q) {
    displayServers = displayServers.filter((link) => {
      const info = parseBasicInfo(link);
      return (
        (info.name || '').toLowerCase().includes(q) ||
        (info.address || '').toLowerCase().includes(q) ||
        (info.type || '').toLowerCase().includes(q)
      );
    });
  }

  // Prepend Auto (Best Ping) virtual card if at least 2 servers are available
  const autoTitle = (t.autoBestServerName || 'auto авто').toLowerCase();
  const autoDesc = (t.autoBestServerDesc || '').toLowerCase();
  const matchesSearch = !q || autoTitle.includes(q) || autoDesc.includes(q) || q.includes('auto') || q.includes('авто');
  if (uniqueServers.length >= 2 && matchesSearch) {
    const isAutoSelected = activeServerLink === AUTO_SERVER_LINK;
    const autoCard = document.createElement('div');
    autoCard.className = `server-card auto-card ${isAutoSelected ? 'selected' : ''}`;
    autoCard.setAttribute('role', 'listitem');
    autoCard.dataset.link = AUTO_SERVER_LINK;

    const autoBtn = document.createElement('button');
    autoBtn.type = 'button';
    autoBtn.className = 'server-card-main';
    if (isAutoSelected) autoBtn.setAttribute('aria-current', 'true');

    const detailsDiv = document.createElement('div');
    detailsDiv.className = 'details';

    const iconDiv = document.createElement('div');
    iconDiv.className = 'server-icon';
    iconDiv.textContent = '⚡';
    iconDiv.setAttribute('aria-hidden', 'true');

    const infoDiv = document.createElement('div');
    const titleH4 = document.createElement('h4');
    titleH4.className = 'server-card-title';

    const protoTag = document.createElement('span');
    protoTag.className = 'protocol-tag';
    protoTag.dataset.proto = 'auto';
    protoTag.textContent = 'AUTO';

    const nameSpan = document.createElement('span');
    nameSpan.className = 'server-name-text';
    nameSpan.textContent = t.autoBestServerName;

    titleH4.appendChild(protoTag);
    titleH4.appendChild(nameSpan);

    const addressP = document.createElement('p');
    addressP.className = 'server-card-address';
    addressP.textContent = t.autoBestServerDesc;

    infoDiv.appendChild(titleH4);
    infoDiv.appendChild(addressP);

    detailsDiv.appendChild(iconDiv);
    detailsDiv.appendChild(infoDiv);

    const pingDiv = document.createElement('div');
    pingDiv.className = 'ping ping--auto';
    pingDiv.textContent = t.autoUrlTestLabel;
    if (t.pingLabel) pingDiv.setAttribute('aria-label', `${t.pingLabel}: ${t.autoSpeedLabel}`);

    autoBtn.appendChild(detailsDiv);
    autoBtn.appendChild(pingDiv);

    autoBtn.addEventListener('click', () => {
      onServerSelect(
        AUTO_SERVER_LINK,
        t.autoBestServerName,
        'AUTO',
        t.autoSelectionLabel,
      );
    });

    autoCard.appendChild(autoBtn);
    container.appendChild(autoCard);
  }

  displayServers.forEach((link) => {
    const info = parseBasicInfo(link);
    const card = document.createElement('div');
    card.className = `server-card ${activeServerLink === link ? 'selected' : ''}`;
    card.setAttribute('role', 'listitem');
    card.dataset.link = link;

    // Карточку нельзя сделать одной большой <button>: внутри неё живёт кнопка
    // избранного, а вложенные друг в друга кнопки — невалидная разметка,
    // которую браузер разбирает по-своему. Поэтому кликабельная часть вынесена
    // в отдельную кнопку, а звёздочка осталась её соседкой. Раньше обработчик
    // висел прямо на <div>, и выбрать сервер с клавиатуры было невозможно.
    const mainBtn = document.createElement('button');
    mainBtn.type = 'button';
    mainBtn.className = 'server-card-main';
    if (activeServerLink === link) mainBtn.setAttribute('aria-current', 'true');

    const { text: latency } = pingDisplay(pings[link]);

    const displayName = info.name || info.address || t.proxyFallbackName;
    const displayType = info.type ? info.type.toUpperCase() : 'VPN';
    const flag = getCountryFlag(info.name, info.address);

    const detailsDiv = document.createElement('div');
    detailsDiv.className = 'details';

    const iconDiv = document.createElement('div');
    iconDiv.className = 'server-icon';
    iconDiv.textContent = flag;
    // Флаг — эмодзи. Скринридер прочёл бы «флаг Нидерландов» перед каждым
    // именем, дублируя то, что и так есть в названии сервера.
    iconDiv.setAttribute('aria-hidden', 'true');

    const infoDiv = document.createElement('div');
    const titleH4 = document.createElement('h4');
    titleH4.className = 'server-card-title';

    const protoTag = document.createElement('span');
    protoTag.className = 'protocol-tag';
    protoTag.dataset.proto = displayType.toLowerCase();
    protoTag.textContent = displayType;

    const nameSpan = document.createElement('span');
    nameSpan.className = 'server-name-text';
    nameSpan.textContent = displayName;

    titleH4.appendChild(protoTag);
    titleH4.appendChild(nameSpan);

    const addressP = document.createElement('p');
    addressP.className = 'server-card-address';
    addressP.textContent = info.address || t.unknownAddress;

    infoDiv.appendChild(titleH4);
    infoDiv.appendChild(addressP);

    detailsDiv.appendChild(iconDiv);
    detailsDiv.appendChild(infoDiv);

    const pingDiv = document.createElement('div');
    pingDiv.className = `ping ping--${pingTone(pings[link])}`;
    pingDiv.textContent = latency;
    // Без подписи «42 мс» читается голосом как одинокое число в конце строки.
    if (t.pingLabel) pingDiv.setAttribute('aria-label', `${t.pingLabel}: ${latency}`);
    pingCells.set(link, pingDiv);

    // Star toggle button
    const starBtn = document.createElement('button');
    starBtn.type = 'button';
    const isFav = favoriteLinks && favoriteLinks.has(link);
    starBtn.className = `server-star ${isFav ? 'starred' : ''}`;
    const starLabel = isFav
      ? t.favoriteRemove
      : t.favoriteAdd;
    // Обе звёздочки — литералы без интерполяции, поэтому textContent, а не innerHTML.
    starBtn.textContent = isFav ? '★' : '☆';
    starBtn.title = starLabel;
    // Именем кнопки был сам символ: скринридер произносил «звёздочка», а не
    // действие. Символ теперь декоративен, имя задаёт aria-label, состояние —
    // aria-pressed.
    starBtn.setAttribute('aria-label', starLabel);
    starBtn.setAttribute('aria-pressed', isFav ? 'true' : 'false');

    starBtn.onclick = (e) => {
      e.stopPropagation();
      if (onToggleFavorite) onToggleFavorite(link);
    };

    mainBtn.appendChild(detailsDiv);
    mainBtn.appendChild(pingDiv);
    mainBtn.onclick = () => onServerSelect(link, displayName, displayType, info.address);

    card.appendChild(mainBtn);
    card.appendChild(starBtn);

    container.appendChild(card);
  });

  if (scrollContainer && prevScrollTop > 0) {
    scrollContainer.scrollTop = prevScrollTop;
  }
}

export function setSortMode(mode: SortMode): void {
  currentSortMode = mode;
}

export function setPingData(link: string, latency: PingValue): void {
  pingData[link] = latency;
}
