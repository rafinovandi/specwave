// Entry module, loaded as the first <script type="module"> in <head>. It
// applies the saved theme before the first render (the CSP forbids an inline
// script for this), then mounts the shell.
import { initTheme } from './theme';
import './tokens.css';
import './styles/fonts.css';
import './styles/global.css';
import './components/shell.css';
import './components/connection.css';
import './components/i18n.css';
import './components/crew.css';
import './components/approval.css';
import './components/replay.css';
import './components/steer.css';
import { render } from 'preact';
import { App } from './components/App';
import { initLang } from './i18n';
import { startDashboardLive, startDashboardReplay } from './state/live';

initTheme();
initLang(); // stored choice, then ui.language, then the browser; sets <html lang> and the title
// Before the first render, so the token leaves the address bar at once and the indicator starts in the right state.
// A link from `specwave replay` carries `#replay=<speed>`: the same store is driven by the recording instead of the live stream.
if (!startDashboardReplay()) startDashboardLive();
const root = document.getElementById('app');
if (root) render(<App />, root);
