import { act, render, screen } from '@testing-library/preact';
import type { ComponentChildren } from 'preact';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { setLang } from '../i18n';
import { createHandoffQueue, HOLD_MS, type Handoff } from '../state/handoffQueue';
import { WireWalkContext, type Walk, type WireWalker } from '../state/wireWalk';
import { emulateReducedMotion, loadStyles } from '../test/dom';
import { frames, GLOW_MS, HandoffSpark, timeAt, walkMs } from './HandoffSpark';

// message-stream › Hand-off animation, Reduced motion, Start and finish hand-offs (tasks 3.2 to 3.4; FR-43, NFR-09).
interface Play {
  kind: string | null;
  frames: Keyframe[];
  duration: number;
  finish: () => void;
}

let plays: Play[] = [];
const proto = Element.prototype as unknown as { animate?: unknown };
const original = proto.animate;

/** A stand-in for Element.animate: records each call, and finishes when the test says so. */
beforeEach(() => {
  plays = [];
  proto.animate = function (this: Element, kf: Keyframe[], options: { duration: number }) {
    let finish!: () => void;
    const finished = new Promise<void>((resolve) => (finish = resolve));
    plays.push({ kind: this.getAttribute('data-kind'), frames: kf, duration: options.duration, finish });
    return { finished, cancel: finish };
  };
});
afterEach(() => {
  proto.animate = original;
  vi.useRealTimers();
});

const settle = (ms = 0) => act(() => new Promise<void>((r) => setTimeout(r, ms)));
/** Finishes the play at index i, then lets the pump move on. */
const finish = async (i: number) => {
  plays[i]!.finish();
  await settle();
};

const A = { x: 10, y: 20 };
const B = { x: 110, y: 20 };
const C = { x: 110, y: 120 };

/** Card elements the glow lands on, by key. */
const cards = new Map<string, HTMLElement>();
const cardEl = (key: string): HTMLElement => {
  let el = cards.get(key);
  if (el === undefined) {
    el = document.createElement('div');
    el.setAttribute('data-key', key);
    document.body.appendChild(el);
    cards.set(key, el);
  }
  return el;
};
afterEach(() => {
  for (const el of cards.values()) el.remove();
  cards.clear();
});

/** One hop for most pairs, two hops through `hub` for a pair that names it; null for `ghost`. */
const walker: WireWalker = {
  walk(from, to): Walk | null {
    if (from === 'ghost' || to === 'ghost') return null;
    if (from === 'same' || to === 'same') return { points: [], stops: [{ key: from, offset: 0 }], settled: true };
    if (from === 'far' || to === 'far') {
      return { points: [A, B, C], stops: [{ key: from, offset: 0 }, { key: 'hub', offset: 0.5 }, { key: to, offset: 1 }], settled: true };
    }
    return { points: [A, B], stops: [{ key: from, offset: 0 }, { key: to, offset: 1 }], settled: true };
  },
  card: (key) => cardEl(key),
};
const wrap = (children: ComponentChildren, w: WireWalker = walker) => <WireWalkContext.Provider value={w}>{children}</WireWalkContext.Provider>;
const handoff = (n: number, kind: string, from = 'main', to = 'a'): Handoff => ({ id: String(n), kind, from, to, via: '', ts: 0 });
const live = () => screen.getByTestId('stream-live');
const lit = (key: string) => cardEl(key).getAttribute('data-lit');

