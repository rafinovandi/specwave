import { act, render, screen, within } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { createHandoffQueue, type Handoff } from '../state/handoffQueue';
import type { CrewEvent } from '../state/types';
import { eid, msgEvent, syncStore } from '../test/messages';
import { MessageStream } from './MessageStream';

// message-stream › the list (tasks 2.1 to 2.4, 4.1; FR-42, FR-44, FR-84, FR-85, SEC-09).
const NOW = () => Date.now();
const setup = (changeId?: string) => {
  const store = syncStore();
  const queue = createHandoffQueue();
  // HandoffSpark takes hand-offs off the queue at once, so record what is pushed.
  const pushed: Handoff[] = [];
  const push = queue.push;
  queue.push = (h) => {
    pushed.push(h);
    push(h);
  };
  const view = render(<MessageStream store={store} queue={queue} changeId={changeId} />);
  return { store, queue, pushed, view };
};
const items = () => screen.queryAllByTestId('message');
const feed = (store: ReturnType<typeof syncStore>, ...events: CrewEvent[]) =>
  act(() => store.applyAll(events));

describe('MessageStream list', () => {
  it('shows the empty state until a message of the selected change arrives', () => {
    const { store } = setup('add-auth');
    expect(items()).toHaveLength(0);
    expect(document.querySelector('[data-empty="stream"]')).not.toBeNull();
    feed(store, msgEvent(1, 'brief', { change: 'add-search' }));
    expect(items()).toHaveLength(0);
    feed(store, msgEvent(2, 'brief', { change: 'add-auth' }));
    expect(items()).toHaveLength(1);
    expect(document.querySelector('[data-empty="stream"]')).toBeNull();
  });

  it('Change selected: lists only that change, newest at the top', () => {
    const { store } = setup('add-auth');
    feed(
      store,
      msgEvent(1, 'brief', { change: 'add-auth', text: 'first' }),
      msgEvent(2, 'brief', { change: 'add-search', text: 'other' }),
      msgEvent(3, 'report', { change: 'add-auth', text: 'second' }),
    );
    expect(screen.getAllByTestId('message-body').map((b) => b.textContent)).toEqual(['second', 'first']);
  });

  it('follows the newest message\'s change when none is chosen', () => {
    const { store } = setup();
    feed(store, msgEvent(1, 'brief', { change: 'a', text: 'in a' }), msgEvent(2, 'brief', { change: 'b', text: 'in b' }));
    expect(screen.getAllByTestId('message-body').map((b) => b.textContent)).toEqual(['in b']);
  });

  it('marks every rendered row as an action (data-sw-action), so a click on it keeps the agent drawer open', () => {
    const { store } = setup('');
    feed(store, msgEvent(1, 'brief', { text: 'one' }), msgEvent(2, 'report', { text: 'two' }), msgEvent(3, 'relay', { text: 'three' }));
    expect(items()).toHaveLength(3);
    for (const row of items()) expect(row.hasAttribute('data-sw-action')).toBe(true);
  });

  it('200 messages: renders exactly the 150 newest, in order', () => {
    const { store } = setup('add-auth');
    feed(store, ...Array.from({ length: 200 }, (_, i) => msgEvent(i + 1, 'brief', { change: 'add-auth', text: `m${i + 1}` })));
    const bodies = screen.getAllByTestId('message-body').map((b) => b.textContent);
    expect(bodies).toHaveLength(150);
    expect(bodies[0]).toBe('m200');
    expect(bodies[149]).toBe('m51');
    expect(items()).toHaveLength(150);
  });

  it('keeps the list at 150 as more arrive while it is shown', () => {
    const { store } = setup('add-auth');
    feed(store, ...Array.from({ length: 150 }, (_, i) => msgEvent(i + 1, 'brief', { change: 'add-auth' })));
    feed(store, msgEvent(151, 'report', { change: 'add-auth', text: 'newest' }));
    expect(items()).toHaveLength(150);
    expect(screen.getAllByTestId('message-body')[0]!.textContent).toBe('newest');
  });
});

const KINDS = ['brief', 'report', 'relay', 'followup', 'resume', 'error'] as const;

