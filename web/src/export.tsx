// Entry module of the export page (add-html-export, FR-70; web/export.html).
// The build inlines this bundle as the page's one script, allowed by its
// hash in the CSP meta tag (ADR-061). It renders the same App as the live
// dashboard, driven by the events in the page's data block through the
// replay driver, and makes no network request (NFR-10). Fonts are not
// bundled here: the page uses the system font stack.
import { initTheme } from './theme';
import './tokens.css';
import './styles/global.css';
import './components/shell.css';
import './components/connection.css';
import './components/i18n.css';
import './components/crew.css';
import './components/approval.css';
import './components/replay.css';
import './components/steer.css';
import './components/export.css';
import { render } from 'preact';
import { App } from './components/App';
import { ExportNotice } from './components/ExportNotice';
import { initLang } from './i18n';
import { startDashboardExport } from './state/exported';

initTheme();
initLang(); // an export has no ui.language setting: the stored choice, else the browser (ADR-054)
const data = startDashboardExport(document);
const root = document.getElementById('app');
if (root) {
  render(
    <>
      <ExportNotice content={data.content} />
      <App />
    </>,
    root,
  );
}
