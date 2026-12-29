import { optionalEl, setFieldLabel, setText, setTitle } from '../modules/dom';
import { errorText, trapFocus } from '../modules/ui-utils';
import { decodeQR } from '../modules/jsqr';
import { translations } from '../modules/translations';
import type { Language, Translations } from '../modules/translations';
import {
  allSubscriptions,
  currentActiveSubId,
  loadSubscriptions as loadSubsBase,
  renderSubStatus,
  renderSubTabs,
} from '../modules/subscription-manager';

export interface SubscriptionsViewOptions {
  getCurrentLanguage: () => Language;
  onUpdateCards: () => void;
  onSubscriptionsLoaded?: () => void;
  showAlert: (title: string, message: string, isError: boolean, t: Translations) => Promise<unknown> | void;
  showConfirm?: (message: string) => Promise<boolean>;
  getAllowInsecureHttp?: () => boolean;
  setAllowInsecureHttp?: (allow: boolean) => Promise<unknown> | unknown;
}

let getLang: () => Language = () => 'RU';
let onUpdateCardsFn: () => void = () => {};
let onSubscriptionsLoadedFn: (() => void) | undefined;
let showAlertFn: (title: string, message: string, isError: boolean, t: Translations) => Promise<unknown> | void = () => {};
let showConfirmFn: (message: string) => Promise<boolean> = async () => true;
let getAllowInsecureHttpFn: (() => boolean) | undefined;
let setAllowInsecureHttpFn: ((allow: boolean) => Promise<unknown> | unknown) | undefined;

let isInitialized = false;
let qrStream: MediaStream | null = null;
let qrAnimationId: number | null = null;
let qrModalRelease: (() => void) | null = null;

export function setSubManagePanelCollapsed(collapsed: boolean): void {
  const panel = optionalEl('subManagePanel');
  const header = optionalEl('subManageHeader');
  const toggleBtn = optionalEl<HTMLButtonElement>('toggleSubPanelBtn');
  if (!panel || !header) return;

  panel.classList.toggle('is-collapsed', collapsed);
  header.setAttribute('aria-expanded', collapsed ? 'false' : 'true');
  if (toggleBtn) {
    toggleBtn.setAttribute('aria-expanded', collapsed ? 'false' : 'true');
  }
}

export function syncSubManagePanelBadge(): void {
  const badge = optionalEl('subManageBadge');
  if (badge) {
    const subCount = allSubscriptions.length;
    const t = translations[getLang()];
    badge.textContent =
      subCount > 0 ? t.subsCountShort.replace('{n}', String(subCount)) : '';
  }
  const stored = localStorage.getItem('neobox_sub_panel_collapsed');
  if (stored === null && allSubscriptions.length === 0) {
    setSubManagePanelCollapsed(false);
  }
}

export function initSubManagePanel(): void {
  const panel = optionalEl('subManagePanel');
  const header = optionalEl('subManageHeader');
  const toggleBtn = optionalEl<HTMLButtonElement>('toggleSubPanelBtn');
  if (!panel || !header) return;

  const toggle = () => {
    const isCollapsed = panel.classList.contains('is-collapsed');
    const next = !isCollapsed;
    setSubManagePanelCollapsed(next);
    localStorage.setItem('neobox_sub_panel_collapsed', next ? '1' : '0');
  };

  header.addEventListener('click', (e) => {
    if ((e.target as HTMLElement).closest('input, button, a')) return;
    toggle();
  });

  header.addEventListener('keydown', (e: KeyboardEvent) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      toggle();
    }
  });

  if (toggleBtn) {
    toggleBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      toggle();
    });
  }

  const stored = localStorage.getItem('neobox_sub_panel_collapsed');
  if (stored !== null) {
    setSubManagePanelCollapsed(stored === '1');
  } else {
    setSubManagePanelCollapsed(allSubscriptions.length > 0);
  }
}

