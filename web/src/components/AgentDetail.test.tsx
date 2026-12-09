import { fireEvent, render, screen } from '@testing-library/preact';
import { describe, expect, it, vi } from 'vitest';
import { agent, change, group, message, stateOf } from '../test/crew';
import { AgentDetail, latestMessages } from './AgentDetail';
import { buildCrew } from './crew-model';

// crew-canvas › Agent detail panel (FR-35), task 4.1.
function detail(state: ReturnType<typeof stateOf>, key: string, onClose = () => {}) {
  const m = buildCrew(state);
  const c = m.cards.get(key)!;
  const parent = c.parent === null ? null : (m.cards.get(c.parent) ?? null);
  return render(<AgentDetail card={c} state={state} parent={parent} onClose={onClose} panelRef={{ current: null }} />);
}
const text = () => screen.getByTestId('agent-detail').textContent ?? '';

const fixture = () =>
  stateOf({
    changes: [change('add-auth', { title: 'Add auth', completed_tasks: 2, total_tasks: 5 })],
    agents: [
      agent('main'),
      agent('rev', {
        type: 'reviewer',
        model: 'claude-opus-4-5',
        change_id: 'add-auth',
        parent_source: 'inferred',
        status: 'done',
        started_at: '2026-11-30T10:00:00.000Z',
        ended_at: '2026-11-30T10:02:05.000Z',
        peak_context: 164_000,
        context_window: 200_000,
      }),
    ],
    messages: [
      message('m1', 'main', 'rev', 'Review the auth diff', 'msg.brief'),
      message('m2', 'other', 'main', 'unrelated', 'msg.report'),
      message('m3', 'rev', 'main', 'Looks fine, two nits', 'msg.report'),
    ],
  });

