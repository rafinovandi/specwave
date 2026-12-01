import { act, render, screen } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { connection } from '../state/live';
import type { Connection } from '../state/types';
import { srcFile } from '../test/dom';
import { ConnectionIndicator } from './ConnectionIndicator';

// dashboard-live-state › Live connection indicator (tasks 4.1, 4.2; FR-83, FR-85, NFR-09).
afterEach(() => connection.set({ state: 'loading', reason: '' }));

const set = (c: Connection) => act(() => connection.set(c));
const indicator = () => screen.getByTestId('connection-indicator');

const WORDS = [
  { c: { state: 'connected', reason: '' }, word: en['conn.connected'], shown: 'connected' },
  { c: { state: 'reconnecting', reason: '' }, word: en['conn.reconnecting'], shown: 'reconnecting' },
  { c: { state: 'loading', reason: '' }, word: en['conn.reconnecting'], shown: 'reconnecting' },
  { c: { state: 'resyncing', reason: '' }, word: en['conn.reconnecting'], shown: 'reconnecting' },
  { c: { state: 'offline', reason: 'failures' }, word: en['conn.offline'], shown: 'offline' },
] as const;

describe('ConnectionIndicator', () => {
  it.each(WORDS)('shows $c.state as the word "$word" with an icon', ({ c, word, shown }) => {
    render(<ConnectionIndicator />);
    set(c);
    const el = indicator();
    expect(el.getAttribute('data-state')).toBe(shown);
    expect(screen.getByTestId('connection-word').textContent).toBe(word);
    // The icon is decorative: the word carries the meaning (FR-85).
    const icon = el.querySelector('svg.sw-icon');
    expect(icon?.getAttribute('aria-hidden')).toBe('true');
  });

  it('uses a different icon shape for each state, so colour is never the only cue', () => {
    render(<ConnectionIndicator />);
    const shapes = new Set<string>();
    for (const c of [{ state: 'connected' }, { state: 'reconnecting' }, { state: 'offline' }] as const) {
      set({ ...c, reason: '' });
      shapes.add(indicator().querySelector('svg')!.innerHTML);
    }
    expect(shapes.size).toBe(3);
  });

  it('carries the state word in its accessible name, and is a polite live status', () => {
    render(<ConnectionIndicator />);
    set({ state: 'reconnecting', reason: '' });
    const el = screen.getByRole('status', { name: `${en['conn.label']}: ${en['conn.reconnecting']}` });
    expect(el).toBe(indicator());
    expect(el.getAttribute('aria-live')).toBe('polite');
    expect(el.getAttribute('aria-atomic')).toBe('true');
    set({ state: 'connected', reason: '' });
    expect(screen.getByRole('status', { name: `${en['conn.label']}: ${en['conn.connected']}` })).toBe(el);
    // Its text, which a live region announces, says what changed.
    expect(el.textContent).toContain(en['conn.connected']);
    expect(el.textContent).toContain(en['conn.label']);
  });

  it('is reached by Tab without hover, and shows the focus ring from the global rule', async () => {
    const user = userEvent.setup();
    render(<ConnectionIndicator />);
    await user.tab();
    expect(document.activeElement).toBe(indicator());
    expect(srcFile('styles/global.css')).toMatch(/:focus-visible\s*\{\s*outline:\s*2px solid var\(--focus\);/);
  });

  it('says what to do when offline, by reason, and only then', () => {
    render(<ConnectionIndicator />);
    set({ state: 'connected', reason: '' });
    expect(indicator().querySelector('.sw-conn__hint')).toBeNull();
    const reasons = [
      ['no-token', en['conn.hint.no-token']],
      ['unauthorized', en['conn.hint.unauthorized']],
      ['forbidden', en['conn.hint.forbidden']],
      ['failures', en['conn.hint.failures']],
    ] as const;
    for (const [reason, text] of reasons) {
      set({ state: 'offline', reason });
      expect(indicator().querySelector('.sw-conn__hint')?.textContent).toBe(text);
    }
    set({ state: 'reconnecting', reason: '' });
    expect(indicator().querySelector('.sw-conn__hint')).toBeNull();
  });

  it('takes every string from the message tables', () => {
    render(<ConnectionIndicator />);
    set({ state: 'offline', reason: 'no-token' });
    setLang('id');
    // Language switching arrives with add-ui-i18n; a re-render picks it up.
    set({ state: 'connected', reason: '' });
    set({ state: 'offline', reason: 'no-token' });
    expect(screen.getByTestId('connection-word').textContent).toBe(id['conn.offline']);
    expect(indicator().querySelector('.sw-conn__hint')?.textContent).toBe(id['conn.hint.no-token']);
    const source = srcFile('components/ConnectionIndicator.tsx');
    // No literal user-visible text in the JSX: every child is an expression.
    expect(source).not.toMatch(/>\s*[A-Za-z][^<>{}]*</);
  });

  it('draws only from design tokens', () => {
    const css = srcFile('components/connection.css');
    expect(css).toMatch(/var\(--status-done\)/);
    expect(css).toMatch(/var\(--status-block\)/);
    expect(css).toMatch(/var\(--status-fail\)/);
    expect(css).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgb\(|hsl\(/);
  });
});