describe('MessageStream item', () => {
  it.each(KINDS)('%s: shows the kind as a word and an icon, with sender, receiver, and time', (kind) => {
    const { store } = setup('');
    feed(store, msgEvent(1, kind, { from: 'sender-1', to: 'receiver-2', text: 'hello', at: Date.UTC(2026, 10, 30, 3, 14, 15) }));
    const item = items()[0]!;
    const word = en[`stream.kind.${kind}`];
    expect(item.querySelector('.sw-msg__word')!.textContent).toBe(word);
    // The icon is decorative: the word carries the meaning (FR-85).
    expect(item.querySelector('.sw-msg__kind svg.sw-icon')!.getAttribute('aria-hidden')).toBe('true');
    expect(item.getAttribute('data-kind')).toBe(kind);
    expect(screen.getByTestId('message-from').textContent).toBe('sender-1');
    expect(screen.getByTestId('message-to').textContent).toBe('receiver-2');
    expect(item.querySelector('time')!.getAttribute('datetime')).toBe('2026-11-30T03:14:15.000Z');
    expect(item.querySelector('time')!.textContent).toMatch(/^\d{2}:\d{2}:\d{2}$/);
    // Sender and receiver are named for a screen reader as well as drawn.
    expect(item.textContent).toContain(`${en['stream.from']}: sender-1`);
    expect(item.textContent).toContain(`${en['stream.to']}: receiver-2`);
  });

  it('uses a different icon shape for each kind, so colour is never the only cue', () => {
    const { store } = setup('');
    feed(store, ...KINDS.map((k, i) => msgEvent(i + 1, k)));
    const shapes = new Set(items().map((i) => i.querySelector('.sw-msg__kind svg')!.innerHTML));
    expect(shapes.size).toBe(6);
  });

  it('Relay message: shows the word, its icon, and the agent it was relayed via', () => {
    const { store } = setup('');
    feed(store, msgEvent(1, 'relay', { from: 'a', to: 'b', via: 'relay-agent' }));
    const item = items()[0]!;
    expect(item.querySelector('.sw-msg__word')!.textContent).toBe('Relay');
    expect(item.querySelector('.sw-msg__kind svg')).not.toBeNull();
    expect(within(item).getByTestId('message-via').textContent).toBe(`${en['stream.via']} relay-agent`);
  });

  it('shows no via for the other kinds', () => {
    const { store } = setup('');
    feed(store, msgEvent(1, 'brief'));
    expect(screen.queryByTestId('message-via')).toBeNull();
  });

  it('Markup in body: shows the markup literally, as one text node', () => {
    const { store } = setup('');
    const markup = '<img src=x onerror=alert(1)><b>bold</b> **not bold** [a](javascript:alert(1)) &amp; <script>1</script>';
    feed(store, msgEvent(1, 'brief', { text: markup }));
    const body = screen.getByTestId('message-body');
    expect(body.textContent).toBe(markup);
    expect(body.childNodes).toHaveLength(1);
    expect(body.childNodes[0]!.nodeType).toBe(Node.TEXT_NODE);
    expect(document.querySelector('img, b, script, a')).toBeNull();
  });

  it('Markup in an agent id and a via is text too', () => {
    const { store } = setup('');
    feed(store, msgEvent(1, 'relay', { from: '<i>x</i>', to: '<u>y</u>', via: '<s>z</s>' }));
    expect(document.querySelector('i, u, s')).toBeNull();
    expect(screen.getByTestId('message-from').textContent).toBe('<i>x</i>');
  });

  it('Truncated body: shows the truncated text and a marker', () => {
    const { store } = setup('');
    feed(store, msgEvent(1, 'report', { text: 'x'.repeat(2500) }));
    expect(Array.from(screen.getByTestId('message-body').textContent!)).toHaveLength(2000);
    expect(screen.getByTestId('message-truncated').textContent).toBe(en['stream.truncated']);
  });

  it('shows no marker for a body that was not cut', () => {
    const { store } = setup('');
    feed(store, msgEvent(1, 'report', { text: 'x'.repeat(2000) }));
    expect(screen.queryByTestId('message-truncated')).toBeNull();
  });

  it('leaves out the body of a message with none', () => {
    const { store } = setup('');
    feed(store, msgEvent(1, 'error', { text: '' }));
    expect(items()).toHaveLength(1);
    expect(screen.queryByTestId('message-body')).toBeNull();
  });

  it('takes every visible word from the catalog: Indonesian shows Indonesian', () => {
    setLang('id');
    const { store } = setup('');
    feed(store, msgEvent(1, 'report', { text: 'x'.repeat(2500), from: 'a', to: 'b' }));
    const item = items()[0]!;
    expect(item.querySelector('.sw-msg__word')!.textContent).toBe(id['stream.kind.report']);
    expect(item.textContent).toContain(id['stream.from']);
    expect(item.textContent).toContain(id['stream.truncated']);
    expect(screen.getByRole('list', { name: id['stream.list'] })).toBeTruthy();
    for (const k of Object.keys(en).filter((k) => k.startsWith('stream.'))) {
      expect(id[k as keyof typeof id], k).toBeTruthy();
    }
  });
});

