// workflow-runs › the crew canvas group card (add-workflow-runs, FR-36,
// FR-37, FR-84, FR-85, NFR-09, SEC-09), tasks 5.1 and 5.2.
import { render, screen, within } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { State } from '../state/types';
import { agent, group, stateOf, workflow } from '../test/crew';
import { emulateReducedMotion, loadStyles, resetMedia } from '../test/dom';
import { CrewCanvasView } from './CrewCanvas';
import { buildCrew, workflowKey } from './crew-model';

const runCards = () => screen.queryAllByTestId('workflow-card');
const agentCards = () => screen.queryAllByTestId('agent-card');
const wire = (to: string) => screen.queryAllByTestId('wire').find((w) => w.getAttribute('data-to') === to);

afterEach(() => {
  vi.restoreAllMocks();
  resetMedia();
});

/** main, a running workflow run review-changes with members, and one ordinary sub-agent. */
function withRun(members: { id: string; link: 'explicit' | 'inferred' }[], over: Parameters<typeof workflow>[2] = {}): State {
  return stateOf({
    agents: [
      agent('main'),
      agent('planner', { type: 'planner' }),
      ...members.map((m) =>
        agent(m.id, { type: 'workflow-subagent', parent_source: 'unknown', workflow_run: 'wf_1', workflow_link: m.link }),
      ),
    ],
    workflows: [workflow('wf_1', members.map((m) => m.id), { name: 'review-changes', ...over })],
  });
}

const three = [
  { id: 'a1', link: 'inferred' as const },
  { id: 'a2', link: 'explicit' as const },
  { id: 'a3', link: 'explicit' as const },
];

describe('workflow run model', () => {
  it('hangs the run under its launcher and its members under the run, linked as the projection says', () => {
    const m = buildCrew(withRun(three));
    const run = m.cards.get(workflowKey('wf_1'))!;
    expect(run.workflow?.run_id).toBe('wf_1');
    expect(run.parent).toBe('main');
    expect(run.link).toBe('explicit');
    expect(run.children).toEqual(['a1', 'a2', 'a3']);
    expect(m.cards.get('a1')!.link).toBe('inferred');
    expect(m.cards.get('a2')!.link).toBe('explicit');
    expect(m.cards.get('planner')!.parent).toBe('main');
  });

  it('a collapsed run hides its members and their wires, and keeps itself', () => {
    const m = buildCrew(withRun(three), new Set([workflowKey('wf_1')]));
    expect(m.cards.has(workflowKey('wf_1'))).toBe(true);
    expect(['a1', 'a2', 'a3'].some((k) => m.cards.has(k))).toBe(false);
    expect(m.edges.some((e) => e.from === workflowKey('wf_1'))).toBe(false);
    expect(m.cards.get(workflowKey('wf_1'))!.members).toHaveLength(3);
  });

  it('a run member never joins a run group card; the group keeps its other members', () => {
    const s = withRun([{ id: 'a1', link: 'inferred' }]);
    s.agents['a1'] = { ...s.agents['a1']!, group: 'a1' };
    s.agents['b1'] = agent('b1', { type: 'workflow-subagent', group: 'a1' });
    s.groups['a1'] = group('a1', ['a1', 'b1'], { type: 'workflow-subagent' });
    const m = buildCrew(s);
    expect(m.cards.get('a1')!.parent).toBe(workflowKey('wf_1'));
    expect(m.cards.get('b1')!.members.map((x) => x.id)).toEqual(['b1']);
    expect(m.cards.get('b1')!.parent).toBe('main');
  });

  it('an agent naming a run that is not projected stays an ordinary sub-agent', () => {
    const s = stateOf({ agents: [agent('main'), agent('a1', { workflow_run: 'wf_gone', workflow_link: 'explicit' })] });
    const m = buildCrew(s);
    expect(m.cards.get('a1')!.parent).toBe('main');
    expect(m.cards.has(workflowKey('wf_gone'))).toBe(false);
  });
});

