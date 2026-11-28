import { render, screen, within } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import en from '../i18n/en.json';
import { srcFile } from '../test/dom';
import { App } from './App';

// dashboard-shell › Layout regions › Empty session (FR-80), task 2.4.
const REGIONS = [
  { id: 'inbox', role: 'region', title: en['inbox.title'], empty: en['inbox.empty'] },
  { id: 'switcher', role: 'navigation', title: en['switcher.title'], empty: en['switcher.empty'] },
  { id: 'board', role: 'region', title: en['board.title'], empty: en['board.empty'] },
  { id: 'pipeline', role: 'region', title: en['pipeline.title'], empty: en['pipeline.empty'] },
  { id: 'crew', role: 'region', title: en['crew.title'], empty: en['crew.empty'] },
  { id: 'detail', role: 'complementary', title: en['detail.title'], empty: en['detail.empty'] },
  { id: 'stream', role: 'region', title: en['stream.title'], empty: en['stream.empty'] },
] as const;

describe('layout', () => {
  it('renders every FR-80 region as a named landmark with a labelled empty state', () => {
    render(<App />);
    for (const r of REGIONS) {
      const region = screen.getByRole(r.role, { name: r.title });
      expect(region.getAttribute('data-region')).toBe(r.id);
      expect(within(region).getByRole('heading', { level: 2, name: r.title })).toBeTruthy();
      expect(within(region).getByText(r.empty)).toBeTruthy();
      // The empty state's control is named, unique, and says what it explains.
      const more = within(region).getByRole('button', { name: `${en['empty.more']}: ${r.title}` });
      expect(more.getAttribute('aria-expanded')).toBe('false');
    }
  });

  it('places the agent detail panel inside the crew area, beside the canvas', () => {
    const { container } = render(<App />);
    const crew = container.querySelector('.sw-crew');
    expect(crew?.querySelector('[data-region="crew"]')).toBeTruthy();
    expect(crew?.querySelector('[data-region="detail"]')).toBeTruthy();
  });

  it('keeps source order equal to reading order', () => {
    const { container } = render(<App />);
    const order = [...container.querySelectorAll('[data-region]')].map((el) => el.getAttribute('data-region'));
    expect(order).toEqual(REGIONS.map((r) => r.id));
  });

  it('has one banner, one main, and one h1 naming the product', () => {
    render(<App />);
    expect(screen.getAllByRole('banner')).toHaveLength(1);
    expect(screen.getAllByRole('main')).toHaveLength(1);
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(en['app.title']);
  });

  it('uses the logo mark files from assets/logo, decorative beside the name', () => {
    const { container } = render(<App />);
    const imgs = [...container.querySelectorAll('img.sw-brand__mark')];
    expect(imgs.map((i) => i.getAttribute('src')?.split('/').pop())).toEqual([
      'specwave-mark.svg',
      'specwave-mark-dark.svg',
    ]);
    for (const img of imgs) expect(img.getAttribute('alt')).toBe('');
  });

  it('links the favicon file from assets/logo, unchanged', () => {
    const html = srcFile('../index.html');
    expect(html).toContain('href="../assets/logo/specwave-favicon.svg"');
  });

  it('renders hints as text, not markup', async () => {
    render(<App />);
    const hint = document.getElementById('inbox-hint');
    expect(hint?.children).toHaveLength(0);
    expect(hint?.textContent).toBe(en['inbox.hint']);
  });
});