export async function loadSubscriptions(): Promise<void> {
  const currentLang = getLang();
  const subTabsContainer = optionalEl('subscription-tabs');
  const subStatusLine = optionalEl('subStatusLine');

  await loadSubsBase(() => {
    renderSubTabs(
      subTabsContainer,
      translations,
      currentLang,
      () => {
        onUpdateCardsFn();
        renderSubStatus(subStatusLine, translations, currentLang);
      },
      () => void loadSubscriptions(),
    );
    onUpdateCardsFn();
    renderSubStatus(subStatusLine, translations, currentLang);
    syncSubManagePanelBadge();
  });

  onSubscriptionsLoadedFn?.();
}

export async function addSubscriptionByUrl(name: string, url: string): Promise<void> {
  const newSubId = Date.now().toString();
  const newSub = { id: newSubId, name, url, links: [], loading: true };
  allSubscriptions.push(newSub);

  await window.api.saveSubscriptions(allSubscriptions);
  await loadSubscriptions(); // Renders the tab instantly with hourglass spinner

  // Background fetch
  (async () => {
    try {
      const res = await window.api.fetchSubscriptionWithInfo(url);
      const sub = allSubscriptions.find((s) => s.id === newSubId);
      if (sub) {
        sub.links = res.links || [];
        if (res.userInfo) {
          sub.userInfo = res.userInfo;
        }
        sub.loading = false;
        sub.updatedAt = Date.now();
        sub.lastError = undefined;
        await window.api.saveSubscriptions(allSubscriptions);
        await loadSubscriptions(); // Refresh tabs to remove hourglass spinner
        if (currentActiveSubId === newSubId || currentActiveSubId === 'all') {
          onUpdateCardsFn();
        }
      }
    } catch (e) {
      console.error('Failed to fetch subscription:', e);
      const sub = allSubscriptions.find((s) => s.id === newSubId);
      if (sub) {
        sub.loading = false;
        await window.api.saveSubscriptions(allSubscriptions);
        await loadSubscriptions();
      }
      const t = translations[getLang()];
      void showAlertFn(t.errorDialogTitle, errorText(e), true, t);
    }
  })().catch((err) => console.error('Background subscription fetch unhandled failure:', err));
}

function stopQrCamera(): void {
  if (qrAnimationId) {
    cancelAnimationFrame(qrAnimationId);
    qrAnimationId = null;
  }
  if (qrStream) {
    qrStream.getTracks().forEach((track) => track.stop());
    qrStream = null;
  }

  const qrVideo = optionalEl<HTMLVideoElement>('qrVideo');
  const qrReticle = optionalEl('qrScannerReticle');
  const qrPlaceholder = optionalEl('qrScannerPlaceholder');

  if (qrVideo) {
    qrVideo.pause();
    qrVideo.srcObject = null;
    qrVideo.style.display = 'none';
  }
  if (qrReticle) qrReticle.style.display = 'none';
  if (qrPlaceholder) qrPlaceholder.style.display = 'flex';
}

export function closeQrModal(): void {
  stopQrCamera();
  const qrModalOverlay = optionalEl('qrModalOverlay');
  if (qrModalOverlay) qrModalOverlay.style.display = 'none';
  qrModalRelease?.();
  qrModalRelease = null;
}

function scanQrFrame(): void {
  const qrVideo = optionalEl<HTMLVideoElement>('qrVideo');
  const qrCanvas = optionalEl<HTMLCanvasElement>('qrCanvas');
  if (!qrVideo || !qrCanvas) return;

  if (qrVideo.readyState === qrVideo.HAVE_ENOUGH_DATA) {
    const canvasCtx = qrCanvas.getContext('2d');
    if (canvasCtx) {
      qrCanvas.width = qrVideo.videoWidth;
      qrCanvas.height = qrVideo.videoHeight;
      canvasCtx.drawImage(qrVideo, 0, 0, qrCanvas.width, qrCanvas.height);

      const imageData = canvasCtx.getImageData(0, 0, qrCanvas.width, qrCanvas.height);
      const codeData = decodeQR(imageData.data, imageData.width, imageData.height);
      if (codeData) {
        void handleQrImport(codeData);
        return;
      }
    }
  }

  if (qrStream) {
    qrAnimationId = requestAnimationFrame(scanQrFrame);
  }
}

