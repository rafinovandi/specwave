import { act, render, screen, waitFor, within } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { setLang } from '../i18n';
import { hydrate } from '../state/store';
import { agent, change, group, sixWay, stateOf } from '../test/crew';
import { emulateReducedMotion, loadStyles } from '../test/dom';
import { createHandoffQueue } from '../state/handoffQueue';
import { CrewCanvasView, wirePath } from './CrewCanvas';

const cards = () => screen.queryAllByTestId('agent-card');
const wires = () => screen.queryAllByTestId('wire');
const names = () => cards().map((c) => c.querySelector('.sw-agent__name')!.textContent);

afterEach(() => vi.restoreAllMocks());

/** Tab past the zoom toolbar (four stops, FR-39) to the tree's one tab stop. */
async function tabToTree(user: ReturnType<typeof userEvent.setup>): Promise<void> {
  for (let i = 0; i < 8 && !(document.activeElement as HTMLElement | null)?.matches('[role="treeitem"]'); i++) await user.tab();
}

/** Gives every element a box, so wire geometry has something to measure (happy-dom lays nothing out). */
function stubBoxes() {
  return vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    const i = Number(this.dataset.n ?? 0);
    return { x: 10 * i, y: 40 * i, left: 10 * i, top: 40 * i, width: 100, height: 50, right: 10 * i + 100, bottom: 40 * i + 50, toJSON: () => ({}) } as DOMRect;
  });
}

// crew-canvas › One card per agent (FR-30), task 3.2.
describe('CrewCanvasView cards', () => {
  it('Six-way fan-out: seven cards, each with its type, status, and activity, in the right hierarchy', () => {
    render(<CrewCanvasView state={sixWay()} />);
    expect(cards()).toHaveLength(7);
    expect(names()).toEqual(['Orchestrator', 'planner', 'coder', 'tester', 'reviewer', 'docs', 'release']);
    for (const c of cards()) {
      expect(within(c).getByTestId('status-badge').textContent).toBe('Running');
      expect(within(c).getByTestId('agent-activity').textContent).not.toBe('');
    }
    const levels = cards().map((c) => c.getAttribute('aria-level'));
    expect(levels).toEqual(['1', '2', '2', '2', '2', '2', '2']);
    expect(screen.getByRole('tree', { name: 'Agents by parent' })).toBeTruthy();
    const section = screen.getByTestId('crew-section');
    expect(section.getAttribute('data-change')).toBe('add-auth');
    expect(within(section).getAllByTestId('agent-card')).toHaveLength(6);
    expect(section.textContent).toContain('Change: Add auth');
  });

  it('keeps the empty regions when there are no agents', () => {
    render(<CrewCanvasView state={stateOf()} />);
    expect(screen.getByText('No agents yet')).toBeTruthy();
    expect(screen.queryByText('No agent selected')).toBeNull();
    expect(screen.queryByTestId('agent-detail')).toBeNull();
    expect(cards()).toHaveLength(0);
  });

  it('Agent without change: appears under Unassigned, not hidden', () => {
    render(<CrewCanvasView state={stateOf({ agents: [agent('main'), agent('stray', { type: 'stray', change_id: '' })] })} />);
    const section = screen.getByTestId('crew-section');
    expect(section.getAttribute('data-change')).toBe('');
    expect(section.textContent).toContain('Unassigned');
    expect(within(section).getAllByTestId('agent-card')).toHaveLength(1);
  });

  it('Role ran three times: the card shows "3 runs"', () => {
    const state = stateOf({
      agents: [
        agent('main'),
        agent('r1', { type: 'reviewer', group: 'r1', status: 'done', started_at: '2026-11-30T10:00:01.000Z' }),
        agent('r2', { type: 'reviewer', group: 'r1', status: 'done', started_at: '2026-11-30T10:00:02.000Z' }),
        agent('r3', { type: 'reviewer', group: 'r1', status: 'running', started_at: '2026-11-30T10:00:03.000Z' }),
      ],
      groups: [group('r1', ['r1', 'r2', 'r3'], { type: 'reviewer', latest: 'r3', runs: 3 })],
    });
    render(<CrewCanvasView state={state} />);
    expect(cards()).toHaveLength(2);
    expect(screen.getByTestId('agent-runs').textContent).toBe('· 3 runs');
  });

  it('Markup in activity: the characters are displayed literally and no element is created', () => {
    const bad = '<img src=x onerror=alert(1)>';
    const { container } = render(<CrewCanvasView state={stateOf({ agents: [agent('main', { activity: bad }), agent('a', { activity: bad })] })} />);
    expect(container.querySelector('img')).toBeNull();
    for (const el of screen.getAllByTestId('agent-activity')) expect(el.textContent).toBe(bad);
  });

  it('Blocked agent: the word Blocked and the blocked icon', () => {
    render(<CrewCanvasView state={stateOf({ agents: [agent('main'), agent('a', { status: 'blocked' })] })} />);
    const badge = within(cards()[1]!).getByTestId('status-badge');
    expect(badge.textContent).toBe('Blocked');
    expect(badge.querySelector('svg path')!.getAttribute('d')).toBe('M9.5 9.5v5M14.5 9.5v5');
  });

  it('draws the golden fan-out session (six agents, one orchestrator)', () => {
    const raw = JSON.parse(readFileSync(join(import.meta.dirname, '../../../testdata/sessions/fanout-6.state.json'), 'utf8'));
    render(<CrewCanvasView state={hydrate(raw)} />);
    // One card per run group and per agent in none: the six agents sit in three groups of two, plus main.
    const grouped = Object.values(raw.groups as Record<string, { agents: string[] }>).reduce((n, g) => n + g.agents.length - 1, 0);
    expect(cards()).toHaveLength(Object.keys(raw.agents).length - grouped);
    expect(cards()).toHaveLength(4);
    expect(screen.getAllByTestId('agent-runs')).toHaveLength(3);
    expect(wires()).toHaveLength(3);
  });
});

