import { render, screen, within } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { initLang, STORAGE_KEY, t } from '../i18n';
import { App } from './App';
import { StatusBadge, STATUSES } from './StatusBadge';

const group = () => screen.getByRole('group', { name: t('lang.label') });
const option = (code: 'EN' | 'ID') => within(group()).getByRole('button', { name: new RegExp(`^${code}:`) });

// dashboard-i18n › Runtime switching › Switch during a live session (task 4.1).
describe('language switcher', () => {
  it('lives in the header, with a labelled group of two pressed-state buttons', () => {
    render(<App />);
    expect(within(screen.getByRole('banner')).getByRole('group', { name: en['lang.label'] })).toBeTruthy();
    expect(option('EN').getAttribute('aria-pressed')).toBe('true');
    expect(option('ID').getAttribute('aria-pressed')).toBe('false');
    // The accessible name starts with the visible text (WCAG 2.5.3), and each option is in its own language.
    expect(option('ID').getAttribute('aria-label')).toBe('ID: Bahasa Indonesia');
    expect(option('ID').getAttribute('lang')).toBe('id');
  });

  it('switches with the keyboard alone, keeps focus, announces, and shows the active one with an icon', async () => {
    const user = userEvent.setup();
    render(<App />);
    await user.tab(); // the connection indicator (add-ui-live-state) comes first
    await user.tab(); // EN
    await user.tab(); // ID
    expect(document.activeElement).toBe(option('ID'));
    await user.keyboard('{Enter}');

    // Everything visible changed language, focus did not move, the page is marked up as Indonesian.
    expect(document.activeElement).toBe(option('ID'));
    expect(option('ID').getAttribute('aria-pressed')).toBe('true');
    expect(option('ID').querySelector('svg')).toBeTruthy();
    expect(option('EN').querySelector('svg')).toBeNull();
    expect(screen.getByRole('heading', { level: 2, name: id['inbox.title'] })).toBeTruthy();
    expect(screen.getByText(id['inbox.empty'])).toBeTruthy();
    expect(screen.getByRole('button', { name: `${id['theme.label']}: ${id['theme.light']}` })).toBeTruthy();
    expect(screen.getByRole('button', { name: `${id['empty.more']}: ${id['inbox.title']}` })).toBeTruthy();
    expect(screen.getByRole('group', { name: id['lang.label'] })).toBeTruthy();
    expect(document.documentElement.getAttribute('lang')).toBe('id');
    const live = within(group()).getByRole('status');
    expect(live.getAttribute('aria-live')).toBe('polite');
    expect(live.textContent).toBe('Bahasa diubah ke Bahasa Indonesia');

    // And back, with Space.
    await user.tab({ shift: true });
    await user.keyboard(' ');
    expect(document.activeElement).toBe(option('EN'));
    expect(screen.getByRole('heading', { level: 2, name: en['inbox.title'] })).toBeTruthy();
    expect(within(group()).getByRole('status').textContent).toBe('Language changed to English');
  });

  it('keeps the page state: same elements, open hints stay open, nothing remounts', async () => {
    const user = userEvent.setup();
    const { container } = render(<App />);
    const crew = container.querySelector('[data-region="crew"]');
    await user.click(screen.getByRole('button', { name: `${en['empty.more']}: ${en['crew.title']}` }));
    expect(screen.getByText(en['crew.hint']).hasAttribute('hidden')).toBe(false);

    await user.click(option('ID'));
    expect(container.querySelector('[data-region="crew"]')).toBe(crew);
    expect(screen.getByText(id['crew.hint']).hasAttribute('hidden')).toBe(false);
    expect(crew?.querySelector('[aria-expanded="true"]')).toBeTruthy();
  });

  it('remembers the choice in this browser and applies it on the next load', async () => {
    const user = userEvent.setup();
    const first = render(<App />);
    await user.click(option('ID'));
    expect(window.localStorage.getItem(STORAGE_KEY)).toBe('id');
    first.unmount();
    initLang('en'); // reload: the server says en, the stored choice wins
    render(<App />);
    expect(screen.getByRole('heading', { level: 2, name: id['inbox.title'] })).toBeTruthy();
    expect(option('ID').getAttribute('aria-pressed')).toBe('true');
  });

  it('opens in Indonesian when the browser prefers it and ui.language is auto (an export, too)', () => {
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['id-ID']);
    initLang('auto');
    render(<App />);
    expect(screen.getByRole('heading', { level: 2, name: id['stream.title'] })).toBeTruthy();
  });
});

