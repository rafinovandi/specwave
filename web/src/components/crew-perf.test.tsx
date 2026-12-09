import { render } from '@testing-library/preact';
import { performance } from 'node:perf_hooks';
import { describe, expect, it } from 'vitest';
import { agent, change, group, message, stateOf } from '../test/crew';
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

// crew-card-liveliness › Running cards animate (FR-30, NFR-02): twenty agents all running, with run
// sub-cards, a footer, and facts on each, render within the existing budget. CSS does not run in
// happy-dom, so this guards render work; the browser-side idle cost is traced in
// web/e2e/specs/crew-card-liveliness.spec.ts.
describe('crew canvas with twenty running agents', () => {
  function fanout20() {
    const agents = [agent('main', { status: 'done' })];
    const messages = [];
    for (let i = 1; i <= 20; i++) {
      agents.push(
        agent(`a${i}`, {
          type: `role-${i % 4}`,
          group: `g${i % 4}`,
          change_id: 'c0',
          activity: `Working on step ${i}`,
          files: [`/r/f${i}.go`, `/r/g${i}.go`],
          started_at: new Date(Date.UTC(2026, 10, 30, 10, 0, i)).toISOString(),
        }),
      );
      messages.push(message(`m${i}`, 'main', `a${i}`, `Do step ${i}`));
    }
    const groups = [0, 1, 2, 3].map((g) => {
      const members = agents.filter((a) => a.group === `g${g}`).map((a) => a.id);
      return group(`g${g}`, members, { type: `role-${g}`, latest: members[members.length - 1]! });
    });
    return stateOf({ agents, groups, messages, changes: [change('c0', { completed_tasks: 3, total_tasks: 10 })] });
  }

  it('builds the model and counts in well under a frame', () => {
    const s = fanout20();
    const ms = time(() => buildCrew(s));
    console.log(`buildCrew(20 running agents in 4 run groups): median ${ms.toFixed(3)} ms`);
    expect(ms).toBeLessThan(16);
    const m = buildCrew(s);
    expect(m.cards.get('g1')!.runKeys).toHaveLength(5);
    expect(m.order.length).toBe(1 + 4 + 20);
  });

  it('renders every card and sub-card once, and an activity-only update keeps the same elements', () => {
    const s = fanout20();
    const { rerender } = render(<CrewCanvasView state={s} />);
    expect(document.querySelectorAll('[data-testid="run-card"]')).toHaveLength(20);
    expect(document.querySelectorAll('[data-testid="agent-card"]')).toHaveLength(5);
    expect(document.querySelector('[data-testid="crew-counts"]')!.textContent).toBe('20 running · 0 blocked · 21 agents');
    const before = [...document.querySelectorAll('[data-testid="agent-card"], [data-testid="run-card"]')];
    const next = { ...s, agents: Object.assign(Object.create(null), s.agents) };
    for (const id of Object.keys(next.agents)) next.agents[id] = { ...next.agents[id]!, activity: 'changed' };
    const t0 = performance.now();
    rerender(<CrewCanvasView state={next} />);
    console.log(`re-render of 20 running agents (happy-dom): ${(performance.now() - t0).toFixed(1)} ms`);
    const after = [...document.querySelectorAll('[data-testid="agent-card"], [data-testid="run-card"]')];
    expect(after.every((el, i) => el === before[i])).toBe(true);
  });

  it('the running animations are CSS only: no requestAnimationFrame or animate() in the card components', async () => {
    const { readFileSync } = await import('node:fs');
    const { join } = await import('node:path');
    for (const f of ['AgentCard.tsx', 'RunCard.tsx']) {
      expect(readFileSync(join(import.meta.dirname, f), 'utf8'), f).not.toMatch(/requestAnimationFrame|animate\(/);
    }
  });
});
