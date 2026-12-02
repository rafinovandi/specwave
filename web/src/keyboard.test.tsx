import { render, screen } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import en from './i18n/en.json';
import { App } from './components/App';
import { srcFile } from './test/dom';

const globalCss = srcFile('styles/global.css');

// dashboard-shell › Accessible baseline › Keyboard-only operation (FR-84), task 3.4.
const ORDER = ['inbox', 'switcher', 'board', 'pipeline', 'crew', 'detail', 'stream'] as const;
const title = (id: (typeof ORDER)[number]) => en[`${id}.title`];

describe('keyboard', () => {
  it('Tab from the top reaches the connection indicator, the language switcher, and the theme toggle, the view toggle, then every empty-state control in reading order', async () => {
    const user = userEvent.setup();
    render(<App />);
    const seen: string[] = [];
    for (let i = 0; i < ORDER.length + 5; i++) {
      await user.tab();
      const el = document.activeElement as HTMLElement;
      seen.push(el.getAttribute('aria-label') ?? el.textContent ?? '');
    }
    expect(seen).toEqual([
      `${en['conn.label']}: ${en['conn.reconnecting']}`,
      `${en['lang.code.en']}: ${en['lang.name.en']}`,
      `${en['lang.code.id']}: ${en['lang.name.id']}`,
      `${en['theme.label']}: ${en['theme.light']}`,
      `${en['view.label']}: ${en['view.crew']}`, ...ORDER.map((id) => `${en['empty.more']}: ${title(id)}`)]);
    await user.tab();
    expect(document.activeElement).toBe(document.body); // nothing else is focusable
  });

  it('Enter and Space toggle the theme', async () => {
    const user = userEvent.setup();
    render(<App />);
    await user.tab(); // the connection indicator
    await user.tab();
    await user.tab();
    await user.tab(); // the two language buttons come first
    await user.keyboard('{Enter}');
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark');
    expect(document.activeElement?.textContent).toBe('Theme: Dark');
    await user.keyboard(' ');
    expect(document.documentElement.getAttribute('data-theme')).toBe('light');
  });

  it('Enter opens and closes an empty-state hint', async () => {
    const user = userEvent.setup();
    render(<App />);
    const more = screen.getByRole('button', { name: `${en['empty.more']}: ${title('crew')}` });
    const hint = document.getElementById(more.getAttribute('aria-controls')!)!;
    expect(hint.hidden).toBe(true);
    more.focus();
    await user.keyboard('{Enter}');
    expect(more.getAttribute('aria-expanded')).toBe('true');
    expect(hint.hidden).toBe(false);
    expect(hint.textContent).toBe(en['crew.hint']);
    await user.keyboard(' ');
    expect(hint.hidden).toBe(true);
  });

  it('every interactive element is a native button with a visible focus rule', () => {
    const { container } = render(<App />);
    const focusable = container.querySelectorAll('a, button, input, select, textarea, [tabindex]');
    // The one exception is the connection indicator: a status region made focusable so its word is
    // reachable by keyboard (dashboard-live-state › Indicator reachable by keyboard).
    for (const el of focusable) {
      if (el.getAttribute('data-testid') === 'connection-indicator') expect(el.getAttribute('role')).toBe('status');
      else expect(el.tagName).toBe('BUTTON');
    }
    // One global :focus-visible outline in the focus token, not removed anywhere.
    expect(globalCss).toMatch(/:focus-visible\s*\{\s*outline:\s*2px solid var\(--focus\);/);
    expect(globalCss).not.toMatch(/outline:\s*(none|0)\b/);
  });
});
