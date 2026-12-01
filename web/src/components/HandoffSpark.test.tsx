import { act, render, screen } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import type { ComponentChildren } from 'preact';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { setLang } from '../i18n';
import { createHandoffQueue, type Handoff } from '../state/handoffQueue';
import { WireGeometryContext, type WireGeometry } from '../state/wireGeometry';
import { emulateReducedMotion, loadStyles, srcFile } from '../test/dom';
import { msgEvent, syncStore } from '../test/messages';
import { HandoffSpark } from './HandoffSpark';
import { MessageStream } from './MessageStream';

// message-stream › Hand-off animation, Reduced motion (tasks 3.2 to 3.4; FR-43, NFR-09).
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
  proto.animate = function (this: Element, frames: Keyframe[], options: { duration: number }) {
    let finish!: () => void;
    const finished = new Promise<void>((resolve) => (finish = resolve));
    plays.push({ kind: this.getAttribute('data-kind'), frames, duration: options.duration, finish });
    return { finished, cancel: finish };
  };
});
afterEach(() => {
  proto.animate = original;
});

const settle = () => act(() => new Promise<void>((r) => setTimeout(r, 0)));
/** Finishes the play at index i, then lets the pump move on. */
const finish = async (i: number) => {
  plays[i]!.finish();
  await settle();
};

const A = { x: 10, y: 20 };
const B = { x: 110, y: 20 };
const geometry: WireGeometry = { path: (from, to) => (from === 'ghost' || to === 'ghost' ? null : [A, B]) };
const wrap = (children: ComponentChildren) => <WireGeometryContext.Provider value={geometry}>{children}</WireGeometryContext.Provider>;
const handoff = (n: number, kind: string, from = 'main', to = 'a'): Handoff => ({ id: String(n), kind, from, to, via: '' });
const live = () => screen.getByTestId('stream-live');

describe('HandoffSpark', () => {
  it('plays a hand-off along the wire from the sender to the receiver', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} />));
    const spark = screen.getByTestId('handoff-spark');
    expect(spark.hidden).toBe(true);
    queue.push(handoff(1, 'msg.report', 'a', 'main'));
    await settle();
    expect(plays).toHaveLength(1);
    expect(plays[0]!.kind).toBe('report');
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
    render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'msg.brief'));
    queue.push(handoff(2, 'msg.report'));
    await settle();
    // Only the first is playing; the second waits for it to end.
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
    render(wrap(<HandoffSpark queue={queue} />));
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

  it('shortens each play when many are waiting', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'msg.brief'));
    await settle();
    for (let n = 2; n < 10; n++) queue.push(handoff(n, 'msg.brief'));
    await finish(0);
    expect(plays[0]!.duration).toBe(700);
    expect(plays[1]!.duration).toBe(350);
  });

  it('skips silently when a card is not rendered, and goes on to the next', async () => {
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'msg.brief', 'main', 'ghost'));
    queue.push(handoff(2, 'msg.report', 'a', 'main'));
    await settle();
    expect(plays.map((p) => p.kind)).toEqual(['report']);
    expect(live().textContent).toBe('');
  });

  it('skips where the browser has no Web Animations API', async () => {
    delete proto.animate;
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'msg.brief'));
    await settle();
    expect(queue.size).toBe(0);
  });

  it('stops and cancels when it leaves the page', async () => {
    const queue = createHandoffQueue();
    const { unmount } = render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'msg.brief'));
    await settle();
    unmount();
    queue.push(handoff(2, 'msg.brief'));
    await settle();
    expect(plays).toHaveLength(1);
  });

  it('Reduced motion enabled: animates nothing and announces sender, receiver, and kind', async () => {
    emulateReducedMotion('reduce');
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'msg.brief', 'main', 'explore-1'));
    await settle();
    expect(plays).toHaveLength(0);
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

  it('announces in the current language', async () => {
    emulateReducedMotion('reduce');
    setLang('id');
    const queue = createHandoffQueue();
    render(wrap(<HandoffSpark queue={queue} />));
    queue.push(handoff(1, 'msg.report', 'a', 'b'));
    await settle();
    expect(live().textContent).toBe('a ke b: Laporan');
  });

  it('is a polite live region and hides the spark from assistive technology', () => {
    render(<HandoffSpark queue={createHandoffQueue()} />);
    expect(live().getAttribute('role')).toBe('status');
    expect(live().getAttribute('aria-live')).toBe('polite');
    expect(screen.getByTestId('handoff-spark').closest('[aria-hidden="true"]')).not.toBeNull();
  });

  it('hides the spark layer under reduced motion in the stylesheet as well', () => {
    emulateReducedMotion('reduce');
    loadStyles();
    const style = document.createElement('style');
    style.setAttribute('data-test-css', '');
    style.textContent = srcFile('components/stream.css');
    document.head.appendChild(style);
    render(<HandoffSpark queue={createHandoffQueue()} />);
    expect(getComputedStyle(document.querySelector('.sw-spark-layer')!).display).toBe('none');
  });
});

describe('MessageStream with HandoffSpark', () => {
  const setup = () => {
    const store = syncStore();
    const queue = createHandoffQueue();
    render(wrap(<MessageStream store={store} queue={queue} changeId="" />));
    return { store, queue };
  };

  it('a message that arrives plays from its sender to its receiver', async () => {
    const { store } = setup();
    act(() => store.apply(msgEvent(1, 'brief', { at: Date.now() })));
    await settle();
    expect(plays.map((p) => p.kind)).toEqual(['brief']);
  });

  it('Two messages at once: a brief and a report in one batch play in order, not overlapping', async () => {
    const { store } = setup();
    act(() => store.applyAll([msgEvent(1, 'brief', { at: Date.now() }), msgEvent(2, 'report', { from: 'explore-1', to: 'main', at: Date.now() })]));
    await settle();
    expect(plays.map((p) => p.kind)).toEqual(['brief']);
    await finish(0);
    expect(plays.map((p) => p.kind)).toEqual(['brief', 'report']);
  });

  it('Replay by click and by Enter plays the message\'s hand-off again', async () => {
    const { store } = setup();
    act(() => store.apply(msgEvent(1, 'relay', { at: Date.now() - 60_000, via: 'v' })));
    await settle();
    expect(plays).toHaveLength(0); // old: not played on arrival
    await userEvent.click(screen.getByTestId('message'));
    await settle();
    expect(plays.map((p) => p.kind)).toEqual(['relay']);
    await finish(0);
    screen.getByTestId('message').focus();
    await userEvent.keyboard('{Enter}');
    await settle();
    expect(plays.map((p) => p.kind)).toEqual(['relay', 'relay']);
  });

  it('Reduced motion: a new message is announced and no spark plays', async () => {
    emulateReducedMotion('reduce');
    const { store } = setup();
    act(() => store.apply(msgEvent(1, 'followup', { from: 'main', to: 'explore-1', at: Date.now() })));
    await settle();
    expect(plays).toHaveLength(0);
    expect(live().textContent).toBe('main to explore-1: Follow-up');
  });
});