describe('walkMs and the pacing numbers (design D5)', () => {
  it('is 700 ms a wire at 1x, half when 5 or more wait, divided by the speed, never under 120 ms a wire', () => {
    expect(walkMs(1, 0, 1)).toBe(700);
    expect(walkMs(1, 5, 1)).toBe(350);
    expect(walkMs(1, 0, 4)).toBe(175);
    expect(walkMs(1, 0, 8)).toBe(120);
    expect(walkMs(1, 5, 8)).toBe(120);
    expect(walkMs(2, 0, 1)).toBe(1400);
    expect(walkMs(5, 0, 1)).toBe(2100);
    expect(walkMs(5, 0, 8)).toBe(525);
    expect(walkMs(6, 0, 4)).toBe(525);
    expect(walkMs(1, 0, 0)).toBe(700);
  });

  it('spaces keyframes by length', () => {
    expect(frames([A, B, C])).toEqual([
      { transform: 'translate(10px, 20px)', offset: 0 },
      { transform: 'translate(110px, 20px)', offset: 0.5 },
      { transform: 'translate(110px, 120px)', offset: 1 },
    ]);
  });

  it('maps a distance along the walk to a time on the ease-in-out curve', () => {
    expect(timeAt(0)).toBe(0);
    expect(timeAt(1)).toBe(1);
    expect(timeAt(0.5)).toBeCloseTo(0.5, 2);
    expect(timeAt(0.25)).toBeGreaterThan(0.25);
  });
});

