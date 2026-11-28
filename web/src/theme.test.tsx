import { act, fireEvent, render, screen } from '@testing-library/preact';
import { describe, expect, it, vi } from 'vitest';
import { App } from './components/App';
import { ThemeToggle } from './components/ThemeToggle';
import { currentTheme, initTheme, readOverride, STORAGE_KEY, setTheme } from './theme';
import { emulateColorScheme, loadStyles, token } from './test/dom';

const LIGHT_BG = '#FAFAFA';
const DARK_BG = '#0F1115';
const toggle = () => screen.getByRole('button', { name: /^Theme: (Light|Dark)$/ });

// dashboard-shell › Theme selection, Theme state named in words (FR-81, FR-85), task 3.1.
describe('theme', () => {
  it('System dark mode: OS prefers dark, no override, dark tokens apply', () => {
    emulateColorScheme('dark');
    loadStyles();
    initTheme();
    render(<App />);
    expect(document.documentElement.hasAttribute('data-theme')).toBe(false);
    expect(token('bg')).toBe(DARK_BG);
    expect(toggle().textContent).toBe('Theme: Dark');
  });

  it('System light mode: OS prefers light, no override, light tokens apply', () => {
    loadStyles();
    initTheme();
    render(<App />);
    expect(token('bg')).toBe(LIGHT_BG);
    expect(toggle().textContent).toBe('Theme: Light');
  });

  it('Manual override persists: choose light while OS prefers dark, then reload', () => {
    emulateColorScheme('dark');
    loadStyles();
    initTheme();
    const first = render(<App />);
    fireEvent.click(toggle());
    expect(document.documentElement.getAttribute('data-theme')).toBe('light');
    expect(window.localStorage.getItem(STORAGE_KEY)).toBe('light');
    expect(token('bg')).toBe(LIGHT_BG);
    expect(toggle().textContent).toBe('Theme: Light');

    // Reload: a fresh document has no data-theme until the entry module runs.
    first.unmount();
    document.documentElement.removeAttribute('data-theme');
    expect(token('bg')).toBe(DARK_BG);
    initTheme();
    render(<App />);
    expect(document.documentElement.getAttribute('data-theme')).toBe('light');
    expect(token('bg')).toBe(LIGHT_BG);
    expect(toggle().textContent).toBe('Theme: Light');
  });

  it('dark override applies over a light OS, through the data-theme block', () => {
    loadStyles();
    render(<ThemeToggle />);
    fireEvent.click(toggle());
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark');
    expect(token('bg')).toBe(DARK_BG);
    expect(token('status-block')).toBe('#FDB022');
  });

  it('Toggle announces state: accessible name has the control name and the theme as a word', () => {
    render(<ThemeToggle />);
    const btn = toggle();
    expect(btn.tagName).toBe('BUTTON');
    expect(btn.getAttribute('type')).toBe('button');
    expect(btn.textContent).toBe('Theme: Light');
    // The icon is decorative; the word carries the state.
    expect(btn.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    fireEvent.click(btn);
    expect(toggle().textContent).toBe('Theme: Dark');
  });

  it('follows a system change while no override is saved', () => {
    // happy-dom does not fire "change" when its settings change, so use a
    // MediaQueryList whose listeners the test can call.
    let dark = false;
    const listeners = new Set<() => void>();
    vi.spyOn(window, 'matchMedia').mockImplementation(
      (query: string) =>
        ({
          media: query,
          get matches() {
            return dark;
          },
          addEventListener: (_: string, fn: () => void) => listeners.add(fn),
          removeEventListener: (_: string, fn: () => void) => listeners.delete(fn),
        }) as unknown as MediaQueryList,
    );
    const view = render(<ThemeToggle />);
    expect(toggle().textContent).toBe('Theme: Light');
    expect(listeners.size).toBe(1);
    act(() => {
      dark = true;
      for (const fn of listeners) fn();
    });
    expect(toggle().textContent).toBe('Theme: Dark');
    view.unmount();
    expect(listeners.size).toBe(0);
  });

  it('ignores an invalid stored value', () => {
    window.localStorage.setItem(STORAGE_KEY, 'purple');
    expect(readOverride()).toBeNull();
    initTheme();
    expect(document.documentElement.hasAttribute('data-theme')).toBe(false);
  });

  it('still applies the choice when storage throws', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('quota');
    });
    setTheme('dark');
    expect(currentTheme()).toBe('dark');
  });

  it('stores only the theme', () => {
    render(<App />);
    fireEvent.click(toggle());
    expect(Object.keys(window.localStorage)).toEqual([STORAGE_KEY]);
  });
});
