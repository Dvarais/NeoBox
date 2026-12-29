import { h, render } from 'preact';
import { el } from './modules/dom';
import { DEFAULT_THEME, applyTheme } from './modules/theme';
import { readMirroredTheme } from './views/settings.view';
import { App } from './components/App';

// Apply the cached theme synchronously before mounting the first frame to avoid a flash of defaults.
applyTheme(readMirroredTheme() ?? DEFAULT_THEME);

render(h(App, null), el('app'));
