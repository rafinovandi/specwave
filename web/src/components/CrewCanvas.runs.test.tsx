import { act, cleanup, render, screen, waitFor, within } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { chooseLang, setLang } from '../i18n';
import { apply, emptyState } from '../state/store';
import type { CrewEvent } from '../state/types';
import { agent, change, group, message, stateOf } from '../test/crew';
import { CrewCanvasView } from './CrewCanvas';

// crew-card-liveliness › run sub-cards, crew counts, announcements (FR-30, FR-32, FR-34, FR-82, FR-84, ADR-077).
const cards = () => screen.queryAllByTestId('agent-card');
const runCards = () => screen.queryAllByTestId('run-card');
const focused = () => document.activeElement as HTMLElement;

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  setLang('en');
  localStorage.clear();
});

async function tabToTree(user: ReturnType<typeof userEvent.setup>): Promise<void> {
  for (let i = 0; i < 8 && !(document.activeElement as HTMLElement | null)?.matches('[role="treeitem"]'); i++) await user.tab();
}

/** An orchestrator and one role that ran `n` times (the last one running), optionally with a child of the last run. */
function runsState(n: number, opts: { child?: boolean } = {}) {
  const ids = Array.from({ length: n }, (_, i) => `b${i + 1}`);
  const agents = [
    agent('main', { status: 'done' }),
    ...ids.map((id, i) =>
      agent(id, {
        type: 'backend-engineer',
        group: 'b1',
        status: i === n - 1 ? 'running' : 'done',
        activity: i === n - 1 ? 'go test ./...' : '',
        started_at: `2026-11-30T10:00:${String(i + 1).padStart(2, '0')}.000Z`,
      }),
    ),
  ];
  if (opts.child) agents.push(agent('kid', { type: 'kid', parent_id: ids[n - 1]!, status: 'done', started_at: '2026-11-30T10:01:00.000Z' }));
  return stateOf({ agents, groups: [group('b1', ids, { type: 'backend-engineer', latest: ids[n - 1]! })] });
}

