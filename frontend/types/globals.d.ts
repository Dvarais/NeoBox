import type { NeoBoxApi } from '../modules/api';
import type * as WailsRuntime from '../wailsjs/runtime/runtime';
import type * as AppServiceBindings from '../wailsjs/go/service/AppService';

declare global {
  interface Window {
    /** Мост к Go-бэкенду. Определяется в wails-bridge.ts до загрузки renderer. */
    api: NeoBoxApi;

    /**
     * Рантайм Wails, который тот сам внедряет в страницу. Partial: набор
     * функций зависит от версии рантайма, поэтому вызовы стоит защищать
     * проверкой, как это делает wails-bridge.
     */
    runtime?: Partial<typeof WailsRuntime>;

    /** Go bindings injected by Wails webview runtime (or dev fallback mock). */
    go?: {
      service?: {
        AppService?: Partial<typeof AppServiceBindings>;
      };
    };
  }
}

export {};
