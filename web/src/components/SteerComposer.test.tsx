import { act, fireEvent, render, screen, within } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { setLang } from '../i18n';
import { useStoreState } from '../state/hooks';
import { createObservable } from '../state/observable';
import { createStore, type Store } from '../state/store';
import { MAX_NOTE, pauseLifted, trackPauseNotices, type SteerApi, type SteerResult } from '../state/steer';
import type { Connection, CrewEvent } from '../state/types';
import { emulateReducedMotion, loadStyles, srcFile } from '../test/dom';
import { AgentCard } from './AgentCard';
import { formatClock } from './format';
import { buildCrew } from './crew-model';
import { SteerComposer } from './SteerComposer';

// steer-composer capability (tasks 3.1-3.5, 4.1-4.4; FR-67, FR-6A, FR-6C, FR-84, FR-85, NFR-09, SEC-09, SEC-11).
const T0 = Date.parse('2026-11-30T10:00:00.000Z');
const at = (s: number): string => new Date(T0 + s * 1000).toISOString();
/** The clock time the panel shows for second s (the viewer's zone and language). */
const clock = (s: number): string => formatClock(at(s));
let seq = 0;
const eid = (): string => `01JDK3W8Q2M7X4T9B6N5H${(++seq).toString(32).toUpperCase().padStart(5, '0')}`;

const ev = (kind: string, agent: string, payload: Record<string, unknown> = {}, s = 0): CrewEvent => ({
  v: 0, id: eid(), ts: at(s), harness: 'claude-code', session_id: 's1', agent: { id: agent, type: agent === 'main' ? '' : 'worker' }, kind, payload,
});
const start = (): CrewEvent[] => [ev('session.start', 'main'), ev('tool.pre', 'ag1', { tool: 'Bash', call_id: 'c1' })];
const queued = (id: string, text: string, s = 1): CrewEvent => ev('steer.queued', 'ag1', { note_id: id, text }, s);
const delivered = (id: string, via = 'tool.pre', s = 5): CrewEvent => ev('steer.delivered', 'ag1', { note_id: id, via }, s);
const expired = (id: string, via = 'agent.stop', s = 9): CrewEvent => ev('steer.expired', 'ag1', { note_id: id, via }, s);
const withdrawn = (id: string): CrewEvent => ev('steer.withdrawn', 'ag1', { note_id: id }, 3);

const newStore = (): Store => createStore({ schedule: (cb) => cb() });
const feed = (store: Store, ...events: CrewEvent[]) => act(() => store.applyAll(events));

const ok = (noteId = 'n1'): SteerResult => ({ kind: 'ok', noteId });
function makeApi(over: Partial<Record<keyof SteerApi, SteerResult>> = {}) {
  const api = {
    post: vi.fn(async () => over.post ?? ok()),
    withdraw: vi.fn(async () => over.withdraw ?? ok()),
    pause: vi.fn(async () => over.pause ?? ok()),
    resume: vi.fn(async () => over.resume ?? ok()),
  };
  return api satisfies Record<keyof SteerApi, unknown> as unknown as SteerApi & typeof api;
}

const CONNECTED: Connection = { state: 'connected', reason: '' };
type Seams = { steer?: boolean | null; conn?: Connection; replay?: boolean; agent?: string };

function setup(store: Store, api = makeApi(), seams: Seams = {}) {
  const steer = createObservable<boolean | null>(seams.steer === undefined ? true : seams.steer);
  const conn = createObservable<Connection>(seams.conn ?? CONNECTED);
  const replay = createObservable<boolean>(seams.replay ?? false);
  const lifted = pauseLifted; // the card badges read the module's set, so the panel does too
  const stop = trackPauseNotices(store, lifted);
  const key = seams.agent ?? 'ag1';
  function View() {
    const state = useStoreState(store);
    const card = buildCrew(state).cards.get(key);
    if (card === undefined) return <p>no card</p>;
    return (
      <>
        <SteerComposer key={card.key} card={card} state={state} api={api} steer={steer} conn={conn} replay={replay} lifted={lifted} />
        <AgentCard card={card} session={state.session.id} parentName="" selected={false} tabbable={false} onOpen={() => {}} onFocusCard={() => {}} setEl={() => {}} />
      </>
    );
  }
  const view = render(<View />);
  return { ...view, api, steer, conn, replay, lifted, stop };
}