describe('run sub-cards on the canvas', () => {
  it('Three runs of one role: the head and three sub-cards in one stack', () => {
    render(<CrewCanvasView state={runsState(3)} />);
    expect(cards()).toHaveLength(2);
    expect(runCards().map((c) => within(c).getByTestId('run-name').textContent)).toEqual([
      'Run 1 · backend-engineer',
      'Run 2 · backend-engineer',
      'Run 3 · backend-engineer',
    ]);
    expect(runCards().map((c) => within(c).getByTestId('status-badge').textContent)).toEqual(['Done', 'Done', 'Running']);
    const stack = screen.getByTestId('agent-stack');
    expect(stack.firstElementChild).toBe(cards()[1]);
    expect(within(stack).getAllByTestId('run-card')).toHaveLength(3);
    const head = cards()[1]!;
    expect(head.querySelector('.sw-agent__name')!.textContent).toBe('backend-engineer · 3 runs');
    expect(within(head).getByTestId('agent-activity').textContent).toBe('Run 3 of 3: go test ./...');
    expect(screen.queryByTestId('earlier-runs')).toBeNull();
  });

  it('One run has no stack and no sub-card', () => {
    render(<CrewCanvasView state={stateOf({ agents: [agent('main'), agent('a', { type: 'a' })] })} />);
    expect(screen.queryByTestId('agent-stack')).toBeNull();
    expect(runCards()).toHaveLength(0);
  });

  it('More than six runs: runs 3 to 8 and one line "2 earlier runs"', () => {
    render(<CrewCanvasView state={runsState(8)} />);
    expect(runCards().map((c) => c.dataset.runIndex)).toEqual(['3', '4', '5', '6', '7', '8']);
    expect(screen.getByTestId('earlier-runs').textContent).toBe('2 earlier runs');
    cleanup();
    render(<CrewCanvasView state={runsState(7)} />);
    expect(screen.getByTestId('earlier-runs').textContent).toBe('1 earlier run');
  });

  it('the earlier-runs line is worded in Bahasa Indonesia', () => {
    chooseLang('id');
    render(<CrewCanvasView state={runsState(8)} />);
    expect(screen.getByTestId('earlier-runs').textContent).toBe('2 proses sebelumnya');
  });

  it('Keyboard reaches each run: Right to Run 1, Down to Run 2, Left back to the head', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={runsState(3)} />);
    await tabToTree(user);
    expect(focused().dataset.agent).toBe('main');
    await user.keyboard('{ArrowDown}');
    expect(focused().dataset.agent).toBe('b3'); // the head shows its latest run
    expect(focused().getAttribute('aria-level')).toBe('2');
    await user.keyboard('{ArrowRight}');
    expect(focused().dataset.key).toBe('run:b1');
    expect(focused().getAttribute('aria-level')).toBe('3');
    expect(document.getElementById(focused().getAttribute('aria-describedby')!)!.textContent).toBe('Level 3, run of backend-engineer');
    await user.keyboard('{ArrowDown}');
    expect(focused().dataset.key).toBe('run:b2');
    await user.keyboard('{ArrowLeft}');
    expect(focused().dataset.key).toBe('b1');
    await user.keyboard('{ArrowRight}{ArrowDown}{ArrowDown}');
    expect(focused().dataset.key).toBe('run:b3');
    await user.keyboard('{ArrowDown}');
    expect(focused().dataset.key).toBe('run:b3'); // the end of the tree
  });

  it('the tree keeps one tab stop with runs shown', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={runsState(3)} />);
    await tabToTree(user);
    await user.keyboard('{ArrowDown}{ArrowRight}');
    expect([...document.querySelectorAll('[role="treeitem"]')].filter((el) => (el as HTMLElement).tabIndex === 0)).toHaveLength(1);
    expect(focused().tabIndex).toBe(0);
  });

  it('Enter on a sub-card opens that run\'s detail, and Escape returns focus to the sub-card', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={runsState(3)} />);
    await tabToTree(user);
    await user.keyboard('{ArrowDown}{ArrowRight}{ArrowDown}{Enter}');
    const panel = screen.getByTestId('agent-detail');
    expect(panel.dataset.agent).toBe('b2');
    expect(document.activeElement).toBe(panel);
    expect(within(panel).getByTestId('status-badge').textContent).toBe('Done');
    expect(within(panel).queryByTestId('detail-members')).toBeNull();
    // The panel names the card that spawned the run (the orchestrator), not the head.
    expect(panel.textContent).toContain('Orchestrator');
    expect(runCards().find((c) => c.dataset.runAgent === 'b2')!.getAttribute('aria-selected')).toBe('true');
    await user.keyboard('{Escape}');
    expect(screen.queryByTestId('agent-detail')).toBeNull();
    expect(focused().dataset.key).toBe('run:b2');
  });

  it('the head\'s detail panel still lists every run', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={runsState(8)} />);
    await tabToTree(user);
    await user.keyboard('{ArrowDown}{Enter}');
    expect(within(screen.getByTestId('detail-members')).getAllByRole('listitem')).toHaveLength(8);
  });

  it('a click on a sub-card opens its detail', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={runsState(3)} />);
    await user.click(runCards()[0]!);
    expect(screen.getByTestId('agent-detail').dataset.agent).toBe('b1');
  });

  it('Workflow members stay under their run: no sub-card for them under the head', () => {
    const state = runsState(3);
    state.agents.b2 = { ...state.agents.b2!, workflow_run: 'wf1', workflow_link: 'explicit' };
    state.workflows.wf1 = { run_id: 'wf1', task_id: '', name: 'wf1', summary: '', status: 'running', error: '', agent_id: 'main', members: ['b2'], started_at: null, ended_at: null };
    render(<CrewCanvasView state={state} />);
    expect(runCards().map((c) => c.dataset.runAgent)).toEqual(['b1', 'b3']);
    expect(screen.getAllByTestId('workflow-card')).toHaveLength(1);
  });

  it('Run text rendered as text: <b>x</b> shows literally and no element is created', () => {
    const state = runsState(3);
    state.agents.b2 = { ...state.agents.b2!, activity: '<b>x</b>' };
    const { container } = render(<CrewCanvasView state={state} />);
    expect(container.querySelector('b')).toBeNull();
    expect(runCards()[1]!.querySelector('[data-testid="run-activity"]')!.textContent).toBe('<b>x</b>');
  });

  it('Child wires leave below the runs: the wire to a child of the last run starts at the bottom of the stack, not the head', async () => {
    const at = (left: number, top: number, w: number, h: number) =>
      ({ x: left, y: top, left, top, width: w, height: h, right: left + w, bottom: top + h, toJSON: () => ({}) }) as DOMRect;
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      if (this.dataset.testid === 'agent-stack') return at(100, 100, 240, 400); // head and three runs: 100 to 500
      if (this.dataset.testid === 'agent-card') return this.dataset.agent === 'main' ? at(100, 0, 240, 60) : at(100, 100, 240, 100);
      if (this.dataset.testid === 'run-card') return at(124, 220 + 90 * Number(this.dataset.runIndex), 216, 80);
      if (this.dataset.agent === 'kid') return at(100, 600, 240, 100);
      return at(0, 0, 600, 800);
    });
    render(<CrewCanvasView state={runsState(3, { child: true })} />);
    const wire = () => screen.getAllByTestId('wire').find((w) => w.getAttribute('data-to') === 'kid')!;
    await waitFor(() => expect(wire().getAttribute('d')).not.toBe(''));
    expect(wire().getAttribute('data-from')).toBe('b1');
    expect(wire().getAttribute('d')).toMatch(/^M220 500/); // centre of the stack, its bottom edge
    // A run is no wire end: only the head and the orchestrator's wires exist.
    expect(screen.getAllByTestId('wire').map((w) => w.getAttribute('data-to')).sort()).toEqual(['b1', 'kid']);
  });
});

