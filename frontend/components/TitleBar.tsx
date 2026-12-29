import type { JSX } from 'preact';
import { Icon } from './Icon';
import { tSignal, versionSignal } from '../modules/store';
import { animateAndAction } from '../modules/settings-controller';

export function TitleBar(): JSX.Element {
  const t = tSignal.value;
  const version = versionSignal.value;

  return (
    <div class="window-header">
      <h1 class="window-title">
        NeoBox <span id="appVersion">{version}</span>
      </h1>
      <div class="window-controls">
        <button
          id="minimizeBtn"
          class="control-btn"
          type="button"
          title={t.minimizeBtnTitle}
          aria-label={t.minimizeBtnTitle}
          onClick={() => void animateAndAction(() => window.api.minimize())}
        >
          <Icon name="minimize" />
        </button>
        <button
          id="closeBtn"
          class="control-btn close"
          type="button"
          title={t.closeBtnTitle}
          aria-label={t.closeBtnTitle}
          onClick={() => void animateAndAction(() => window.api.close())}
        >
          <Icon name="x" />
        </button>
      </div>
    </div>
  );
}