// crew-canvas › Parent links drawn as wires (FR-31 display), task 3.3.
describe('wires', () => {
  const state = () =>
    stateOf({
      changes: [change('c')],
      agents: [
        agent('main'),
        agent('exp', { type: 'explicit-one', change_id: 'c', parent_source: 'explicit' }),
        agent('inf', { type: 'inferred-one', change_id: 'c', parent_source: 'inferred' }),
        agent('unk', { type: 'unknown-one', change_id: 'c', parent_id: '', parent_source: 'unknown' }),
      ],
    });

  it('solid for an explicit parent, dashed for inferred and unknown; unknown hangs under the orchestrator', () => {
    render(<CrewCanvasView state={state()} />);
    const byTo = (to: string) => wires().find((w) => w.getAttribute('data-to') === to)!;
    expect(wires()).toHaveLength(3);
    expect(byTo('exp').getAttribute('stroke-dasharray')).toBeNull();
    expect(byTo('inf').getAttribute('stroke-dasharray')).not.toBeNull();
    expect(byTo('inf').getAttribute('data-link')).toBe('inferred');
    expect(byTo('unk').getAttribute('stroke-dasharray')).not.toBeNull();
    expect(byTo('unk').getAttribute('data-from')).toBe('main');
    expect(byTo('unk').getAttribute('data-link')).toBe('unknown');
  });

  it('computes each path from the measured card positions in the next frame', async () => {
    const spy = stubBoxes();
    render(<CrewCanvasView state={state()} />);
    await waitFor(() => expect(wires().every((w) => /^M[\d.-]+ [\d.-]+[VC]/.test(w.getAttribute('d')!))).toBe(true));
    expect(spy).toHaveBeenCalled();
  });

  it('measures the resting boxes: a card mid entry animation (translateY) does not move its wire', async () => {
    const real = window.getComputedStyle.bind(window);
    vi.spyOn(window, 'getComputedStyle').mockImplementation((el: Element, pseudo?: string | null) => {
      const cs = real(el, pseudo);
      return el instanceof HTMLElement && el.dataset.testid === 'agent-card' ? new Proxy(cs, { get: (t, k) => (k === 'transform' ? 'matrix(1, 0, 0, 1, 0, 4)' : Reflect.get(t, k)) }) : cs;
    });
    // Reported boxes include the 4 px transform; the stage itself is not transformed.
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const at = (left: number, top: number, h: number) => ({ x: left, y: top, left, top, width: 100, height: h, right: left + 100, bottom: top + h, toJSON: () => ({}) }) as DOMRect;
      if (this.dataset.testid === 'agent-card') return this.dataset.agent === 'main' ? at(100, 4, 50) : at(100, 104, 50);
      return at(0, 0, 400);
    });
    render(<CrewCanvasView state={stateOf({ changes: [change('c')], agents: [agent('main'), agent('exp', { type: 'x', change_id: 'c', parent_source: 'explicit' })] })} />);
    await waitFor(() => expect(wires()[0]!.getAttribute('d')).toBe('M150 50L150 100'));
  });

  it('the wires are hidden from assistive technology; the parent is in the card description', () => {
    render(<CrewCanvasView state={state()} />);
    expect(screen.getByTestId('crew-wires').getAttribute('aria-hidden')).toBe('true');
    const inf = cards().find((c) => c.dataset.agent === 'inf')!;
    expect(document.getElementById(inf.getAttribute('aria-describedby')!)!.textContent).toBe('Level 2, child of Orchestrator, link inferred');
  });

  it('a text-only change does not measure the layout again; a new agent does', async () => {
    const spy = stubBoxes();
    const s1 = state();
    const { rerender } = render(<CrewCanvasView state={s1} />);
    await waitFor(() => expect(wires()[0]!.getAttribute('d')).not.toBe(''));
    await act(() => new Promise((r) => setTimeout(r, 60)));
    spy.mockClear();
    const s2 = { ...s1, agents: { ...s1.agents } };
    s2.agents = Object.assign(Object.create(null), s1.agents, { exp: { ...s1.agents['exp']!, activity: 'new words' } });
    rerender(<CrewCanvasView state={s2} />);
    await act(() => new Promise((r) => setTimeout(r, 60)));
    expect(screen.getAllByTestId('agent-activity').some((a) => a.textContent === 'new words')).toBe(true);
    expect(spy).not.toHaveBeenCalled();
    const s3 = { ...s2, agents: Object.assign(Object.create(null), s2.agents, { extra: agent('extra', { type: 'extra', change_id: 'c' }) }) };
    rerender(<CrewCanvasView state={s3} />);
    await waitFor(() => expect(spy).toHaveBeenCalled());
    expect(wires()).toHaveLength(4);
  });
});