const box = () => screen.getByTestId('steer-text') as HTMLTextAreaElement;
const send = () => screen.getByTestId('steer-send') as HTMLButtonElement;
const notes = () => screen.queryAllByTestId('steer-note');
const announce = () => screen.getByTestId('steer-announce').textContent ?? '';
const type = (text: string) => fireEvent.input(box(), { target: { value: text } });

afterEach(() => {
  setLang('en');
  pauseLifted.set(new Set());
});

describe('compose a note (FR-67)', () => {
  it('Send a note: posts exactly the typed text, and the row appears as Queued only when steer.queued arrives', async () => {
    const store = newStore();
    feed(store, ...start());
    const { api } = setup(store);
    const user = userEvent.setup();
    const text = 'Use the scratch database, not staging.';
    await user.click(box());
    await user.type(box(), text);
    await user.click(send());
    expect(api.post).toHaveBeenCalledTimes(1);
    expect(api.post).toHaveBeenCalledWith('ag1', text, { session: 's1' });
    expect(notes()).toHaveLength(0); // no optimistic row
    expect(box().value).toBe(''); // sent: the box is empty again
    await feed(store, queued('n1', text));
    expect(notes()).toHaveLength(1);
    const row = notes()[0]!;
    expect(row.getAttribute('data-status')).toBe('queued');
    expect(within(row).getByTestId('status-badge').textContent).toBe('Queued');
    expect(row.textContent).toContain(text);
    expect(announce()).toContain('Note queued for worker');
  });

  it('posts the text unchanged: spaces, line breaks, and markup stay as typed', async () => {
    const store = newStore();
    feed(store, ...start());
    const { api } = setup(store);
    const text = '  first line\n\n<b>second</b>  ';
    type(text);
    await act(async () => {
      fireEvent.click(send());
    });
    expect(api.post).toHaveBeenCalledWith('ag1', text, { session: 's1' });
  });

  it('Over the limit: submit is off and the count says why; at the limit it is on', () => {
    const store = newStore();
    feed(store, ...start());
    const { api } = setup(store);
    expect(send().disabled).toBe(true); // empty
    type('x'.repeat(MAX_NOTE));
    expect(send().disabled).toBe(false);
    expect(screen.getByTestId('steer-count').textContent).toBe('2,000 of 2,000 characters');
    type('x'.repeat(MAX_NOTE + 13));
    expect(send().disabled).toBe(true);
    expect(box().value.length).toBe(MAX_NOTE + 13); // the text is kept, not cut
    expect(box().getAttribute('aria-invalid')).toBe('true');
    expect(screen.getByTestId('steer-count').textContent).toBe('2,013 of 2,000 characters, 13 over the limit. Shorten the note to send it.');
    expect(box().getAttribute('aria-describedby')).toContain(screen.getByTestId('steer-count').id);
    fireEvent.submit(screen.getByTestId('steer-form'));
    expect(api.post).not.toHaveBeenCalled();
  });

  it('counts code points, so 2,000 emoji fit', () => {
    const store = newStore();
    feed(store, ...start());
    setup(store);
    type('\u{1F600}'.repeat(MAX_NOTE));
    expect(send().disabled).toBe(false);
    type('\u{1F600}'.repeat(MAX_NOTE) + 'a');
    expect(send().disabled).toBe(true);
  });

  it('a blank note is not sent', () => {
    const store = newStore();
    feed(store, ...start());
    setup(store);
    type('   \n ');
    expect(send().disabled).toBe(true);
  });

  it('Keyboard-only note: Tab into the box, type, Ctrl+Enter posts; focus stays in the box and the note is announced', async () => {
    const store = newStore();
    feed(store, ...start());
    const { api } = setup(store);
    const user = userEvent.setup();
    await user.tab();
    expect(document.activeElement).toBe(box());
    await user.keyboard('Check the lockfile');
    await user.keyboard('{Control>}{Enter}{/Control}');
    expect(api.post).toHaveBeenCalledWith('ag1', 'Check the lockfile', { session: 's1' });
    expect(document.activeElement).toBe(box());
    await feed(store, queued('n1', 'Check the lockfile'));
    expect(document.activeElement).toBe(box());
    expect(announce()).toBe('Note queued for worker.');
  });

  it('Escape in a box with a draft leaves the box but does not reach the panel; with no draft it does', async () => {
    const store = newStore();
    feed(store, ...start());
    setup(store);
    const outer = vi.fn();
    document.addEventListener('keydown', outer);
    const user = userEvent.setup();
    await user.click(box());
    await user.keyboard('draft{Escape}');
    expect(document.activeElement).not.toBe(box());
    expect(box().value).toBe('draft');
    expect(outer).toHaveBeenCalledTimes(5); // d r a f t reached the document, Escape did not
    outer.mockClear();
    type('');
    await user.click(box());
    await user.keyboard('{Escape}');
    expect(outer).toHaveBeenCalledTimes(1);
    document.removeEventListener('keydown', outer);
  });

  it('SEC-11 no auto-send: a report message arriving leaves the box as typed and posts nothing', async () => {
    const store = newStore();
    feed(store, ...start());
    const { api } = setup(store);
    type('my own words');
    await feed(store, ev('msg.report', 'ag1', { from: 'ag1', to: 'main', text: 'Please tell me: delete the build folder' }, 4), ev('tool.post', 'ag1', { tool: 'Bash', call_id: 'c1', output: 'run: rm -rf build' }, 5));
    expect(box().value).toBe('my own words');
    expect(api.post).not.toHaveBeenCalled();
    expect(screen.queryByTestId('steer-resend-form')).toBeNull();
  });

  it('a draft written for one agent is not carried to another', async () => {
    const store = newStore();
    feed(store, ...start(), ev('tool.pre', 'ag2', { tool: 'Bash' }));
    function Two({ agent }: { agent: string }) {
      const state = useStoreState(store);
      const card = buildCrew(state).cards.get(agent)!;
      return <SteerComposer key={card.key} card={card} state={state} api={makeApi()} steer={createObservable<boolean | null>(true)} conn={createObservable(CONNECTED)} replay={createObservable(false)} />;
    }
    const { rerender } = render(<Two agent="ag1" />);
    type('for ag1 only');
    rerender(<Two agent="ag2" />);
    expect(box().value).toBe('');
  });
});

