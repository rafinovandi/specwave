import { act, render, screen } from '@testing-library/preact';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { rebuildPrompt, trackPrompts, type PromptNotice } from '../state/command';
import { createHandoffQueue, feedHandoffs, HOLD_MS } from '../state/handoffQueue';
import { createObservable } from '../state/observable';
import { createReplay } from '../state/replay';
import { createStore } from '../state/store';
import type { CrewEvent } from '../state/types';
import { domWalker, WireWalkContext, type Walk, type WireWalker } from '../state/wireWalk';
import { emulateReducedMotion } from '../test/dom';
import { CommandPanel } from './CommandPanel';
import { HandoffSpark, walkMs } from './HandoffSpark';

// Stage 3 (crew-command-wires): the seams between the observed feed, the player, the replay driver and the command
// panel, checked against the delta-spec scenarios that the per-module tests do not reach on their own.

const T0 = Date.parse('2026-12-10T10:00:00.000Z');
const id = (n: number) => `01HZZZZZZZZZZZZZZZZZZZZZ${String(n).padStart(2, '0')}`;
const at = (s: number) => new Date(T0 + s * 1000).toISOString();
const ev = (n: number, s: number, kind: string, agent: CrewEvent['agent'], payload: Record<string, unknown> = {}): CrewEvent =>
  ({ id: id(n), ts: at(s), session_id: 's', kind, agent, payload }) as CrewEvent;

/** Records every element.animate call; the test DOM has no Web Animations API. */
interface Anim {
  el: Element;
  kind: string | null;
}
let anims: Anim[] = [];
const proto = Element.prototype as unknown as { animate?: unknown };
const original = proto.animate;
beforeEach(() => {
  anims = [];
  proto.animate = function (this: Element) {
    anims.push({ el: this, kind: this.getAttribute('data-kind') });
    return { finished: new Promise<void>(() => undefined), cancel() {} };
  };
});
afterEach(() => {
  proto.animate = original;
  emulateReducedMotion('no-preference');
  vi.restoreAllMocks();
});

const settle = (ms = 0) => act(() => new Promise<void>((r) => setTimeout(r, ms)));

// message-stream › Start and finish hand-offs › Start with a brief (FR-43, FR-40, NFR-09). The correlator emits the
// msg.brief in the same Enrich call as its agent.spawn, the server flushes each SSE frame on its own
// (internal/api/stream.go), and stream.ts applies each read chunk as one applyAll: the two often arrive as two
// batches one microtask or more apart. "Arrive together" must still give one hand-off under the brief.
describe('message-stream › Start with a brief, frames in two stream chunks (FR-43)', () => {
  const spawn = ev(1, 0, 'agent.spawn', { id: 'qa-engineer', parent_id: 'main' });
  const brief = ev(2, 0, 'msg.brief', { id: 'main' }, { from: 'main', to: 'qa-engineer', text: 'test it' });

  function setup(walker: WireWalker) {
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    const queue = createHandoffQueue();
    feedHandoffs(store, queue, { now: () => T0, replay: () => false });
    render(
      <WireWalkContext.Provider value={walker}>
        <HandoffSpark queue={queue} />
      </WireWalkContext.Provider>,
    );
    return { store, queue };
  }

  it('under reduced motion the one announcement says "Brief"', async () => {
    emulateReducedMotion('reduce');
    const { store } = setup({ walk: () => null });
    await act(async () => {
      store.applyAll([spawn]);
      await Promise.resolve(); // the next reader.read() resolves at least one microtask later
      store.applyAll([brief]);
    });
    await settle(HOLD_MS + 40); // a start is held one beat, so its brief can still name it
    const heard = [...screen.getByTestId('stream-live').querySelectorAll('p')].map((p) => p.textContent);
    expect(heard).toEqual(['main to qa-engineer: Brief']);
  });

  it('with motion the one walk plays in the brief\'s kind, though the new card is drawn a frame later', async () => {
    let drawn = false;
    const walker: WireWalker = {
      walk: (from, to): Walk | null =>
        !drawn && (from === 'qa-engineer' || to === 'qa-engineer')
          ? null
          : { points: [{ x: 0, y: 0 }, { x: 0, y: 80 }], stops: [{ key: from, offset: 0 }, { key: to, offset: 1 }], settled: true },
    };
    const { store } = setup(walker);
    await act(async () => {
      store.applyAll([spawn]);
      await Promise.resolve();
      store.applyAll([brief]);
    });
    drawn = true; // the render that draws qa-engineer's card and wire
    await settle(HOLD_MS + 140);
    expect(anims.map((a) => a.kind)).toEqual(['brief']);
  });
});

