'use strict';

// Local servers for the launcher tests: an HTTPS "release host" that serves
// byte strings by path, and an HTTP CONNECT proxy. Both listen on 127.0.0.1
// only; nothing here reaches the network.

const crypto = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const https = require('node:https');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');

const { selfSigned } = require('./cert');

const sha256 = (buf) => crypto.createHash('sha256').update(buf).digest('hex');

// releaseHost({ files, redirects, chunked }) serves files[urlPath] (Buffer)
// with 200; redirects[urlPath] = location answers 302. requests records every
// path. chunked: true sends the files without Content-Length (chunked
// encoding), as a hostile or misconfigured host might. stalled: a list of
// paths whose answer sends the headers and half of the file, then waits
// forever (a download that is still running when the test interrupts it).
// hostHeaders records the Host header of every request.
async function releaseHost({ files = {}, redirects = {}, chunked = false, stalled = [] } = {}) {
  const { cert, key } = selfSigned();
  const requests = [];
  const hostHeaders = [];
  const server = https.createServer({ cert, key }, (req, res) => {
    requests.push(req.url);
    hostHeaders.push(req.headers.host);
    if (stalled.includes(req.url) && Object.prototype.hasOwnProperty.call(files, req.url)) {
      const body = files[req.url];
      res.writeHead(200, { 'Content-Type': 'application/octet-stream', 'Content-Length': body.length });
      res.write(body.subarray(0, Math.max(1, body.length >> 1)));
      return;
    }
    if (Object.prototype.hasOwnProperty.call(redirects, req.url)) {
      res.writeHead(302, { Location: redirects[req.url] });
      res.end();
      return;
    }
    if (Object.prototype.hasOwnProperty.call(files, req.url)) {
      const headers = { 'Content-Type': 'application/octet-stream' };
      if (!chunked) headers['Content-Length'] = files[req.url].length;
      res.writeHead(200, headers);
      res.end(files[req.url]);
      return;
    }
    res.writeHead(404);
    res.end('not found');
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;
  return {
    ca: cert,
    caFile(dir) {
      const file = path.join(dir, 'ca.pem');
      fs.writeFileSync(file, cert);
      return file;
    },
    port,
    base: `https://127.0.0.1:${port}`,
    files,
    redirects,
    requests,
    hostHeaders,
    close: () => new Promise((resolve) => {
      server.closeAllConnections();
      server.close(resolve);
    }),
  };
}

// connectProxy() is an HTTP proxy that supports CONNECT only. seen records
// { target, auth } of every tunnel; status makes it refuse. upstreamPort, when
// set, sends every tunnel to 127.0.0.1:upstreamPort whatever the CONNECT
// target, so a test can name a target the client cannot reach directly.
// tunnelled counts the bytes the client sent through its tunnels.
async function connectProxy({ status = 200, upstreamPort } = {}) {
  const seen = [];
  const sockets = new Set();
  const stats = { tunnelled: 0 };
  const server = http.createServer((req, res) => {
    res.writeHead(405);
    res.end();
  });
  server.on('connect', (req, client, head) => {
    seen.push({ target: req.url, auth: req.headers['proxy-authorization'] });
    if (status !== 200) {
      client.end(`HTTP/1.1 ${status} Refused\r\n\r\n`);
      return;
    }
    const [host, port] = upstreamPort ? ['127.0.0.1', upstreamPort] : req.url.split(':');
    const upstream = net.connect(Number(port), host, () => {
      client.write('HTTP/1.1 200 Connection Established\r\n\r\n');
      if (head && head.length) {
        stats.tunnelled += head.length;
        upstream.write(head);
      }
      client.on('data', (chunk) => {
        stats.tunnelled += chunk.length;
      });
      upstream.pipe(client);
      client.pipe(upstream);
    });
    for (const s of [client, upstream]) {
      sockets.add(s);
      s.on('error', () => s.destroy());
      s.on('close', () => sockets.delete(s));
    }
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  return {
    port: server.address().port,
    seen,
    get tunnelled() {
      return stats.tunnelled;
    },
    close: () => new Promise((resolve) => {
      for (const s of sockets) s.destroy();
      server.closeAllConnections();
      server.close(resolve);
    }),
  };
}

function tempDir(prefix = 'specwave-npm-') {
  return fs.mkdtempSync(path.join(fs.realpathSync(os.tmpdir()), prefix));
}

// Windows keeps a file that was just closed or deleted in the folder for a
// moment, so removal retries; a leftover scratch folder there is not a test
// failure, and a throw here must never skip the hooks that close servers.
function removeDir(dir) {
  try {
    fs.rmSync(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
  } catch (err) {
    if (process.platform !== 'win32') throw err;
  }
}

module.exports = { connectProxy, releaseHost, removeDir, sha256, tempDir };
