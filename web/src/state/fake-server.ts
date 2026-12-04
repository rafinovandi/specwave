// A fake specwave server for the stream tests: GET /v1/state and
// GET /v1/stream as ARCHITECTURE §8 describes them, with a token check,
// Last-Event-ID replay, and controls to drop, restart, and break it. It is a
// test helper only; the real routes (add-state-stream-api) are checked by
// seam.test.ts and the Playwright run of web/e2e/specs/add-ui-live-state.spec.ts.
import { fold } from './store';
import type { CrewEvent } from './types';

interface Call {
  path: string;
  authorization: string | null;
  lastEventId: string | null;
  /** The request's `credentials` option, as the page set it. */
  credentials: RequestCredentials | undefined;
}

export class FakeServer {
  readonly log: CrewEvent[] = [];
  readonly calls: Call[] = [];
  token = 'tok-test';
  /** While false, every request fails like a refused connection. */
  up = true;
  /** When set, /v1/stream answers with this status instead of a stream. */
  streamStatus = 200;
  /** An id that is not in the log replays the whole log (ARCHITECTURE §8) when true, else nothing. */
  replayAllWhenUnknown = true;
  /** Sent on every stream open before the replay, for a test that wants a first frame at or before the cursor. */
  private streams = new Set<ReadableStreamDefaultController<Uint8Array>>();
  private enc = new TextEncoder();

  get stateCalls(): number {
    return this.calls.filter((c) => c.path === '/v1/state').length;
  }

  get streamCalls(): number {
    return this.calls.filter((c) => c.path === '/v1/stream').length;
  }

  get openStreams(): number {
    return this.streams.size;
  }

  /** The projection the server would return now. */
  snapshot(): unknown {
    return JSON.parse(JSON.stringify(fold(this.log)));
  }

  publish(...events: CrewEvent[]): void {
    for (const e of events) {
      this.log.push(e);
      this.send(frame(e));
    }
  }

  /** Appends to the log without sending: events that happen while the client is away. */
  append(...events: CrewEvent[]): void {
    this.log.push(...events);
  }

  send(text: string): void {
    const bytes = this.enc.encode(text);
    for (const c of this.streams) c.enqueue(bytes);
  }

  /** Ends every open stream cleanly, as a server that closes the connection. */
  dropStreams(): void {
    for (const c of this.streams) {
      try {
        c.close();
      } catch {
        // already closed
      }
    }
    this.streams.clear();
  }

  /** Stops answering and drops every stream. */
  goDown(): void {
    this.up = false;
    this.dropStreams();
  }

  fetch = (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(String(input), 'http://127.0.0.1:4777');
    const headers = new Headers(init?.headers);
    this.calls.push({ path: url.pathname, authorization: headers.get('authorization'), lastEventId: headers.get('last-event-id'), credentials: init?.credentials });
    if (!this.up) return Promise.reject(new TypeError('network error'));
    if (url.searchParams.has('token') || headers.get('authorization') !== `Bearer ${this.token}`) {
      return Promise.resolve(reply(401, 'application/json', '{"error":"unauthorized"}'));
    }
    if (url.pathname === '/v1/state') return Promise.resolve(reply(200, 'application/json', JSON.stringify(this.snapshot())));
    if (url.pathname !== '/v1/stream') return Promise.resolve(reply(404, 'application/json', '{}'));
    if (this.streamStatus !== 200) return Promise.resolve(reply(this.streamStatus, 'application/json', '{}'));

    const after = headers.get('last-event-id') ?? '';
    let replay: CrewEvent[] = [];
    const at = this.log.findIndex((e) => e.id === after);
    if (after === '') replay = [];
    else if (at >= 0) replay = this.log.slice(at + 1);
    else replay = this.replayAllWhenUnknown ? this.log.slice() : [];

    const signal = init?.signal;
    let ctl!: ReadableStreamDefaultController<Uint8Array>;
    const body = new ReadableStream<Uint8Array>({
      start: (c) => {
        ctl = c;
        for (const e of replay) c.enqueue(this.enc.encode(frame(e)));
        this.streams.add(c);
      },
      cancel: () => {
        this.streams.delete(ctl);
      },
    });
    signal?.addEventListener('abort', () => {
      this.streams.delete(ctl);
      try {
        ctl.error(new DOMException('aborted', 'AbortError'));
      } catch {
        // already closed
      }
    });
    return Promise.resolve(reply(200, 'text/event-stream', body));
  };
}

export function frame(e: CrewEvent): string {
  return `id: ${e.id}\nevent: crew\ndata: ${JSON.stringify(e)}\n\n`;
}

/** The minimal part of Response the client uses. */
function reply(status: number, type: string, body: string | ReadableStream<Uint8Array>): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: new Headers({ 'content-type': type }),
    body: typeof body === 'string' ? null : body,
    json: () => Promise.resolve(typeof body === 'string' ? (JSON.parse(body) as unknown) : null),
  } as unknown as Response;
}
