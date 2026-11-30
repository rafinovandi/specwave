'use strict';

// Spec: npm-launcher › Download only from the release host (FR-02, NFR-10),
// against a local HTTPS fixture server. Nothing leaves 127.0.0.1.

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');

const { downloadTo, proxyFor } = require('../lib/download');
const { connectProxy, releaseHost, removeDir, sha256, tempDir } = require('./support/fixtures');

const payload = Buffer.from('not a real binary\n'.repeat(1000));

async function withDir(t) {
  const dir = tempDir();
  t.after(() => removeDir(dir));
  return dir;
}

test('downloads over HTTPS, hashing as it writes', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/v0.1.0/asset': payload } });
  t.after(() => host.close());
  const file = path.join(dir, 'asset');
  const got = await downloadTo(`${host.base}/v0.1.0/asset`, file, { ca: host.ca });
  assert.equal(got.sha256, sha256(payload));
  assert.equal(got.bytes, payload.length);
  assert.ok(fs.readFileSync(file).equals(payload));
  if (process.platform !== 'win32') assert.equal(fs.statSync(file).mode & 0o777, 0o600);
});

test('follows HTTPS redirects, as GitHub does to its asset host', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/cdn/asset': payload }, redirects: { '/v0.1.0/asset': '/cdn/asset' } });
  t.after(() => host.close());
  const got = await downloadTo(`${host.base}/v0.1.0/asset`, path.join(dir, 'a'), { ca: host.ca });
  assert.equal(got.sha256, sha256(payload));
  assert.deepEqual(host.requests, ['/v0.1.0/asset', '/cdn/asset']);
});

test('refuses a redirect to plain HTTP', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ redirects: { '/v0.1.0/asset': 'http://127.0.0.1:9/asset' } });
  t.after(() => host.close());
  await assert.rejects(downloadTo(`${host.base}/v0.1.0/asset`, path.join(dir, 'a'), { ca: host.ca }), /HTTPS only/);
});

test('refuses a plain HTTP URL without connecting', async (t) => {
  const dir = await withDir(t);
  let connections = 0;
  const server = http.createServer(() => {
    connections++;
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(() => server.close());
  await assert.rejects(
    downloadTo(`http://127.0.0.1:${server.address().port}/asset`, path.join(dir, 'a')),
    /HTTPS only/,
  );
  assert.equal(connections, 0);
});

test('stops after too many redirects', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ redirects: { '/a': '/a' } });
  t.after(() => host.close());
  await assert.rejects(downloadTo(`${host.base}/a`, path.join(dir, 'a'), { ca: host.ca }), /redirects/);
});

// FR-02: the redirect limit is 5 (npm/lib/download.js MAX_REDIRECTS): a chain
// of five redirects is followed, the sixth is refused before it is fetched.
test('follows five redirects and refuses the sixth', async (t) => {
  const dir = await withDir(t);
  const chain = (n) => {
    const redirects = {};
    for (let i = 0; i < n; i++) redirects[`/r${i}`] = i === n - 1 ? '/final' : `/r${i + 1}`;
    return redirects;
  };
  const five = await releaseHost({ files: { '/final': payload }, redirects: chain(5) });
  t.after(() => five.close());
  const got = await downloadTo(`${five.base}/r0`, path.join(dir, 'five'), { ca: five.ca });
  assert.equal(got.sha256, sha256(payload));
  assert.equal(five.requests.length, 6);

  const six = await releaseHost({ files: { '/final': payload }, redirects: chain(6) });
  t.after(() => six.close());
  await assert.rejects(downloadTo(`${six.base}/r0`, path.join(dir, 'six'), { ca: six.ca }), /more than 5 redirects/);
  assert.ok(!six.requests.includes('/final'), 'the sixth redirect was not followed');
});

// FR-02 (signals reach the launcher during the first download): the abort
// signal ends a request in flight at once.
test('an aborted signal ends a download in flight and fails it', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload }, stalled: ['/a'] });
  t.after(() => host.close());
  const controller = new AbortController();
  const file = path.join(dir, 'a');
  const running = downloadTo(`${host.base}/a`, file, { ca: host.ca, signal: controller.signal });
  for (let i = 0; i < 200 && !fs.existsSync(file); i++) await new Promise((r) => setTimeout(r, 25));
  controller.abort();
  // The abort itself must end the download. The 30 s idle timeout would fail
  // it too, with "closed before", so the rejection has to come well before.
  let timer;
  const late = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new Error('the abort did not end the download within 10 s')), 10000);
  });
  await assert.rejects(
    Promise.race([running, late]).finally(() => clearTimeout(timer)),
    /interrupted|closed before|aborted/,
  );
  // Already aborted: nothing is requested at all.
  const before = host.requests.length;
  await assert.rejects(downloadTo(`${host.base}/a`, path.join(dir, 'b'), { ca: host.ca, signal: controller.signal }), /interrupted/);
  assert.equal(host.requests.length, before);
});

