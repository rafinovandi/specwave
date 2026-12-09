import { cleanup, render, screen, within } from '@testing-library/preact';
import { afterEach, describe, expect, it } from 'vitest';
import { setLang } from '../i18n';
import { agent, change, group, message, stateOf } from '../test/crew';
import { AgentCard, cutBody, filesLabel, type LastMessage } from './AgentCard';
import { buildCrew } from './crew-model';
import { lastMessageOf, newestPerReceiver } from './last-message';
import type { Change } from '../state/types';

// crew-card-liveliness › Last message to the agent, Files touched, Change task progress, Grouped runs (FR-30, FR-32, SEC-09).
type Extra = { change?: Change | undefined; last?: LastMessage | undefined };
function card(state: ReturnType<typeof stateOf>, key: string, extra: Extra = {}) {
  const c = buildCrew(state).cards.get(key)!;
  return render(
    <AgentCard card={c} parentName="Orchestrator" selected={false} tabbable={true} onOpen={() => {}} onFocusCard={() => {}} setEl={() => {}} {...extra} />,
  );
}
const one = (a: Parameters<typeof agent>[1] = {}) => stateOf({ agents: [agent('main'), agent('a1', { type: 'backend-engineer', ...a })] });

afterEach(() => {
  cleanup();
  setLang('en');
});

describe('files touched on the card', () => {
  it.each([
    [['a.go', 'b.go', 'c.go'], '3 files'],
    [['a.go'], '1 file'],
  ])('%j reads %s', (files, text) => {
    card(one({ files }), 'a1');
    expect(screen.getByTestId('agent-files').textContent).toBe(text);
  });

  it('shows no count and no facts line when the agent wrote nothing', () => {
    card(one(), 'a1');
    expect(screen.queryByTestId('agent-files')).toBeNull();
    expect(screen.queryByTestId('agent-facts')).toBeNull();
  });

  it('reads "64+ files" for a full list', () => {
    card(one({ files: Array.from({ length: 64 }, (_, i) => `/r/f${i}`) }), 'a1');
    expect(screen.getByTestId('agent-files').textContent).toBe('64+ files');
  });

  it('is worded in Bahasa Indonesia', () => {
    setLang('id');
    expect(filesLabel(3)).toBe('3 berkas');
    expect(filesLabel(64)).toBe('64+ berkas');
  });
});

describe('change task progress on the card', () => {
  const c = change('add-auth', { completed_tasks: 3, total_tasks: 10 });
  it('reads "3/10 change tasks" for an agent of the change', () => {
    card(one({ change_id: 'add-auth' }), 'a1', { change: c });
    expect(screen.getByTestId('agent-change-tasks').textContent).toBe('3/10 change tasks');
  });

  it('is absent without a change, for a change with no task count, and for the orchestrator', () => {
    card(one(), 'a1');
    expect(screen.queryByTestId('agent-change-tasks')).toBeNull();
    cleanup();
    card(one({ change_id: 'add-auth' }), 'a1', { change: change('add-auth', { total_tasks: 0 }) });
    expect(screen.queryByTestId('agent-change-tasks')).toBeNull();
    cleanup();
    card(stateOf({ agents: [agent('main', { change_id: 'add-auth' })] }), 'main', { change: c });
    expect(screen.queryByTestId('agent-change-tasks')).toBeNull();
  });

  it('follows the change: a later sync moves 3/10 to 4/10', () => {
    const state = one({ change_id: 'add-auth' });
    const m = buildCrew(state).cards.get('a1')!;
    const props = { parentName: '', selected: false, tabbable: true, onOpen: () => {}, onFocusCard: () => {}, setEl: () => {} };
    const { rerender } = render(<AgentCard card={m} change={c} {...props} />);
    expect(screen.getByTestId('agent-change-tasks').textContent).toBe('3/10 change tasks');
    rerender(<AgentCard card={m} change={{ ...c, completed_tasks: 4 }} {...props} />);
    expect(screen.getByTestId('agent-change-tasks').textContent).toBe('4/10 change tasks');
  });

  it('shows files and tasks together on one line', () => {
    card(one({ change_id: 'add-auth', files: ['a'] }), 'a1', { change: c });
    expect(screen.getByTestId('agent-facts').textContent).toBe('1 file3/10 change tasks');
  });

  it('is worded in Bahasa Indonesia', () => {
    setLang('id');
    card(one({ change_id: 'add-auth' }), 'a1', { change: c });
    expect(screen.getByTestId('agent-change-tasks').textContent).toBe('3/10 tugas perubahan');
  });
});