describe('HandoffSpark', () => {
  it('plays a hand-off along the walk from the sender to the receiver', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={0} speed={() => 1} />));
    const spark = screen.getByTestId('handoff-spark');
    expect(spark.hidden).toBe(true);
    queue.push(handoff(1, 'msg.report', 'a', 'main'));
    await settle();
    expect(plays).toHaveLength(1);
    expect(plays[0]!.kind).toBe('report');
    expect(plays[0]!.duration).toBe(700);
    expect(plays[0]!.frames).toEqual([
      { transform: 'translate(10px, 20px)', offset: 0 },
      { transform: 'translate(110px, 20px)', offset: 1 },
    ]);
    expect(spark.hidden).toBe(false);
    await finish(0);
    expect(spark.hidden).toBe(true);
  });

  it('Two messages at once: plays them one after another, in arrival order', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={0} />));
    queue.push(handoff(1, 'msg.brief'));
    queue.push(handoff(2, 'msg.report'));
    await settle();
    expect(plays.map((p) => p.kind)).toEqual(['brief']);
    await settle();
    expect(plays).toHaveLength(1);
    await finish(0);
    expect(plays.map((p) => p.kind)).toEqual(['brief', 'report']);
    await finish(1);
    expect(plays).toHaveLength(2);
    expect(queue.size).toBe(0);
  });

  it('plays a hand-off pushed while another is playing, after it', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={0} />));
    queue.push(handoff(1, 'msg.brief'));
    await settle();
    queue.push(handoff(2, 'msg.relay'));
    queue.push(handoff(3, 'msg.error'));
    await settle();
    expect(plays).toHaveLength(1);
    await finish(0);
    await finish(1);
    await finish(2);
    expect(plays.map((p) => p.kind)).toEqual(['brief', 'relay', 'error']);
  });

  it('shortens each play when many are waiting, and at 8x', async () => {
    const queue = createHandoffQueue();
    let speed = 1;
    render(wrap(<HandoffSpark queue={queue} settleMs={0} speed={() => speed} />));
    queue.push(handoff(1, 'msg.brief'));
    await settle();
    for (let n = 2; n < 10; n++) queue.push(handoff(n, 'msg.brief'));
    await finish(0);
    expect(plays[0]!.duration).toBe(700);
    expect(plays[1]!.duration).toBe(350);
    queue.drain();
    await finish(1);
    speed = 8;
    queue.push(handoff(11, 'msg.brief'));
    await settle();
    expect(plays[2]!.duration).toBe(120);
  });

  it('a walk through two wires takes two hops of time and draws every point', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={0} speed={() => 1} />));
    queue.push(handoff(1, 'msg.brief', 'main', 'far'));
    await settle();
    expect(plays[0]!.duration).toBe(1400);
    expect(plays[0]!.frames).toHaveLength(3);
  });

  it('Card not on the canvas: skips silently when a card is not drawn, and goes on to the next', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={0} />));
    queue.push(handoff(1, 'msg.brief', 'main', 'ghost'));
    queue.push(handoff(2, 'msg.report', 'a', 'main'));
    await settle();
    expect(plays.map((p) => p.kind)).toEqual(['report']);
    expect(live().textContent).toBe('');
  });

  it('waits a moment for a card that is drawn a frame later, then plays', async () => {
    let drawn = false;
    const late: WireWalker = { ...walker, walk: (from, to) => (drawn ? walker.walk(from, to) : null) };
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={500} />, late));
    queue.push(handoff(1, 'start', 'main', 'a'));
    await settle();
    expect(plays).toHaveLength(0);
    drawn = true;
    await act(() => new Promise<void>((r) => setTimeout(r, 120)));
    expect(plays.map((p) => p.kind)).toEqual(['start']);
  });

  it('waits for a wire that has no path yet, then plays anyway when it never comes', async () => {
    const unsettled: WireWalker = { ...walker, walk: (from, to) => ({ ...walker.walk(from, to)!, settled: false }) };
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={100} />, unsettled));
    queue.push(handoff(1, 'msg.brief'));
    await settle();
    expect(plays).toHaveLength(0);
    await act(() => new Promise<void>((r) => setTimeout(r, 160)));
    expect(plays).toHaveLength(1);
  });

  it('skips where the browser has no Web Animations API', async () => {
    delete proto.animate;
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={0} />));
    queue.push(handoff(1, 'msg.brief'));
    await settle();
    expect(queue.size).toBe(0);
  });

  it('stops and cancels when it leaves the page', async () => {
    const queue = createHandoffQueue();
    const { unmount } = render(wrap(<HandoffSpark queue={queue} settleMs={0} />));
    queue.push(handoff(1, 'msg.brief'));
    await settle();
    unmount();
    queue.push(handoff(2, 'msg.brief'));
    await settle();
    expect(plays).toHaveLength(1);
  });

  it('drops a backlog that waited before the crew view mounted, and plays one that is news', async () => {
    const queue = createHandoffQueue();
    queue.push({ ...handoff(1, 'msg.brief'), born: Date.now() - 5000 });
    queue.push({ ...handoff(2, 'msg.report'), born: Date.now() - 5000 });
    queue.push(handoff(3, 'msg.relay'));
    render(wrap(<HandoffSpark queue={queue} settleMs={0} />));
    await settle();
    expect(plays.map((p) => p.kind)).toEqual(['relay']);
  });

  it('drops the backlog of a hidden tab when it becomes visible again', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={0} />));
    queue.push(handoff(1, 'msg.brief'));
    await settle();
    // Hand-offs pushed long ago while the tab was hidden wait behind the one playing.
    queue.push({ ...handoff(2, 'msg.report'), born: Date.now() - 5000 });
    queue.push({ ...handoff(3, 'msg.relay'), born: Date.now() - 5000 });
    document.dispatchEvent(new Event('visibilitychange'));
    expect(queue.size).toBe(0);
    await finish(0);
    expect(plays).toHaveLength(1);
  });

  it('is a polite live region and hides the light from assistive technology', () => {
    render(<HandoffSpark queue={createHandoffQueue()} />);
    expect(live().getAttribute('role')).toBe('status');
    expect(live().getAttribute('aria-live')).toBe('polite');
    expect(screen.getByTestId('handoff-spark').closest('[aria-hidden="true"]')).not.toBeNull();
  });

  it('leaves no overlay box over the cards, so axe can decide their contrast (FR-84)', () => {
    loadStyles();
    render(<HandoffSpark queue={createHandoffQueue()} />);
    expect(getComputedStyle(document.querySelector('.sw-spark-layer')!).display).toBe('contents');
    expect(getComputedStyle(screen.getByTestId('handoff-spark', { exact: true })).pointerEvents).toBe('none');
  });

  it('hides the light layer under reduced motion in the stylesheet as well', () => {
    emulateReducedMotion('reduce');
    loadStyles();
    render(<HandoffSpark queue={createHandoffQueue()} />);
    expect(getComputedStyle(document.querySelector('.sw-spark-layer')!).display).toBe('none');
  });
});

