// Test helpers: emulate media features through happy-dom's browser
// settings, and load the real stylesheets so computed styles can be checked.
import { act } from '@testing-library/preact';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { vi } from 'vitest';
import { NARROW_QUERY } from '../components/useNarrow';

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

/**
 * Makes `(max-width: 560px)` (the narrow-window query of the detail drawer) read `initial`, and returns a function
 * that changes it and tells every listener, as a window resize does. Other queries behave as before.
 */
export function stubNarrowWindow(initial: boolean): (narrow: boolean) => void {
  let narrow = initial;
  const listeners = new Set<EventListenerOrEventListenerObject>();
  const real = window.matchMedia.bind(window);
  vi.spyOn(window, 'matchMedia').mockImplementation((query: string) => {
    if (query !== NARROW_QUERY) return real(query);
    return {
      get matches() {
        return narrow;
      },
      media: query,
      onchange: null,
      addEventListener: (_type: string, fn: EventListenerOrEventListenerObject) => listeners.add(fn),
      removeEventListener: (_type: string, fn: EventListenerOrEventListenerObject) => listeners.delete(fn),
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => true,
    } as unknown as MediaQueryList;
  });
  return (next) => {
    narrow = next;
    act(() => {
      for (const fn of [...listeners]) (typeof fn === 'function' ? fn : fn.handleEvent.bind(fn))(new Event('change'));
    });
  };
}