describe('last message footer', () => {
  const last = (over: Partial<LastMessage> = {}): LastMessage => ({ from: 'Orchestrator', kind: 'msg.brief', text: 'Implement the login form', ...over });

  it('Brief from the orchestrator: "↳ Orchestrator: Implement the login form"', () => {
    card(one(), 'a1', { last: last() });
    expect(screen.getByTestId('agent-last-message').textContent).toBe('↳ Orchestrator: Implement the login form');
    expect(screen.getByTestId('agent-last-message').querySelector('[aria-hidden="true"]')!.textContent).toBe('↳');
  });

  it('Long body cut on the card: the first 140 code points and an ellipsis', () => {
    const text = '\u{1F600}'.repeat(600);
    card(one(), 'a1', { last: last({ text }) });
    expect(screen.getByTestId('agent-last-message').querySelector('.sw-agent__lasttext')!.textContent).toBe('\u{1F600}'.repeat(140) + '…');
    expect(cutBody('x'.repeat(140))).toBe('x'.repeat(140));
    expect(cutBody('x'.repeat(141))).toBe('x'.repeat(140) + '…');
  });

  it('Markup in a brief: shown literally, no element created', () => {
    const bad = '<img src=x onerror=alert(1)>';
    const { container } = card(one(), 'a1', { last: last({ text: bad }) });
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByTestId('agent-last-message').querySelector('.sw-agent__lasttext')!.textContent).toBe(bad);
  });

  it('Body not captured: the sender and the kind word, no body', () => {
    card(one(), 'a1', { last: last({ text: '' }) });
    const el = screen.getByTestId('agent-last-message');
    expect(el.textContent).toBe('↳ Orchestrator · Brief');
    expect(el.querySelector('.sw-agent__lasttext')).toBeNull();
  });

  it('No message yet: no footer', () => {
    card(one(), 'a1');
    expect(screen.queryByTestId('agent-last-message')).toBeNull();
  });

  it('the kind word follows the language', () => {
    setLang('id');
    card(one(), 'a1', { last: last({ text: '', kind: 'msg.report' }) });
    expect(screen.getByTestId('agent-last-message').textContent).toBe('↳ Orchestrator · Laporan');
  });
});

describe('newest message per receiver', () => {
  const state = stateOf({
    agents: [agent('main'), agent('a1', { type: 'backend-engineer' }), agent('a2', { type: '' })],
    messages: [
      message('m1', 'main', 'a1', 'old brief'),
      message('m2', 'main', 'a1', 'newer brief'),
      message('m3', 'a1', 'main', 'the report', 'msg.report'),
      message('m4', 'a2', 'a1', 'from an agent with no type', 'msg.relay'),
    ],
  });
  const newest = newestPerReceiver(state.messages);

  it('keeps the newest to each receiver', () => {
    expect([...newest.keys()].sort()).toEqual(['a1', 'main']);
    expect(newest.get('a1')!.id).toBe('m4');
    expect(newest.get('main')!.text).toBe('the report');
  });

  it('names the sender: Orchestrator for main, else its type, else its id', () => {
    expect(lastMessageOf(state, newest, 'main')).toEqual({ from: 'backend-engineer', kind: 'msg.report', text: 'the report' });
    expect(lastMessageOf(state, newest, 'a1')!.from).toBe('a2');
    expect(lastMessageOf(stateOf({ agents: [agent('main')], messages: [message('m', 'main', 'x', 'hi')] }), newestPerReceiver([message('m', 'main', 'x', 'hi')]), 'x')!.from).toBe('Orchestrator');
  });

  it('is undefined when no message names the agent as receiver', () => {
    expect(lastMessageOf(state, newest, 'a2')).toBeUndefined();
  });

  it('a group head uses its latest run\'s messages', () => {
    const g = stateOf({
      agents: [agent('main'), agent('r1', { type: 'reviewer', group: 'r1' }), agent('r2', { type: 'reviewer', group: 'r1' })],
      groups: [group('r1', ['r1', 'r2'], { type: 'reviewer' })],
      messages: [message('m1', 'main', 'r1', 'first run'), message('m2', 'main', 'r2', 'second run')],
    });
    expect(buildCrew(g).cards.get('r1')!.agent.id).toBe('r2');
    expect(lastMessageOf(g, newestPerReceiver(g.messages), buildCrew(g).cards.get('r1')!.agent.id)!.text).toBe('second run');
  });
});