// session-replay › Hand-offs play during playback (FR-72, FR-45) and command-panel › Command illustration plays once:
// play and Step animate the panel "as in a live session"; only a scrub, a seek and the export's opening show the final frame.
describe('session-replay › the command panel illustration plays on playback (FR-72, FR-45)', () => {
  const events: CrewEvent[] = [
    ev(1, 0, 'session.start', { id: 'main' }, { cwd: '/work' }),
    ev(2, 1, 'note', { id: 'main' }, { type: 'user_prompt', prompt: 'Fix the login bug', prompt_len: 17 }),
    ev(3, 2, 'agent.spawn', { id: 'qa-engineer', parent_id: 'main' }),
  ];

  function setup() {
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    const source = createObservable<PromptNotice | null>(null);
    trackPrompts(store, source, { replay: () => true });
    const driver = createReplay({ store, events, onSeek: (shown) => rebuildPrompt(shown, source) });
    const queue = createHandoffQueue();
    const view = render(<CommandPanel state={store.getState()} source={source} queue={queue} />);
    const show = () => act(() => view.rerender(<CommandPanel state={store.getState()} source={source} queue={queue} />));
    const typed = () => anims.filter((a) => a.el.classList.contains('sw-command__body')).length;
    return { driver, show, typed };
  }

  it('Export opens at the end, then Play from the start: the prompt types in once it is applied', async () => {
    const { driver, show, typed } = setup();
    driver.seek(events.length); // an export opens at its final state: history
    await show();
    expect(screen.getByTestId('command-text').textContent).toBe('Fix the login bug');
    expect(typed()).toBe(0);
    driver.seek(0);
    await show();
    driver.step(); // session.start
    driver.step(); // the prompt, applied by playback
    await show();
    expect(typed()).toBe(1);
  });

  it('a demo rewound and played again plays the illustration again', async () => {
    const { driver, show, typed } = setup();
    driver.step();
    driver.step();
    await show();
    expect(typed()).toBe(1);
    driver.seek(0); // scrub back to the start
    await show();
    driver.step();
    driver.step();
    await show();
    expect(typed()).toBe(2);
  });
});

// session-replay › Scrub plays nothing (FR-72, FR-45): after a prompt played as news, a scrub or seek forward over
// agent spawns shows the final frame; no entry pops in and no wire reveals (gate probe A).
describe('session-replay › Scrub plays nothing: the panel after a forward seek (FR-72, FR-45)', () => {
  const events: CrewEvent[] = [
    ev(1, 0, 'session.start', { id: 'main' }, { cwd: '/work' }),
    ev(2, 1, 'note', { id: 'main' }, { type: 'user_prompt', prompt: 'Fix the login bug', prompt_len: 17 }),
    ev(3, 2, 'agent.spawn', { id: 'qa-engineer', parent_id: 'main' }),
    ev(4, 3, 'agent.spawn', { id: 'reviewer', parent_id: 'main' }),
    ev(5, 4, 'agent.spawn', { id: 'writer', parent_id: 'main' }),
  ];

  it('stepping past the prompt plays it, then a seek to the end lists the agents with no entry or wire animation', async () => {
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    const source = createObservable<PromptNotice | null>(null);
    trackPrompts(store, source, { replay: () => true });
    const driver = createReplay({ store, events, onSeek: (shown) => rebuildPrompt(shown, source) });
    const queue = createHandoffQueue();
    const view = render(<CommandPanel state={store.getState()} source={source} queue={queue} />);
    const show = () => act(() => view.rerender(<CommandPanel state={store.getState()} source={source} queue={queue} />));
    driver.step();
    driver.step();
    await show();
    expect(anims.filter((a) => a.el.classList.contains('sw-command__body')).length).toBe(1);
    anims = [];
    driver.seek(events.length); // a forward scrub over three spawns
    await show();
    await settle(20);
    expect(screen.getAllByTestId('command-entry')).toHaveLength(3);
    expect(anims.filter((a) => a.el.classList.contains('sw-command__entry') || a.el.classList.contains('sw-command__wire'))).toEqual([]);
  });
});

