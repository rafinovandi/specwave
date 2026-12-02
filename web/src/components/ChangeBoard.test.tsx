import { act, render, screen, within } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { createObservable } from '../state/observable';
import { createSelection, type Selection } from '../state/selection';
import { createStore, type Store } from '../state/store';
import type { DashboardView } from '../state/view';
import { takeCrewFocus } from '../state/view';
import type { State } from '../state/types';
import { agent, change, stateOf } from '../test/crew';
import { emulateReducedMotion, loadStyles, resetMedia } from '../test/dom';
import { changeAt, withStages } from '../test/stages';
import { ARCHIVED_COLLAPSE_OVER, ChangeBoard } from './ChangeBoard';

// change-board › lanes, cards, counts, keyboard, reduced motion (FR-74, FR-76, FR-84, FR-85, NFR-09, SEC-09).
const newStore = (initial: State): Store => createStore({ initial, schedule: (cb) => cb() });
const lane = (name: string): HTMLElement => document.querySelector(`[data-testid="board-lane"][data-lane="${name}"]`)!;
const cardsIn = (name: string): string[] => [...lane(name).querySelectorAll('[data-testid="change-card"]')].map((c) => c.getAttribute('data-change')!);

/** One change per lane; add-auth is in progress with two running agents. */
function fixture(): State {
  return stateOf({
    changes: [
      change('no-plan', { order: 0, status: 'no-tasks' }),
      withStages('add-auth', { explore: 'done', propose: 'done', specs: 'done', design: 'done', tasks: 'done', apply: 'running' }, { order: 1, completed_tasks: 3, total_tasks: 8, status: 'in-progress' }),
      changeAt('add-search', 'verify', 'running', { order: 2, completed_tasks: 2, total_tasks: 2, status: 'complete' }),
      changeAt('add-billing', 'archive', 'done', { order: 3, archived: true, completed_tasks: 4, total_tasks: 4, status: 'complete' }),
    ],
    agents: [agent('main', { change_id: 'add-auth' }), agent('a1', { change_id: 'add-auth' }), agent('a2', { change_id: 'add-auth', status: 'done' })],
  });
}

let selection: Selection;
let view: ReturnType<typeof createObservable<DashboardView>>;

beforeEach(() => {
  selection = createSelection();
  view = createObservable<DashboardView>('board');
  takeCrewFocus();
});
afterEach(() => {
  resetMedia();
  setLang('en');
});

const board = (store: Store) => render(<ChangeBoard store={store} source={selection} view={view} />);

describe('ChangeBoard lanes', () => {
  it('Mixed changes: each lane holds exactly one of the four', () => {
    board(newStore(fixture()));
    expect(cardsIn('no-tasks')).toEqual(['no-plan']);
    expect(cardsIn('in-progress')).toEqual(['add-auth']);
    expect(cardsIn('complete')).toEqual(['add-search']);
    expect(cardsIn('archived')).toEqual(['add-billing']);
    expect(screen.getAllByTestId('change-card')).toHaveLength(4);
  });

  it('Archived wins: an archived change with every task done is only in Archived', () => {
    board(newStore(fixture()));
    expect(cardsIn('complete')).not.toContain('add-billing');
    expect(cardsIn('archived')).toContain('add-billing');
  });

  it('names each lane in a labelled region with its count in the heading', () => {
    board(newStore(fixture()));
    for (const [name, label] of [['no-tasks', 'No tasks'], ['in-progress', 'In progress'], ['complete', 'Complete'], ['archived', 'Archived']] as const) {
      const region = screen.getByRole('region', { name: `${label} (1)` });
      expect(region).toBe(lane(name));
      expect(within(region).getByRole('heading', { level: 3 }).textContent).toBe(`${label} (1)`);
    }
    // Lanes come in board order.
    expect([...document.querySelectorAll('[data-testid="board-lane"]')].map((l) => l.getAttribute('data-lane'))).toEqual(['no-tasks', 'in-progress', 'complete', 'archived']);
  });

  it('shows an empty lane as a labelled lane with a sentence, not a hole', () => {
    board(newStore(stateOf({ changes: [change('only', { total_tasks: 2 })] })));
    expect(screen.getByRole('region', { name: 'No tasks (0)' })).toBeTruthy();
    expect(within(lane('no-tasks')).getByText('No changes in this lane')).toBeTruthy();
  });

  it('shows the empty state while no change is known, whichever view is shown', () => {
    const store = newStore(stateOf());
    board(store);
    expect(document.querySelector('[data-empty="board"]')).not.toBeNull();
    expect(screen.queryByTestId('change-board')).toBeNull();
    act(() => store.replace(fixture()));
    expect(document.querySelector('[data-empty="board"]')).toBeNull();
    expect(screen.getByTestId('change-board')).toBeTruthy();
  });

  it('Counts after reconciliation: a change that completes moves lane and both counts update', () => {
    const store = newStore(fixture());
    board(store);
    const next = fixture();
    next.changes['add-auth']!.completed_tasks = 8;
    next.changes['add-auth']!.status = 'complete';
    act(() => store.replace(next));
    expect(cardsIn('in-progress')).toEqual([]);
    expect(cardsIn('complete').sort()).toEqual(['add-auth', 'add-search']);
    expect(screen.getByRole('region', { name: 'In progress (0)' })).toBeTruthy();
    expect(screen.getByRole('region', { name: 'Complete (2)' })).toBeTruthy();
  });

  it('collapses an archived lane of more than ten behind a disclosure, and opens it', async () => {
    const many = Array.from({ length: ARCHIVED_COLLAPSE_OVER + 1 }, (_, i) => change(`old-${i}`, { order: i, archived: true, completed_tasks: 1, total_tasks: 1 }));
    board(newStore(stateOf({ changes: many })));
    expect(screen.getByRole('region', { name: `Archived (${many.length})` })).toBeTruthy();
    expect(cardsIn('archived')).toEqual([]);
    const toggle = within(lane('archived')).getByRole('button', { name: `Show ${many.length} archived changes` });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    await userEvent.setup().click(toggle);
    expect(cardsIn('archived')).toHaveLength(many.length);
    expect(within(lane('archived')).getByRole('button', { name: `Hide ${many.length} archived changes` }).getAttribute('aria-expanded')).toBe('true');
  });

  it('keeps an archived lane of ten open with no disclosure', () => {
    const ten = Array.from({ length: ARCHIVED_COLLAPSE_OVER }, (_, i) => change(`old-${i}`, { order: i, archived: true }));
    board(newStore(stateOf({ changes: ten })));
    expect(cardsIn('archived')).toHaveLength(ten.length);
    expect(screen.queryByTestId('lane-toggle')).toBeNull();
  });
});