describe('MessageStream keyboard', () => {
  const keys = ['one', 'two', 'three', 'four', 'five'];
  const load = () => {
    const ctx = setup('');
    feed(ctx.store, ...keys.map((text, i) => msgEvent(i + 1, 'brief', { text, at: NOW() })));
    ctx.pushed.length = 0; // the arrivals' own hand-offs are not under test
    return ctx;
  };

  it('has one item in the tab order, the newest', async () => {
    load();
    expect(items().filter((i) => i.tabIndex === 0)).toHaveLength(1);
    expect(items()[0]!.tabIndex).toBe(0);
    await userEvent.tab();
    expect(document.activeElement).toBe(items()[0]);
  });

  it('Keyboard only: arrow keys reach every rendered item in order', async () => {
    load();
    await userEvent.tab();
    const seen = [(document.activeElement as HTMLElement).querySelector('.sw-msg__body')!.textContent];
    for (let i = 0; i < 4; i++) {
      await userEvent.keyboard('{ArrowDown}');
      seen.push((document.activeElement as HTMLElement).querySelector('.sw-msg__body')!.textContent);
    }
    expect(seen).toEqual([...keys].reverse());
    // The ends hold, and the focused item is the one in the tab order.
    await userEvent.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(items()[4]);
    expect(items()[4]!.tabIndex).toBe(0);
    await userEvent.keyboard('{Home}');
    expect(document.activeElement).toBe(items()[0]);
    await userEvent.keyboard('{End}');
    expect(document.activeElement).toBe(items()[4]);
    await userEvent.keyboard('{ArrowUp}');
    expect(document.activeElement).toBe(items()[3]);
  });

  it('Enter replays the focused message\'s hand-off; click does too', async () => {
    const { pushed } = load();
    await userEvent.tab();
    await userEvent.keyboard('{ArrowDown}{Enter}');
    expect(pushed.map((h) => h.id)).toEqual([eid(4)]);
    pushed.length = 0;
    await userEvent.click(items()[2]!);
    const [h] = pushed;
    expect(h).toMatchObject({ id: eid(3), kind: 'msg.brief', from: 'main', to: 'explore-1' });
  });

  it('mounting the list pushes no hand-off, and a message that arrives is pushed by the feed (live.ts), not the list', () => {
    const { store, pushed } = setup();
    feed(store, msgEvent(1, 'brief', { at: NOW() }));
    expect(items()).toHaveLength(1);
    expect(pushed).toHaveLength(0);
  });

  it('no longer renders the hand-off light or its live region (they are in the crew canvas)', () => {
    load();
    expect(screen.queryByTestId('handoff-spark')).toBeNull();
    expect(screen.queryByTestId('stream-live')).toBeNull();
  });

  it('describes each item by how to replay it', () => {
    load();
    const hint = document.getElementById(items()[0]!.getAttribute('aria-describedby')!)!;
    expect(hint.textContent).toBe(en['stream.replay']);
  });
});
