import { render, screen } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { srcFile } from '../test/dom';
import { BADGE_STATUSES, REQUEST_KINDS, RequestBadge, StatusBadge, statusWord, type RequestKind } from './StatusBadge';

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

// approval-inbox › Status as word and icon (FR-85).
const WORDS: Record<RequestKind, string> = {
  pending: en['status.pending'],
  approved: en['status.approved'],
  denied: en['status.denied'],
  expired: en['status.requestExpired'],
  released: en['status.released'],
  resolved: en['status.resolved'],
  gone: en['status.gone'],
  closed: en['status.closed'],
};

describe('RequestBadge', () => {
  it('covers every request kind', () => {
    expect([...REQUEST_KINDS].sort()).toEqual(Object.keys(WORDS).sort());
  });

  it.each(Object.entries(WORDS) as [RequestKind, string][])('%s shows its word and a decorative icon', (kind, word) => {
    const { container } = render(<RequestBadge kind={kind} />);
    const badge = container.querySelector('.sw-status')!;
    expect(badge.textContent).toBe(word);
    expect(badge.getAttribute('data-status')).toBe(kind);
    expect(badge.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
  });

  it('gives every kind its own icon shape, so the status reads without colour', () => {
    const shapes = new Set<string>();
    for (const kind of REQUEST_KINDS) {
      const { container, unmount } = render(<RequestBadge kind={kind} />);
      shapes.add(container.querySelector('svg')!.innerHTML);
      unmount();
    }
    expect(shapes.size).toBe(REQUEST_KINDS.length);
  });

  it('says "Expired, sent to terminal" for an expired request, in both languages, apart from an expired note', () => {
    expect(render(<RequestBadge kind="expired" />).container.textContent).toBe('Expired, sent to terminal');
    expect(render(<StatusBadge status="expired" />).container.textContent).toBe(en['status.expired']);
    setLang('id');
    expect(render(<RequestBadge kind="expired" />).container.textContent).toContain(id['status.requestExpired']);
  });

  it('has a word for every request kind in both languages', () => {
    for (const kind of REQUEST_KINDS) {
      expect(en[`status.${kind === 'expired' ? 'requestExpired' : kind}`].length).toBeGreaterThan(0);
      expect(id[`status.${kind === 'expired' ? 'requestExpired' : kind}`].length).toBeGreaterThan(0);
    }
  });

  it('draws its colours from status tokens only', () => {
    const css = srcFile('components/i18n.css');
    for (const s of ['block', 'done', 'fail', 'wait']) {
      expect(css).toContain(`var(--status-${s})`);
      expect(css).toContain(`var(--status-${s}-bg)`);
    }
    expect(css).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgb\(|hsl\(/);
  });
});

// crew-card-liveliness › Running cards animate (FR-30, FR-85): the ring is opt-in and only for `running`.
describe('StatusBadge ring', () => {
  it('adds a decorative ring after the unchanged running icon only with spin', () => {
    const { container, rerender } = render(<StatusBadge status="running" spin />);
    const badge = screen.getByTestId('status-badge');
    const ring = badge.querySelector('.sw-status__ring')!;
    expect(ring.getAttribute('aria-hidden')).toBe('true');
    expect(ring.textContent).toBe('');
    expect(badge.firstElementChild!.tagName.toLowerCase()).toBe('svg');
    expect(ring.previousElementSibling!.tagName.toLowerCase()).toBe('svg');
    expect(badge.textContent).toBe('Running');
    const withRing = container.querySelector('svg')!.innerHTML;
    rerender(<StatusBadge status="running" />);
    expect(container.querySelector('.sw-status__ring')).toBeNull();
    expect(container.querySelector('svg')!.innerHTML).toBe(withRing);
  });

  it.each(BADGE_STATUSES.filter((s) => s !== 'running'))('draws no ring for %s even with spin', (status) => {
    const { container } = render(<StatusBadge status={status} spin />);
    expect(container.querySelector('.sw-status__ring')).toBeNull();
  });
});