function isRemoteSubscriptionUrl(url: string): boolean {
  return Boolean(url) && url !== 'clipboard' && url !== 'qrcode' && /^https?:\/\//i.test(url);
}

async function handleQrImport(link: string): Promise<void> {
  const t = translations[getLang()];
  const trimmed = link.trim();

  // Validate proxy links via the shared backend contract (core.IsProxyLink),
  // which handles all supported schemes including http:// host:port proxies
  // while rejecting plain http:// subscription URLs like http://example.com/sub.
  let matchedLinks: string[];
  try {
    const res = await window.api.importClipboard(trimmed);
    matchedLinks = Array.isArray(res) ? res : [];
  } catch (e) {
    console.error('importClipboard failed during QR validation:', e);
    void showAlertFn(t.errorDialogTitle, errorText(e), true, t);
    return;
  }

  if (matchedLinks.length > 0) {
    let qrSub = allSubscriptions.find((s) => s.url === 'qrcode');
    if (qrSub) {
      const existing = new Set(qrSub.links);
      for (const matched of matchedLinks) {
        existing.add(matched);
      }
      qrSub.links = Array.from(existing);
    } else {
      const name = t.qrSubName;
      qrSub = {
        id: Date.now().toString(),
        name,
        url: 'qrcode',
        links: Array.from(new Set(matchedLinks)),
      };
      allSubscriptions.push(qrSub);
    }

    await window.api.saveSubscriptions(allSubscriptions);
    closeQrModal();
    await loadSubscriptions();
    void showAlertFn(t.alertDialogTitle, t.qrSuccessImport, false, t);
    return;
  }

  if (/^https?:\/\//i.test(trimmed)) {
    if (trimmed.toLowerCase().startsWith('http://')) {
      if (getAllowInsecureHttpFn && !getAllowInsecureHttpFn()) {
        const confirmed = await showConfirmFn(t.httpSubWarningMessage);
        if (!confirmed) {
          return;
        }
        await setAllowInsecureHttpFn?.(true);
      }
    }
    closeQrModal();
    let name = trimmed;
    try {
      name = new URL(trimmed).hostname || trimmed;
    } catch (e) {
      console.debug('Could not parse subscription URL hostname:', e);
    }
    await addSubscriptionByUrl(name, trimmed);
    return;
  }

  void showAlertFn(
    t.errorDialogTitle,
    t.qrUnsupportedContent.replace('{content}', trimmed.slice(0, 120)),
    true,
    t,
  );
}

export function applySubscriptionsLanguage(t: Translations): void {
  setText('addSubBtn', t.addBtn);
  setText('updateSubBtn', t.updateCurrentBtn);
  setTitle('updateSubBtn', t.updateCurrentBtnTitle);
  setText('importClipboardBtn', t.importClipboardBtn);

  setText('subManagementTitle', t.subManagement);
  setFieldLabel('subName', t.subNamePlaceholder);
  setFieldLabel('subUrl', t.subUrlPlaceholder);

  setText('importQrBtn', t.importQrBtn);
  setText('qrModalTitle', t.qrModalTitle);
  setText('qrStartCameraBtnText', t.qrStartCameraBtn);
  setText('qrUploadFileBtnText', t.qrUploadFileBtn);
  setText('qrPlaceholderText', t.qrPlaceholderText);
  setText('qrModalClose', t.errorDialogClose);

  const currentLang = getLang();
  const subTabsContainer = optionalEl('subscription-tabs');
  renderSubTabs(
    subTabsContainer,
    translations,
    currentLang,
    () => {
      onUpdateCardsFn();
      renderSubStatus(optionalEl('subStatusLine'), translations, currentLang);
    },
    () => void loadSubscriptions(),
  );
  renderSubStatus(optionalEl('subStatusLine'), translations, currentLang);
  syncSubManagePanelBadge();
}