describe('ChangeCard', () => {
  it('Card content: id, stage as word and icon, 3 / 8, and 2 agents', () => {
    board(newStore(fixture()));
    const card = within(lane('in-progress')).getByTestId('change-card');
    expect(within(card).getByTestId('card-id').textContent).toBe('add-auth');
    expect(within(card).getByTestId('card-stage').textContent).toContain('apply');
    const badge = within(card).getByTestId('status-badge');
    expect(badge.textContent).toBe('Running');
    expect(badge.querySelector('svg')).not.toBeNull(); // a word and an icon, never colour alone (FR-85)
    expect(within(card).getByTestId('card-progress').textContent).toBe('3 / 8 tasks');
    expect(within(card).getByTestId('card-agents').textContent).toBe('2 agents');
  });

  it('says one agent in the singular and none as 0 agents', () => {
    const s = fixture();
    s.agents['a1']!.status = 'done';
    board(newStore(s));
    expect(within(lane('in-progress')).getByTestId('card-agents').textContent).toBe('1 agent');
    expect(within(lane('complete')).getByTestId('card-agents').textContent).toBe('0 agents');
  });

  it('a change with no tasks shows a sentence instead of a bar, and Queued for no stage yet', () => {
    board(newStore(fixture()));
    const card = within(lane('no-tasks')).getByTestId('change-card');
    expect(within(card).getByTestId('card-progress').textContent).toBe('No tasks yet');
    expect(card.querySelector('.sw-card__bar')).toBeNull();
    expect(within(card).getByTestId('status-badge').textContent).toBe('Queued');
    expect(card.querySelector('.sw-card__stage-name')).toBeNull();
  });

  it('shows the title beside the id when the CLI gave one', () => {
    board(newStore(stateOf({ changes: [change('add-auth', { title: 'Add authentication', total_tasks: 2 })] })));
    expect(screen.getByTestId('card-title').textContent).toBe('Add authentication');
  });

  it('Title rendered as text: markup characters are shown literally and create no element', () => {
    const evil = '<img src=x onerror=alert(1)><b>bold</b> & <script>1</script>';
    board(newStore(stateOf({ changes: [change('add-auth', { title: evil, total_tasks: 2 })] })));
    const title = screen.getByTestId('card-title');
    expect(title.textContent).toBe(evil);
    expect(title.children).toHaveLength(0);
    expect(document.querySelector('img, b, script')).toBeNull();
  });

  it('a card is a native button, named by its content, with no title and no tooltip markup', () => {
    board(newStore(fixture()));
    const card = within(lane('in-progress')).getByRole('button', { name: /add-auth/ });
    expect(card.tagName).toBe('BUTTON');
    expect(card.getAttribute('type')).toBe('button');
  });
});