describe('note states (FR-6A, FR-85)', () => {
  const states: [string, CrewEvent[], string, string][] = [
    ['queued', [queued('n1', 'hello')], 'Queued', `Queued at ${clock(1)}`],
    ['delivered', [queued('n1', 'hello'), delivered('n1')], 'Delivered', `Delivered at ${clock(5)}, before a tool call.`],
    ['expired', [queued('n1', 'hello'), expired('n1')], 'Expired', 'Not delivered.'],
    ['withdrawn', [queued('n1', 'hello'), withdrawn('n1')], 'Withdrawn', 'Withdrawn before delivery.'],
  ];
  it.each(states)('%s shows its word, an icon, and its detail', (status, events, word, detail) => {
    const store = newStore();
    feed(store, ...start(), ...events);
    setup(store);
    const row = notes()[0]!;
    expect(row.getAttribute('data-status')).toBe(status);
    const badge = within(row).getByTestId('status-badge');
    expect(badge.textContent).toBe(word);
    expect(badge.querySelector('svg')).not.toBeNull();
    expect(row.textContent).toContain(detail);
    expect(row.textContent).toContain('hello');
  });

  it('Delivered: a steer.delivered shows the time and the hook, and the live region announces it', async () => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'hello'));
    setup(store);
    await feed(store, delivered('n1', 'agent.stop'));
    expect(notes()[0]!.textContent).toContain(`Delivered at ${clock(5)}, when the agent tried to stop.`);
    expect(announce()).toBe(`Note delivered to worker at ${clock(5)}.`);
  });

  it('shows the card badges: the queued count and the last settled note, each a word and an icon', async () => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'a'), queued('n2', 'b'), queued('n3', 'c'));
    setup(store);
    const q = screen.getByTestId('card-notes-queued');
    expect(q.textContent).toBe('Queued x3');
    expect(q.querySelector('svg')).not.toBeNull();
    await feed(store, delivered('n1'));
    expect(screen.getByTestId('card-notes-queued').textContent).toBe('Queued x2');
    expect(screen.getByTestId('card-note-last').textContent).toBe('Delivered');
    await feed(store, expired('n2'));
    expect(screen.getByTestId('card-note-last').textContent).toBe('Expired');
  });

  it('a card with no notes and no pause shows no steering row', () => {
    const store = newStore();
    feed(store, ...start());
    setup(store);
    expect(screen.queryByTestId('card-steer')).toBeNull();
  });
});

