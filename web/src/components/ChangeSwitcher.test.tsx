import { act, render, screen, within } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { createHandoffQueue } from '../state/handoffQueue';
import { createSelection, useSelected, type Selection } from '../state/selection';
import { createStore, type Store } from '../state/store';
import type { Message, State } from '../state/types';
import { agent, change, message, stateOf } from '../test/crew';
import { changeAt, withStages } from '../test/stages';
import { ChangeSwitcher } from './ChangeSwitcher';
import { CrewCanvasView } from './CrewCanvas';
import { MessageStream } from './MessageStream';
import { StagePipeline } from './StagePipeline';

// stage-pipeline-view › change switcher (task 4.1; FR-80, FR-84, FR-85).
const newStore = (initial: State): Store => createStore({ initial, schedule: (cb) => cb() });
const T = (s: number): string => `2026-11-30T10:00:${String(s).padStart(2, '0')}.000Z`;
const msg = (mid: string, changeId: string, text: string, ts: string): Message => ({ ...message(mid, 'main', 'a', text), change_id: changeId, ts });
const options = () => screen.getAllByTestId('change-option');
const agentNames = () => screen.getAllByTestId('agent-card').map((c) => c.getAttribute('data-agent-id'));
const names = () => options().map((o) => o.querySelector('.sw-change__name')!.textContent);

function fixture(): State {
  return stateOf({
    changes: [
      withStages('add-auth', { explore: 'done', propose: 'done', specs: 'done', design: 'done', tasks: 'done', apply: 'running' }, { order: 0, completed_tasks: 3, total_tasks: 8 }),
      changeAt('add-billing', 'tasks', 'blocked', { order: 1 }),
      changeAt('add-search', 'archive', 'done', { order: 2, archived: true }),
    ],
    agents: [agent('main'), agent('a1', { change_id: 'add-auth', started_at: T(5) }), agent('b1', { change_id: 'add-billing', started_at: T(9) })],
    messages: [msg('1', 'add-auth', 'auth brief', T(6)), msg('2', 'add-billing', 'billing brief', T(10))],
  });
}

function Crew({ store, source }: { store: Store; source: Selection }) {
  const { state, id } = useSelected(store, source);
  return <CrewCanvasView state={state} changeId={id} />;
}

function Dashboard({ store, source }: { store: Store; source: Selection }) {
  return (
    <>
      <ChangeSwitcher store={store} source={source} />
      <StagePipeline store={store} source={source} />
      <Crew store={store} source={source} />
      <MessageStream store={store} queue={createHandoffQueue()} source={source} />
    </>
  );
}

