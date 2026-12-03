import { render, screen } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import { agent, group, stateOf } from '../test/crew';
import { AgentCard } from './AgentCard';
import { AgentDetail } from './AgentDetail';
import { buildCrew } from './crew-model';
import { distinctWorktrees, MAX_CARD_WORKTREES, WorktreeLabel } from './WorktreeLabel';

// worktree-labels › Worktree and branch on the card, Path and branch rendered as text, Branch unknown,
// Removed worktree (FR-75, FR-84, FR-85, SEC-09), task 4.2.
const LONG = '/Users/a/projects/repo/.worktrees/add-auth-task-3';

function card(over: Parameters<typeof agent>[1]) {
  const state = stateOf({ agents: [agent('main'), agent('w3', { type: 'backend-engineer', ...over })] });
  const c = buildCrew(state).cards.get('w3')!;
  return render(<AgentCard card={c} parentName="Orchestrator" selected={false} tabbable={true} onOpen={() => {}} onFocusCard={() => {}} setEl={() => {}} />);
}

function detail(over: Parameters<typeof agent>[1]) {
  const state = stateOf({ agents: [agent('main'), agent('w3', { type: 'backend-engineer', ...over })] });
  const m = buildCrew(state);
  const c = m.cards.get('w3')!;
  return render(<AgentDetail card={c} state={state} parent={m.cards.get('main') ?? null} onClose={() => {}} panelRef={{ current: null }} />);
}

describe('WorktreeLabel', () => {
  it('Long path: shows the short form and puts the full path in the accessible name and title', () => {
    card({ worktree: LONG, branch: 'change/add-auth-3', worktree_source: 'explicit' });
    const label = screen.getByTestId('agent-worktree');
    expect(label.querySelector('.sw-worktree__path')!.textContent).toBe('\u2026/add-auth-task-3');
    expect(label.getAttribute('title')).toBe(LONG);
    expect(screen.getByTestId('agent-branch').textContent).toBe('change/add-auth-3');
    // Full path by keyboard: the card's accessible name carries it, no hover needed.
    const item = screen.getByRole('treeitem', { name: new RegExp(`Worktree ${LONG.replace(/[.]/g, '\\.')}, branch change/add-auth-3`) });
    expect(item).toBe(screen.getByTestId('agent-card'));
  });

  it('Branch unknown: shows the path and no branch label, never a placeholder', () => {
    card({ worktree: '/repo/.claude/worktrees/agent-1', worktree_source: 'inferred' });
    expect(screen.queryByTestId('agent-branch')).toBeNull();
    const name = screen.getByTestId('agent-worktree').querySelector('.sw-vh')!.textContent;
    expect(name).toBe('Worktree /repo/.claude/worktrees/agent-1');
  });

  it('Markup in branch name: shown literally, no element created', () => {
    card({ worktree: '/repo/.worktrees/t', branch: '<b>x</b>', worktree_source: 'explicit' });
    const label = screen.getByTestId('agent-worktree');
    expect(screen.getByTestId('agent-branch').textContent).toBe('<b>x</b>');
    expect(label.querySelector('b')).toBeNull();
  });

  it('Markup in path: shown literally', () => {
    card({ worktree: '/repo/.worktrees/<img src=x onerror=alert(1)>', worktree_source: 'inferred' });
    expect(screen.getByTestId('agent-worktree').querySelector('img')).toBeNull();
    expect(screen.getByTestId('agent-worktree').textContent).toContain('<img src=x onerror=alert(1)>');
  });

  it('Worktree removed: keeps the path and shows the word', () => {
    card({ worktree: LONG, worktree_source: 'inferred', worktree_removed: true });
    const label = screen.getByTestId('agent-worktree');
    expect(label.getAttribute('data-removed')).toBe('true');
    expect(label.querySelector('.sw-worktree__removed')!.textContent).toBe('removed');
    expect(label.querySelector('.sw-vh')!.textContent).toBe(`Worktree ${LONG}, removed`);
  });

  it('renders nothing without a worktree', () => {
    card({});
    expect(screen.queryByTestId('agent-worktree')).toBeNull();
    const { container } = render(<WorktreeLabel agent={{ worktree: '', branch: 'x', worktree_removed: false }} />);
    expect(container.innerHTML).toBe('');
  });

  it('Full path by keyboard: the detail panel lists the full path, branch, and removed', () => {
    detail({ worktree: LONG, branch: '<b>x</b>', worktree_source: 'explicit', worktree_removed: true });
    const d = screen.getByTestId('detail-worktree');
    expect(d.textContent).toContain(LONG);
    expect(d.textContent).toContain('branch <b>x</b>');
    expect(d.textContent).toContain('removed');
    expect(d.querySelector('b')).toBeNull();
  });

  it('the detail panel has no worktree row for an agent without one', () => {
    detail({});
    expect(screen.queryByTestId('detail-worktree')).toBeNull();
  });
});