// crew-canvas › Accessible canvas (FR-84, NFR-09), tasks 3.4, 4.2.
describe('keyboard', () => {
  const state = () =>
    stateOf({
      changes: [change('c1', { order: 0 }), change('c2', { order: 1 })],
      agents: [
        agent('main'),
        agent('lead', { type: 'lead', change_id: 'c1', started_at: '2026-11-30T10:00:01.000Z' }),
        agent('helper', { type: 'helper', parent_id: 'lead', change_id: 'c1', started_at: '2026-11-30T10:00:02.000Z' }),
        agent('other', { type: 'other', change_id: 'c2', started_at: '2026-11-30T10:00:03.000Z' }),
        agent('stray', { type: 'stray', change_id: '', started_at: '2026-11-30T10:00:04.000Z' }),
      ],
    });
  const focused = () => (document.activeElement as HTMLElement).dataset.agent;

  it('the tree is one tab stop; arrows, Home, and End reach every card', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={state()} />);
    expect(cards().filter((c) => c.tabIndex === 0)).toHaveLength(1);
    await tabToTree(user);
    expect(focused()).toBe('main');
    const seen = ['main'];
    for (let i = 0; i < 4; i++) {
      await user.keyboard('{ArrowDown}');
      seen.push(focused()!);
    }
    // Reading order: the orchestrator, then each change by depth, Unassigned last.
    expect(seen).toEqual(['main', 'lead', 'helper', 'other', 'stray']);
    await user.keyboard('{ArrowDown}');
    expect(focused()).toBe(seen[4]); // End of the tree: stays
    await user.keyboard('{Home}');
    expect(focused()).toBe('main');
    await user.keyboard('{End}');
    expect(focused()).toBe(seen[4]);
    await user.keyboard('{ArrowUp}');
    expect(focused()).toBe(seen[3]);
  });

  it('Right moves to the first child, Left to the parent; the card announces its level and parent', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={state()} />);
    await tabToTree(user);
    await user.keyboard('{ArrowRight}');
    expect(focused()).toBe('lead');
    await user.keyboard('{ArrowRight}');
    expect(focused()).toBe('helper');
    const el = document.activeElement as HTMLElement;
    expect(el.getAttribute('aria-level')).toBe('3');
    expect(document.getElementById(el.getAttribute('aria-describedby')!)!.textContent).toBe('Level 3, child of lead, link confirmed');
    await user.keyboard('{ArrowRight}');
    expect(focused()).toBe('helper'); // a leaf
    await user.keyboard('{ArrowLeft}{ArrowLeft}');
    expect(focused()).toBe('main');
    await user.keyboard('{ArrowLeft}');
    expect(focused()).toBe('main');
  });

  it('the roving tab stop follows the last focused card', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={state()} />);
    await tabToTree(user);
    await user.keyboard('{ArrowDown}');
    expect(cards().filter((c) => c.tabIndex === 0).map((c) => c.dataset.agent)).toEqual(['lead']);
  });

  it('Open by keyboard: Enter opens the detail panel and moves focus into it; Escape closes it and returns focus to the card', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={state()} />);
    await tabToTree(user);
    await user.keyboard('{ArrowDown}');
    expect(screen.queryByTestId('agent-detail')).toBeNull();
    await user.keyboard('{Enter}');
    const panel = screen.getByTestId('agent-detail');
    expect(panel.dataset.agent).toBe('lead');
    expect(document.activeElement).toBe(panel);
    expect(cards().find((c) => c.dataset.agent === 'lead')!.getAttribute('aria-selected')).toBe('true');
    await user.keyboard('{Escape}');
    expect(screen.queryByTestId('agent-detail')).toBeNull();
    expect(focused()).toBe('lead');
    expect(screen.queryByText('No agent selected')).toBeNull();
  });

  it('Space opens too; Escape on a card closes an open panel; the Close button returns focus to the card', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={state()} />);
    await tabToTree(user);
    await user.keyboard(' ');
    expect(screen.getByTestId('agent-detail').dataset.agent).toBe('main');
    await user.click(screen.getByRole('button', { name: 'Close agent details' }));
    expect(screen.queryByTestId('agent-detail')).toBeNull();
    expect(focused()).toBe('main');
    await user.keyboard('{Enter}');
    cards()[0]!.focus();
    await user.keyboard('{Escape}');
    expect(screen.queryByTestId('agent-detail')).toBeNull();
  });

  it('a click opens the panel without moving focus; the selection follows the agent and drops with it', async () => {
    const user = userEvent.setup();
    const s = state();
    const { rerender } = render(<CrewCanvasView state={s} />);
    await user.click(cards()[2]!);
    expect(screen.getByTestId('agent-detail').dataset.agent).toBe(cards()[2]!.dataset.agent);
    expect(document.activeElement).not.toBe(screen.getByTestId('agent-detail'));
    const rest = Object.assign(Object.create(null), s.agents);
    delete rest[cards()[2]!.dataset.agent!];
    rerender(<CrewCanvasView state={{ ...s, agents: rest }} />);
    await waitFor(() => expect(screen.queryByTestId('agent-detail')).toBeNull());
  });
});

