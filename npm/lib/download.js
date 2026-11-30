'use strict';

// HTTPS download of one release asset (FR-02, NFR-10). Node built-ins only.
//
// - HTTPS only, for the first request and for every redirect. TLS
//   verification is never switched off.
// - HTTPS_PROXY / https_proxy and NO_PROXY / no_proxy are honoured through an
//   HTTP CONNECT tunnel (Node 18 has no built-in proxy support).
// - The body goes into a file the caller created, hashed as it arrives, and
//   is capped, so a hostile server cannot fill the disk.
// - The only network access of the launcher; nothing is sent but the GET.

const crypto = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const https = require('node:https');
const net = require('node:net');
const tls = require('node:tls');

const { NAME } = require('./constants');

const MAX_REDIRECTS = 5;
const MAX_BYTES = 100 * 1024 * 1024; // 100 MiB, as bin/specwave
const IDLE_MS = 30 * 1000;
const TOTAL_MS = 5 * 60 * 1000;

class DownloadError extends Error {}

function hostname(url) {
  // URL keeps the brackets of an IPv6 literal; net and tls want none.
  return url.hostname.replace(/^\[|\]$/g, '');
}

// proxyFor(url, env) returns the proxy URL to tunnel through, or null.
function proxyFor(url, env) {
  const raw = env.HTTPS_PROXY || env.https_proxy || '';
  if (!raw || bypass(hostname(url), env.NO_PROXY || env.no_proxy || '')) return null;
  let proxy;
  try {
    proxy = new URL(raw.includes('://') ? raw : `http://${raw}`);
  } catch {
    throw new DownloadError('HTTPS_PROXY is not a valid URL');
  }
  if (proxy.protocol !== 'http:' && proxy.protocol !== 'https:') {
    throw new DownloadError(`HTTPS_PROXY scheme ${proxy.protocol} is not supported (use http: or https:)`);
  }
  return proxy;
}

function bypass(host, noProxy) {
  const h = host.toLowerCase();
  for (let entry of noProxy.split(',')) {
    entry = entry.trim().toLowerCase().replace(/:\d+$/, '');
    if (!entry) continue;
    if (entry === '*') return true;
    entry = entry.replace(/^\*?\./, '');
    if (h === entry || h.endsWith(`.${entry}`)) return true;
  }
  return false;
}

// tunnel(proxy, host, port, deadline) resolves to a socket connected to
// host:port through the proxy.
function tunnel(proxy, host, port, idle) {
  return new Promise((resolve, reject) => {
    const headers = { Host: `${host}:${port}` };
    if (proxy.username || proxy.password) {
      const user = `${decodeURIComponent(proxy.username)}:${decodeURIComponent(proxy.password)}`;
      headers['Proxy-Authorization'] = `Basic ${Buffer.from(user).toString('base64')}`;
    }
    const mod = proxy.protocol === 'https:' ? https : http;
    const req = mod.request({
      hostname: hostname(proxy),
      port: proxy.port || (proxy.protocol === 'https:' ? 443 : 80),
      method: 'CONNECT',
      path: `${host}:${port}`,
      headers,
      agent: false,
      timeout: idle,
    });
    req.on('connect', (res, socket) => {
      if (res.statusCode !== 200) {
        socket.destroy();
        reject(new DownloadError(`the proxy answered ${res.statusCode} to CONNECT ${host}:${port}`));
        return;
      }
      resolve(socket);
    });
    req.on('timeout', () => req.destroy(new DownloadError('the proxy did not answer in time')));
    req.on('error', (err) => reject(new DownloadError(`cannot reach the proxy: ${err.message}`)));
    req.end();
  });
}

// get(url, opts) resolves to the response of one HTTPS GET.
async function get(url, opts) {
  const host = hostname(url);
  const port = Number(url.port) || 443;
  const request = {
    protocol: 'https:',
    hostname: host,
    port,
    path: `${url.pathname}${url.search}`,
    method: 'GET',
    headers: { 'User-Agent': `${NAME}-npm-launcher`, Accept: 'application/octet-stream' },
    agent: false,
    timeout: opts.idleMs,
  };
  if (opts.ca) request.ca = opts.ca;
  const proxy = proxyFor(url, opts.env);
  if (proxy) {
    const socket = await tunnel(proxy, host, port, opts.idleMs);
    // With an agent, even agent: false, Node ignores createConnection and
    // dials the host directly, around the tunnel. Without one, the request
    // uses the tunnel socket, and closing the request closes it. TLS
    // verification stays on in tls.connect below.
    delete request.agent;
    // Without the agent the default port is lost too, and Node would send
    // "Host: example.com:443"; a direct request sends "Host: example.com".
    request.defaultPort = 443;
    request.createConnection = () =>
      tls.connect({
        socket,
        host,
        servername: net.isIP(host) ? undefined : host,
        ca: opts.ca,
      });
  }
  return new Promise((resolve, reject) => {
    const req = https.request(request, resolve);
    req.on('timeout', () => req.destroy(new DownloadError('the server did not answer in time')));
    req.on('error', reject);
    opts.onRequest(req);
    req.end();
  });
}