// dashboard-i18n › Translated statuses keep word and icon (task 4.2).
describe('status badge', () => {
  it.each(STATUSES.flatMap((s) => [['en', s] as const, ['id', s] as const]))('%s: %s shows its translated word beside an icon', (l, status) => {
    initLang(l);
    const { container } = render(<StatusBadge status={status} />);
    const word = (l === 'en' ? en : id)[`status.${status}`];
    expect(container.querySelector('.sw-status__word')?.textContent).toBe(word);
    expect(container.querySelector('svg[aria-hidden="true"]')).toBeTruthy();
    expect(container.textContent).toBe(word); // the word is the only text; colour is not the signal
    expect(container.querySelector('[data-status]')?.getAttribute('data-status')).toBe(status);
  });

  it('shows Terblokir with the blocked icon for a blocked agent in Bahasa Indonesia', () => {
    initLang('id');
    const { container } = render(<StatusBadge status="blocked" />);
    expect(screen.getByText('Terblokir')).toBeTruthy();
    expect(container.querySelector('svg path:last-child')?.getAttribute('d')).toBe('M9.5 9.5v5M14.5 9.5v5'); // the blocked icon, unchanged
  });

  it('gives every status a different icon, in both languages', () => {
    const shapes = new Set<string>();
    for (const l of ['en', 'id'] as const) {
      initLang(l);
      for (const s of STATUSES) {
        const { container, unmount } = render(<StatusBadge status={s} />);
        shapes.add(`${s}|${container.querySelector('svg')!.innerHTML}`);
        unmount();
      }
    }
    expect(shapes.size).toBe(STATUSES.length); // same icon per status in both languages
    expect(new Set([...shapes].map((x) => x.split('|')[1])).size).toBe(STATUSES.length);
  });
});

// dashboard-i18n › Agent text is never translated (task 4.3). The brief views
// arrive with the message stream and crew changes; this stand-in renders agent
// text the way they must: a label from t(), the text as a child text node.
function Brief({ from, text }: { from: string; text: string }) {
  return (
    <article>
      <h3>{t('stream.title')}</h3>
      <p data-agent-text>{text}</p>
      <small>{from}</small>
    </article>
  );
}

describe('agent text', () => {
  it.each(['Write the failing test first.', '<b>bold</b> <img src=x onerror=alert(1)>'])('is shown as recorded under Bahasa Indonesia: %s', (brief) => {
    initLang('id');
    const { container } = render(<Brief from="main" text={brief} />);
    expect(screen.getByRole('heading', { level: 3 }).textContent).toBe(id['stream.title']);
    const p = container.querySelector('[data-agent-text]')!;
    expect(p.textContent).toBe(brief);
    expect(p.children).toHaveLength(0);
    expect(container.querySelector('b, img')).toBeNull();
  });

  // dashboard-i18n › Markup in agent text: "while the UI is in either locale" (SEC-09, FR-82).
  it.each(['en', 'id'] as const)('shows <b>bold</b> literally with the UI in %s', (l) => {
    initLang(l);
    const brief = '<b>bold</b>';
    const { container } = render(<Brief from="main" text={brief} />);
    expect(screen.getByRole('heading', { level: 3 }).textContent).toBe((l === 'en' ? en : id)['stream.title']);
    const p = container.querySelector('[data-agent-text]')!;
    expect(p.textContent).toBe(brief);
    expect(p.children).toHaveLength(0);
    expect(container.querySelector('b')).toBeNull();
  });
});