// crew-canvas › Reduced motion on the canvas (NFR-09), task 3.5.
describe('motion', () => {
  const durations = (el: Element) => {
    const s = getComputedStyle(el);
    return { animation: s.animationDuration, transition: s.transitionDuration };
  };

  it('cards and wires animate when motion is allowed (control case)', () => {
    loadStyles();
    render(<CrewCanvasView state={sixWay()} />);
    expect(durations(cards()[0]!).animation).toBe('180ms');
    expect(durations(cards()[0]!).transition).toBe('120ms');
    expect(durations(wires()[0]!).animation).toBe('180ms');
  });

  it('Reduced motion: a new card and its wire have no animation or transition', () => {
    emulateReducedMotion('reduce');
    loadStyles();
    const s = sixWay();
    const { rerender } = render(<CrewCanvasView state={s} />);
    const more = { ...s, agents: Object.assign(Object.create(null), s.agents, { late: agent('late', { type: 'late', change_id: 'add-auth' }) }) };
    rerender(<CrewCanvasView state={more} />);
    expect(cards()).toHaveLength(8);
    const late = cards().find((c) => c.dataset.agent === 'late')!;
    for (const el of [late, ...wires(), ...cards()]) {
      expect(durations(el).animation, el.className.toString()).toMatch(/^0s(, 0s)*$/);
      expect(durations(el).transition, el.className.toString()).toMatch(/^0s(, 0s)*$/);
    }
  });

  it('a status change is announced in a live region as text, with or without motion', async () => {
    const s = sixWay();
    const { rerender } = render(<CrewCanvasView state={s} />);
    const live = screen.getByTestId('crew-announce');
    expect(live.getAttribute('role')).toBe('status');
    expect(live.textContent).toBe('');
    const next = { ...s, agents: Object.assign(Object.create(null), s.agents, { a2: { ...s.agents['a2']!, status: 'blocked' } }) };
    rerender(<CrewCanvasView state={next} />);
    await waitFor(() => expect(live.textContent).toBe('coder: Blocked'));
  });

  it('a status announced before a language switch is re-worded in the new language', async () => {
    const s = sixWay();
    const { rerender } = render(<CrewCanvasView state={s} />);
    const live = screen.getByTestId('crew-announce');
    const next = { ...s, agents: Object.assign(Object.create(null), s.agents, { a2: { ...s.agents['a2']!, status: 'blocked' } }) };
    rerender(<CrewCanvasView state={next} />);
    await waitFor(() => expect(live.textContent).toBe('coder: Blocked'));
    try {
      act(() => setLang('id'));
      rerender(<CrewCanvasView state={next} />);
      expect(live.textContent).toBe('coder: Terblokir');
    } finally {
      act(() => setLang('en'));
    }
    rerender(<CrewCanvasView state={next} />);
    expect(live.textContent).toBe('coder: Blocked');
  });
});