describe('crew counts', () => {
  const counts = () => screen.queryByTestId('crew-counts');

  it('Fan-out counts: 5 running, 1 blocked, 7 agents', () => {
    const state = stateOf({
      agents: [
        agent('main', { status: 'done' }),
        ...[1, 2, 3, 4, 5].map((n) => agent(`r${n}`, { type: `r${n}`, status: 'running' })),
        agent('held', { type: 'held', status: 'blocked' }),
      ],
    });
    render(<CrewCanvasView state={state} />);
    expect(counts()!.textContent).toBe('5 running · 1 blocked · 7 agents');
  });

  it('Run group members count one by one: 4 agents, 1 running', () => {
    render(<CrewCanvasView state={runsState(3)} />);
    expect(counts()!.textContent).toBe('1 running · 0 blocked · 4 agents');
  });

  it('one agent reads "1 agent"', () => {
    render(<CrewCanvasView state={stateOf({ agents: [agent('main', { status: 'done' })] })} />);
    expect(counts()!.textContent).toBe('0 running · 0 blocked · 1 agent');
  });

  it('Paused agent is not counted as running', () => {
    render(<CrewCanvasView state={stateOf({ agents: [agent('main', { status: 'done' }), agent('a', { type: 'a' }), agent('b', { type: 'b', paused: true })] })} />);
    expect(screen.getByTestId('count-running').textContent).toBe('1 running');
  });

  it('counts the agents of the selected change, with the orchestrator and Unassigned ones', () => {
    const state = stateOf({
      changes: [change('c1'), change('c2')],
      agents: [agent('main', { status: 'done' }), agent('a', { type: 'a', change_id: 'c1' }), agent('b', { type: 'b', change_id: 'c2' })],
    });
    render(<CrewCanvasView state={state} changeId="c1" />);
    expect(counts()!.textContent).toBe('1 running · 0 blocked · 2 agents');
  });

  it('is absent while the canvas is empty', () => {
    render(<CrewCanvasView state={stateOf()} />);
    expect(counts()).toBeNull();
  });

  it('Counts in Bahasa Indonesia, without a reload', () => {
    const state = stateOf({ agents: [agent('main', { status: 'done' }), agent('a', { type: 'a' }), agent('b', { type: 'b', status: 'blocked' })] });
    render(<CrewCanvasView state={state} />);
    expect(counts()!.textContent).toBe('1 running · 1 blocked · 3 agents');
    act(() => chooseLang('id'));
    expect(counts()!.textContent).toBe('1 berjalan · 1 terblokir · 3 agen');
  });

  it('sits in the heading, is not a live region, and takes no tab stop', () => {
    render(<CrewCanvasView state={runsState(3)} />);
    const el = counts()!;
    expect(el.closest('.sw-region__head')).not.toBeNull();
    expect(el.closest('[aria-live], [role="status"], [role="alert"]')).toBeNull();
    expect(el.querySelector('[aria-live]')).toBeNull();
    expect(el.tabIndex).toBe(-1);
    expect(el.querySelector('a, button, input, [tabindex]')).toBeNull();
    expect(screen.getByRole('heading', { name: 'Crew canvas' })).toBeTruthy();
  });

  it('updates in place when an agent starts running', () => {
    const state = stateOf({ agents: [agent('main', { status: 'done' }), agent('a', { type: 'a', status: 'queued' })] });
    const { rerender } = render(<CrewCanvasView state={state} />);
    expect(screen.getByTestId('count-running').textContent).toBe('0 running');
    const el = counts();
    rerender(<CrewCanvasView state={{ ...state, agents: Object.assign(Object.create(null), state.agents, { a: { ...state.agents.a!, status: 'running' } }) }} />);
    expect(screen.getByTestId('count-running').textContent).toBe('1 running');
    expect(counts()).toBe(el);
  });
});