describe('a run group head', () => {
  const grouped = () =>
    stateOf({
      agents: [
        agent('main'),
        agent('b1', { type: 'backend-engineer', group: 'b1', status: 'done', started_at: '2026-11-30T10:00:01.000Z' }),
        agent('b2', { type: 'backend-engineer', group: 'b1', status: 'done', started_at: '2026-11-30T10:00:02.000Z' }),
        agent('b3', { type: 'backend-engineer', group: 'b1', status: 'running', activity: 'go test ./...', started_at: '2026-11-30T10:00:03.000Z' }),
      ],
      groups: [group('b1', ['b1', 'b2', 'b3'], { type: 'backend-engineer', latest: 'b3' })],
    });

  it('reads "backend-engineer · 3 runs" with the latest run status and "Run 3 of 3:" before its activity', () => {
    card(grouped(), 'b1');
    expect(document.querySelector('.sw-agent__name')!.textContent).toBe('backend-engineer · 3 runs');
    expect(within(screen.getByTestId('agent-card')).getByTestId('status-badge').textContent).toBe('Running');
    expect(screen.getByTestId('agent-activity').textContent).toBe('Run 3 of 3: go test ./...');
    expect(screen.getByTestId('agent-run-of').textContent).toBe('Run 3 of 3:');
  });

  it('a single run has no "Run i of n" and no run count', () => {
    card(one({ activity: 'go test ./...' }), 'a1');
    expect(screen.queryByTestId('agent-run-of')).toBeNull();
    expect(screen.getByTestId('agent-activity').textContent).toBe('go test ./...');
  });

  it('is worded in Bahasa Indonesia', () => {
    setLang('id');
    card(grouped(), 'b1');
    expect(screen.getByTestId('agent-activity').textContent).toBe('Proses 3 dari 3: go test ./...');
  });

  it('keeps run text as text', () => {
    const s = grouped();
    s.agents.b3 = { ...s.agents.b3!, activity: '<b>x</b>' };
    const { container } = card(s, 'b1');
    expect(container.querySelector('b')).toBeNull();
    expect(screen.getByTestId('agent-activity').textContent).toBe('Run 3 of 3: <b>x</b>');
  });
});

describe('running ring on the card badge', () => {
  it('a running card has the ring beside the unchanged running icon and word', () => {
    card(one({ status: 'running' }), 'a1');
    const badge = screen.getByTestId('status-badge');
    expect(badge.querySelector('.sw-status__ring')!.getAttribute('aria-hidden')).toBe('true');
    expect(badge.textContent).toBe('Running');
    expect(badge.querySelector('svg path')!.getAttribute('d')).toBe('M8 5.5v13l10-6.5z');
  });

  it.each(['queued', 'blocked', 'done', 'failed'] as const)('a %s card has no ring', (status) => {
    card(one({ status }), 'a1');
    expect(document.querySelector('.sw-status__ring')).toBeNull();
  });

  it('a paused running card has no ring and reads Paused', () => {
    card(one({ status: 'running', paused: true }), 'a1');
    expect(document.querySelector('.sw-status__ring')).toBeNull();
    expect(screen.getByTestId('status-badge').textContent).toBe('Paused');
  });
});
