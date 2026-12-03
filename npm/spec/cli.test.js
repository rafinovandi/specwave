'use strict';

// Spec: npm-launcher › Second run offline, › Demo flag, › Tampered binary
// rejected, through the real entry point (`node bin/specwave.js`) in a copy
// of the package whose checksums.json pins a fake binary. The release host is
// a local HTTPS server trusted through NODE_EXTRA_CA_CERTS.

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { spawn } = require('node:child_process');

const { VERSION, assetName, executable, host: hostTarget } = require('./support/fake');
const { releaseHost, removeDir, sha256, tempDir } = require('./support/fixtures');

const pkgRoot = path.join(__dirname, '..');

function copyPackage(dir, sums) {
  const out = path.join(dir, 'pkg');
  for (const rel of ['bin/specwave.js', 'lib/constants.js', 'lib/download.js', 'lib/launcher.js', 'lib/platform.js', 'package.json']) {
    fs.mkdirSync(path.dirname(path.join(out, rel)), { recursive: true });
    fs.copyFileSync(path.join(pkgRoot, rel), path.join(out, rel));
  }
  fs.writeFileSync(path.join(out, 'checksums.json'), JSON.stringify(sums));
  return path.join(out, 'bin', 'specwave.js');
}

function launch(entry, args, env) {
  return new Promise((resolve) => {
    const child = spawn(process.execPath, [entry, ...args], { env, stdio: ['ignore', 'pipe', 'pipe'] });
    let stdout = '';
    let stderr = '';
    child.stdout.on('data', (d) => (stdout += d));
    child.stderr.on('data', (d) => (stderr += d));
    child.on('close', (code, signal) => resolve({ code, signal, stdout, stderr }));
  });
}

test('npx-style run: downloads once, verifies, passes args and exit code, then runs offline', async (t) => {
  const target = hostTarget();
  if (!target) return t.skip('this machine is not a release target');
  const fake = executable();
  const asset = assetName(target);
  const dir = tempDir();
  const host = await releaseHost({ files: { [`/v${VERSION}/${asset}`]: fake.bytes } });
  t.after(async () => {
    await host.close();
    removeDir(dir);
  });
  const entry = copyPackage(dir, { version: VERSION, assets: { [asset]: sha256(fake.bytes) } });
  const cache = path.join(dir, 'cache');
  const env = {
    PATH: process.env.PATH,
    SystemRoot: process.env.SystemRoot,
    HOME: dir,
    USERPROFILE: dir,
    XDG_CACHE_HOME: cache,
    SPECWAVE_RELEASE_BASE_URL: host.base,
    NODE_EXTRA_CA_CERTS: host.caFile(dir),
  };

  const first = await launch(entry, fake.args, env);
  assert.equal(first.code, fake.expectCode, first.stderr);
  assert.equal(first.stdout, fake.expectOut, 'stdout is the binary\'s, nothing from the launcher');
  assert.match(first.stderr, /downloading/);
  assert.equal(host.requests.length, 1);
  const cached = path.join(cache, 'specwave', VERSION, `specwave${target.ext}`);
  assert.ok(fs.readFileSync(cached).equals(fake.bytes));

  await host.close();
  const second = await launch(entry, fake.args, { ...env, SPECWAVE_RELEASE_BASE_URL: 'https://127.0.0.1:1' });
  assert.equal(second.code, fake.expectCode, second.stderr);
  assert.equal(second.stdout, fake.expectOut);
  assert.equal(second.stderr, '', 'a cached run prints nothing of its own');

  fs.writeFileSync(cached, Buffer.concat([fake.bytes, Buffer.from('x')]));
  const tampered = await launch(entry, fake.args, env);
  assert.equal(tampered.code, 1);
  assert.equal(tampered.stdout, '', 'the tampered file did not run');
  assert.match(tampered.stderr, /checksum mismatch/);
  assert.ok(!fs.existsSync(cached), 'deleted');
});

// Spec: npm-launcher › Pass arguments and exit code through › No arguments (FR-02).
// `node bin/specwave.js` with no arguments (a bare `npx @santekno/specwave`):
// the fake binary prints `fake:` and nothing after it, so it got no argument
// (one empty argument prints the same line; the launcher suite pins the exact
// empty list), and the launcher exits with its code. The Windows fake is
// cmd.exe, which starts a shell without arguments, so this runs on POSIX; the
// launcher suite covers the zero-argument spawn on every platform.
test('No arguments: the binary sees none and the launcher exits with its exit code', { skip: process.platform === 'win32' }, async (t) => {
  const target = hostTarget();
  if (!target) return t.skip('this machine is not a release target');
  const fake = executable();
  const asset = assetName(target);
  const dir = tempDir();
  const host = await releaseHost({ files: { [`/v${VERSION}/${asset}`]: fake.bytes } });
  t.after(async () => {
    await host.close();
    removeDir(dir);
  });
  const entry = copyPackage(dir, { version: VERSION, assets: { [asset]: sha256(fake.bytes) } });
  const env = {
    PATH: process.env.PATH,
    HOME: dir,
    XDG_CACHE_HOME: path.join(dir, 'cache'),
    SPECWAVE_RELEASE_BASE_URL: host.base,
    NODE_EXTRA_CA_CERTS: host.caFile(dir),
    FAKE_EXIT: '2',
  };
  const result = await launch(entry, [], env);
  assert.equal(result.stdout, 'fake:\n', 'the binary received no arguments');
  assert.equal(result.code, 2, result.stderr);
  assert.equal(result.signal, null);
});

// FR-02 (Pass arguments and exit code through): a binary that a signal ends
// has no exit code; the launcher process ends with the same signal, so the
// shell that ran `npx` sees what it would have seen from the binary.
test('a binary ended by a signal ends the launcher with the same signal', { skip: process.platform === 'win32' }, async (t) => {
  const target = hostTarget();
  if (!target) return t.skip('this machine is not a release target');
  const script = Buffer.from('#!/bin/sh\nkill -TERM $$\nsleep 5\n');
  const asset = assetName(target);
  const dir = tempDir();
  const host = await releaseHost({ files: { [`/v${VERSION}/${asset}`]: script } });
  t.after(async () => {
    await host.close();
    removeDir(dir);
  });
  const entry = copyPackage(dir, { version: VERSION, assets: { [asset]: sha256(script) } });
  const env = {
    PATH: process.env.PATH,
    HOME: dir,
    XDG_CACHE_HOME: path.join(dir, 'cache'),
    SPECWAVE_RELEASE_BASE_URL: host.base,
    NODE_EXTRA_CA_CERTS: host.caFile(dir),
  };
  const result = await launch(entry, [], env);
  assert.equal(result.signal, 'SIGTERM', `exit code ${result.code}, stderr: ${result.stderr}`);
  assert.equal(result.code, null);
  assert.equal(result.stdout, '');
});

test('the shipped checksums.json is read, and an unpinned package refuses to run', async (t) => {
  const target = hostTarget();
  if (!target) return t.skip('this machine is not a release target');
  const dir = tempDir();
  t.after(() => removeDir(dir));
  const entry = copyPackage(dir, { version: VERSION, assets: {} });
  const result = await launch(entry, ['version'], { PATH: process.env.PATH, SystemRoot: process.env.SystemRoot, HOME: dir, USERPROFILE: dir, XDG_CACHE_HOME: path.join(dir, 'cache') });
  assert.equal(result.code, 1);
  assert.equal(result.stdout, '');
  assert.match(result.stderr, /no pinned checksum/);
  assert.ok(!fs.existsSync(path.join(dir, 'cache')), 'nothing downloaded or created');
});