describe('last message and card facts on the canvas', () => {
  it('shows the newest message to each agent, the orchestrator included', () => {
    const state = stateOf({
      agents: [agent('main'), agent('a1', { type: 'backend-engineer' })],
      messages: [message('m1', 'main', 'a1', 'Implement the login form'), message('m2', 'a1', 'main', 'Done, 3 files changed', 'msg.report')],
    });
    render(<CrewCanvasView state={state} />);
    const [orch, a1] = cards();
    expect(within(orch!).getByTestId('agent-last-message').textContent).toBe('↳ backend-engineer: Done, 3 files changed');
    expect(within(a1!).getByTestId('agent-last-message').textContent).toBe('↳ Orchestrator: Implement the login form');
  });

  it('Markup in a brief is shown literally', () => {
    const bad = '<img src=x onerror=alert(1)>';
    const { container } = render(<CrewCanvasView state={stateOf({ agents: [agent('main'), agent('a1', { type: 'a' })], messages: [message('m', 'main', 'a1', bad)] })} />);
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByTestId('agent-last-message').textContent).toContain(bad);
  });

  it('a run sub-card has no footer; the head shows its latest run\'s message', () => {
    const state = runsState(3);
    state.messages = [message('m1', 'main', 'b1', 'first run'), message('m3', 'main', 'b3', 'third run')];
    render(<CrewCanvasView state={state} />);
    expect(screen.getAllByTestId('agent-last-message')).toHaveLength(1);
    expect(screen.getByTestId('agent-last-message').textContent).toBe('↳ Orchestrator: third run');
    expect(runCards().every((c) => c.querySelector('[data-testid="agent-last-message"]') === null)).toBe(true);
  });

  it('Change with tasks: "3/10 change tasks", then "4/10" after a later sync, for the agents of the change but not the orchestrator', () => {
    const state = stateOf({
      changes: [change('add-auth', { completed_tasks: 3, total_tasks: 10 })],
      agents: [agent('main', { change_id: 'add-auth' }), agent('a1', { type: 'a', change_id: 'add-auth' }), agent('a2', { type: 'b' })],
    });
    const { rerender } = render(<CrewCanvasView state={state} />);
    expect(screen.getAllByTestId('agent-change-tasks').map((e) => e.textContent)).toEqual(['3/10 change tasks']);
    rerender(<CrewCanvasView state={{ ...state, changes: Object.assign(Object.create(null), state.changes, { 'add-auth': { ...state.changes['add-auth']!, completed_tasks: 4 } }) }} />);
    expect(screen.getAllByTestId('agent-change-tasks').map((e) => e.textContent)).toEqual(['4/10 change tasks']);
  });

  it('a second change.sync from the store moves the card from 3/10 to 4/10 without a reload', () => {
    let seq = 0;
    const ev = (kind: string, agentId: string, payload: unknown, changeId = 'add-auth'): CrewEvent => {
      seq += 1;
      return { v: 0, id: `01JDK3W8Q2M7X4T9B6N5H${String(seq).padStart(5, '0')}`, ts: '2026-11-30T10:00:00.000Z', harness: 'claude-code', session_id: 's1', change_id: changeId, agent: { id: agentId }, kind, payload } as CrewEvent;
    };
    const sync = (done: number) => ev('change.sync', 'main', { completedTasks: done, totalTasks: 10 });
    let state = [ev('session.start', 'main', { cwd: '/w' }), ev('agent.spawn', 'a1', { child_type: 'coder' }), sync(3)].reduce(apply, emptyState());
    const { rerender } = render(<CrewCanvasView state={state} />);
    expect(screen.getByTestId('agent-change-tasks').textContent).toBe('3/10 change tasks');
    state = apply(state, sync(4));
    rerender(<CrewCanvasView state={state} />);
    expect(screen.getByTestId('agent-change-tasks').textContent).toBe('4/10 change tasks');
  });

  it('shows the files count on a head and on a sub-card', () => {
    const state = runsState(3);
    state.agents.b3 = { ...state.agents.b3!, files: ['a', 'b', 'c'] };
    state.agents.b1 = { ...state.agents.b1!, files: ['a'] };
    render(<CrewCanvasView state={state} />);
    expect(screen.getByTestId('agent-files').textContent).toBe('3 files');
    expect(runCards().map((c) => c.querySelector('[data-testid="run-files"]')?.textContent ?? null)).toEqual(['1 file', null, '3 files']);
  });
});