describe('WorkflowCard', () => {
  it('Running run with three members: name, "Running" with its icon, "3 agents", three agent cards under it', () => {
    render(<CrewCanvasView state={withRun(three)} />);
    expect(runCards()).toHaveLength(1);
    const card = runCards()[0]!;
    expect(within(card).getByTestId('workflow-name').textContent).toBe('review-changes');
    const badge = within(card).getByTestId('status-badge');
    expect(badge.textContent).toBe('Running');
    expect(badge.querySelector('svg')).not.toBeNull();
    expect(within(card).getByTestId('workflow-members').textContent).toBe('3 agents');
    const members = agentCards().filter((c) => ['a1', 'a2', 'a3'].includes(c.dataset.agent!));
    expect(members).toHaveLength(3);
    for (const c of members) expect(Number(c.getAttribute('aria-level'))).toBe(Number(card.getAttribute('aria-level')) + 1);
  });

  it('Failed run: the word "Failed" with its icon, never colour alone, and its error as text', () => {
    render(<CrewCanvasView state={withRun([], { status: 'failed', error: 'Script check failed' })} />);
    const card = runCards()[0]!;
    const badge = within(card).getByTestId('status-badge');
    expect(badge.textContent).toBe('Failed');
    expect(badge.querySelector('svg')).not.toBeNull();
    expect(within(card).getByTestId('workflow-members').textContent).toBe('0 agents');
    expect(within(card).getByTestId('workflow-error').textContent).toBe('Script check failed');
  });

  it('unknown and done statuses read as words', () => {
    const { rerender } = render(<CrewCanvasView state={withRun([{ id: 'a1', link: 'explicit' }], { status: 'unknown' })} />);
    expect(within(runCards()[0]!).getByTestId('status-badge').textContent).toBe('Unknown');
    expect(within(runCards()[0]!).getByTestId('workflow-members').textContent).toBe('1 agent');
    rerender(<CrewCanvasView state={withRun([{ id: 'a1', link: 'explicit' }], { status: 'done' })} />);
    expect(within(runCards()[0]!).getByTestId('status-badge').textContent).toBe('Done');
  });

  it('Markup in a workflow name: shown literally, no element created (SEC-09)', () => {
    const evil = '<img src=x onerror=alert(1)>';
    render(<CrewCanvasView state={withRun([], { name: evil, summary: '<b>bold</b>', status: 'failed', error: '<script>x</script>' })} />);
    const card = runCards()[0]!;
    expect(within(card).getByTestId('workflow-name').textContent).toBe(evil);
    expect(card.querySelector('img, script, p b')).toBeNull();
    expect(document.querySelector('img[src="x"]')).toBeNull();
  });

  it('inferred member links are drawn dashed, explicit ones solid', () => {
    render(<CrewCanvasView state={withRun(three)} />);
    expect(wire('a1')!.getAttribute('data-link')).toBe('inferred');
    expect(wire('a1')!.getAttribute('stroke-dasharray')).toBe('6 5');
    expect(wire('a2')!.getAttribute('data-link')).toBe('explicit');
    expect(wire('a2')!.getAttribute('stroke-dasharray')).toBeNull();
    expect(wire(workflowKey('wf_1'))!.getAttribute('data-from')).toBe('main');
  });

  it('Keyboard expand: Enter toggles the members and focus stays on the card', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={withRun(three)} />);
    const card = runCards()[0]!;
    card.focus();
    expect(card.getAttribute('aria-expanded')).toBe('true');
    await user.keyboard('{Enter}');
    expect(runCards()[0]!.getAttribute('aria-expanded')).toBe('false');
    expect(agentCards().some((c) => ['a1', 'a2', 'a3'].includes(c.dataset.agent!))).toBe(false);
    expect(document.activeElement).toBe(runCards()[0]);
    await user.keyboard('{Enter}');
    expect(runCards()[0]!.getAttribute('aria-expanded')).toBe('true');
    expect(agentCards().filter((c) => ['a1', 'a2', 'a3'].includes(c.dataset.agent!))).toHaveLength(3);
    expect(document.activeElement).toBe(runCards()[0]);
    // The card never opens the agent detail panel.
    expect(screen.queryByTestId('agent-detail')).toBeNull();
  });

  it('a click toggles too', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={withRun(three)} />);
    await user.click(runCards()[0]!);
    expect(runCards()[0]!.getAttribute('aria-expanded')).toBe('false');
  });

  it('Reduced motion: a member joining a run appears without animation', () => {
    emulateReducedMotion('reduce');
    loadStyles();
    const s = withRun([{ id: 'a1', link: 'inferred' }]);
    const { rerender } = render(<CrewCanvasView state={s} />);
    const more = withRun([
      { id: 'a1', link: 'inferred' },
      { id: 'a2', link: 'inferred' },
    ]);
    rerender(<CrewCanvasView state={more} />);
    const joined = agentCards().find((c) => c.dataset.agent === 'a2')!;
    for (const el of [joined, runCards()[0]!]) {
      const st = getComputedStyle(el);
      expect(st.animationDuration).toMatch(/^0s(, 0s)*$/);
      expect(st.transitionDuration).toMatch(/^0s(, 0s)*$/);
    }
  });

  it('the run card animates like an agent card when motion is allowed (control case)', () => {
    loadStyles();
    render(<CrewCanvasView state={withRun(three)} />);
    expect(getComputedStyle(runCards()[0]!).animationDuration).toBe('180ms');
  });
});
