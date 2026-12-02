import { describe, expect, it } from 'vitest';
import { eid, msgEvent } from '../test/messages';
import { defaultChange, LIST_CAP, listMessages } from './messages';
import { fold } from './store';

// message-stream › Per-change message list, Bounded DOM size (tasks 2.1; FR-42).
describe('listMessages', () => {
  // FR-25: the server writes a change on a message only from a stage signal, so most are Unassigned.
  it('with withUnassigned, the messages with no change come with the change\'s own, newest first', () => {
    const state = fold([
      msgEvent(1, 'brief', { change: 'add-auth' }),
      msgEvent(2, 'brief', { change: 'add-search' }),
      msgEvent(3, 'report', { change: '' }),
      msgEvent(4, 'relay', { change: 'add-auth' }),
    ]);
    expect(listMessages(state, 'add-auth', undefined, true).map((m) => m.id)).toEqual([eid(4), eid(3), eid(1)]);
    expect(listMessages(state, 'add-auth').map((m) => m.id)).toEqual([eid(4), eid(1)]);
    expect(listMessages(state, '', undefined, true).map((m) => m.id)).toEqual([eid(3)]);
  });

  it('lists only the selected change, newest first', () => {
    const state = fold([
      msgEvent(1, 'brief', { change: 'add-auth' }),
      msgEvent(2, 'brief', { change: 'add-search' }),
      msgEvent(3, 'report', { change: 'add-auth' }),
      msgEvent(4, 'relay', { change: '' }),
    ]);
    expect(listMessages(state, 'add-auth').map((m) => m.id)).toEqual([eid(3), eid(1)]);
    expect(listMessages(state, 'add-search').map((m) => m.id)).toEqual([eid(2)]);
    expect(listMessages(state, '').map((m) => m.id)).toEqual([eid(4)]);
    expect(listMessages(state, 'no-such-change')).toEqual([]);
  });

  it('keeps the 150 newest of 200', () => {
    const events = Array.from({ length: 200 }, (_, i) => msgEvent(i + 1, 'brief', { change: 'add-auth' }));
    const got = listMessages(fold(events), 'add-auth');
    expect(LIST_CAP).toBe(150);
    expect(got).toHaveLength(150);
    expect(got[0]!.id).toBe(eid(200));
    expect(got[149]!.id).toBe(eid(51));
  });

  it('counts the cap among the change\'s own messages, not the ring', () => {
    const events = [msgEvent(1, 'brief', { change: 'a' })];
    for (let i = 2; i <= 400; i++) events.push(msgEvent(i, 'brief', { change: 'b' }));
    expect(listMessages(fold(events), 'a').map((m) => m.id)).toEqual([eid(1)]);
  });
});

describe('defaultChange', () => {
  it('follows the newest message, else the first change, else Unassigned', () => {
    expect(defaultChange(fold([]))).toBe('');
    const s = fold([msgEvent(1, 'brief', { change: 'a' }), msgEvent(2, 'brief', { change: 'b' })]);
    expect(defaultChange(s)).toBe('b');
    const noMessages = fold([{ id: eid(1), kind: 'agent.spawn', change_id: 'z', agent: { id: 'x' } }]);
    expect(defaultChange(noMessages)).toBe('z');
  });
});