test('a non-200 answer is an error naming the status', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost();
  t.after(() => host.close());
  await assert.rejects(downloadTo(`${host.base}/missing`, path.join(dir, 'a'), { ca: host.ca }), /HTTP 404/);
});

test('TLS is always verified: an untrusted certificate is rejected', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload } });
  t.after(() => host.close());
  await assert.rejects(downloadTo(`${host.base}/a`, path.join(dir, 'a')), (err) => {
    assert.match(err.code || err.message, /SELF_SIGNED|UNABLE_TO_VERIFY|certificate/i);
    return true;
  });
  assert.ok(!fs.existsSync(path.join(dir, 'a')), 'nothing written');
});

test('a file over the size limit is refused', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload } });
  t.after(() => host.close());
  await assert.rejects(downloadTo(`${host.base}/a`, path.join(dir, 'a'), { ca: host.ca, maxBytes: 100 }), /limit/);
});

// FR-02, NFR-12: a host that sends no Content-Length (chunked) is still
// capped while the body streams in, so it cannot fill the disk.
test('a chunked body over the size limit is refused while it streams', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload }, chunked: true });
  t.after(() => host.close());
  const file = path.join(dir, 'a');
  await assert.rejects(downloadTo(`${host.base}/a`, file, { ca: host.ca, maxBytes: 100 }), /limit/);
  assert.ok(!fs.existsSync(file) || fs.statSync(file).size <= 100, 'no more than the limit is written');
});

// Windows cannot remove a folder that holds a file still being closed, and the
// launcher deletes the partial file as soon as a download fails, so a failed
// download settles only after its file handle is closed.
test('a failed download settles only after its file is closed', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload }, chunked: true });
  t.after(() => host.close());
  const real = fs.createWriteStream;
  const streams = [];
  fs.createWriteStream = (...args) => {
    const stream = real(...args);
    streams.push(stream);
    return stream;
  };
  t.after(() => {
    fs.createWriteStream = real;
  });
  await assert.rejects(downloadTo(`${host.base}/a`, path.join(dir, 'a'), { ca: host.ca, maxBytes: 100 }), /limit/);
  fs.createWriteStream = real;
  assert.equal(streams.length, 1);
  assert.equal(streams[0].closed, true, 'the file handle is closed when the download rejects');
});

test('refuses to overwrite an existing file', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload } });
  t.after(() => host.close());
  const file = path.join(dir, 'a');
  fs.writeFileSync(file, 'planted');
  await assert.rejects(downloadTo(`${host.base}/a`, file, { ca: host.ca }), /EEXIST/);
  assert.equal(fs.readFileSync(file, 'utf8'), 'planted');
});

// FR-02, NFR-10: HTTPS_PROXY with credentials opens one CONNECT tunnel.
test('goes through HTTPS_PROXY with a CONNECT tunnel and its credentials', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload } });
  const proxy = await connectProxy();
  t.after(() => Promise.all([host.close(), proxy.close()]));
  // Fake proxy credentials, put together at run time so that no source line
  // holds a credential-shaped URL. The "@" in the password must arrive decoded.
  const user = 'user';
  const pass = ['p', 'ss'].join('@');
  const proxyUrl = new URL(`http://127.0.0.1:${proxy.port}`);
  proxyUrl.username = user;
  proxyUrl.password = pass;
  const env = { HTTPS_PROXY: proxyUrl.href };
  const got = await downloadTo(`${host.base}/a`, path.join(dir, 'a'), { ca: host.ca, env });
  assert.equal(got.sha256, sha256(payload));
  assert.equal(proxy.seen.length, 1);
  assert.equal(proxy.seen[0].target, `127.0.0.1:${host.port}`);
  assert.equal(proxy.seen[0].auth, `Basic ${Buffer.from([user, pass].join(':')).toString('base64')}`);
});