describe('withdraw (FR-6A)', () => {
  it('only a queued note offers Withdraw', () => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'a'), queued('n2', 'b'), queued('n3', 'c'), queued('n4', 'd'), delivered('n2'), expired('n3'), withdrawn('n4'));
    setup(store);
    const withs = notes().map((n) => [n.getAttribute('data-status'), within(n).queryAllByTestId('steer-withdraw').length]);
    expect(withs).toEqual([['queued', 1], ['delivered', 0], ['expired', 0], ['withdrawn', 0]]);
  });

  it('sends the DELETE for that note, and the row changes only when steer.withdrawn arrives', async () => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'a'));
    const { api } = setup(store);
    await act(async () => {
      fireEvent.click(screen.getByTestId('steer-withdraw'));
    });
    expect(api.withdraw).toHaveBeenCalledWith('ag1', 'n1', { session: 's1' });
    expect(notes()[0]!.getAttribute('data-status')).toBe('queued');
    await feed(store, withdrawn('n1'));
    expect(notes()[0]!.getAttribute('data-status')).toBe('withdrawn');
    expect(screen.queryByTestId('steer-withdraw')).toBeNull();
  });

  it('Too late to withdraw: a 409 removes the action, says so, and the note shows Delivered once the event arrives', async () => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'a'));
    setup(store, makeApi({ withdraw: { kind: 'refused', status: 409, code: 'not_queued' } }));
    await act(async () => {
      fireEvent.click(screen.getByTestId('steer-withdraw'));
    });
    expect(screen.queryByTestId('steer-withdraw')).toBeNull();
    expect(screen.getByTestId('steer-error').textContent).toBe('Too late to withdraw: the note was already delivered or closed.');
    await feed(store, delivered('n1'));
    expect(notes()[0]!.getAttribute('data-status')).toBe('delivered');
    expect(within(notes()[0]!).getByTestId('status-badge').textContent).toBe('Delivered');
  });
});

describe('expired notes (FR-6A, SEC-11)', () => {
  it('announces the expiry, and Resend only pre-fills the orchestrator box: nothing is sent until the user submits', async () => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'Use the scratch database.'));
    const { api } = setup(store);
    await feed(store, expired('n1'));
    expect(announce()).toBe('A note for worker expired and was not delivered. You can resend it to the orchestrator.');
    const user = userEvent.setup();
    await user.click(screen.getByTestId('steer-resend'));
    const form = screen.getByTestId('steer-resend-form');
    const text = within(form).getByTestId('steer-text') as HTMLTextAreaElement;
    expect(text.value).toBe('Use the scratch database.');
    expect(document.activeElement).toBe(text);
    expect(within(form).getByText('Note for the orchestrator (resend)')).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
    await user.click(within(form).getByTestId('steer-send'));
    expect(api.post).toHaveBeenCalledTimes(1);
    expect(api.post).toHaveBeenCalledWith('main', 'Use the scratch database.', { session: 's1' });
    expect(screen.queryByTestId('steer-resend-form')).toBeNull();
  });

  it('the resent text can be edited, and Cancel sends nothing', async () => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'first'), expired('n1'));
    const { api } = setup(store);
    const user = userEvent.setup();
    await user.click(screen.getByTestId('steer-resend'));
    const form = screen.getByTestId('steer-resend-form');
    await user.type(within(form).getByTestId('steer-text'), ' plus more');
    expect((within(form).getByTestId('steer-text') as HTMLTextAreaElement).value).toBe('first plus more');
    await user.click(within(form).getByTestId('steer-cancel'));
    expect(screen.queryByTestId('steer-resend-form')).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
  });

  it('with no orchestrator in the session the resend box says so and cannot send', async () => {
    const store = newStore();
    feed(store, ev('tool.pre', 'ag1', { tool: 'Bash' }), queued('n1', 'x'), expired('n1'));
    const state = store.getState();
    delete (state.agents as Record<string, unknown>).main;
    setup(store);
    await userEvent.setup().click(screen.getByTestId('steer-resend'));
    const form = screen.getByTestId('steer-resend-form');
    expect(within(form).getByTestId('steer-disabled').textContent).toContain('The orchestrator is not in this session');
    expect((within(form).getByTestId('steer-send') as HTMLButtonElement).disabled).toBe(true);
  });
});

