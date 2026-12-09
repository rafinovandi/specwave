import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { latestPrompt, rebuildPrompt, trackPrompts } from './command';
import { createHandoffQueue, feedHandoffs } from './handoffQueue';
import { createReplay, replayActive, replayDriver } from './replay';
import { createStore } from './store';
import type { CrewEvent } from './types';

// session-replay › Hand-offs play during playback (FR-72, FR-43, FR-45): the bundled demo, whose recorded time is days old.
const demo = readFileSync(join(import.meta.dirname, '../../../testdata/sessions/demo.events.jsonl'), 'utf8')
  .split('\n')
  .filter((l) => l.trim() !== '')
  .map((l) => JSON.parse(l) as CrewEvent);

function setup(speed: 1 | 2 | 4 | 8 = 1) {
  replayActive.set(true);
  const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
  const queue = createHandoffQueue();
  feedHandoffs(store, queue);
  trackPrompts(store);
  const replay = createReplay({ store, events: demo, speed, onSeek: (shown) => rebuildPrompt(shown) });
  return { store, queue, replay };
}

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  vi.useRealTimers();
  replayDriver.set(null);
  replayActive.set(false);
  latestPrompt.set(null);
});

describe('the demo, played', () => {
  it('Demo playback: reaching the first brief walks a hand-off although the recorded time is days in the past', () => {
    const { queue, replay } = setup();
    replay.play();
    vi.advanceTimersByTime(10 * 60_000);
    const kinds = queue.drain().map((h) => h.kind);
    expect(kinds.length).toBeGreaterThan(0);
    // The demo's spawns and stops each have their brief and report, so they play once, under the message's kind.
    expect(kinds).toContain('msg.brief');
    expect(kinds).toContain('msg.report');
    expect(kinds).not.toContain('start');
  });

  it('Step onto a start: the applied agent.spawn plays from its parent to the new agent', () => {
    const { queue, replay } = setup();
    const at = demo.findIndex((e) => e.kind === 'agent.spawn');
    expect(at).toBeGreaterThan(0);
    replay.seek(at);
    queue.drain();
    replay.step();
    expect(queue.drain().map((h) => [h.kind, h.to])).toEqual([['start', demo[at]!.agent!.id]]);
  });

  it('Scrub plays nothing: dragging forward over the whole demo plays no hand-off and shows the last prompt as history', () => {
    const { queue, replay } = setup();
    replay.seek(demo.length);
    expect(queue.size).toBe(0);
    expect(latestPrompt.get()).toMatchObject({ fresh: false });
    replay.seek(0);
    expect(queue.size).toBe(0);
    expect(latestPrompt.get()).toBeNull();
  });

  it('Faster speed: at 8x the backlog still never holds more than 20', () => {
    const { queue, replay } = setup(8);
    replay.seek(0);
    replay.play();
    let most = 0;
    for (let i = 0; i < 400; i++) {
      vi.advanceTimersByTime(250);
      most = Math.max(most, queue.size);
    }
    expect(most).toBeLessThanOrEqual(20);
  });

  it('a prompt that plays is fresh, and one reached by a scrub is history', () => {
    const { replay } = setup();
    const at = demo.findIndex((e) => e.kind === 'note' && (e.payload as { type?: string }).type === 'user_prompt');
    expect(at).toBeGreaterThanOrEqual(0);
    replay.seek(at);
    replay.step();
    expect(latestPrompt.get()?.fresh).toBe(true);
    replay.seek(0);
    replay.seek(demo.length);
    expect(latestPrompt.get()?.fresh).toBe(false);
  });
});
