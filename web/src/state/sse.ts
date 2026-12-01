// A parser for the text/event-stream wire format (WHATWG HTML §9.2), enough
// for /v1/stream: `id`, `event`, and `data` fields, comments (`: ping`),
// CRLF, CR, and LF line ends, and messages split across chunks. It exists
// because EventSource cannot send `Authorization` or the `Last-Event-ID` of a
// snapshot's cursor on its first request (see stream.ts).

export interface SseMessage {
  /** The last `id` field seen on this stream (may be empty). */
  id: string;
  /** The `event` field, or "message" when absent. */
  event: string;
  /** The `data` lines joined by "\n". */
  data: string;
}

export class SseParser {
  private partial = '';
  private skipLF = false;
  private lastId = '';
  private event = '';
  private data: string[] = [];
  private sawData = false;

  /**
   * Feeds the next decoded chunk and returns the messages it completes.
   * `activity` is set to true when the chunk held any complete line, a comment
   * (ping) included, so a caller can tell the connection is alive.
   */
  feed(chunk: string): { messages: SseMessage[]; activity: boolean } {
    const messages: SseMessage[] = [];
    let activity = false;
    const text = this.partial + chunk;
    this.partial = '';
    let start = 0;
    for (let i = 0; i < text.length; i++) {
      const c = text.charCodeAt(i);
      if (this.skipLF && i === start) {
        this.skipLF = false;
        if (c === 10) {
          start = i + 1;
          continue;
        }
      }
      if (c !== 10 && c !== 13) continue;
      this.line(text.slice(start, i), messages);
      activity = true;
      if (c === 13) {
        if (i + 1 < text.length && text.charCodeAt(i + 1) === 10) i++;
        else if (i + 1 >= text.length) this.skipLF = true;
      }
      start = i + 1;
    }
    this.partial = text.slice(start);
    return { messages, activity };
  }

  private line(line: string, out: SseMessage[]): void {
    if (line === '') {
      if (this.sawData) out.push({ id: this.lastId, event: this.event === '' ? 'message' : this.event, data: this.data.join('\n') });
      this.event = '';
      this.data = [];
      this.sawData = false;
      return;
    }
    if (line.startsWith(':')) return;
    const colon = line.indexOf(':');
    const field = colon < 0 ? line : line.slice(0, colon);
    let value = colon < 0 ? '' : line.slice(colon + 1);
    if (value.startsWith(' ')) value = value.slice(1);
    switch (field) {
      case 'event':
        this.event = value;
        break;
      case 'data':
        this.data.push(value);
        this.sawData = true;
        break;
      case 'id':
        if (!value.includes('\u0000')) this.lastId = value;
        break;
      default: // retry and unknown fields are ignored
    }
  }
}