// FR-02, NFR-10: behind HTTPS_PROXY the GET itself travels through the
// tunnel. The URL names 127.0.0.1:1, where nothing listens, and the proxy
// routes the tunnel to the release host: only a request that really uses the
// tunnel can succeed, and a direct connection around the proxy is refused.
test('behind HTTPS_PROXY the request goes through the tunnel, never around it', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload } });
  const proxy = await connectProxy({ upstreamPort: host.port });
  t.after(() => Promise.all([host.close(), proxy.close()]));
  const env = { HTTPS_PROXY: `http://127.0.0.1:${proxy.port}` };
  const got = await downloadTo('https://127.0.0.1:1/a', path.join(dir, 'a'), { ca: host.ca, env });
  assert.equal(got.sha256, sha256(payload));
  assert.deepEqual(proxy.seen.map((s) => s.target), ['127.0.0.1:1']);
  assert.deepEqual(host.requests, ['/a'], 'the release host got the GET through the tunnel');
  assert.ok(proxy.tunnelled > 0, 'the TLS session crossed the tunnel');
});

// Through the tunnel the Host header is the one a direct request sends: no
// ":443" for a URL on the default port (the proxy routes the tunnel to the
// local release host whatever port the URL names).
test('behind HTTPS_PROXY a default-port URL sends the same Host header as a direct GET', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload } });
  const proxy = await connectProxy({ upstreamPort: host.port });
  t.after(() => Promise.all([host.close(), proxy.close()]));
  const env = { HTTPS_PROXY: `http://127.0.0.1:${proxy.port}` };
  await downloadTo('https://127.0.0.1/a', path.join(dir, 'a'), { ca: host.ca, env });
  assert.deepEqual(proxy.seen.map((s) => s.target), ['127.0.0.1:443']);
  assert.deepEqual(host.hostHeaders, ['127.0.0.1']);
  await downloadTo(`https://127.0.0.1:${host.port}/a`, path.join(dir, 'b'), { ca: host.ca });
  assert.equal(host.hostHeaders[1], `127.0.0.1:${host.port}`, 'a non-default port stays in the header');
});

// FR-02: TLS is verified inside the tunnel too, so a proxy cannot stand in
// for the release host. Without the test CA the handshake through the tunnel
// must fail on the certificate (not on a refused direct connection).
test('behind HTTPS_PROXY an untrusted certificate is still rejected', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload } });
  const proxy = await connectProxy({ upstreamPort: host.port });
  t.after(() => Promise.all([host.close(), proxy.close()]));
  const env = { HTTPS_PROXY: `http://127.0.0.1:${proxy.port}` };
  const file = path.join(dir, 'a');
  await assert.rejects(downloadTo('https://127.0.0.1:1/a', file, { env }), (err) => {
    assert.match(err.code || err.message, /SELF_SIGNED|UNABLE_TO_VERIFY|certificate/i);
    return true;
  });
  assert.equal(proxy.seen.length, 1, 'the attempt went to the proxy');
  assert.deepEqual(host.requests, [], 'no request reached the host');
  assert.ok(!fs.existsSync(file) || fs.statSync(file).size === 0, 'nothing written');
});

test('a proxy that refuses CONNECT is an error, not a direct connection', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload } });
  const proxy = await connectProxy({ status: 403 });
  t.after(() => Promise.all([host.close(), proxy.close()]));
  const env = { https_proxy: `127.0.0.1:${proxy.port}` };
  await assert.rejects(downloadTo(`${host.base}/a`, path.join(dir, 'a'), { ca: host.ca, env }), /403/);
  assert.deepEqual(host.requests, []);
});

test('NO_PROXY bypasses the proxy', async (t) => {
  const dir = await withDir(t);
  const host = await releaseHost({ files: { '/a': payload } });
  const proxy = await connectProxy();
  t.after(() => Promise.all([host.close(), proxy.close()]));
  const env = { HTTPS_PROXY: `http://127.0.0.1:${proxy.port}`, NO_PROXY: 'example.org, 127.0.0.1' };
  await downloadTo(`${host.base}/a`, path.join(dir, 'a'), { ca: host.ca, env });
  assert.deepEqual(proxy.seen, []);
});

test('proxy selection', () => {
  const url = new URL('https://github.com/santekno/specwave/releases/download/v0.1.0/x');
  assert.equal(proxyFor(url, {}), null);
  assert.equal(proxyFor(url, { HTTPS_PROXY: 'proxy.example:3128' }).host, 'proxy.example:3128');
  assert.equal(proxyFor(url, { HTTPS_PROXY: 'http://p:1', NO_PROXY: '*' }), null);
  assert.equal(proxyFor(url, { HTTPS_PROXY: 'http://p:1', NO_PROXY: '.github.com' }), null);
  assert.equal(proxyFor(url, { HTTPS_PROXY: 'http://p:1', no_proxy: 'other.com' }).hostname, 'p');
  assert.throws(() => proxyFor(url, { HTTPS_PROXY: 'socks5://p:1' }), /not supported/);
});
