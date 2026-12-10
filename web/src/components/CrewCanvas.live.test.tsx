import { act, render, screen } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { emptyState } from '../state/store';
import { liveStore } from '../state/live';
import { selection } from '../state/selection';
import { agent, change, sixWay, stateOf, workflow } from '../test/crew';
import { App } from './App';

// crew-canvas wired into the dashboard: the canvas follows the live store (add-ui-live-state).
afterEach(() => {
  liveStore.replace(emptyState());
  selection.follow();
  setLang('en');
});

describe('CrewCanvas in the dashboard', () => {
  it('shows the empty region until agents arrive, then one card per agent, and follows later changes', async () => {
    render(<App />);
    expect(screen.queryAllByTestId('agent-card')).toHaveLength(0);
    expect(screen.getByText('No agents yet')).toBeTruthy();
    await act(async () => {
      liveStore.replace(sixWay());
      await new Promise((r) => setTimeout(r, 40));
    });
    expect(screen.getAllByTestId('agent-card')).toHaveLength(7);
    const s = stateOf({ agents: [agent('main'), agent('only', { type: 'only', status: 'failed' })] });
    await act(async () => {
      liveStore.replace(s);
      await new Promise((r) => setTimeout(r, 40));
    });
    expect(screen.getAllByTestId('agent-card')).toHaveLength(2);
    expect(screen.getAllByTestId('status-badge').map((b) => b.textContent)).toContain('Failed');
  });

  // FR-36 with a scoped canvas: once a change is known, a run the orchestrator launched with no member yet is still drawn.
  it('keeps a member-less workflow run on the canvas once a change is known', async () => {
    liveStore.replace(
      stateOf({
        changes: [change('add-auth')],
        agents: [agent('main')],
        workflows: [workflow('wf-bare', [], { status: 'failed', error: 'script check failed' })],
      }),
    );
    render(<App />);
    await act(async () => {
      await new Promise((r) => setTimeout(r, 40));
    });
    expect(screen.getAllByTestId('workflow-card')).toHaveLength(1);
  });

  // stage-pipeline-view › Switch change (FR-80) through the dashboard's own canvas and selection, with the
  // user decision 2026-12-02 (option a, FR-33): the selected change's agents and the agents with no change
  // show, another change's do not; Unassigned shows only the agents with no change. Fails if the live
  // canvas ignores the selection or the scope drops the unassigned agents.
  it('scopes the live canvas to the selected change and keeps the agents with no change under it', async () => {
    liveStore.replace(
      stateOf({
        changes: [change('add-auth'), change('add-billing', { order: 1 })],
        agents: [
          agent('main', { change_id: 'add-auth' }),
          agent('a1', { change_id: 'add-auth', started_at: '2026-11-30T10:00:09.000Z' }),
          agent('b1', { change_id: 'add-billing', started_at: '2026-11-30T10:00:05.000Z' }),
          agent('u1', { started_at: '2026-11-30T10:00:07.000Z' }),
        ],
      }),
    );
    render(<App />);
    const shown = async (pick?: string): Promise<(string | null)[]> => {
      await act(async () => {
        if (pick !== undefined) selection.select(pick);
        await new Promise((r) => setTimeout(r, 40));
      });
      return screen.getAllByTestId('agent-card').map((c) => c.getAttribute('data-agent-id'));
    };
    // Default selection: add-auth has the most recent activity (a1).
    expect(await shown()).toEqual(['main', 'a1', 'u1']);
    expect(await shown('add-billing')).toEqual(['main', 'b1', 'u1']);
    expect(await shown('')).toEqual(['main', 'u1']);
  });

  // dashboard-i18n › Translated statuses keep word and icon: the canvas re-renders in the chosen language.
  it('shows card and detail words in Bahasa Indonesia after the language changes, without touching the store', async () => {
    liveStore.replace(sixWay());
    render(<App />);
    await act(async () => {
      await new Promise((r) => setTimeout(r, 40));
    });
    const before = liveStore.getState();
    const words = (): string[] => screen.getAllByTestId('status-badge').map((b) => b.textContent ?? '');
    expect(words().every((w) => Object.values(en).includes(w) || w.startsWith('Running'))).toBe(true);
    await act(async () => {
      setLang('id');
    });
    expect(liveStore.getState()).toBe(before);
    expect(screen.getByText(id['crew.title'])).toBeTruthy();
    const idWords = new Set(Object.values(id));
    expect(words().every((w) => idWords.has(w) || /x\d+$/.test(w))).toBe(true);
    expect(screen.getAllByText(id['crew.orchestrator']).length).toBeGreaterThan(0);
  });
});

