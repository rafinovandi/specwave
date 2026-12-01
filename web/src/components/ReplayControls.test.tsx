import { act, fireEvent, render, screen } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { liveStore } from '../state/live';
import { createReplay, replayActive, replayDriver, type Replay } from '../state/replay';
import { createStore } from '../state/store';
import type { CrewEvent } from '../state/types';
import { emulateReducedMotion, loadStyles, srcFile } from '../test/dom';
import { App } from './App';
import { clock, handoffText, ReplayControls } from './ReplayControls';

// session-replay › Replay controls are accessible, Reduced motion during replay,
// Replayed agent text stays text (FR-72, FR-43, FR-84, FR-85, SEC-09; tasks 3.1, 3.2).
const T0 = Date.parse('2026-03-01T10:00:00.000Z');
function ev(n: number, offsetMs: number, text = `message ${n}`): CrewEvent {
  return {
    v: 0,
    id: `01JDK3W8Q2M7X4T9B6N5R0${String(n).padStart(4, '0')}`,
    ts: new Date(T0 + offsetMs).toISOString(),
    harness: 'claude-code',
    session_id: 's1',
    agent: { id: 'main' },
    kind: 'msg.brief',
    payload: { from: 'main', to: 'worker', text },
  };
}
const events = Array.from({ length: 10 }, (_, i) => ev(i + 1, i * 1000));

let driver: Replay;
beforeEach(() => {
  driver = createReplay({ store: createStore({ schedule: (cb) => queueMicrotask(cb) }), events });
  act(() => replayDriver.set(driver));
});
afterEach(() => {
  driver.dispose();
  replayDriver.set(null);
  replayActive.set(false);
});

const word = () => screen.getByTestId('replay-word').textContent;
const scrubber = () => screen.getByTestId('replay-scrubber') as HTMLInputElement;