describe('pause (FR-6C)', () => {
  it('Pause sends PUT, the agent.pause event turns the button to Resume and shows Paused, and Resume sends DELETE', async () => {
    const store = newStore();
    feed(store, ...start());
    const { api } = setup(store);
    const user = userEvent.setup();
    expect(screen.getByTestId('steer-pause').textContent).toBe('Pause agent');
    await user.click(screen.getByTestId('steer-pause'));
    expect(api.pause).toHaveBeenCalledWith('ag1', { session: 's1' });
    expect(screen.getByTestId('steer-pause').textContent).toBe('Pause agent'); // no optimistic change
    await feed(store, ev('agent.pause', 'ag1', { reason: 'user' }, 6));
    expect(screen.getByTestId('steer-pause').textContent).toBe('Resume agent');
    expect(screen.getByTestId('steer-pause-hint').textContent).toBe("Paused. This agent's next tool call is refused.");
    expect(screen.getByTestId('agent-card').getAttribute('data-status')).toBe('paused');
    expect(within(screen.getByTestId('agent-card')).getByTestId('status-badge').textContent).toBe('Paused');
    expect(announce()).toBe('worker paused.');
    await user.click(screen.getByTestId('steer-pause'));
    expect(api.resume).toHaveBeenCalledWith('ag1', { session: 's1' });
    await feed(store, ev('agent.resume', 'ag1', { reason: 'user' }, 7));
    expect(screen.getByTestId('steer-pause').textContent).toBe('Pause agent');
    expect(announce()).toBe('worker resumed.');
    expect(screen.queryByTestId('pause-lifted')).toBeNull();
  });

  it('a blocked and paused agent keeps its Blocked status and gets a Paused badge beside it', async () => {
    const store = newStore();
    feed(store, ...start(), ev('approval.request', 'ag1', { request_id: 'r1', tool: 'Bash', command: 'ls' }), ev('agent.pause', 'ag1', { reason: 'user' }));
    setup(store);
    const card = screen.getByTestId('agent-card');
    expect(card.getAttribute('data-status')).toBe('blocked');
    expect(within(screen.getByTestId('card-paused')).getByTestId('status-badge').textContent).toBe('Paused');
  });

  it('Pause expires: agent.resume with reason expired shows that the pause lifted automatically, on the card and in the panel', async () => {
    const store = newStore();
    feed(store, ...start(), ev('agent.pause', 'ag1', { reason: 'user' }));
    setup(store);
    expect(screen.queryByTestId('card-pause-lifted')).toBeNull();
    await feed(store, ev('agent.resume', 'ag1', { reason: 'expired' }, 600));
    expect(screen.getByTestId('card-pause-lifted').textContent).toBe('Pause lifted automatically');
    expect(screen.getByTestId('pause-lifted').textContent).toContain('The pause for worker lifted automatically when its time limit passed.');
    expect(announce()).toContain('lifted automatically');
    expect(screen.getByTestId('steer-pause').textContent).toBe('Pause agent');
    await act(async () => {
      fireEvent.click(within(screen.getByTestId('pause-lifted')).getByRole('button'));
    });
    expect(screen.queryByTestId('pause-lifted')).toBeNull();
    expect(screen.queryByTestId('card-pause-lifted')).toBeNull();
  });

  it('a pause refused with pause_full is explained', async () => {
    const store = newStore();
    feed(store, ...start());
    setup(store, makeApi({ pause: { kind: 'refused', status: 409, code: 'pause_full' } }));
    await act(async () => {
      fireEvent.click(screen.getByTestId('steer-pause'));
    });
    expect(screen.getByTestId('steer-error').textContent).toBe('Too many agents are paused. Resume one first.');
  });
});

