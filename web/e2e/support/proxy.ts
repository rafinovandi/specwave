// A loopback HTTP proxy in front of a real `specwave serve`, for the e2e
// checks that need the network to fail while the server keeps running with
// the same token (dashboard-live-state: a network blip, a sleeping laptop).
// It can cut every open /v1/stream connection mid-stream, hold new requests
// unanswered (a server that does not answer yet), or refuse them (the server
// cannot be reached). Context.setOffline does not end an open stream in
// Chromium, so the drop has to happen on the wire.
//
// The page loads from the proxy's origin. The proxy rewrites Host (and Origin
// when a request has one) to the server's own address, so the server's
// Host/Origin guard (SEC-03) sees what a direct request would carry. It
// listens on 127.0.0.1 only and forwards to the loopback server it was given.
// Test-only; never part of the product.
import { createServer, request as httpRequest, type IncomingMessage, type ServerResponse } from 'node:http';
import type { AddressInfo, Socket } from 'node:net';

/** pass: forward; hold: keep new requests unanswered until release(); refuse: reset the connection. */
export type ProxyMode = 'pass' | 'hold' | 'refuse';

export interface Proxy {
  /** http://127.0.0.1:<port> of the proxy. */
  readonly origin: string;
  mode: ProxyMode;
  /** Cuts every open /v1/stream connection on both sides; returns how many were open. */
  cutStreams(): number;
  /** Number of /v1/stream responses open now. */
  openStreams(): number;
  /** Number of requests refused so far (mode refuse). */
  refused(): number;
  /** Forwards every held request now (switch the mode first if later ones must pass too). */
  release(): void;
  close(): Promise<void>;
}

interface Open {
  up: IncomingMessage | null;
  down: ServerResponse;
}

// SW_E2E_PROXY_DEBUG=1 logs each /v1/ request and stream end to stderr.
const debug = process.env.SW_E2E_PROXY_DEBUG === '1' ? (...a: unknown[]) => console.error('[proxy]', Date.now(), ...a) : () => undefined;

export async function startProxy(target: string): Promise<Proxy> {
  const t = new URL(target);
  if (t.hostname !== '127.0.0.1') throw new Error(`proxy target must be loopback, got ${target}`);
  const streams = new Set<Open>();
  const held: Array<() => void> = [];
  const sockets = new Set<Socket>();
  let mode: ProxyMode = 'pass';
  let refused = 0;

  const forward = (req: IncomingMessage, res: ServerResponse): void => {
    if (res.destroyed || req.socket.destroyed) return; // the page gave up while the request was held
    const headers = { ...req.headers, host: t.host };
    if (headers.origin !== undefined) headers.origin = t.origin;
    const isStream = (req.url ?? '').startsWith('/v1/stream');
    const open: Open = { up: null, down: res };
    const upReq = httpRequest({ host: t.hostname, port: t.port, method: req.method, path: req.url, headers }, (up) => {
      open.up = up;
      debug(req.url, up.statusCode, 'last-event-id', req.headers['last-event-id'] ?? '-');
      if (isStream) {
        up.once('end', () => debug(req.url, 'upstream end'));
        res.once('close', () => debug(req.url, 'downstream close, finished', res.writableFinished));
      }
      res.writeHead(up.statusCode ?? 502, up.headers);
      res.flushHeaders();
      up.pipe(res);
      if (isStream) {
        streams.add(open);
        const gone = (): void => {
          streams.delete(open);
        };
        up.once('close', gone);
        res.once('close', gone);
      }
    });
    upReq.on('error', (err) => {
      debug(req.url, 'upstream error', err.message);
      res.socket?.destroy();
    });
    res.once('close', () => upReq.destroy());
    // The dashboard sends only GETs; a held one may have been read to its end already.
    if (req.method === 'GET' || req.method === 'HEAD') upReq.end();
    else req.pipe(upReq);
  };

  const server = createServer((req, res) => {
    if (mode !== 'pass') debug(req.url, mode);
    if (mode === 'refuse') {
      refused += 1;
      req.socket.destroy();
      return;
    }
    if (mode === 'hold') {
      held.push(() => forward(req, res));
      return;
    }
    forward(req, res);
  });
  server.on('connection', (s) => {
    sockets.add(s);
    s.once('close', () => sockets.delete(s));
  });
  await new Promise<void>((ok, fail) => {
    server.once('error', fail);
    server.listen(0, '127.0.0.1', () => ok());
  });
  const { port } = server.address() as AddressInfo;

  return {
    origin: `http://127.0.0.1:${port}`,
    get mode() {
      return mode;
    },
    set mode(m: ProxyMode) {
      mode = m;
    },
    cutStreams() {
      const n = streams.size;
      for (const s of [...streams]) {
        s.down.socket?.destroy();
        s.up?.destroy();
      }
      streams.clear();
      return n;
    },
    openStreams: () => streams.size,
    refused: () => refused,
    release() {
      for (const go of held.splice(0)) go();
    },
    close: () =>
      new Promise<void>((ok) => {
        held.length = 0;
        for (const s of sockets) s.destroy();
        server.close(() => ok());
      }),
  };
}