describe('opening a change from the board', () => {
  it('Keyboard selection: Enter on a card selects the change, shows the crew view, and asks for focus', async () => {
    const user = userEvent.setup();
    board(newStore(fixture()));
    await user.tab();
    // Tab order is lane order: the first card is in No tasks.
    expect(document.activeElement).toBe(within(lane('no-tasks')).getByTestId('change-card'));
    await user.tab();
    const auth = within(lane('in-progress')).getByTestId('change-card');
    expect(document.activeElement).toBe(auth);
    await user.keyboard('{Enter}');
    expect(selection.pinned.get()).toBe('add-auth');
    expect(view.get()).toBe('crew');
    expect(takeCrewFocus()).toBe(true);
  });

  it('Space opens the change too, and a click', async () => {
    const user = userEvent.setup();
    board(newStore(fixture()));
    within(lane('complete')).getByTestId('change-card').focus();
    await user.keyboard(' ');
    expect(selection.pinned.get()).toBe('add-search');
    act(() => view.set('board'));
    await user.click(within(lane('archived')).getByTestId('change-card'));
    expect(selection.pinned.get()).toBe('add-billing');
    expect(view.get()).toBe('crew');
  });

  it('Keyboard-only traversal reaches every card in lane order', async () => {
    const user = userEvent.setup();
    board(newStore(fixture()));
    const seen: string[] = [];
    for (let i = 0; i < 4; i++) {
      await user.tab();
      seen.push((document.activeElement as HTMLElement).getAttribute('data-change')!);
    }
    expect(seen).toEqual(['no-plan', 'add-auth', 'add-search', 'add-billing']);
  });
});

describe('the crew view keeps the region as a count per lane', () => {
  it('shows one count per lane and no cards while the crew view is shown', () => {
    view.set('crew');
    board(newStore(fixture()));
    expect(screen.queryByTestId('change-card')).toBeNull();
    const list = screen.getByRole('list', { name: 'Changes per lane' });
    expect([...list.querySelectorAll('li')].map((li) => li.textContent)).toEqual(['No tasks1', 'In progress1', 'Complete1', 'Archived1']);
  });

  it('switches to the lanes when the view becomes the board', () => {
    view.set('crew');
    board(newStore(fixture()));
    act(() => view.set('board'));
    expect(screen.getAllByTestId('change-card')).toHaveLength(4);
  });
});

describe('lane moves and reduced motion', () => {
  const complete = (): State => {
    const next = fixture();
    next.changes['add-auth']!.completed_tasks = 8;
    return next;
  };

  it('announces a move once, in text, and never announces a first render or a new change', () => {
    const store = newStore(fixture());
    board(store);
    expect(screen.getByTestId('board-announce').textContent).toBe('');
    const added = fixture();
    added.changes['fresh'] = change('fresh', { order: 9, total_tasks: 1 });
    act(() => store.replace(added));
    expect(screen.getByTestId('board-announce').textContent).toBe('');
    act(() => store.replace(complete()));
    expect(screen.getByTestId('board-announce').textContent).toBe('add-auth moved to Complete');
    const live = screen.getByTestId('board-announce');
    expect(live.getAttribute('role')).toBe('status');
    // Another update that moves nothing says nothing new.
    const again = complete();
    again.agents['a1']!.status = 'done';
    act(() => store.replace(again));
    expect(screen.getByTestId('board-announce').textContent).toBe('add-auth moved to Complete');
  });

  it('highlights the moved card when motion is allowed (control case)', () => {
    loadStyles();
    const store = newStore(fixture());
    board(store);
    act(() => store.replace(complete()));
    const card = within(lane('complete')).getByRole('button', { name: /add-auth/ });
    expect(card.getAttribute('data-moved')).toBe('true');
    expect(getComputedStyle(card).animationDuration).toBe('600ms');
  });

  it('Change completes with reduced motion: no animation or transition, and one announcement', () => {
    emulateReducedMotion('reduce');
    loadStyles();
    const store = newStore(fixture());
    board(store);
    act(() => store.replace(complete()));
    const card = within(lane('complete')).getByRole('button', { name: /add-auth/ });
    for (const el of document.querySelectorAll('.sw-card')) {
      expect(getComputedStyle(el).animationDuration, el.getAttribute('data-change')!).toMatch(/^0s(, 0s)*$/);
      expect(getComputedStyle(el).transitionDuration, el.getAttribute('data-change')!).toMatch(/^0s(, 0s)*$/);
    }
    expect(card.getAttribute('data-moved')).toBe('true');
    expect(screen.getAllByTestId('board-announce')).toHaveLength(1);
    expect(screen.getByTestId('board-announce').textContent).toBe('add-auth moved to Complete');
  });
});

describe('language', () => {
  it('Indonesian: lane names, counts, card words, and the announcement come from the catalogue', () => {
    setLang('id');
    const store = newStore(fixture());
    board(store);
    expect(screen.getByRole('region', { name: `${id['board.lane.in-progress']} (1)` })).toBeTruthy();
    const card = within(lane('in-progress')).getByTestId('change-card');
    expect(within(card).getByTestId('card-progress').textContent).toBe(`3 / 8 ${id['board.card.tasks']}`);
    expect(within(card).getByTestId('card-agents').textContent).toBe(`2 ${id['board.card.agents.other'].replace('{n} ', '')}`);
    const next = fixture();
    next.changes['add-auth']!.completed_tasks = 8;
    act(() => store.replace(next));
    expect(screen.getByTestId('board-announce').textContent).toBe(id['board.announce'].replace('{name}', 'add-auth').replace('{lane}', id['board.lane.complete']));
  });
});