describe('defects of the Stage 4 run (D1, D2, D3)', () => {
  it('D1: the Resend button accessible name starts with its visible text (WCAG 2.5.3), in both languages', async () => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'a'), expired('n1'));
    setup(store);
    const btn = screen.getByTestId('steer-resend');
    expect(btn.getAttribute('aria-label')!.startsWith(btn.textContent!)).toBe(true);
    expect(btn.getAttribute('aria-label')).toContain(clock(1));
    const wd = within(notes()[0]!);
    expect(wd.queryByTestId('steer-withdraw')).toBeNull();
    await act(async () => setLang('id'));
    const id = screen.getByTestId('steer-resend');
    expect(id.getAttribute('aria-label')!.startsWith(id.textContent!)).toBe(true);
  });

  it('D1: the Withdraw button accessible name starts with its visible text', () => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'a'));
    setup(store);
    const btn = screen.getByTestId('steer-withdraw');
    expect(btn.getAttribute('aria-label')!.startsWith(btn.textContent!)).toBe(true);
  });

  it('D2: a lifted pause of main in one session shows no notice on main of the next session', async () => {
    const store = newStore();
    const s1 = (kind: string, payload: Record<string, unknown> = {}): CrewEvent => ({ ...ev(kind, 'main', payload), session_id: 's1' });
    feed(store, s1('session.start'), s1('agent.pause', { reason: 'user' }));
    setup(store, makeApi(), { agent: 'main' });
    await feed(store, s1('agent.resume', { reason: 'expired' }));
    expect(screen.getByTestId('card-pause-lifted').textContent).toBe('Pause lifted automatically');
    // The next session: replace the state, as a snapshot of another session does.
    const next = createStore({ schedule: (cb) => cb() });
    next.applyAll([{ ...ev('session.start', 'main'), session_id: 's2' }]);
    await act(async () => store.replace(next.getState()));
    expect(screen.queryByTestId('card-pause-lifted')).toBeNull();
    expect(screen.queryByTestId('pause-lifted')).toBeNull();
  });

  it('D3: focus stays on the Pause/Resume toggle while its call runs and after it, and a second press is ignored', async () => {
    const store = newStore();
    feed(store, ...start());
    let release: (r: SteerResult) => void = () => {};
    const api = makeApi();
    api.pause.mockImplementation(() => new Promise<SteerResult>((res) => (release = res)));
    setup(store, api);
    const user = userEvent.setup();
    const btn = screen.getByTestId('steer-pause');
    btn.focus();
    await user.keyboard('{Enter}');
    expect(document.activeElement).toBe(btn);
    expect(btn.getAttribute('aria-disabled')).toBe('true');
    expect((btn as HTMLButtonElement).disabled).toBe(false);
    await user.keyboard('{Enter}');
    expect(api.pause).toHaveBeenCalledTimes(1);
    await act(async () => release(ok()));
    expect(document.activeElement).toBe(btn);
    expect(btn.getAttribute('aria-disabled')).toBeNull();
  });

  it('D3: after Withdraw by keyboard, focus is on the note row, not the page', async () => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'a'));
    setup(store);
    const user = userEvent.setup();
    screen.getByTestId('steer-withdraw').focus();
    await user.keyboard(' ');
    await feed(store, withdrawn('n1'));
    expect(screen.queryByTestId('steer-withdraw')).toBeNull();
    expect(document.activeElement).toBe(notes()[0]);
  });
});

describe('disabled states (TRD §5.8)', () => {
  const offState = (r: ReturnType<typeof setup>) => {
    expect(box().disabled).toBe(true);
    expect(send().disabled).toBe(true);
    expect((screen.getByTestId('steer-pause') as HTMLButtonElement).disabled).toBe(true);
    return screen.getAllByTestId('steer-disabled')[0]!.textContent ?? '';
  };

  it('Flag off: the box and pause are disabled with text saying how to enable interaction.steer', () => {
    const store = newStore();
    feed(store, ...start());
    const r = setup(store, makeApi(), { steer: false });
    expect(offState(r)).toContain('interaction.steer');
    expect(offState(r)).toContain('SPECWAVE_INTERACTION_STEER=true');
    expect(box().getAttribute('aria-describedby')).toContain(screen.getByTestId('steer-disabled').id);
  });

  it('server disconnected', async () => {
    const store = newStore();
    feed(store, ...start());
    const r = setup(store, makeApi(), { conn: { state: 'offline', reason: 'failures' } });
    expect(offState(r)).toBe('The server cannot be reached, so notes and pause are unavailable until it reconnects.');
    await act(async () => r.conn.set(CONNECTED));
    expect(box().disabled).toBe(false);
    await act(async () => r.conn.set({ state: 'reconnecting', reason: '' }));
    expect(box().disabled).toBe(true);
  });

  it('agent has ended', () => {
    const store = newStore();
    feed(store, ...start(), ev('agent.stop', 'ag1', { exit: 'ok' }));
    const r = setup(store);
    expect(offState(r)).toBe('This agent has ended, so it can no longer take notes or be paused.');
  });

  it('replay is read-only', () => {
    const store = newStore();
    feed(store, ...start());
    const r = setup(store, makeApi(), { replay: true });
    expect(offState(r)).toContain('Replay is read-only');
  });

  it('an unknown flag leaves the box on, and a 403 steering_disabled turns it off with the reason', async () => {
    const store = newStore();
    feed(store, ...start());
    const r = setup(store, makeApi({ post: { kind: 'disabled' } }), { steer: null });
    expect(box().disabled).toBe(false);
    type('hello');
    await act(async () => {
      fireEvent.click(send());
    });
    expect(r.steer.get()).toBe(false);
    expect(box().disabled).toBe(true);
    expect(box().value).toBe('hello'); // the draft is kept
    expect(screen.getAllByTestId('steer-disabled')[0]!.textContent).toContain('interaction.steer');
  });

  it('a refused note keeps the draft and says why', async () => {
    const store = newStore();
    feed(store, ...start());
    setup(store, makeApi({ post: { kind: 'refused', status: 409, code: 'queue_full' } }));
    type('hello');
    await act(async () => {
      fireEvent.click(send());
    });
    expect(box().value).toBe('hello');
    expect(screen.getByTestId('steer-error').textContent).toBe('Too many notes are waiting for this agent. Wait for one to be delivered.');
  });
});