describe('wirePath', () => {
  it('runs down, across in the gap above the child, and down into it', () => {
    expect(wirePath(100, 50, 300, 150)).toBe('M100 50V126Q100 134 108 134H292Q300 134 300 142V150');
    expect(wirePath(300, 50, 100, 150)).toBe('M300 50V126Q300 134 292 134H108Q100 134 100 142V150');
  });

  it('is a straight line when the child is right below, and a curve when it is not below the parent', () => {
    expect(wirePath(100, 50, 100, 150)).toBe('M100 50V150');
    expect(wirePath(100, 50, 200, 60)).toMatch(/^M100 50C/);
  });
});

// message-stream › Hand-off animation (Scrolled or zoomed canvas), command-panel › Accessible command panel (tasks 3.2, 4.2).
describe('CrewCanvasView hand-off light and command panel', () => {
  it('puts the light and its live region inside the crew stage, so the canvas clips and zooms them', () => {
    render(<CrewCanvasView state={sixWay()} />);
    const stage = screen.getByTestId('crew-canvas');
    expect(stage.contains(screen.getByTestId('handoff-spark'))).toBe(true);
    expect(stage.contains(screen.getByTestId('stream-live'))).toBe(true);
    // The light is outside the tree, so the tree keeps its one tab stop and its items.
    expect(screen.getByRole('tree').contains(screen.getByTestId('handoff-spark'))).toBe(false);
  });

  it('shows the command panel above the canvas, outside the zoom transform, and with an empty crew', () => {
    const { unmount } = render(<CrewCanvasView state={sixWay()} />);
    const panel = screen.getByTestId('command-panel');
    expect(screen.getByTestId('crew-canvas').contains(panel)).toBe(false);
    expect(screen.getByTestId('crew-viewport').contains(panel)).toBe(false);
    expect(panel.compareDocumentPosition(screen.getByTestId('crew-viewport')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.getByTestId('command-empty')).toBeTruthy();
    unmount();
    render(<CrewCanvasView state={stateOf()} />);
    expect(screen.getByTestId('command-panel')).toBeTruthy();
    expect(screen.getByTestId('stream-live')).toBeTruthy();
  });

  it('Keyboard only: the command panel adds no tab stop, so the tree keeps exactly one', () => {
    render(<CrewCanvasView state={sixWay()} />);
    expect(screen.getByTestId('command-panel').querySelectorAll('[tabindex]')).toHaveLength(0);
    expect(screen.getAllByRole('treeitem').filter((c) => c.getAttribute('tabindex') === '0')).toHaveLength(1);
  });
});

describe('CrewCanvasView plays a hand-off along its own wires', () => {
  it('Light follows the wire: a brief from the orchestrator walks the drawn wire and lights both cards', async () => {
    stubBoxes();
    const plays: { frames: Keyframe[]; duration: number }[] = [];
    const proto = Element.prototype as unknown as { animate?: unknown };
    const original = proto.animate;
    proto.animate = function (frames: Keyframe[], o: { duration: number }) {
      plays.push({ frames, duration: o.duration });
      return { finished: new Promise<void>(() => undefined), cancel() {} };
    };
    try {
      const queue = createHandoffQueue();
      render(<CrewCanvasView state={sixWay()} queue={queue} />);
      await waitFor(() => expect(wires().every((w) => (w.getAttribute('d') ?? '') !== '')).toBe(true));
      queue.push({ id: 'h1', kind: 'msg.brief', from: 'main', to: 'a2', via: '', ts: 0 });
      await waitFor(() => expect(plays).toHaveLength(1));
      expect(plays[0]!.duration).toBe(700);
      expect(plays[0]!.frames.length).toBeGreaterThanOrEqual(2);
      const lit = [...document.querySelectorAll('[data-lit]')].map((el) => el.getAttribute('data-key'));
      expect(lit).toContain('main');
      await waitFor(() => expect(document.querySelector('[data-key="a2"]')?.getAttribute('data-lit')).toBe('brief'), { timeout: 2000 });
    } finally {
      proto.animate = original;
    }
  });
});
