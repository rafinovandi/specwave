import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { setLang } from '../i18n';
import { agent, group, stateOf } from '../test/crew';
import { buildCrew } from './crew-model';
import { RunCard } from './RunCard';

// crew-card-liveliness › Grouped runs show a run count, Run text rendered as text (FR-32, ADR-077, SEC-09).
function runs(over: (i: number) => Parameters<typeof agent>[1] = () => ({})) {
  return stateOf({
    agents: [
      agent('main'),
      ...[1, 2, 3].map((n) => agent(`b${n}`, { type: 'backend-engineer', group: 'b1', started_at: `2026-11-30T10:00:0${n}.000Z`, ...over(n) })),
    ],
    groups: [group('b1', ['b1', 'b2', 'b3'], { type: 'backend-engineer', latest: 'b3' })],
  });
}

function run(state: ReturnType<typeof stateOf>, key: string, props: Partial<Parameters<typeof RunCard>[0]> = {}) {
  const c = buildCrew(state).cards.get(key)!;
  return render(
    <RunCard card={c} parentName="backend-engineer" selected={false} tabbable={false} onOpen={() => {}} onFocusCard={() => {}} setEl={() => {}} {...props} />,
  );
}

afterEach(() => {
  cleanup();
  setLang('en');
});

describe('RunCard', () => {
  it('reads "Run 2 · backend-engineer" and is a treeitem one level below the head', () => {
    run(runs(), 'run:b2');
    const el = screen.getByTestId('run-card');
    expect(el.getAttribute('role')).toBe('treeitem');
    expect(screen.getByTestId('run-name').textContent).toBe('Run 2 · backend-engineer');
    expect(el.getAttribute('aria-level')).toBe('3');
    expect(el.getAttribute('aria-posinset')).toBe('2');
    expect(el.getAttribute('aria-setsize')).toBe('3');
    expect(el.getAttribute('data-run-agent')).toBe('b2');
    expect(el.hasAttribute('data-agent-id')).toBe(false);
    expect(el.getAttribute('data-testid')).toBe('run-card');
  });

  it('shows its status as a word and an icon, with the ring only while running', () => {
    run(runs((n) => ({ status: n === 3 ? 'running' : 'done' })), 'run:b3');
    const badge = screen.getByTestId('status-badge');
    expect(badge.textContent).toBe('Running');
    expect(badge.querySelector('svg path')!.getAttribute('d')).toBe('M8 5.5v13l10-6.5z');
    expect(badge.querySelector('.sw-status__ring')).not.toBeNull();
    expect(screen.getByTestId('run-card').getAttribute('data-status')).toBe('running');
    cleanup();
    run(runs((n) => ({ status: n === 3 ? 'running' : 'done' })), 'run:b1');
    expect(screen.getByTestId('status-badge').textContent).toBe('Done');
    expect(document.querySelector('.sw-status__ring')).toBeNull();
    expect(screen.getByTestId('run-card').getAttribute('data-status')).toBe('done');
  });

  it('a paused run reads Paused and has no ring', () => {
    run(runs((n) => (n === 3 ? { status: 'running', paused: true } : {})), 'run:b3');
    expect(screen.getByTestId('status-badge').textContent).toBe('Paused');
    expect(document.querySelector('.sw-status__ring')).toBeNull();
  });

  it('shows its activity, or a word for none, as text', () => {
    run(runs((n) => (n === 3 ? { activity: 'go test ./...' } : {})), 'run:b3');
    expect(screen.getByTestId('run-activity').textContent).toBe('go test ./...');
    cleanup();
    run(runs(), 'run:b1');
    expect(screen.getByTestId('run-activity').textContent).toBe('No activity yet');
  });

  it('Run text rendered as text: markup shows literally and creates no element', () => {
    const { container } = run(runs((n) => (n === 2 ? { activity: '<b>x</b>', type: '<i>t</i>' } : {})), 'run:b2');
    expect(container.querySelector('b, img')).toBeNull();
    expect(screen.getByTestId('run-name').children).toHaveLength(0);
    expect(screen.getByTestId('run-activity').children).toHaveLength(0);
    expect(screen.getByTestId('run-name').textContent).toBe('Run 2 \u00B7 <i>t</i>');
    expect(screen.getByTestId('run-activity').textContent).toBe('<b>x</b>');
  });

  it('shows the files it wrote, and the meter, but no footer and no change tasks', () => {
    run(runs((n) => (n === 1 ? { files: ['a', 'b'], peak_context: 40_000, context_window: 200_000 } : {})), 'run:b1');
    expect(screen.getByTestId('run-files').textContent).toBe('2 files');
    expect(document.querySelector('.sw-meter')).not.toBeNull();
    expect(screen.queryByTestId('agent-last-message')).toBeNull();
    expect(screen.queryByTestId('agent-change-tasks')).toBeNull();
    cleanup();
    run(runs(), 'run:b1');
    expect(screen.queryByTestId('run-files')).toBeNull();
  });

  it('opens its detail on click and takes the roving tab stop when tabbable', () => {
    const onOpen = vi.fn();
    run(runs(), 'run:b2', { onOpen, tabbable: true, selected: true });
    const el = screen.getByTestId('run-card');
    fireEvent(el, new MouseEvent('click', { detail: 1, bubbles: true }));
    expect(onOpen).toHaveBeenCalledWith('run:b2', 1);
    fireEvent.click(el);
    expect(onOpen).toHaveBeenLastCalledWith('run:b2', 0);
    expect(el.getAttribute('tabindex')).toBe('0');
    expect(el.getAttribute('aria-selected')).toBe('true');
  });

  it('describes its level and parent', () => {
    run(runs(), 'run:b2');
    expect(document.getElementById(screen.getByTestId('run-card').getAttribute('aria-describedby')!)!.textContent).toBe('Level 3, run of backend-engineer');
  });

  it('is worded in Bahasa Indonesia', () => {
    setLang('id');
    run(runs(), 'run:b2');
    expect(screen.getByTestId('run-name').textContent).toBe('Proses 2 · backend-engineer');
  });
});