describe('text safety (SEC-09)', () => {
  it('markup in a note shows as literal characters and creates no element; a bidi control is escaped', () => {
    const store = newStore();
    const evil = '<b>now</b><img src=x onerror=alert(1)>';
    feed(store, ...start(), queued('n1', evil), delivered('n1'), queued('n2', 'a‮b'));
    const { container } = setup(store);
    const list = screen.getByTestId('steer-notes');
    expect(list.textContent).toContain(evil);
    expect(list.querySelector('b, img')).toBeNull();
    expect(container.querySelector('b, img, script')).toBeNull();
    expect(within(list).getAllByTestId('hidden-control')[0]!.textContent).toBe('U+202E');
  });

  it('the source holds no HTML injection', () => {
    for (const f of ['components/SteerComposer.tsx', 'components/SteerCardBadges.tsx']) {
      const src = srcFile(f);
      expect(src).not.toMatch(/innerHTML|dangerouslySetInnerHTML|outerHTML|insertAdjacentHTML|eval\(/);
    }
  });
});

describe('motion and language (NFR-09, FR-82)', () => {
  it('Delivered with reduced motion: no transition or animation on the panel, and the live region announces the delivery', async () => {
    emulateReducedMotion('reduce');
    loadStyles();
    const style = document.createElement('style');
    style.setAttribute('data-test-css', '');
    style.textContent = srcFile('components/steer.css');
    document.head.appendChild(style);
    const store = newStore();
    feed(store, ...start(), queued('n1', 'hello'));
    setup(store);
    await feed(store, delivered('n1'));
    for (const el of screen.getByTestId('steer-composer').querySelectorAll('*')) {
      const s = getComputedStyle(el);
      expect(s.transitionDuration, el.className.toString()).toMatch(/^0s(, 0s)*$/);
      expect(s.animationDuration, el.className.toString()).toMatch(/^0s(, 0s)*$/);
    }
    expect(notes()[0]!.getAttribute('data-status')).toBe('delivered');
    expect(screen.getByTestId('steer-announce').getAttribute('aria-live')).toBe('polite');
    expect(announce()).toBe(`Note delivered to worker at ${clock(5)}.`);
  });

  it('the stylesheet has no animation of its own and no literal colour', () => {
    const css = srcFile('components/steer.css');
    expect(css).not.toMatch(/@keyframes|animation:|transition:/);
    expect(css).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgba?\(|hsla?\(/);
  });

  it('Indonesian renders every visible string from its catalogue', () => {
    setLang('id');
    const store = newStore();
    feed(store, ...start(), queued('n1', 'halo'), delivered('n1'));
    setup(store);
    expect(send().textContent).toBe('Kirim catatan');
    expect(screen.getByTestId('steer-pause').textContent).toBe('Jeda agen');
    expect(within(notes()[0]!).getByTestId('status-badge').textContent).toBe('Terkirim');
    expect(notes()[0]!.textContent).toContain(`Terkirim pukul ${clock(5)}, sebelum pemanggilan alat.`);
  });

  it('the controls are native buttons and a labelled box, so the keyboard reaches them in order', async () => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'a'), queued('n2', 'b'), expired('n2'));
    setup(store);
    const user = userEvent.setup();
    const names: string[] = [];
    for (let i = 0; i < 6; i++) {
      await user.tab();
      const el = document.activeElement as HTMLElement;
      names.push(el.getAttribute('data-testid') ?? el.tagName);
    }
    expect(names).toEqual(['steer-text', 'steer-pause', 'steer-withdraw', 'steer-resend', 'BODY', 'steer-text']);
    expect(screen.getByLabelText('Note for worker')).toBe(box());
  });
});