// crew-canvas: the agent detail drawer inside the dashboard (FR-35, FR-80, FR-84, ADR-080).
describe('Agent detail drawer in the dashboard', () => {
  const settle = () =>
    act(async () => {
      await new Promise((r) => setTimeout(r, 40));
    });
  const cardOf = (agentId: string) => screen.getAllByTestId('agent-card').find((c) => c.dataset.agent === agentId)!;

  // dashboard-shell › Keyboard-only operation (FR-84) with crew-canvas › Canvas usable behind the drawer: the wide drawer
  // is non-modal and follows the canvas in the source (design D3), so Tab goes card, drawer, message stream, and
  // nothing traps it.
  it('Tab order with the drawer open on a wide window: from the card into the drawer, then on to the message stream; Shift+Tab comes back', async () => {
    liveStore.replace(sixWay());
    const user = userEvent.setup();
    render(<App />);
    await settle();
    await user.click(cardOf('a2'));
    const d = screen.getByTestId('agent-detail') as HTMLDialogElement;
    expect(d.dataset.mode).toBe('drawer');
    expect(document.activeElement).toBe(cardOf('a2'));
    await user.tab();
    const close = screen.getByRole('button', { name: en['detail.close'] });
    expect(document.activeElement).toBe(close);
    for (let i = 0; i < 50 && d.contains(document.activeElement); i++) await user.tab();
    expect(screen.getByTestId('agent-detail')).toBe(d);
    expect(d.open).toBe(true);
    expect((document.activeElement as HTMLElement).closest('[data-region]')?.getAttribute('data-region')).toBe('stream');
    await user.tab({ shift: true });
    expect(d.contains(document.activeElement)).toBe(true);
    close.focus();
    await user.tab({ shift: true });
    expect(document.activeElement).toBe(cardOf('a2'));
  });

  // crew-canvas › Detail drawer closes and returns focus › Chosen agent disappears (FR-35, FR-84), through the trigger the
  // scenario names: the change selection moves while focus is in the drawer.
  it('Chosen agent disappears after the change selection moves: the drawer closes and focus is on a card of the canvas, not the page body', async () => {
    liveStore.replace(
      stateOf({
        changes: [change('add-auth'), change('add-billing', { order: 1 })],
        agents: [
          agent('main', { change_id: 'add-auth' }),
          agent('a1', { type: 'coder', change_id: 'add-auth', started_at: '2026-11-30T10:00:09.000Z' }),
          agent('b1', { type: 'biller', change_id: 'add-billing', started_at: '2026-11-30T10:00:05.000Z' }),
        ],
      }),
    );
    const user = userEvent.setup();
    render(<App />);
    await act(async () => {
      selection.select('add-auth');
      await new Promise((r) => setTimeout(r, 40));
    });
    await user.click(cardOf('a1'));
    await settle();
    await user.tab();
    const d = screen.getByTestId('agent-detail');
    expect(d.dataset.agent).toBe('a1');
    expect(d.contains(document.activeElement)).toBe(true);
    await act(async () => {
      selection.select('add-billing');
      await new Promise((r) => setTimeout(r, 40));
    });
    expect(screen.queryByTestId('agent-detail')).toBeNull();
    expect(screen.queryAllByTestId('agent-card').map((c) => c.dataset.agent)).not.toContain('a1');
    const active = document.activeElement as HTMLElement;
    expect(active).not.toBe(document.body);
    expect(active.getAttribute('role')).toBe('treeitem');
    expect(active.tabIndex).toBe(0);
    expect(['main', 'b1']).toContain(active.dataset.agent);
  });
});