describe('announcements for runs', () => {
  const said = () => screen.getByTestId('crew-announce').textContent;

  it('names the run when a run changes status, once per agent', async () => {
    const state = runsState(3);
    const { rerender } = render(<CrewCanvasView state={state} />);
    const next = { ...state, agents: Object.assign(Object.create(null), state.agents, { b3: { ...state.agents.b3!, status: 'done' } }) };
    rerender(<CrewCanvasView state={next} />);
    await waitFor(() => expect(said()).toBe('backend-engineer, run 3: Done'));
  });

  it('an agent without a sub-card is announced as before', async () => {
    const state = stateOf({ agents: [agent('main'), agent('a', { type: 'planner' })] });
    const { rerender } = render(<CrewCanvasView state={state} />);
    rerender(<CrewCanvasView state={{ ...state, agents: Object.assign(Object.create(null), state.agents, { a: { ...state.agents.a!, status: 'blocked' } }) }} />);
    await waitFor(() => expect(said()).toBe('planner: Blocked'));
  });

  it('is worded in Bahasa Indonesia', async () => {
    chooseLang('id');
    const state = runsState(2);
    const { rerender } = render(<CrewCanvasView state={state} />);
    rerender(<CrewCanvasView state={{ ...state, agents: Object.assign(Object.create(null), state.agents, { b2: { ...state.agents.b2!, status: 'failed' } }) }} />);
    await waitFor(() => expect(said()).toBe('backend-engineer, proses 2: Gagal'));
  });
});