// worktree-labels › Six parallel agents: the recorded Claude Code shape is six sub-agents of one role,
// which FR-32 draws as one run-group card; each run's worktree must still be shown (5.4 defect).
function runGroup(n: number, over: (i: number) => Parameters<typeof agent>[1]) {
  const ids = Array.from({ length: n }, (_, i) => `w${i + 1}`);
  const state = stateOf({
    agents: [agent('main'), ...ids.map((id, i) => agent(id, { type: 'backend-engineer', group: 'w1', status: 'running', ...over(i) }))],
    groups: [group('w1', ids, { type: 'backend-engineer' })],
  });
  const m = buildCrew(state);
  const c = m.cards.get('w1')!;
  return { state, m, c };
}

function renderGroupCard(n: number, over: (i: number) => Parameters<typeof agent>[1]) {
  const { c } = runGroup(n, over);
  expect(c.members).toHaveLength(n);
  return render(<AgentCard card={c} parentName="Orchestrator" selected={false} tabbable={true} onOpen={() => {}} onFocusCard={() => {}} setEl={() => {}} />);
}

const wt = (i: number) => `/work/demo/.claude/worktrees/agent-a${i + 1}c0d2e3f4051a2b3`;

describe('CardWorktrees on a run group', () => {
  it('Six parallel agents: a run group of six in six worktrees shows six shortened paths, one per run', () => {
    renderGroupCard(6, (i) => ({ worktree: wt(i), worktree_source: 'inferred' }));
    const paths = screen.getAllByTestId('agent-worktree').map((l) => l.querySelector('.sw-worktree__path')!.textContent);
    expect(paths.sort()).toEqual(Array.from({ length: 6 }, (_, i) => `\u2026/agent-a${i + 1}c0d2e3f4051a2b3`).sort());
    expect(screen.queryByTestId('agent-branch')).toBeNull();
    expect(screen.queryByTestId('agent-worktrees-more')).toBeNull();
    // Each full path is in the card's accessible name.
    const name = screen.getByTestId('agent-card').textContent ?? '';
    for (let i = 0; i < 6; i++) expect(name).toContain(`Worktree ${wt(i)}`);
  });

  it('a run group whose runs share one worktree shows it once', () => {
    renderGroupCard(3, () => ({ worktree: '/repo/.worktrees/shared', branch: 'feat/x', worktree_source: 'explicit' }));
    expect(screen.getAllByTestId('agent-worktree')).toHaveLength(1);
    expect(screen.queryByTestId('agent-worktrees')).toBeNull();
    expect(screen.getByTestId('agent-branch').textContent).toBe('feat/x');
  });

  it('a run group with no worktree shows none', () => {
    renderGroupCard(3, () => ({}));
    expect(screen.queryByTestId('agent-worktree')).toBeNull();
  });

  it('runs without a worktree are left out; branch and removed stay per run', () => {
    renderGroupCard(3, (i) => (i === 0 ? {} : { worktree: wt(i), branch: i === 1 ? '<b>x</b>' : '', worktree_source: 'inferred', worktree_removed: i === 2 }));
    const labels = screen.getAllByTestId('agent-worktree');
    expect(labels).toHaveLength(2);
    expect(screen.getAllByTestId('agent-branch').map((b) => b.textContent)).toEqual(['<b>x</b>']);
    expect(screen.getByTestId('agent-worktrees').querySelector('b')).toBeNull();
    expect(labels.filter((l) => l.getAttribute('data-removed') === 'true')).toHaveLength(1);
  });

  it(`past ${MAX_CARD_WORKTREES} worktrees the card counts the rest`, () => {
    renderGroupCard(MAX_CARD_WORKTREES + 2, (i) => ({ worktree: wt(i), worktree_source: 'inferred' }));
    expect(screen.getAllByTestId('agent-worktree')).toHaveLength(MAX_CARD_WORKTREES);
    expect(screen.getByTestId('agent-worktrees-more').textContent).toBe('+2 more worktrees');
  });

  it('distinctWorktrees keeps member order and one entry per path, branch, and removed mark', () => {
    const a = (worktree: string, branch = '', worktree_removed = false) => ({ worktree, branch, worktree_removed });
    expect(distinctWorktrees([a('/p'), a(''), a('/p'), a('/p', 'b'), a('/p', '', true), a('/q')])).toEqual([a('/p'), a('/p', 'b'), a('/p', '', true), a('/q')]);
  });

  it('the detail panel lists each run with its full worktree, and no single Worktree row', () => {
    const { state, m, c } = runGroup(6, (i) => ({ worktree: wt(i), worktree_source: 'inferred' }));
    render(<AgentDetail card={c} state={state} parent={m.cards.get('main') ?? null} onClose={() => {}} panelRef={{ current: null }} />);
    expect(screen.queryByTestId('detail-worktree')).toBeNull();
    const rows = [...screen.getByTestId('detail-members').querySelectorAll('li')];
    expect(rows).toHaveLength(6);
    expect(screen.getAllByTestId('detail-member-worktree').map((d) => d.textContent).sort()).toEqual(Array.from({ length: 6 }, (_, i) => wt(i)).sort());
  });
});