describe('card glow (design D4)', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  });

  const tick = (ms: number) =>
    act(async () => {
      await vi.advanceTimersByTimeAsync(ms);
    });

  it('lights the sender at once and each card as the light reaches it, and clears each after 1.4 s', async () => {
    expect(GLOW_MS).toBe(1400);
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={0} speed={() => 1} />));
    queue.push(handoff(1, 'msg.brief', 'main', 'far'));
    await tick(0);
    expect(lit('main')).toBe('brief');
    expect(lit('hub')).toBeNull();
    expect(lit('far')).toBeNull();
    await tick(700); // half of 1400 ms, the middle of the walk
    expect(lit('hub')).toBe('brief');
    expect(lit('far')).toBeNull();
    await tick(700);
    expect(lit('far')).toBe('brief');
    await tick(1400);
    expect(lit('main')).toBeNull();
    expect(lit('hub')).toBeNull();
    plays[0]!.finish();
    await tick(1400);
    expect(lit('far')).toBeNull();
  });

  it('lights every card on the way when the animation ends a hair before a timer', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={0} speed={() => 1} />));
    queue.push(handoff(1, 'msg.report', 'main', 'far'));
    await tick(0);
    plays[0]!.finish();
    await tick(0);
    expect(lit('hub')).toBe('report');
    expect(lit('far')).toBe('report');
  });

  it('a card lit again restarts its glow', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={0} speed={() => 1} />));
    queue.push(handoff(1, 'msg.brief', 'main', 'a'));
    await tick(0);
    await tick(1000);
    plays[0]!.finish();
    await tick(0);
    queue.push(handoff(2, 'msg.error', 'main', 'b'));
    await tick(0);
    expect(lit('main')).toBe('error');
    await tick(1000); // 1 s after the restart, 2 s after the first: still lit
    expect(lit('main')).toBe('error');
    await tick(500);
    expect(lit('main')).toBeNull();
  });

  it('a prompt item lights its card and plays no light', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={0} />));
    queue.push(handoff(1, 'prompt', 'same', 'same'));
    await tick(0);
    expect(plays).toHaveLength(0);
    expect(lit('same')).toBe('prompt');
    await tick(1400);
    expect(lit('same')).toBeNull();
  });

  it('uses the start kind for an agent that starts, and clears the glow when it unmounts', async () => {
    const queue = createHandoffQueue();
    const { unmount } = render(wrap(<HandoffSpark queue={queue} settleMs={0} />));
    queue.push(handoff(1, 'start', 'main', 'a'));
    await tick(HOLD_MS); // a start is held one beat for a brief that may follow
    expect(lit('main')).toBe('start');
    unmount();
    expect(lit('main')).toBeNull();
  });
});

