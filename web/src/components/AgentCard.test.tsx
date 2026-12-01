import { render, screen } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import { agent, group, stateOf } from '../test/crew';
import { AgentCard } from './AgentCard';
import { buildCrew } from './crew-model';
import { AGENT_ATTR, MEMBERS_ATTR } from '../state/wireGeometry';

// crew-canvas › One card per agent, Grouped runs, Agent text rendered as text (FR-30, FR-32, SEC-09), task 3.1.
function card(state: ReturnType<typeof stateOf>, key: string, parentName = 'Orchestrator') {
  const m = buildCrew(state);
  const c = m.cards.get(key)!;
  return render(<AgentCard card={c} parentName={parentName} selected={false} tabbable={true} onOpen={() => {}} onFocusCard={() => {}} setEl={() => {}} />);
}

describe('AgentCard', () => {
  it('shows type, model when known, status word, and activity', () => {
    card(stateOf({ agents: [agent('main'), agent('r', { type: 'reviewer', model: 'claude-opus-4-5', activity: 'Reading auth.go', status: 'blocked' })] }), 'r');
    const el = screen.getByTestId('agent-card');
    expect(el.textContent).toContain('reviewer');
    expect(el.textContent).toContain('claude-opus-4-5');
    expect(screen.getByTestId('status-badge').textContent).toBe('Blocked');
    expect(screen.getByTestId('agent-activity').textContent).toBe('Reading auth.go');
    expect(el.getAttribute('data-status')).toBe('blocked');
  });

  it('leaves the model out when unknown and says so for an empty activity', () => {
    card(stateOf({ agents: [agent('main'), agent('r', { type: 'reviewer' })] }), 'r');
    expect(document.querySelector('.sw-agent__meta')).toBeNull();
    expect(screen.getByTestId('agent-activity').textContent).toBe('No activity yet');
  });

  // message-stream › Hand-off spark: the crew card carries the attribute the spark's default geometry looks for.
  it('carries the agent id the hand-off spark finds it by', () => {
    card(stateOf({ agents: [agent('main'), agent('r-1', { type: 'reviewer' })] }), 'r-1');
    expect(screen.getByTestId('agent-card').getAttribute(AGENT_ATTR)).toBe('r-1');
  });

  it('lists every member of a run group, so a hand-off from an earlier run finds the card', () => {
    const st = stateOf({
      agents: [agent('main'), agent('w1', { type: 'worker', group: 'g' }), agent('w2', { type: 'worker', group: 'g' })],
      groups: [group('g', ['w1', 'w2'])],
    });
    card(st, 'g');
    const el = screen.getByTestId('agent-card');
    expect(el.getAttribute(AGENT_ATTR)).toBe('w2');
    expect(JSON.parse(el.getAttribute(MEMBERS_ATTR)!)).toEqual(['w1', 'w2']);
  });

  it('lists no members for an ungrouped card', () => {
    card(stateOf({ agents: [agent('main'), agent('r-1', { type: 'reviewer' })] }), 'r-1');
    expect(screen.getByTestId('agent-card').hasAttribute(MEMBERS_ATTR)).toBe(false);
  });

  it('names the orchestrator and describes its level', () => {
    card(stateOf({ agents: [agent('main')] }), 'main');
    expect(document.querySelector('.sw-agent__name')!.textContent).toBe('Orchestrator');
    expect(screen.getByTestId('agent-card').getAttribute('aria-level')).toBe('1');
  });

  it('Markup in activity renders literally and creates no element', () => {
    const bad = '<img src=x onerror=alert(1)>';
    const { container } = card(stateOf({ agents: [agent('main'), agent('r', { type: '<b>t</b>', model: '<i>m</i>', activity: bad })] }), 'r');
    expect(screen.getByTestId('agent-activity').textContent).toBe(bad);
    expect(container.querySelector('img')).toBeNull();
    expect(container.querySelector('.sw-agent__name')!.textContent).toBe('<b>t</b>');
    expect(container.querySelector('.sw-agent__meta')!.textContent).toBe('<i>m</i>');
  });

  it('Role ran three times: shows "3 runs"; one run shows no count', () => {
    card(stateOf({ agents: [agent('main'), agent('r', { type: 'reviewer', runs: 3 })] }), 'r');
    expect(screen.getByTestId('agent-runs').textContent).toBe('3 runs');
  });

  it('shows no run count for a single run', () => {
    card(stateOf({ agents: [agent('main'), agent('r', { runs: 1 })] }), 'r');
    expect(screen.queryByTestId('agent-runs')).toBeNull();
  });

  it('a run group shows every member status, not only the latest', () => {
    card(
      stateOf({
        agents: [
          agent('w1', { type: 'worker', group: 'w1', status: 'running' }),
          agent('w2', { type: 'worker', group: 'w1', status: 'running' }),
          agent('w3', { type: 'worker', group: 'w1', status: 'blocked' }),
          agent('main'),
        ],
        groups: [group('w1', ['w1', 'w2', 'w3'], { type: 'worker' })],
      }),
      'w1',
    );
    const words = [...document.querySelectorAll('.sw-agent__members [data-testid="status-badge"]')].map((b) => b.textContent);
    expect(words).toEqual(['Running x2', 'Blocked']);
    expect(screen.getByTestId('agent-runs').textContent).toBe('3 runs');
  });

  it('exposes level, position, and parent to assistive technology', () => {
    card(stateOf({ agents: [agent('main'), agent('r', { type: 'reviewer', parent_source: 'inferred' })] }), 'r');
    const el = screen.getByTestId('agent-card');
    expect(el.getAttribute('role')).toBe('treeitem');
    expect(el.getAttribute('aria-level')).toBe('2');
    expect(el.getAttribute('aria-posinset')).toBe('1');
    expect(el.getAttribute('aria-setsize')).toBe('1');
    expect(el.getAttribute('aria-labelledby')).toBeNull(); // named from its own content (WCAG 2.5.3)
    const desc = document.getElementById(el.getAttribute('aria-describedby')!)!;
    expect(desc.textContent).toBe('Level 2, child of Orchestrator, link inferred');
  });

  it('a paused agent shows the Paused word', () => {
    card(stateOf({ agents: [agent('main'), agent('r', { paused: true })] }), 'r');
    expect(screen.getByTestId('status-badge').textContent).toBe('Paused');
  });

  it('shows a meter only when context data exists', () => {
    const { unmount } = card(stateOf({ agents: [agent('main'), agent('r', { peak_context: 164_000, context_window: 200_000 })] }), 'r');
    expect(screen.getByTestId('context-meter').getAttribute('data-level')).toBe('warning');
    unmount();
    card(stateOf({ agents: [agent('main'), agent('r')] }), 'r');
    expect(screen.queryByTestId('context-meter')).toBeNull();
  });
});