describe('AgentDetail', () => {
  it('shows role, model, change, parent with its inferred label, timing, tasks, token usage, and the agent latest messages', () => {
    detail(fixture(), 'rev');
    expect(screen.getByRole('heading', { level: 3 }).textContent).toBe('reviewer');
    const t = text();
    expect(t).toContain('Rolereviewer');
    expect(t).toContain('Modelclaude-opus-4-5');
    expect(t).toContain('ChangeAdd auth');
    expect(t).toContain('ParentOrchestrator (link inferred)');
    expect(t).toContain('Duration2m 05s');
    expect(t).toContain('Tasks2 of 5 done in Add auth');
    expect(t).toContain('Token usage');
    expect(t).toContain('164,000 of 200,000 tokens');
    expect(screen.getByTestId('status-badge').textContent).toBe('Done');
    const msgs = [...screen.getByTestId('detail-messages').querySelectorAll('li')].map((li) => li.textContent);
    expect(msgs).toEqual(['Brief, main to revReview the auth diff', 'Report, rev to mainLooks fine, two nits']);
  });

  it('an unknown model, no context data, and no tasks read as such', () => {
    detail(stateOf({ agents: [agent('main'), agent('x', { type: 'worker' })] }), 'x');
    const t = text();
    expect(t).toContain('ModelUnknown');
    expect(t).toContain('Token usageNot available');
    expect(t).toContain('TasksNo task counts for this change');
    expect(t).toContain('ChangeUnassigned');
    expect(t).toContain('EndedNot ended');
    expect(screen.getByText('No messages for this agent yet')).toBeTruthy();
  });

  // crew-canvas › Exact model id: the card reads a family label, the detail row keeps the exact id.
  it('the Model row shows the exact id, not the family label', () => {
    detail(stateOf({ agents: [agent('main'), agent('x', { type: 'worker', model: 'claude-sonnet-4-5-20250929' })] }), 'x');
    expect(text()).toContain('Modelclaude-sonnet-4-5-20250929');
    expect(text()).not.toContain('Claude Sonnet');
  });

  it('the orchestrator has no parent', () => {
    detail(fixture(), 'main');
    expect(text()).toContain('ParentNone');
    expect(text()).toContain('RoleOrchestrator');
  });

  it('a run group lists each run with its status and the total run count', () => {
    const state = stateOf({
      agents: [
        agent('main'),
        agent('w1', { type: 'worker', group: 'w1', status: 'done', started_at: '2026-11-30T10:00:00.000Z', ended_at: '2026-11-30T10:00:10.000Z' }),
        agent('w2', { type: 'worker', group: 'w1', status: 'running', started_at: '2026-11-30T10:00:20.000Z' }),
      ],
      groups: [group('w1', ['w1', 'w2'], { type: 'worker' })],
    });
    detail(state, 'w1');
    const rows = [...screen.getByTestId('detail-members').querySelectorAll('li')].map((li) => li.textContent);
    expect(rows).toEqual(['Donew1', 'Runningw2']);
    expect(text()).toContain('Runs2');
    expect(text()).toContain('EndedNot ended'); // one member is still running
  });

  it('F2: a draft typed for one run of a group is dropped when the card shows the next run, so it is never posted to another agent', () => {
    const mk = (latest: string) =>
      stateOf({
        agents: [
          agent('main'),
          agent('w1', { type: 'worker', group: 'w1', status: 'done' }),
          agent('w2', { type: 'worker', group: 'w1', status: 'running' }),
        ],
        groups: [group('w1', ['w1', 'w2'], { type: 'worker', latest })],
      });
    const view = (state: ReturnType<typeof stateOf>) => {
      const m = buildCrew(state);
      return <AgentDetail card={m.cards.get('w1')!} state={state} parent={null} onClose={() => {}} panelRef={{ current: null }} />;
    };
    const { rerender } = render(view(mk('w1')));
    const box = () => screen.getByTestId('steer-text') as HTMLTextAreaElement;
    fireEvent.input(box(), { target: { value: 'Draft typed for run one' } });
    expect(box().value).toBe('Draft typed for run one');
    rerender(view(mk('w2')));
    expect(box().value).toBe('');
  });

  it('S4: a draft and an open Resend box written in one session are dropped when the view moves to another session, so a note is never posted to a session the user did not choose', async () => {
    const mk = (session: string) => {
      const st = stateOf({
        agents: [agent('main', { notes: [{ id: 'n1', text: 'Use the scratch database.', status: 'expired', via: 'agent.stop', queued_at: '2026-11-30T10:00:00.000Z', delivered_at: null }] })],
      });
      st.session.id = session;
      return st;
    };
    const view = (state: ReturnType<typeof stateOf>) => {
      const m = buildCrew(state);
      return <AgentDetail card={m.cards.get('main')!} state={state} parent={null} onClose={() => {}} panelRef={{ current: null }} />;
    };
    const { rerender } = render(view(mk('sess-a')));
    const box = () => screen.getAllByTestId('steer-text')[0] as HTMLTextAreaElement;
    fireEvent.input(box(), { target: { value: 'A draft for session A' } });
    fireEvent.click(screen.getByTestId('steer-resend'));
    expect(screen.getByTestId('steer-resend-form')).toBeTruthy();
    expect(box().value).toBe('A draft for session A');
    // Same session, same agent: the draft and the Resend box stay.
    rerender(view(mk('sess-a')));
    expect(box().value).toBe('A draft for session A');
    expect(screen.getByTestId('steer-resend-form')).toBeTruthy();
    // Another session whose orchestrator is also `main`: both are dropped.
    rerender(view(mk('sess-b')));
    expect(box().value).toBe('');
    expect(screen.queryByTestId('steer-resend-form')).toBeNull();
  });

  it('renders markup in a message or an agent type literally', () => {
    const bad = '<img src=x onerror=alert(1)>';
    const { container } = detail(
      stateOf({ agents: [agent('main'), agent('x', { type: bad })], messages: [message('m', 'x', 'main', bad)] }),
      'x',
    );
    expect(container.querySelector('img')).toBeNull();
    expect(container.querySelector('.sw-detail__txt')!.textContent).toBe(bad);
    expect(screen.getByRole('heading', { level: 3 }).textContent).toBe(bad);
  });

  it('the close button and Escape both call onClose', () => {
    const onClose = vi.fn();
    detail(fixture(), 'rev', onClose);
    screen.getByRole('button', { name: 'Close agent details' }).click();
    expect(onClose).toHaveBeenCalledTimes(1);
    screen.getByTestId('agent-detail').dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it('latestMessages keeps the newest five, oldest first', () => {
    const s = stateOf({ messages: Array.from({ length: 9 }, (_, i) => message(`m${i}`, 'a', 'b', `t${i}`)) });
    expect(latestMessages(s, new Set(['a'])).map((m) => m.id)).toEqual(['m4', 'm5', 'm6', 'm7', 'm8']);
    expect(latestMessages(s, new Set(['z']))).toEqual([]);
  });
});
