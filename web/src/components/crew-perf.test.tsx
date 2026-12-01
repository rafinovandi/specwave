import { render } from '@testing-library/preact';
import { performance } from 'node:perf_hooks';
import { describe, expect, it } from 'vitest';
import { agent, change, stateOf } from '../test/crew';
import { buildCrew } from './crew-model';
import { CrewCanvasView } from './CrewCanvas';

// crew-canvas › task 5.3 (NFR-02): 50 agents keep a layout update inside one 60 Hz frame (16.7 ms).
// The model is a pure function, so it is timed without a DOM; the browser-side cost is measured in
// web/e2e/specs/add-crew-canvas.spec.ts.
function crowd(n: number) {
  const agents = [agent('main')];
  for (let i = 1; i <= n; i++) {
    const nested = i % 5 === 0;
    agents.push(
      agent(`a${i}`, {
        type: `role-${i % 9}`,
        change_id: i % 3 === 0 ? '' : `c${i % 4}`,
        parent_id: nested ? `a${i - 1}` : 'main',
        parent_source: i % 2 === 0 ? 'inferred' : 'explicit',
        activity: `Working on step ${i}`,
        started_at: new Date(Date.UTC(2026, 10, 30, 10, 0, i)).toISOString(),
      }),
    );
  }
  return stateOf({ agents, changes: [0, 1, 2, 3].map((i) => change(`c${i}`, { order: i })) });
}

const median = (xs: number[]) => [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)]!;
const time = (fn: () => void, runs = 31) => {
  fn(); // warm up
  const xs: number[] = [];
  for (let i = 0; i < runs; i++) {
    const t0 = performance.now();
    fn();
    xs.push(performance.now() - t0);
  }
  return median(xs);
};

describe('crew canvas at 50 agents', () => {
  it('builds the layout model in under one frame', () => {
    const s = crowd(50);
    const ms = time(() => buildCrew(s));
    console.log(`buildCrew(50 agents): median ${ms.toFixed(3)} ms`);
    expect(buildCrew(s).order).toHaveLength(51);
    expect(ms).toBeLessThan(16);
  });

  it('builds the layout model for the 512-agent cap within a few frames', () => {
    const s = crowd(512);
    const ms = time(() => buildCrew(s), 11);
    console.log(`buildCrew(512 agents): median ${ms.toFixed(3)} ms`);
    expect(ms).toBeLessThan(50);
  });

  it('renders 50 cards and 50 wires, and an activity-only update keeps the same elements', () => {
    const s = crowd(50);
    const { rerender } = render(<CrewCanvasView state={s} />);
    const before = [...document.querySelectorAll('[data-testid="agent-card"]')];
    expect(before).toHaveLength(51);
    expect(document.querySelectorAll('[data-testid="wire"]')).toHaveLength(50);
    const next = { ...s, agents: Object.assign(Object.create(null), s.agents) };
    for (const id of Object.keys(next.agents)) next.agents[id] = { ...next.agents[id]!, activity: 'changed' };
    const t0 = performance.now();
    rerender(<CrewCanvasView state={next} />);
    console.log(`re-render of 50 changed cards (happy-dom): ${(performance.now() - t0).toFixed(1)} ms`);
    const after = [...document.querySelectorAll('[data-testid="agent-card"]')];
    expect(after.every((el, i) => el === before[i])).toBe(true);
  });
});