// session-replay › Hand-offs play during playback › Faster speed (FR-72, FR-43): "At 4× and 8× each hand-off is
// shortened by the speed"; at 8× it plays in at most one quarter of its 1× time. The canvas draws any depth
// (crew-model), so a walk may cross more than four wires.
describe('session-replay › Faster speed: every walk is shortened by the speed (FR-72)', () => {
  it('at 4x and 8x a walk of 1 to 6 wires takes at most a quarter of its 1x time', () => {
    const over: string[] = [];
    for (let hops = 1; hops <= 6; hops++) {
      for (const speed of [4, 8]) {
        const t = walkMs(hops, 0, speed);
        const quarter = walkMs(hops, 0, 1) / 4;
        if (t > quarter) over.push(`${hops} wires at ${speed}x: ${t} ms > ${quarter} ms`);
      }
    }
    expect(over).toEqual([]);
  });
});

// message-stream › Hand-off animation › Light follows the wire (FR-43): the light starts where the wire leaves the
// sender's card, follows each bend of that wire, and ends where it enters the receiver's card.
describe('message-stream › Light follows the wire (FR-43)', () => {
  it('walks the bent wire from its start to its end, every point on the wire; a report walks it back', () => {
    document.body.innerHTML = `<div class="sw-crew__stage">
      <svg><path class="sw-wire" data-from="main" data-to="a" d="M50 40 L50 100 L200 100"></path></svg>
      <div data-key="main" data-agent-id="main"></div><div data-key="a" data-agent-id="a"></div></div>`;
    const wire = document.querySelector<SVGPathElement>('path.sw-wire')!;
    // An L-shaped wire: 60 down, then 150 right.
    Object.assign(wire, {
      getTotalLength: () => 210,
      getPointAtLength: (l: number) => (l <= 60 ? { x: 50, y: 40 + l } : { x: 50 + (l - 60), y: 100 }),
    });
    const onWire = (p: { x: number; y: number }) => (p.x === 50 && p.y >= 40 && p.y <= 100) || (p.y === 100 && p.x >= 50 && p.x <= 200);
    const down = domWalker(document).walk('main', 'a')!;
    expect(down.points[0]).toEqual({ x: 50, y: 40 });
    expect(down.points[down.points.length - 1]).toEqual({ x: 200, y: 100 });
    expect(down.points.every(onWire)).toBe(true);
    expect(down.points.some((p) => p.x === 50 && p.y > 40 && p.y < 100)).toBe(true);
    expect(down.points.some((p) => p.y === 100 && p.x > 50 && p.x < 200)).toBe(true);
    expect(down.stops.map((s) => s.key)).toEqual(['main', 'a']);
    const up = domWalker(document).walk('a', 'main')!;
    expect(up.points).toEqual([...down.points].reverse());
    document.body.innerHTML = '';
  });
});

// command-panel › Prompt text privacy › Nothing persisted (SEC-10, FR-71, FR-45): the prompt shown is written to no
// storage, no address, and no request.
describe('command-panel › Nothing persisted (SEC-10)', () => {
  it('a prompt read from the store and shown touches no storage, URL, or network', async () => {
    const marker = 'zq-private-prompt-7731';
    const setItem = vi.spyOn(Storage.prototype, 'setItem');
    const push = vi.spyOn(history, 'pushState');
    const replace = vi.spyOn(history, 'replaceState');
    const fetchSpy = vi.fn(() => Promise.reject(new Error('no network')));
    vi.stubGlobal('fetch', fetchSpy);
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    const source = createObservable<PromptNotice | null>(null);
    trackPrompts(store, source, { now: () => T0 + 2000, replay: () => false });
    const href = location.href;
    store.applyAll([ev(1, 0, 'session.start', { id: 'main' }), ev(2, 1, 'note', { id: 'main' }, { type: 'user_prompt', prompt: `Ship ${marker}` })]);
    render(<CommandPanel state={store.getState()} source={source} queue={createHandoffQueue()} />);
    await settle(1000); // past the typing and the orchestrator light
    expect(screen.getByTestId('command-text').textContent).toBe(`Ship ${marker}`);
    expect(setItem).not.toHaveBeenCalled();
    expect(push).not.toHaveBeenCalled();
    expect(replace).not.toHaveBeenCalled();
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(location.href).toBe(href);
    for (const s of [localStorage, sessionStorage]) for (let i = 0; i < s.length; i++) expect(s.getItem(s.key(i)!) ?? '').not.toContain(marker);
    expect(document.cookie).not.toContain(marker);
    vi.unstubAllGlobals();
  });
});
