// Test helpers: emulate media features through happy-dom's browser
// settings, and load the real stylesheets so computed styles can be checked.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/** Reads a file relative to web/src. (Vitest returns empty CSS for ?raw imports.) */
export function srcFile(rel: string): string {
  return readFileSync(join(import.meta.dirname, '..', rel), 'utf8');
}

const STYLES = ['tokens.css', 'styles/fonts.css', 'styles/global.css', 'components/shell.css', 'components/connection.css', 'components/i18n.css', 'components/crew.css', 'components/approval.css', 'components/board.css'];

type HappyWindow = Window & {
  happyDOM: { settings: { device: { prefersColorScheme: string; prefersReducedMotion: string } } };
};

const device = () => (window as unknown as HappyWindow).happyDOM.settings.device;

/** Emulates prefers-color-scheme for matchMedia and @media rules. */
export function emulateColorScheme(scheme: 'light' | 'dark'): void {
  device().prefersColorScheme = scheme;
}

/** Emulates prefers-reduced-motion for matchMedia and @media rules. */
export function emulateReducedMotion(value: 'reduce' | 'no-preference'): void {
  device().prefersReducedMotion = value;
}

export function resetMedia(): void {
  emulateColorScheme('light');
  emulateReducedMotion('no-preference');
}

/** Adds the app's stylesheets to the document, as main.tsx does in the bundle. */
export function loadStyles(): void {
  for (const name of STYLES) {
    const style = document.createElement('style');
    style.setAttribute('data-test-css', '');
    style.textContent = srcFile(name);
    document.head.appendChild(style);
  }
}

/** Reads a custom property from <html>'s computed style. */
export function token(name: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(`--${name}`).trim().toUpperCase();
}