export function initSubscriptionsView(options: SubscriptionsViewOptions): void {
  getLang = options.getCurrentLanguage;
  onUpdateCardsFn = options.onUpdateCards;
  onSubscriptionsLoadedFn = options.onSubscriptionsLoaded;
  showAlertFn = options.showAlert;
  if (options.showConfirm) showConfirmFn = options.showConfirm;
  getAllowInsecureHttpFn = options.getAllowInsecureHttp;
  setAllowInsecureHttpFn = options.setAllowInsecureHttp;

  if (isInitialized) return;
  isInitialized = true;

  initSubManagePanel();

  const addSubBtn = optionalEl<HTMLButtonElement>('addSubBtn');
  if (addSubBtn) {
    addSubBtn.onclick = async () => {
      const nameInput = optionalEl<HTMLInputElement>('subName');
      const urlInput = optionalEl<HTMLInputElement>('subUrl');
      if (!nameInput || !urlInput) return;

      const name = nameInput.value.trim();
      const url = urlInput.value.trim();
      if (!name || !url) return;

      if (url.toLowerCase().startsWith('http://')) {
        if (getAllowInsecureHttpFn && !getAllowInsecureHttpFn()) {
          const t = translations[getLang()];
          const confirmed = await showConfirmFn(t.httpSubWarningMessage);
          if (!confirmed) {
            return;
          }
          await setAllowInsecureHttpFn?.(true);
        }
      }

      nameInput.value = '';
      urlInput.value = '';

      await addSubscriptionByUrl(name, url);
    };
  }

  const importClipboardBtn = optionalEl<HTMLButtonElement>('importClipboardBtn');
  if (importClipboardBtn) {
    importClipboardBtn.onclick = () => {
      window.api.importFromClipboard().catch((err) => {
        console.error('importFromClipboard failed:', err);
        const t = translations[getLang()];
        void showAlertFn(t.errorDialogTitle, errorText(err) || t.clipboardReadError, true, t);
      });
    };
  }

  const updateSubBtn = optionalEl<HTMLButtonElement>('updateSubBtn');
  if (updateSubBtn) {
    updateSubBtn.onclick = async () => {
      const targetIds =
        currentActiveSubId === 'all'
          ? allSubscriptions.filter((s) => isRemoteSubscriptionUrl(s.url)).map((s) => s.id)
          : (() => {
              const sub = allSubscriptions.find((s) => s.id === currentActiveSubId);
              return sub && isRemoteSubscriptionUrl(sub.url) ? [sub.id] : [];
            })();
      if (targetIds.length === 0) return;

      const t = translations[getLang()];
      const originalText = updateSubBtn.textContent || '';
      updateSubBtn.disabled = true;
      updateSubBtn.textContent = t.updateSubBtnBusy;

      try {
        const failures: string[] = [];
        for (const id of targetIds) {
          try {
            await window.api.updateSubscriptionNow(id);
          } catch (e) {
            const subName = allSubscriptions.find((s) => s.id === id)?.name || id;
            console.error('Failed to update subscription:', subName, e);
            failures.push(`${subName}: ${errorText(e)}`);
          }
        }
        await loadSubscriptions();
        for (const id of targetIds) {
          const updated = allSubscriptions.find((s) => s.id === id);
          if (updated?.lastError) {
            failures.push(`${updated.name}: ${updated.lastError}`);
          }
        }
        if (failures.length > 0) {
          void showAlertFn(t.errorDialogTitle, failures.join('\n\n'), true, t);
        }
      } finally {
        updateSubBtn.disabled = false;
        updateSubBtn.textContent = originalText;
      }
    };
  }

  // QR Modal setup
  const importQrBtn = optionalEl<HTMLButtonElement>('importQrBtn');
  const qrModalOverlay = optionalEl('qrModalOverlay');
  const qrModalClose = optionalEl<HTMLButtonElement>('qrModalClose');
  const qrStartCameraBtn = optionalEl<HTMLButtonElement>('qrStartCameraBtn');
  const qrUploadFileBtn = optionalEl<HTMLButtonElement>('qrUploadFileBtn');
  const qrFileInput = optionalEl<HTMLInputElement>('qrFileInput');
  const qrVideo = optionalEl<HTMLVideoElement>('qrVideo');
  const qrPlaceholder = optionalEl('qrScannerPlaceholder');
  const qrPlaceholderText = optionalEl('qrPlaceholderText');
  const qrReticle = optionalEl('qrScannerReticle');

  if (importQrBtn && qrModalOverlay) {
    importQrBtn.onclick = () => {
      const t = translations[getLang()];
      if (qrPlaceholderText) qrPlaceholderText.textContent = t.qrPlaceholderText;
      qrModalOverlay.style.display = 'flex';
      const focusTarget = qrStartCameraBtn || qrModalOverlay;
      qrModalRelease = trapFocus(qrModalOverlay, focusTarget, closeQrModal);
    };
  }

  if (qrModalClose) {
    qrModalClose.onclick = closeQrModal;
  }

  if (qrUploadFileBtn && qrFileInput) {
    qrUploadFileBtn.onclick = () => {
      stopQrCamera();
      qrFileInput.click();
    };

    qrFileInput.onchange = (e) => {
      const input = e.target as HTMLInputElement;
      const file = input.files?.[0];
      if (!file) return;

      const t = translations[getLang()];
      const reader = new FileReader();
      reader.onload = (event) => {
        const img = new Image();
        img.onload = async () => {
          const tempCanvas = document.createElement('canvas');
          const ctx = tempCanvas.getContext('2d');
          if (!ctx) return;
          tempCanvas.width = img.width;
          tempCanvas.height = img.height;
          ctx.drawImage(img, 0, 0);

          const imageData = ctx.getImageData(0, 0, tempCanvas.width, tempCanvas.height);
          const codeData = decodeQR(imageData.data, imageData.width, imageData.height);
          if (codeData) {
            await handleQrImport(codeData);
          } else {
            void showAlertFn(t.errorDialogTitle, t.qrNoCodeError, true, t);
          }
        };
        img.src = String(event.target?.result ?? '');
      };
      reader.readAsDataURL(file);
      input.value = '';
    };
  }

  if (qrStartCameraBtn && qrVideo && qrReticle && qrPlaceholder) {
    qrStartCameraBtn.onclick = async () => {
      stopQrCamera();
      const t = translations[getLang()];

      try {
        qrStream = await navigator.mediaDevices.getUserMedia({
          video: { facingMode: 'environment' },
        });
        qrVideo.srcObject = qrStream;
        qrVideo.setAttribute('playsinline', 'true');
        qrVideo.style.display = 'block';
        qrReticle.style.display = 'block';
        qrPlaceholder.style.display = 'none';
        await qrVideo.play();

        qrAnimationId = requestAnimationFrame(scanQrFrame);
      } catch (err) {
        console.error('Camera access failed:', err);
        void showAlertFn(t.errorDialogTitle, t.qrCameraError, true, t);
      }
    };
  }

  // Background auto-update events listener
  window.api.onSubscriptionsUpdated(() => {
    void loadSubscriptions();
  });

  // Clipboard import listener
  window.api.onSubscriptionResult(async (links) => {
    const t = translations[getLang()];
    if (!links || links.length === 0) {
      void showAlertFn(t.alertDialogTitle, t.clipboardNoLinks, false, t);
      return;
    }

    let clipSub = allSubscriptions.find((s) => s.url === 'clipboard');
    if (clipSub) {
      const existing = new Set(clipSub.links);
      links.forEach((l) => existing.add(l));
      clipSub.links = Array.from(existing);
    } else {
      const name = t.clipboardSubName;
      clipSub = {
        id: Date.now().toString(),
        name,
        url: 'clipboard',
        links,
      };
      allSubscriptions.push(clipSub);
    }

    await window.api.saveSubscriptions(allSubscriptions);
    await loadSubscriptions();
  });
}
