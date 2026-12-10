import { describe, expect, it } from 'vitest';
import { agent, stateOf, workflow } from '../test/crew';
import { createObservable } from './observable';
import { eid, syncStore } from '../test/messages';
import { MAX_STARTED, noticeKind, promptView, rebuildPrompt, startedAfter, trackPrompts, type PromptNotice } from './command';
import type { CrewEvent } from './types';

// command-panel › Latest prompt shown as text, Prompt text privacy, Agents started by the prompt (task 4.1; FR-45).
const NOW = Date.UTC(2026, 10, 30, 3, 14, 15, 0);
const note = (n: number, type: string, payload: Record<string, unknown> = {}, session = 's1', at = NOW): CrewEvent => ({
  id: eid(n),
  ts: new Date(at).toISOString(),
  session_id: session,
  kind: 'note',
  agent: { id: 'main' },
  payload: { type, ...payload },
});
const prompt = (n: number, text: string, extra: Record<string, unknown> = {}, session = 's1', at = NOW): CrewEvent =>
  note(n, 'user_prompt', { prompt: text, prompt_hash: 'h', prompt_len: Array.from(text).length, ...extra }, session, at);

describe('trackPrompts', () => {
  const setup = () => {
    const store = syncStore();
    const into = createObservable<PromptNotice | null>(null);
    const off = trackPrompts(store, into, { now: () => NOW, replay: () => false });
    return { store, into, off };
  };

  it('Prompt sent: reads the text, the id, the time, the session, and the length', () => {
    const { store, into } = setup();
    store.apply(prompt(1, 'Fix the login bug'));
    expect(into.get()).toEqual({ session: 's1', id: eid(1), ts: new Date(NOW).toISOString(), text: 'Fix the login bug', len: 17, fresh: true });
  });

  it('Background agent result is not a prompt: a task_notification, skill, and turn_end are ignored', () => {
    const { store, into } = setup();
    store.apply(prompt(1, 'first'));
    for (const [i, type] of ['task_notification', 'skill', 'turn_end', 'notification'].entries()) store.apply(note(2 + i, type, { text: 'x', prompt: 'not a prompt' }));
    store.apply({ id: eid(9), ts: new Date(NOW).toISOString(), kind: 'tool.pre', payload: { type: 'user_prompt' } });
    expect(into.get()?.text).toBe('first');
  });

  it('Newer prompt: a second prompt replaces the first', () => {
    const { store, into } = setup();
    store.apply(prompt(1, 'first'));
    store.apply(prompt(2, 'second'));
    expect(into.get()).toMatchObject({ id: eid(2), text: 'second' });
  });

  it('Capture off: no text, the length only', () => {
    const { store, into } = setup();
    store.apply(note(1, 'user_prompt', { prompt_hash: 'h', prompt_len: 42 }));
    expect(into.get()).toMatchObject({ text: '', len: 42 });
  });

  it('a prompt older than 15 s is history, and so is one applied during a replay seek', () => {
    const { store, into } = setup();
    store.apply(prompt(1, 'old', {}, 's1', NOW - 60_000));
    expect(into.get()?.fresh).toBe(false);
    const store2 = syncStore();
    const into2 = createObservable<PromptNotice | null>(null);
    let seeking = true;
    trackPrompts(store2, into2, { replay: () => true, seeking: () => seeking });
    store2.apply(prompt(1, 'seek', {}, 's1', NOW - 86_400_000));
    expect(into2.get()?.fresh).toBe(false);
    seeking = false;
    store2.apply(prompt(2, 'tick', {}, 's1', NOW - 86_400_000));
    expect(into2.get()?.fresh).toBe(true);
  });

  it('stops after unsubscribe, and ignores a payload that is not an object', () => {
    const { store, into, off } = setup();
    store.apply({ ...prompt(1, 'x'), payload: 'x' });
    store.apply({ ...prompt(2, 'x'), payload: null });
    expect(into.get()).toBeNull();
    off();
    store.apply(prompt(3, 'x'));
    expect(into.get()).toBeNull();
  });
});

describe('rebuildPrompt', () => {
  it('a seek gives the last prompt shown, as history', () => {
    const into = createObservable<PromptNotice | null>(null);
    rebuildPrompt([prompt(1, 'a'), prompt(2, 'b'), note(3, 'task_notification')], into);
    expect(into.get()).toMatchObject({ id: eid(2), text: 'b', fresh: false });
    rebuildPrompt([note(3, 'skill')], into);
    expect(into.get()).toBeNull();
    rebuildPrompt([prompt(1, 'a')], into);
    rebuildPrompt([], into);
    expect(into.get()).toBeNull();
  });
});

