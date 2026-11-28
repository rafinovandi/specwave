// Theme selection (FR-81). The system colour scheme applies by default; a
// manual override is stored in localStorage and set as data-theme on <html>,
// which tokens.css reads. The override is the only thing the shell stores.
import { NAME } from './brand';

export type Theme = 'light' | 'dark';

export const STORAGE_KEY = `${NAME}.theme`;
const DARK_QUERY = '(prefers-color-scheme: dark)';

function storage(): Storage | null {
  try {
    return window.localStorage;
  } catch {
    return null; // storage disabled: the override lasts for this page only
  }
}

const isTheme = (v: unknown): v is Theme => v === 'light' || v === 'dark';

/** The saved override, or null when the system setting applies. */
export function readOverride(): Theme | null {
  try {
    const v = storage()?.getItem(STORAGE_KEY);
    return isTheme(v) ? v : null;
  } catch {
    return null;
  }
}

/** The colour scheme the operating system prefers. */
export function systemTheme(): Theme {
  return typeof window.matchMedia === 'function' && window.matchMedia(DARK_QUERY).matches ? 'dark' : 'light';
}

/** The theme on screen: the override when present, else the system's. */
export function currentTheme(root: HTMLElement = document.documentElement): Theme {
  const attr = root.getAttribute('data-theme');
  return isTheme(attr) ? attr : systemTheme();
}

/** Sets or clears data-theme on <html>. */
export function applyTheme(override: Theme | null, root: HTMLElement = document.documentElement): void {
  if (override) root.setAttribute('data-theme', override);
  else root.removeAttribute('data-theme');
}

/** Applies the saved override. Runs before the first render. */
export function initTheme(): void {
  applyTheme(readOverride());
}

/** Saves and applies a manual choice. */
export function setTheme(theme: Theme): void {
  try {
    storage()?.setItem(STORAGE_KEY, theme);
  } catch {
    // quota or privacy mode: still apply for this page
  }
  applyTheme(theme);
}

/** Calls fn when the system colour scheme changes; returns an unsubscribe. */
export function onSystemThemeChange(fn: () => void): () => void {
  if (typeof window.matchMedia !== 'function') return () => {};
  const mq = window.matchMedia(DARK_QUERY);
  mq.addEventListener('change', fn);
  return () => mq.removeEventListener('change', fn);
}