describe('ChangeSwitcher', () => {
  it('shows the empty state until a change is known', () => {
    const store = newStore(stateOf());
    render(<ChangeSwitcher store={store} source={createSelection()} />);
    expect(document.querySelector('[data-empty="switcher"]')).not.toBeNull();
    act(() => store.replace(fixture()));
    expect(screen.getByRole('listbox')).toBeTruthy();
    expect(document.querySelector('[data-empty="switcher"]')).toBeNull();
  });

  it('lists changes by activity with archived last, each with stage, status word, and tasks', () => {
    render(<ChangeSwitcher store={newStore(fixture())} source={createSelection()} />);
    expect(names()).toEqual(['add-billing', 'add-auth', 'add-search']);
    const auth = options()[1]!;
    expect(within(auth).getByText('apply')).toBeTruthy();
    expect(within(auth).getByTestId('status-badge').textContent).toBe('Running');
    expect(within(auth).getByText('3 / 8 tasks')).toBeTruthy();
    expect(within(options()[0]!).getByTestId('status-badge').textContent).toBe('Blocked');
    expect(within(options()[2]!).getByTestId('status-badge').textContent).toBe('Done');
  });

  it('shows counts of active and archived changes', () => {
    render(<ChangeSwitcher store={newStore(fixture())} source={createSelection()} />);
    expect(screen.getByTestId('change-counts').textContent).toBe('2 active, 1 archived');
  });

  it('a change with no stage yet shows Queued and no stage name', () => {
    render(<ChangeSwitcher store={newStore(stateOf({ changes: [change('fresh')] }))} source={createSelection()} />);
    expect(within(options()[0]!).getByTestId('status-badge').textContent).toBe('Queued');
    expect(options()[0]!.querySelector('.sw-change__stage')).toBeNull();
  });

  it('marks the most recently active change selected by default', () => {
    render(<ChangeSwitcher store={newStore(fixture())} source={createSelection()} />);
    expect(options().map((o) => o.getAttribute('aria-selected'))).toEqual(['true', 'false', 'false']);
    expect(screen.getByRole('listbox').getAttribute('aria-activedescendant')).toBe(options()[0]!.id);
  });

  it('adds an Unassigned entry last when agents or messages have no change', () => {
    const s = fixture();
    s.messages.push(msg('3', '', 'stray', T(1)));
    render(<ChangeSwitcher store={newStore(s)} source={createSelection()} />);
    expect(names()).toEqual(['add-billing', 'add-auth', 'add-search', 'Unassigned']);
    expect(screen.getByTestId('change-counts').textContent).toBe('2 active, 1 archived');
  });

  it('Keyboard switch: arrows move, Enter selects, with no pointer', async () => {
    const source = createSelection();
    const user = userEvent.setup();
    render(<ChangeSwitcher store={newStore(fixture())} source={source} />);
    await user.tab();
    const box = screen.getByRole('listbox');
    expect(document.activeElement).toBe(box);
    await user.keyboard('{ArrowDown}');
    expect(box.getAttribute('aria-activedescendant')).toBe(options()[1]!.id);
    expect(source.pinned.get()).toBeNull(); // moving is not choosing
    await user.keyboard('{Enter}');
    expect(source.pinned.get()).toBe('add-auth');
    expect(options().map((o) => o.getAttribute('aria-selected'))).toEqual(['false', 'true', 'false']);
    await user.keyboard('{End}{ }');
    expect(source.pinned.get()).toBe('add-search');
    await user.keyboard('{Home}{ArrowUp}{Enter}');
    expect(source.pinned.get()).toBe('add-billing');
  });

  it('Type-ahead: typing a name jumps to it, a repeated letter walks the matches', async () => {
    const user = userEvent.setup();
    render(<ChangeSwitcher store={newStore(fixture())} source={createSelection()} />);
    await user.tab();
    const box = screen.getByRole('listbox');
    await user.keyboard('add-s');
    expect(box.getAttribute('aria-activedescendant')).toBe('change-option-add-search');
    await user.keyboard('{Escape}');
    await new Promise((r) => setTimeout(r, 650));
    await user.keyboard('a');
    expect(box.getAttribute('aria-activedescendant')).toBe('change-option-add-billing');
    await new Promise((r) => setTimeout(r, 650));
    await user.keyboard('a');
    expect(box.getAttribute('aria-activedescendant')).toBe('change-option-add-auth');
    await user.keyboard('{ArrowDown}');
    await new Promise((r) => setTimeout(r, 650));
    await user.keyboard('x');
    expect(box.getAttribute('aria-activedescendant')).toBe('change-option-add-search');
  });

  it('a click selects', async () => {
    const source = createSelection();
    render(<ChangeSwitcher store={newStore(fixture())} source={source} />);
    await userEvent.click(options()[2]!);
    expect(source.pinned.get()).toBe('add-search');
  });

  it('Switch change: the pipeline and the message stream show the chosen change', async () => {
    const store = newStore(fixture());
    const source = createSelection();
    const user = userEvent.setup();
    render(<Dashboard store={store} source={source} />);
    expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('add-billing');
    expect(screen.getAllByTestId('message-body').map((b) => b.textContent)).toEqual(['billing brief']);
    expect(agentNames()).toEqual(['main', 'b1']);
    await user.tab();
    await user.keyboard('{ArrowDown}{Enter}');
    expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('add-auth');
    expect(screen.getAllByTestId('message-body').map((b) => b.textContent)).toEqual(['auth brief']);
    expect(agentNames()).toEqual(['main', 'a1']);
  });

  // The shape the server writes (docs/ARCHITECTURE.md §6): only the orchestrator carries the change, its
  // sub-agents and every message are Unassigned. Reverting the orchestrator clause of the activity rule fails it.
  it('Default selection: a server-shaped session selects the change the orchestrator works on, not the newest by order', () => {
    const s = stateOf({
      changes: [
        changeAt('add-html-export', 'apply', 'running', { order: 0 }),
        changeAt('add-stage-pipeline-ui', 'explore', 'queued', { order: 1 }),
        changeAt('add-change-board', 'explore', 'queued', { order: 2 }),
      ],
      agents: [
        agent('main', { change_id: 'add-html-export', started_at: T(1) }),
        agent('s1', { parent_id: 'main', type: 'worker', started_at: T(5) }),
      ],
      messages: [msg('1', '', 'brief one', T(7))],
    });
    render(<Dashboard store={newStore(s)} source={createSelection()} />);
    expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('add-html-export');
    expect(options().find((o) => o.getAttribute('aria-selected') === 'true')?.getAttribute('data-change')).toBe('add-html-export');
  });

  // The shape the server writes (docs/ARCHITECTURE.md §6): only the orchestrator carries the change, its
  // sub-agents and every message are Unassigned. Reverting either the orchestrator clause of the activity rule
  // or the Unassigned clause of the scope makes these fail.
  describe('server-shaped session', () => {
    const real = (): State =>
      stateOf({
        changes: [
          changeAt('add-html-export', 'apply', 'running', { order: 0 }),
          changeAt('add-stage-pipeline-ui', 'explore', 'queued', { order: 1 }),
          changeAt('add-change-board', 'explore', 'queued', { order: 2 }),
        ],
        agents: [
          agent('main', { change_id: 'add-html-export', started_at: T(1) }),
          agent('s1', { parent_id: 'main', type: 'worker', started_at: T(5) }),
          agent('s2', { parent_id: 'main', type: 'reviewer', started_at: T(6) }),
        ],
        messages: [msg('1', '', 'brief one', T(7)), msg('2', '', 'report one', T(8))],
      });

    it('Default selection: the change the orchestrator works on, and the crew and messages show under it', () => {
      render(<Dashboard store={newStore(real())} source={createSelection()} />);
      expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('add-html-export');
      expect(agentNames()).toEqual(['main', 's1', 's2']);
      expect(screen.getAllByTestId('message-body').map((b) => b.textContent)).toEqual(['report one', 'brief one']);
    });

    it('Switch change: another change keeps the unassigned crew and messages, Unassigned shows them alone', async () => {
      const source = createSelection();
      const user = userEvent.setup();
      render(<Dashboard store={newStore(real())} source={source} />);
      act(() => source.select('add-change-board'));
      expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('add-change-board');
      expect(agentNames()).toEqual(['main', 's1', 's2']);
      expect(screen.getAllByTestId('message-body')).toHaveLength(2);
      await user.click(options().at(-1)!);
      expect(source.pinned.get()).toBe('');
      expect(agentNames()).toEqual(['main', 's1', 's2']);
      expect(screen.getAllByTestId('message-body')).toHaveLength(2);
    });

    it('CLI missing: the notice promises the crew and the stream, and they show under the change the skill created', () => {
      const s = real();
      s.openspec = { ...s.openspec, state: 'unavailable', reason: 'cli_missing' };
      for (const id of ['add-stage-pipeline-ui', 'add-change-board']) delete s.changes[id];
      render(<Dashboard store={newStore(s)} source={createSelection()} />);
      expect(screen.getByTestId('openspec-reason')).toBeTruthy();
      expect(agentNames()).toEqual(['main', 's1', 's2']);
      expect(screen.getAllByTestId('message-body')).toHaveLength(2);
    });
  });

  it('Default selection and sticky pick: activity elsewhere moves auto, not a pin', () => {
    const store = newStore(fixture());
    const source = createSelection();
    render(<Dashboard store={store} source={source} />);
    expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('add-billing');
    act(() => store.applyAll([]));
    const s = fixture();
    s.messages.push(msg('3', 'add-auth', 'later', T(30)));
    act(() => store.replace(s));
    expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('add-auth');
    act(() => source.select('add-billing'));
    const t = fixture();
    t.messages.push(msg('4', 'add-auth', 'later still', T(40)));
    act(() => store.replace(t));
    expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('add-billing');
  });

  it('a pinned change that disappears returns the selection to following activity', () => {
    const store = newStore(fixture());
    const source = createSelection();
    render(<Dashboard store={store} source={source} />);
    act(() => source.select('add-search'));
    expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('add-search');
    const s = fixture();
    delete s.changes['add-search'];
    act(() => store.replace(s));
    expect(source.pinned.get()).toBeNull();
    expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('add-billing');
  });

  it('shows names as text and is in Bahasa Indonesia after the language changes', () => {
    const s = fixture();
    s.changes['add-auth']!.title = '<i>Auth</i>';
    render(<ChangeSwitcher store={newStore(s)} source={createSelection()} />);
    expect(names()).toContain('<i>Auth</i> (add-auth)');
    expect(document.querySelector('.sw-change i')).toBeNull();
    act(() => setLang('id'));
    expect(screen.getByTestId('change-counts').textContent).toBe('2 aktif, 1 diarsipkan');
    expect(screen.getByRole('listbox').getAttribute('aria-label')).toBe(id['switcher.list']);
  });
});