describe('promptView', () => {
  it('Prompt sent: short text is as written', () => {
    expect(promptView('Fix the login bug')).toEqual({ command: '', text: 'Fix the login bug' });
  });

  it('Long prompt: 300 code points with line breaks become 120 code points with every whitespace run as one space, then an ellipsis', () => {
    const text = Array.from({ length: 60 }, (_, i) => `w${i}\n\n  x`).join('\n');
    const v = promptView(text);
    const collapsed = Array.from(text.replace(/\s+/g, ' ').trim()).slice(0, 120).join('');
    expect(Array.from(text).length).toBeGreaterThan(300);
    expect(v.command).toBe('');
    expect(v.text).toBe(collapsed + '…');
    expect(Array.from(v.text)).toHaveLength(121);
    expect(v.text).not.toMatch(/\s\s|\n/);
  });

  it('exactly 120 code points is not cut', () => {
    expect(promptView('a'.repeat(120)).text).toBe('a'.repeat(120));
    expect(promptView('a'.repeat(121)).text).toBe('a'.repeat(120) + '…');
  });

  it('Slash command: a leading command is its own token', () => {
    expect(promptView('/openspec-apply add-dark-mode')).toEqual({ command: '/openspec-apply', text: 'add-dark-mode' });
    expect(promptView('  /opsx:apply\n x ')).toEqual({ command: '/opsx:apply', text: 'x' });
    expect(promptView('/openspec-apply')).toEqual({ command: '/openspec-apply', text: '' });
  });

  it('a path or a slash in the middle is not a command', () => {
    expect(promptView('/usr/bin/env run')).toEqual({ command: '', text: '/usr/bin/env run' });
    expect(promptView('run /openspec-apply')).toEqual({ command: '', text: 'run /openspec-apply' });
  });

  it('counts an emoji as one code point, and reads a lone surrogate as U+FFFD', () => {
    const emoji = '\u{1F680}'.repeat(121);
    expect(Array.from(promptView(emoji).text)).toHaveLength(121);
    expect(promptView(emoji).text.endsWith('…')).toBe(true);
    expect(promptView('a\uD800b').text).toBe('a�b');
  });

  it('Markup in a prompt stays literal text', () => {
    expect(promptView('<img src=x onerror=alert(1)> **bold**').text).toBe('<img src=x onerror=alert(1)> **bold**');
  });
});

describe('noticeKind', () => {
  const base: PromptNotice = { session: 's', id: 'i', ts: null, text: '', len: null, fresh: false };
  it('text, then not stored, then not in this export, then not available', () => {
    expect(noticeKind({ ...base, text: 'x' }, false)).toBe('text');
    expect(noticeKind({ ...base, len: 42 }, null)).toBe('notStored');
    expect(noticeKind(base, false)).toBe('notInExport');
    expect(noticeKind(base, true)).toBe('unavailable');
    expect(noticeKind(base, null)).toBe('unavailable');
  });
});

describe('startedAfter', () => {
  const T = '2026-11-30T10:00:00.000Z';
  const at = (s: number) => new Date(Date.parse(T) + s * 1000).toISOString();

  it('lists the agents the orchestrator started at or after the prompt, in start order', () => {
    const state = stateOf({
      agents: [
        agent('main'),
        agent('qa', { started_at: at(5) }),
        agent('backend', { started_at: at(1) }),
        agent('frontend', { started_at: at(3) }),
        agent('before', { started_at: at(-1) }),
        agent('grandchild', { started_at: at(2), parent_id: 'backend' }),
      ],
    });
    const { items, more } = startedAfter(state, T);
    expect(items.map((s) => s.id)).toEqual(['backend', 'frontend', 'qa']);
    expect(more).toBe(0);
  });

  it('includes an agent that started at the very moment of the prompt, and orders a tie by id', () => {
    const state = stateOf({ agents: [agent('main'), agent('b', { started_at: T }), agent('a', { started_at: T })] });
    expect(startedAfter(state, T).items.map((s) => s.id)).toEqual(['a', 'b']);
  });

  it('merges the workflow runs the orchestrator launched, by start time', () => {
    const state = stateOf({
      agents: [agent('main'), agent('qa', { started_at: at(5) })],
      workflows: [workflow('r1', [], { started_at: at(2) }), workflow('r2', [], { started_at: at(1), agent_id: 'qa' })],
    });
    expect(startedAfter(state, T).items.map((s) => [s.id, s.run !== null])).toEqual([['r1', true], ['qa', false]]);
  });

  it('12 started agents give 8 and a count of 4', () => {
    const agents = [agent('main'), ...Array.from({ length: 12 }, (_, i) => agent(`a${String(i).padStart(2, '0')}`, { started_at: at(i + 1) }))];
    const { items, more } = startedAfter(stateOf({ agents }), T);
    expect(MAX_STARTED).toBe(8);
    expect(items.map((s) => s.id)).toEqual(Array.from({ length: 8 }, (_, i) => `a${String(i).padStart(2, '0')}`));
    expect(more).toBe(4);
  });

  it('lists nothing without a prompt time, or for an agent with no start time', () => {
    const state = stateOf({ agents: [agent('main'), agent('x', { started_at: null })] });
    expect(startedAfter(state, null)).toEqual({ items: [], more: 0 });
    expect(startedAfter(state, T).items).toEqual([]);
  });
});

describe('trackPrompts › a seek ends the illustration (FR-72, FR-45)', () => {
  it('history seen after a fresh prompt sets the notice again with fresh false; a fresh event does not', () => {
    const store = syncStore();
    const into = createObservable<PromptNotice | null>(null);
    let seeking = false;
    trackPrompts(store, into, { replay: () => true, seeking: () => seeking });
    store.apply(prompt(1, 'go'));
    expect(into.get()?.fresh).toBe(true);
    store.apply({ id: eid(2), ts: new Date(NOW).toISOString(), session_id: 's1', kind: 'tool.pre', agent: { id: 'main' }, payload: {} });
    expect(into.get()?.fresh).toBe(true);
    seeking = true;
    store.apply({ id: eid(3), ts: new Date(NOW).toISOString(), session_id: 's1', kind: 'tool.pre', agent: { id: 'main' }, payload: {} });
    expect(into.get()).toMatchObject({ id: eid(1), text: 'go', fresh: false });
  });
});