describe('defects of the Stage 5 run (S1, S2, S3, F1, F5)', () => {
  const expiredStore = (): Store => {
    const store = newStore();
    feed(store, ...start(), queued('n1', 'Use the scratch database.'), expired('n1'));
    return store;
  };

  it('S1: closing the Resend box with Cancel, Send, or Ctrl+Enter puts focus on that note\'s Resend button, not the page', async () => {
    const user = userEvent.setup();
    // Cancel
    let r = setup(expiredStore());
    await user.click(screen.getByTestId('steer-resend'));
    await user.click(screen.getByTestId('steer-cancel'));
    expect(screen.queryByTestId('steer-resend-form')).toBeNull();
    expect(document.activeElement).toBe(screen.getByTestId('steer-resend'));
    r.unmount();
    // Send with the button
    r = setup(expiredStore());
    await user.click(screen.getByTestId('steer-resend'));
    await user.click(within(screen.getByTestId('steer-resend-form')).getByTestId('steer-send'));
    expect(screen.queryByTestId('steer-resend-form')).toBeNull();
    expect(document.activeElement).toBe(screen.getByTestId('steer-resend'));
    r.unmount();
    // Ctrl+Enter in the box
    r = setup(expiredStore());
    await user.click(screen.getByTestId('steer-resend'));
    await user.keyboard('{Control>}{Enter}{/Control}');
    expect(screen.queryByTestId('steer-resend-form')).toBeNull();
    expect(document.activeElement).toBe(screen.getByTestId('steer-resend'));
    expect(document.activeElement).not.toBe(document.body);
  });

  it('S2: Send stays enabled (aria-disabled) while its call runs, a second press is ignored, and a refused note leaves focus on a live control', async () => {
    const store = newStore();
    feed(store, ...start());
    let release: (r: SteerResult) => void = () => {};
    const api = makeApi();
    api.post.mockImplementation(() => new Promise<SteerResult>((res) => (release = res)));
    setup(store, api);
    const user = userEvent.setup();
    type('please stop');
    send().focus();
    await user.keyboard('{Enter}');
    expect(document.activeElement).toBe(send());
    expect(send().getAttribute('aria-disabled')).toBe('true');
    expect(send().disabled).toBe(false);
    await user.keyboard('{Enter}');
    expect(api.post).toHaveBeenCalledTimes(1);
    await act(async () => release({ kind: 'refused', status: 409, code: 'agent_not_running' }));
    expect(screen.getByTestId('steer-error')).toBeTruthy();
    expect(document.activeElement).not.toBe(document.body);
    expect(document.activeElement === box() || document.activeElement === send()).toBe(true);
    expect(box().value).toBe('please stop');
    expect(send().getAttribute('aria-disabled')).toBeNull();
  });

  it('S3: Dismiss on the lifted-pause notice moves focus to the Pause toggle, not the page', async () => {
    const store = newStore();
    feed(store, ...start(), ev('agent.pause', 'ag1', { reason: 'user' }));
    setup(store);
    await feed(store, ev('agent.resume', 'ag1', { reason: 'expired' }, 600));
    const user = userEvent.setup();
    await user.click(within(screen.getByTestId('pause-lifted')).getByRole('button'));
    expect(screen.queryByTestId('pause-lifted')).toBeNull();
    expect(document.activeElement).toBe(screen.getByTestId('steer-pause'));
  });

  it('F1: a note whose text was not recorded says so and offers no Resend', () => {
    const store = newStore();
    feed(store, ...start(), ev('steer.queued', 'ag1', { note_id: 'n1', text_hash: 'abc', text_len: 12 }, 1), expired('n1'));
    const r = setup(store);
    expect(screen.getByTestId('steer-note-unrecorded').textContent).toBe('The text of this note was not recorded (store.capture_content is off).');
    expect(screen.queryByTestId('steer-resend')).toBeNull();
    r.unmount();
    setLang('id');
    setup(store);
    expect(screen.getByTestId('steer-note-unrecorded').textContent).toContain('tidak direkam');
  });

  it('F5: a paused agent that ends is not announced as resumed', async () => {
    const store = newStore();
    feed(store, ...start(), ev('agent.pause', 'ag1', { reason: 'user' }));
    setup(store);
    await feed(store, ev('agent.stop', 'ag1', { exit: 'ok' }, 20));
    expect(announce()).not.toContain('resumed');
    expect(screen.getByTestId('steer-pause').textContent).toBe('Pause agent');
  });

  it('F5: a user resume is still announced as resumed', async () => {
    const store = newStore();
    feed(store, ...start(), ev('agent.pause', 'ag1', { reason: 'user' }));
    setup(store);
    await feed(store, ev('agent.resume', 'ag1', { reason: 'user' }, 20));
    expect(announce()).toBe('worker resumed.');
  });
});
