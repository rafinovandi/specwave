import { render, screen } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { BADGE_STATUSES, StatusBadge, statusWord } from './StatusBadge';

// crew-canvas › Status shown with word and icon (FR-34, FR-85), task 2.1.
describe('StatusBadge', () => {
  it.each(BADGE_STATUSES)('shows the word for %s next to a decorative icon', (status) => {
    render(<StatusBadge status={status} />);
    const badge = screen.getByTestId('status-badge');
    expect(badge.textContent).toBe(en[`status.${status}`]);
    expect(badge.getAttribute('data-status')).toBe(status);
    const icon = badge.querySelector('svg.sw-icon');
    expect(icon?.getAttribute('aria-hidden')).toBe('true');
    expect(icon?.querySelector('path, circle')).not.toBeNull();
  });

  it('draws a different icon for every status, so colour is never the only cue', () => {
    const shapes = new Set<string>();
    for (const status of BADGE_STATUSES) {
      const { container, unmount } = render(<StatusBadge status={status} />);
      shapes.add(container.querySelector('svg')!.innerHTML);
      unmount();
    }
    expect(shapes.size).toBe(BADGE_STATUSES.length);
  });

  it('shows Blocked with the blocked icon', () => {
    render(<StatusBadge status="blocked" />);
    expect(screen.getByText('Blocked')).toBeTruthy();
    expect(screen.getByTestId('status-badge').querySelector('svg path')?.getAttribute('d')).toBe('M9.5 9.5v5M14.5 9.5v5');
  });

  it('adds a count for a run group summary, never for one', () => {
    const { rerender } = render(<StatusBadge status="running" count={2} />);
    expect(screen.getByTestId('status-badge').textContent).toBe('Running x2');
    rerender(<StatusBadge status="running" count={1} />);
    expect(screen.getByTestId('status-badge').textContent).toBe('Running');
  });

  it('has a word for every status in both languages', () => {
    for (const status of BADGE_STATUSES) {
      expect(en[`status.${status}`].length).toBeGreaterThan(0);
      expect(id[`status.${status}`].length).toBeGreaterThan(0);
    }
    setLang('id');
    expect(statusWord('blocked')).toBe(id['status.blocked']);
  });
});