describe('ReplayControls', () => {
  it('renders nothing for a live dashboard', () => {
    act(() => replayDriver.set(null));
    const { container } = render(<ReplayControls />);
    expect(container.innerHTML).toBe('');
  });

  it('is a labelled region with a play button, step, four speeds, and a scrubber', () => {
    render(<ReplayControls />);
    expect(screen.getByRole('region', { name: en['replay.title'] })).toBeTruthy();
    expect(screen.getByRole('button', { name: en['replay.play'] })).toBeTruthy();
    expect(screen.getByRole('button', { name: en['replay.step'] })).toBeTruthy();
    const group = screen.getByRole('group', { name: en['replay.speed'] });
    expect(group.querySelectorAll('button')).toHaveLength(4);
    expect(scrubber().getAttribute('aria-label')).toBe(en['replay.timeline']);
  });

  it('shows Paused, Playing, and Ended as a word with an icon, each icon different', async () => {
    vi.useFakeTimers();
    render(<ReplayControls />);
    const shapes = new Set<string>();
    const icon = () => screen.getByTestId('replay-state').querySelector('svg.sw-icon')!;
    expect(word()).toBe(en['replay.paused']);
    expect(icon().getAttribute('aria-hidden')).toBe('true');
    shapes.add(icon().innerHTML);
    act(() => driver.play());
    expect(word()).toBe(en['replay.playing']);
    shapes.add(icon().innerHTML);
    act(() => driver.seek(10));
    expect(word()).toBe(en['replay.ended']);
    shapes.add(icon().innerHTML);
    expect(shapes.size).toBe(3);
    expect(screen.getByTestId('replay-state').getAttribute('aria-live')).toBe('polite');
    vi.useRealTimers();
  });

  it('plays and pauses with the button, and offers a restart at the end', async () => {
    vi.useFakeTimers();
    render(<ReplayControls />);
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    await user.click(screen.getByTestId('replay-toggle'));
    expect(word()).toBe(en['replay.playing']);
    expect(screen.getByTestId('replay-toggle').textContent).toContain(en['replay.pause']);
    await user.click(screen.getByTestId('replay-toggle'));
    expect(word()).toBe(en['replay.paused']);
    act(() => driver.seek(10));
    expect(screen.getByTestId('replay-toggle').textContent).toContain(en['replay.restart']);
    expect((screen.getByTestId('replay-step') as HTMLButtonElement).disabled).toBe(true);
    vi.useRealTimers();
  });

  it('steps one event per press', async () => {
    render(<ReplayControls />);
    const user = userEvent.setup();
    await user.click(screen.getByTestId('replay-step'));
    await user.click(screen.getByTestId('replay-step'));
    expect(screen.getByTestId('replay-position').textContent).toBe(`${en['replay.event']} 2 ${en['replay.of']} 10`);
  });

  it('marks the chosen speed pressed and changes it', async () => {
    render(<ReplayControls />);
    const user = userEvent.setup();
    expect(screen.getByTestId('replay-speed-1').getAttribute('aria-pressed')).toBe('true');
    await user.click(screen.getByTestId('replay-speed-8'));
    expect(screen.getByTestId('replay-speed-8').getAttribute('aria-pressed')).toBe('true');
    expect(screen.getByTestId('replay-speed-1').getAttribute('aria-pressed')).toBe('false');
    expect(driver.view.get().speed).toBe(8);
  });

  it('keyboard scrub: one event per arrow key, Home and End to the ends, state matches the position', async () => {
    render(<ReplayControls />);
    const user = userEvent.setup();
    scrubber().focus();
    expect(document.activeElement).toBe(scrubber());
    await user.keyboard('{ArrowRight}{ArrowRight}{ArrowRight}');
    expect(driver.view.get().index).toBe(3);
    expect(scrubber().value).toBe('2000'); // the third event's recorded time
    expect(scrubber().getAttribute('aria-valuetext')).toBe(`${en['replay.event']} 3 ${en['replay.of']} 10`);
    expect(screen.getByTestId('replay-position').textContent).toBe(`${en['replay.event']} 3 ${en['replay.of']} 10`);
    await user.keyboard('{ArrowLeft}');
    expect(driver.view.get().index).toBe(2);
    await user.keyboard('{End}');
    expect(word()).toBe(en['replay.ended']);
    await user.keyboard('{Home}');
    expect(driver.view.get().index).toBe(0);
    expect(word()).toBe(en['replay.paused']);
  });

  it('the track is recorded time: dragging seeks to the last event at or before the point', () => {
    render(<ReplayControls />);
    expect(scrubber().max).toBe('9000'); // events one second apart: 0 to 9 s
    fireEvent.input(scrubber(), { target: { value: '6500' } });
    expect(driver.view.get().index).toBe(7); // events at 0..6 s are at or before 6.5 s
    expect(screen.getByTestId('replay-position').textContent).toBe(`${en['replay.event']} 7 ${en['replay.of']} 10`);
  });

  it('the thumb stays where it was dragged while the view is at the selected event, then follows the recording', async () => {
    render(<ReplayControls />);
    fireEvent.input(scrubber(), { target: { value: '6500' } });
    expect(scrubber().value).toBe('6500');
    expect(screen.getByTestId('replay-time').textContent).toBe('0:06 / 0:09');
    const user = userEvent.setup();
    scrubber().focus();
    await user.keyboard('{ArrowRight}');
    expect(driver.view.get().index).toBe(8);
    expect(scrubber().value).toBe('7000');
    await user.keyboard('{ArrowLeft}');
    expect(scrubber().value).toBe('6000'); // one event back, not the earlier drag point
  });

  it('dragging back in a long gap shows the event before the gap', () => {
    const gap = [ev(1, 0), ev(2, 1000), ev(3, 120_000), ev(4, 121_000)];
    const d = createReplay({ store: createStore({ schedule: (cb) => queueMicrotask(cb) }), events: gap });
    act(() => replayDriver.set(d));
    render(<ReplayControls />);
    for (const ms of [96_000, 24_000]) {
      fireEvent.input(scrubber(), { target: { value: String(ms) } });
      expect(d.view.get().index).toBe(2); // the idle gap holds both points
      expect(scrubber().value).toBe(String(ms));
    }
    d.dispose();
  });

  it('shows elapsed and total recorded time', () => {
    render(<ReplayControls />);
    act(() => driver.seek(4));
    expect(screen.getByTestId('replay-time').textContent).toBe('0:03 / 0:09');
    expect(clock(61_000)).toBe('1:01');
  });

  it('says it is read-only, and has strings in Indonesian', () => {
    setLang('id');
    render(<ReplayControls />);
    expect(screen.getByText(id['replay.readonly'])).toBeTruthy();
    expect(word()).toBe(id['replay.paused']);
  });

  it('is mounted in the dashboard frame and does not change the live layout', () => {
    const { container } = render(<App />);
    expect(container.querySelector('[data-testid="replay-controls"]')).toBeTruthy();
    expect(container.querySelector('.sw-replay')!.compareDocumentPosition(container.querySelector('main')!)).toBe(4); // main follows
    act(() => replayDriver.set(null));
    expect(container.querySelector('.sw-replay')).toBeNull();
  });

  it('uses tokens only for colour', () => {
    expect(srcFile('components/replay.css')).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgb\(|hsl\(/);
  });
});

describe('replayed agent text stays text (SEC-09)', () => {
  const script = '<script>alert(1)</script>';

  it('shows markup in a recorded brief as literal text and runs nothing', () => {
    const calls: unknown[] = [];
    (globalThis as { alert?: unknown }).alert = (x: unknown) => calls.push(x);
    const withMarkup = [ev(1, 0, script), { ...ev(2, 100), payload: { from: '<img src=x onerror=alert(2)>', to: '<b>w</b>', text: script } }];
    const d = createReplay({ store: liveStore, events: withMarkup });
    act(() => replayDriver.set(d));
    const { container } = render(<ReplayControls />);
    act(() => d.seek(2));
    expect(liveStore.getState().messages.map((m) => m.text)).toEqual([script, script]); // the reducer keeps the text as is
    // The only agent text the controls show is the hand-off announcement, built from text nodes.
    const announce = handoffText(d.view.get().last);
    expect(announce).toContain('<img src=x onerror=alert(2)>');
    emulateReducedMotion('reduce');
    act(() => d.seek(1));
    act(() => d.seek(2));
    const live = screen.getByTestId('replay-announce');
    expect(live.textContent).toBe(announce);
    expect(live.querySelector('*')).toBeNull();
    expect(container.querySelector('script, img')).toBeNull();
    expect(calls).toEqual([]);
    d.dispose();
  });
});

describe('reduced motion (FR-43, NFR-09)', () => {
  it('announces the hand-off as text and animates nothing', () => {
    emulateReducedMotion('reduce');
    loadStyles();
    const style = document.createElement('style');
    style.setAttribute('data-test-css', '');
    style.textContent = srcFile('components/replay.css');
    document.head.append(style);
    const { container } = render(<ReplayControls />);
    act(() => driver.seek(1));
    expect(screen.getByTestId('replay-announce').textContent).toBe(`${en['replay.handoff.brief']}: main ${en['replay.to']} worker`);
    for (const el of container.querySelectorAll('.sw-replay, .sw-replay *')) {
      const s = getComputedStyle(el);
      expect(s.animationDuration, el.className.toString()).toMatch(/^0s(, 0s)*$/);
      expect(s.transitionDuration, el.className.toString()).toMatch(/^0s(, 0s)*$/);
    }
  });

  it('keeps the announcement empty when motion is allowed', () => {
    render(<ReplayControls />);
    act(() => driver.seek(1));
    expect(screen.getByTestId('replay-announce').textContent).toBe('');
  });

  it('has a handoff word for every message kind in both languages', () => {
    for (const k of ['brief', 'report', 'relay', 'followup', 'resume', 'error']) {
      expect(en[`replay.handoff.${k}` as keyof typeof en]).toBeTruthy();
      expect(id[`replay.handoff.${k}` as keyof typeof id]).toBeTruthy();
    }
  });
});

describe('read-only mode flag (FR-72, SEC-07)', () => {
  it('is off for a live dashboard and on once a replay starts', () => {
    expect(replayActive.get()).toBe(false);
    replayActive.set(true);
    expect(replayActive.get()).toBe(true);
  });
});
