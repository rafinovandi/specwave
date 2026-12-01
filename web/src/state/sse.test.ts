import { describe, expect, it } from 'vitest';
import { SseParser } from './sse';

// dashboard-live-state › Initial snapshot then live events (FR-83): the parser the
// stream client reads /v1/stream frames with, since it uses fetch, not EventSource (ADR-052).

describe('SseParser', () => {
  it('reads id, event and data, and defaults the event to "message"', () => {
    const p = new SseParser();
    const { messages } = p.feed('id: 7\nevent: crew\ndata: {"a":1}\n\ndata: plain\n\n');
    expect(messages).toEqual([
      { id: '7', event: 'crew', data: '{"a":1}' },
      { id: '7', event: 'message', data: 'plain' },
    ]);
  });

  it('joins data lines with a newline and strips one leading space only', () => {
    const { messages } = new SseParser().feed('data:  two spaces\ndata:no space\ndata\n\n');
    expect(messages[0]?.data).toBe(' two spaces\nno space\n');
  });

  it('ignores comments but reports them as activity', () => {
    const p = new SseParser();
    expect(p.feed(': ping\n\n')).toEqual({ messages: [], activity: true });
    expect(p.feed('')).toEqual({ messages: [], activity: false });
  });

  it('handles CRLF, CR, and LF, including a CRLF split between chunks', () => {
    const p = new SseParser();
    const a = p.feed('id: 1\r\nevent: crew\r\ndata: x\r');
    const b = p.feed('\n\r\ndata: y\r\r');
    expect([...a.messages, ...b.messages].map((m) => m.data)).toEqual(['x', 'y']);
  });

  it('joins a message split across chunks at any byte', () => {
    const text = 'id: 9\nevent: crew\ndata: {"kind":"agent.spawn"}\n\n';
    for (let cut = 1; cut < text.length; cut++) {
      const p = new SseParser();
      const got = [...p.feed(text.slice(0, cut)).messages, ...p.feed(text.slice(cut)).messages];
      expect(got).toEqual([{ id: '9', event: 'crew', data: '{"kind":"agent.spawn"}' }]);
    }
  });

  it('does not dispatch a message with no data, and keeps the last id', () => {
    const p = new SseParser();
    expect(p.feed('id: 5\nevent: crew\n\n').messages).toEqual([]);
    expect(p.feed('data: z\n\n').messages).toEqual([{ id: '5', event: 'message', data: 'z' }]);
  });

  it('ignores an id with a NUL and unknown fields and retry', () => {
    const p = new SseParser();
    expect(p.feed('id: a\u0000b\nretry: 100\nfoo: bar\ndata: d\n\n').messages).toEqual([{ id: '', event: 'message', data: 'd' }]);
  });
});