describe('Reduced motion (FR-43, NFR-09)', () => {
  it('Reduced motion enabled: animates nothing, lights nothing, and announces sender, receiver, and kind', async () => {
    emulateReducedMotion('reduce');
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'msg.brief', 'main', 'explore-1'));
    await settle();
    expect(plays).toHaveLength(0);
    expect(lit('main')).toBeNull();
    expect(live().textContent).toBe('main to explore-1: Brief');
    // Later ones are added after it, not over it.
    queue.push(handoff(2, 'msg.report', 'explore-1', 'main'));
    queue.push(handoff(3, 'msg.error', 'explore-1', 'main'));
    await settle();
    expect(plays).toHaveLength(0);
    expect([...live().querySelectorAll('p')].map((p) => p.textContent)).toEqual([
      'main to explore-1: Brief',
      'explore-1 to main: Report',
      'explore-1 to main: Error',
    ]);
    expect(queue.size).toBe(0);
  });

  it('Start announced: a start and a finish are heard as words; a prompt light is not announced', async () => {
    emulateReducedMotion('reduce');
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'start', 'main', 'backend-engineer'));
    queue.push(handoff(2, 'prompt', 'main', 'main'));
    queue.push(handoff(3, 'finish', 'backend-engineer', 'main'));
    await settle(HOLD_MS + 30);
    expect(plays).toHaveLength(0);
    expect(document.querySelectorAll('[data-lit]')).toHaveLength(0);
    expect([...live().querySelectorAll('p')].map((p) => p.textContent)).toEqual(['main to backend-engineer: Start', 'backend-engineer to main: Finish']);
  });

  // The switch to reduced motion can come while a hand-off already left the queue: in the hold of a start (HOLD_MS), in the
  // settle poll for a card not drawn yet, or while the light crosses. None may animate after the switch (NFR-09).
  it('a start held when reduced motion turns on is announced, not animated', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'start', 'main', 'backend-engineer'));
    await settle(HOLD_MS / 2);
    expect(queue.size).toBe(0);
    emulateReducedMotion('reduce');
    await settle(HOLD_MS + 30);
    expect(plays).toHaveLength(0);
    expect(document.querySelectorAll('[data-lit]')).toHaveLength(0);
    expect([...live().querySelectorAll('p')].map((p) => p.textContent)).toEqual(['main to backend-engineer: Start']);
  });

  it('a hand-off waiting for its wire when reduced motion turns on is announced, not animated', async () => {
    let drawn = false;
    const late: WireWalker = { walk: (from, to) => (drawn ? walker.walk(from, to) : { points: [], stops: [], settled: false }), card: (key) => cardEl(key) };
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} settleMs={300} />, late));
    queue.push(handoff(1, 'msg.brief', 'main', 'a'));
    await settle(100);
    emulateReducedMotion('reduce');
    drawn = true;
    await settle(300);
    expect(plays).toHaveLength(0);
    expect(document.querySelectorAll('[data-lit]')).toHaveLength(0);
    expect([...live().querySelectorAll('p')].map((p) => p.textContent)).toEqual(['main to a: Brief']);
  });

  it('a light that is crossing when reduced motion turns on stops at once and the hand-off is announced', async () => {
    const handlers: Array<() => void> = [];
    const real = window.matchMedia.bind(window);
    vi.spyOn(window, 'matchMedia').mockImplementation((query: string) => {
      const mql = real(query);
      if (query.includes('prefers-reduced-motion')) mql.addEventListener = ((_t: string, fn: () => void) => void handlers.push(fn)) as never;
      return mql;
    });
    let cancelled = 0;
    proto.animate = function (this: Element, kf: Keyframe[], options: { duration: number }) {
      let reject!: (e: Error) => void;
      const finished = new Promise<void>((_, r) => (reject = r));
      plays.push({ kind: this.getAttribute('data-kind'), frames: kf, duration: options.duration, finish: () => undefined });
      return { finished, cancel: () => (cancelled++, reject(new Error('AbortError'))) };
    };
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'msg.brief', 'main', 'a'));
    await settle();
    expect(plays).toHaveLength(1);
    emulateReducedMotion('reduce');
    act(() => handlers.forEach((fn) => fn()));
    await settle();
    expect(cancelled).toBe(1);
    expect(screen.getByTestId('handoff-spark').hidden).toBe(true);
    expect([...live().querySelectorAll('p')].map((p) => p.textContent)).toEqual(['main to a: Brief']);
    vi.restoreAllMocks();
  });

  it('announces in the current language', async () => {
    emulateReducedMotion('reduce');
    setLang('id');
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'msg.report', 'a', 'b'));
    queue.push(handoff(2, 'start', 'a', 'b'));
    await settle(HOLD_MS + 30);
    expect([...live().querySelectorAll('p')].map((p) => p.textContent)).toEqual(['a ke b: Laporan', 'a ke b: Mulai']);
  });
});