// downloadTo(url, file, opts) downloads url into file, which must not exist
// (it is created with flags 'wx', mode 0600), and resolves to
// { sha256, bytes }. The caller owns the file afterwards, success or not.
//
// opts: env (proxy variables), ca (extra trusted certificates, tests),
// maxBytes, idleMs, totalMs, signal (an AbortSignal: when it aborts, the
// request in flight is destroyed and the download fails).
async function downloadTo(url, file, opts = {}) {
  const o = {
    env: opts.env || {},
    ca: opts.ca,
    maxBytes: opts.maxBytes || MAX_BYTES,
    idleMs: opts.idleMs || IDLE_MS,
    totalMs: opts.totalMs || TOTAL_MS,
    signal: opts.signal,
  };
  let current;
  try {
    current = new URL(url);
  } catch {
    throw new DownloadError(`${url} is not a valid URL`);
  }

  let pending = null;
  const timer = setTimeout(() => pending && pending.destroy(new DownloadError('the download took too long')), o.totalMs);
  timer.unref();
  const interrupted = () => new DownloadError('the download was interrupted');
  const abort = () => pending && pending.destroy(interrupted());
  o.onRequest = (req) => {
    pending = req;
    if (o.signal && o.signal.aborted) abort();
  };
  if (o.signal) o.signal.addEventListener('abort', abort, { once: true });

  try {
    for (let hops = 0; ; hops++) {
      if (o.signal && o.signal.aborted) throw interrupted();
      if (current.protocol !== 'https:') {
        throw new DownloadError(`refusing to download over ${current.protocol.replace(':', '')}: ${current.origin} (HTTPS only)`);
      }
      const res = await get(current, o);
      pending = res;
      const status = res.statusCode;
      if ([301, 302, 303, 307, 308].includes(status) && res.headers.location) {
        res.resume();
        if (hops >= MAX_REDIRECTS) throw new DownloadError(`more than ${MAX_REDIRECTS} redirects`);
        try {
          current = new URL(res.headers.location, current);
        } catch {
          throw new DownloadError('the server sent an invalid redirect');
        }
        continue;
      }
      if (status !== 200) {
        res.resume();
        throw new DownloadError(`the server answered HTTP ${status}`);
      }
      const length = Number(res.headers['content-length']);
      if (Number.isFinite(length) && length > o.maxBytes) {
        res.destroy();
        throw new DownloadError(`the file is ${length} bytes, more than the ${o.maxBytes} byte limit`);
      }
      res.setTimeout(o.idleMs, () => res.destroy(new DownloadError('the download stalled')));
      return await save(res, file, o.maxBytes);
    }
  } finally {
    clearTimeout(timer);
    if (o.signal) o.signal.removeEventListener('abort', abort);
  }
}

function save(res, file, maxBytes) {
  return new Promise((resolve, reject) => {
    const hash = crypto.createHash('sha256');
    let bytes = 0;
    let failed = false;
    const out = fs.createWriteStream(file, { flags: 'wx', mode: 0o600 });
    // A failure settles only once the file handle is closed: the caller
    // deletes the partial file next, and Windows cannot remove a directory
    // that still holds a file that is being closed.
    const fail = (err) => {
      if (failed) return;
      failed = true;
      res.destroy();
      const error = err instanceof DownloadError ? err : new DownloadError(err.message);
      if (out.closed) {
        reject(error);
        return;
      }
      out.once('close', () => reject(error));
      out.destroy();
    };
    res.on('data', (chunk) => {
      bytes += chunk.length;
      if (bytes > maxBytes) {
        fail(new DownloadError(`the file is larger than the ${maxBytes} byte limit`));
        return;
      }
      hash.update(chunk);
      if (!out.write(chunk)) {
        res.pause();
        out.once('drain', () => res.resume());
      }
    });
    res.on('error', fail);
    res.on('aborted', () => fail(new DownloadError('the connection closed before the file was complete')));
    let ended = false;
    res.on('end', () => {
      if (failed) return;
      if (!res.complete) {
        fail(new DownloadError('the connection closed before the file was complete'));
        return;
      }
      ended = true;
      out.end();
    });
    out.on('error', fail);
    // 'close' follows the flush and the release of the file handle, which
    // Windows needs before the file can be renamed; an error closes it too.
    out.on('close', () => {
      if (ended && !failed) resolve({ sha256: hash.digest('hex'), bytes });
    });
  });
}

module.exports = { DownloadError, downloadTo, proxyFor, MAX_BYTES };
