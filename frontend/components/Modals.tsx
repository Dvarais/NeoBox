import type { JSX } from 'preact';
import { useRef } from 'preact/hooks';
import { Icon } from './Icon';
import { tSignal } from '../modules/store';

export function Modals(): JSX.Element {
  const t = tSignal.value;
  const initialT = useRef(tSignal.peek()).current;

  return (
    <>
      <div id="modalOverlay" class="modal-overlay">
        <div class="modal-content" role="dialog" aria-modal="true" aria-labelledby="modalTitle">
          <h3 id="modalTitle">{t.defaultModalTitle}</h3>
          <input type="text" id="modalInput" placeholder="..." aria-labelledby="modalTitle" />
          <div class="modal-actions">
            <button id="modalCancel" class="btn-glass" type="button">
              {t.modalCancel}
            </button>
            <button id="modalConfirm" class="btn-glass" type="button">
              {t.modalConfirm}
            </button>
          </div>
        </div>
      </div>

      <div id="updateModalOverlay" class="modal-overlay">
        <div
          class="modal-content modal-content--rich update-modal-content"
          role="dialog"
          aria-modal="true"
          aria-labelledby="updateModalTitle"
        >
          <div class="update-header">
            <div class="update-icon-wrapper" aria-hidden="true">
              <Icon name="updateSpinner" size={28} strokeWidth={2.5} />
            </div>
            <div class="update-title-area">
              <h3 id="updateModalTitle">{t.updateModalTitle}</h3>
              <span id="updateModalVersion" class="update-badge" />
            </div>
          </div>

          <div class="update-body">
            <p class="update-changelog-title">{t.updateModalChangelogTitle}</p>
            <div id="updateModalChangelog" class="update-changelog" />
          </div>

          <div id="updateProgressSection" class="update-progress-section">
            <div class="progress-info">
              <span id="updateProgressStatus">{t.updateProgressStatusDownloading}</span>
              <span id="updateProgressPercent">0%</span>
            </div>
            <div
              class="progress-bar-container"
              role="progressbar"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={0}
              aria-labelledby="updateProgressStatus"
            >
              <div id="updateProgressBar" class="progress-bar" />
            </div>
          </div>

          <div id="updateModalActions" class="modal-actions">
            <button id="updateModalCancel" class="btn-glass" type="button">
              {t.updateModalCancel}
            </button>
            <button id="updateModalConfirm" class="btn-glass btn-primary-premium" type="button">
              {t.updateModalConfirm}
            </button>
          </div>
        </div>
      </div>

      <div id="alertOverlay" class="modal-overlay alert-modal-overlay">
        <div
          class="modal-content modal-content--rich alert-modal-content"
          role="alertdialog"
          aria-modal="true"
          aria-labelledby="alertTitleText"
          aria-describedby="alertMessageText"
        >
          <div class="alert-icon-container" aria-hidden="true">
            <Icon name="alertTriangle" strokeWidth={2.5} className="alert-svg" />
          </div>
          <h3 id="alertTitleText">{t.alertDialogTitle}</h3>
          <div id="alertMessageText" class="alert-message-content" />
          <div id="errorTerminalContainer">
            <pre id="errorTerminalText" />
          </div>
          <div class="modal-actions modal-actions--spaced">
            <button id="alertCopyBtn" class="btn-glass" type="button">
              <Icon name="copy" size={14} className="btn-inline-icon" />
              <span id="alertCopyBtnText">{t.errorDialogCopy}</span>
            </button>
            <button id="alertConfirmBtn" class="btn-glass" type="button">
              {t.errorDialogClose}
            </button>
          </div>
        </div>
      </div>

      <div class="custom-scroll-widget" id="serversScrollWidget">
        <button
          type="button"
          class="scroll-arrow scroll-arrow-up"
          id="scrollUpBtn"
          title={t.scrollUpTitle}
          aria-label={t.scrollUpTitle}
        >
          <Icon name="chevronUp" strokeWidth={2.5} />
        </button>
        <div class="scroll-track" id="scrollTrack" aria-hidden="true">
          <div class="scroll-thumb" id="scrollThumb" />
        </div>
        <button
          type="button"
          class="scroll-arrow scroll-arrow-down"
          id="scrollDownBtn"
          title={t.scrollDownTitle}
          aria-label={t.scrollDownTitle}
        >
          <Icon name="chevronDown" strokeWidth={2.5} />
        </button>
      </div>

      <div id="qrModalOverlay" class="modal-overlay">
        <div
          class="modal-content modal-content--qr"
          role="dialog"
          aria-modal="true"
          aria-labelledby="qrModalTitle"
        >
          <h3 id="qrModalTitle">{t.qrModalTitle}</h3>

          <div id="qrScannerContainer">
            <video id="qrVideo" />
            <canvas id="qrCanvas" />
            <div id="qrScannerPlaceholder">
              <p id="qrPlaceholderText">{t.qrPlaceholderText}</p>
            </div>
            <div id="qrScannerReticle" aria-hidden="true" />
          </div>

          <input type="file" id="qrFileInput" accept="image/*" />

          <div class="qr-actions-row">
            <button id="qrStartCameraBtn" class="btn-glass" type="button">
              <Icon name="camera" size={16} />
              <span id="qrStartCameraBtnText">{t.qrStartCameraBtn}</span>
            </button>
            <button id="qrUploadFileBtn" class="btn-glass" type="button">
              <Icon name="folder" size={16} />
              <span id="qrUploadFileBtnText">{t.qrUploadFileBtn}</span>
            </button>
          </div>

          <div class="modal-actions modal-actions--divided">
            <button id="qrModalClose" class="btn-glass" type="button">
              {t.errorDialogClose}
            </button>
          </div>
        </div>
      </div>

      <div id="dnsLeakModalOverlay" class="modal-overlay">
        <div
          class="modal-content modal-content--rich dns-leak-modal"
          role="dialog"
          aria-modal="true"
          aria-labelledby="dnsLeakModalTitle"
        >
          <div class="dns-leak-header">
            <div class="dns-leak-icon-wrap" id="dnsLeakIconWrap" aria-hidden="true">
              <Icon name="shield" size={28} strokeWidth={2.5} />
            </div>
            <div>
              <h3 id="dnsLeakModalTitle">{t.dnsLeakModalTitle}</h3>
              <p id="dnsLeakModalSubtitle">{t.dnsLeakModalSubtitle}</p>
            </div>
          </div>

          <div id="dnsLeakLoading" class="dns-leak-loading" role="status">
            <div class="dns-leak-spinner" aria-hidden="true" />
            <span id="dnsLeakLoadingText">{t.dnsLeakLoadingText}</span>
          </div>

          <div id="dnsLeakResult">
            <div id="dnsLeakStatusBanner" class="dns-leak-status-banner" role="status">
              <span id="dnsLeakStatusIcon" aria-hidden="true">
                <Icon name="checkCircle" size={18} />
              </span>
              <span id="dnsLeakStatusText">{initialT.dnsLeakSafe}</span>
            </div>
            <div class="dns-leak-info-grid">
              <div class="dns-leak-info-item">
                <span class="dns-leak-info-label" id="dnsLeakIpLabel">
                  {t.dnsLeakIpLabel}
                </span>
                <span class="dns-leak-info-value" id="dnsLeakIp">
                  —
                </span>
              </div>
              <div class="dns-leak-info-item">
                <span class="dns-leak-info-label" id="dnsLeakDnsLabel">
                  {t.dnsLeakDnsLabel}
                </span>
                <div id="dnsLeakDnsList" class="dns-leak-dns-list" />
              </div>
            </div>
          </div>

          <div class="modal-actions modal-actions--spaced modal-actions--divided">
            <button id="dnsLeakRetryBtn" class="btn-glass" type="button">
              <Icon name="rotateHalf" size={14} />
              <span id="dnsLeakRetryBtnText">{t.dnsLeakRetryBtn}</span>
            </button>
            <button id="dnsLeakCloseBtn" class="btn-glass" type="button">
              {t.modalConfirm}
            </button>
          </div>
        </div>
      </div>

      <div id="processPickerModalOverlay" class="modal-overlay">
        <div
          class="modal-content modal-content--rich process-picker-modal"
          role="dialog"
          aria-modal="true"
          aria-labelledby="processPickerTitle"
          aria-describedby="processPickerSubtitle"
        >
          <div class="process-picker-header">
            <div class="process-picker-icon-wrap" aria-hidden="true">
              <Icon name="monitor" size={24} />
            </div>
            <div>
              <h3 id="processPickerTitle">{t.processPickerTitle}</h3>
              <p id="processPickerSubtitle">{t.processPickerSubtitle}</p>
            </div>
          </div>

          <div class="process-picker-search-bar">
            <Icon name="search" size={16} className="process-search-icon" />
            <input
              type="text"
              id="processPickerSearch"
              class="process-search-input"
              placeholder={t.processPickerSearch}
              aria-label={t.processPickerSearch}
            />
          </div>

          <div id="processPickerLoading" class="process-picker-loading" role="status">
            <div class="dns-leak-spinner" aria-hidden="true" />
            <span id="processPickerLoadingText">{t.processPickerLoading}</span>
          </div>

          <div id="processPickerList" class="process-picker-list" role="group" aria-label={t.processPickerTitle} />

          <div id="processPickerEmpty" class="process-picker-empty">
            <span id="processPickerEmptyText">{t.processPickerEmpty}</span>
          </div>

          <div class="modal-actions modal-actions--spaced modal-actions--divided">
            <div class="process-picker-counter">
              <span id="processPickerSelectedCount">{initialT.processPickerSelected.replace('{n}', '0')}</span>
            </div>
            <div class="process-picker-btns">
              <button id="processPickerCancelBtn" class="btn-glass" type="button">
                {t.modalCancel}
              </button>
              <button id="processPickerApplyBtn" class="btn-glass btn-glass--primary" type="button">
                {t.processPickerApply}
              </button>
            </div>
          </div>
        </div>
      </div>

      <div id="lanSharingModalOverlay" class="modal-overlay">
        <div
          class="modal-content modal-content--rich lan-sharing-modal"
          role="dialog"
          aria-modal="true"
          aria-labelledby="lanSharingTitle"
          aria-describedby="lanSharingSubtitle"
        >
          <div class="lan-sharing-header">
            <div class="lan-sharing-icon-wrap" aria-hidden="true">
              <Icon name="wifi" size={24} />
            </div>
            <div>
              <h3 id="lanSharingTitle">{t.lanSharingTitle}</h3>
              <p id="lanSharingSubtitle">{t.lanSharingSubtitle}</p>
            </div>
          </div>

          <div class="lan-controls-grid">
            <div class="lan-field-group">
              <label id="lanSelectInterfaceLabel" htmlFor="lanInterfaceSelect" class="lan-field-label">
                {t.lanSelectInterface}
              </label>
              <select id="lanInterfaceSelect" class="custom-select-control" />
            </div>
            <div class="lan-field-group">
              <label id="lanProtocolLabel" htmlFor="lanProtocolSelect" class="lan-field-label">
                {t.lanProtocolLabel}
              </label>
              <select id="lanProtocolSelect" class="custom-select-control" defaultValue="socks5">
                <option value="socks5">
                  {t.lanProtocolSocks5}
                </option>
                <option value="http">{t.lanProtocolHttp}</option>
              </select>
            </div>
          </div>

          <div class="lan-qr-container">
            <div class="lan-qr-frame">
              <img id="lanQrImage" src="" alt={t.lanQrAlt} class="lan-qr-img" />
              <div id="lanQrLoading" class="lan-qr-loading">
                <div class="dns-leak-spinner" aria-hidden="true" />
              </div>
            </div>
          </div>

          <div class="lan-address-card">
            <div class="lan-address-info">
              <span class="lan-address-label" id="lanAddressLabel">
                {t.lanAddressLabel}
              </span>
              <span class="lan-address-value" id="lanAddressValue">
                192.168.1.100:20809
              </span>
            </div>
            <div class="lan-address-actions">
              <button id="lanCopyAddressBtn" class="btn-glass" type="button">
                <Icon name="copy" size={14} className="btn-inline-icon" />
                <span id="lanCopyAddressBtnText">{t.lanCopyAddress}</span>
              </button>
              <button id="lanCopyLinkBtn" class="btn-glass" type="button">
                <Icon name="link" size={14} className="btn-inline-icon" />
                <span id="lanCopyLinkBtnText">{t.lanCopyLink}</span>
              </button>
            </div>
          </div>

          <div class="lan-guide-box">
            <span class="lan-guide-title" id="lanManualGuideTitle">
              {t.lanManualGuideTitle}
            </span>
            <p class="lan-guide-text" id="lanManualGuideDesc">
              {t.lanManualGuideDesc}
            </p>
          </div>

          <div class="modal-actions modal-actions--divided">
            <button id="lanSharingCloseBtn" class="btn-glass" type="button">
              {t.errorDialogClose}
            </button>
          </div>
        </div>
      </div>

      <div id="globalToast" class="global-toast" role="status" aria-live="polite" />
    </>
  );
}
