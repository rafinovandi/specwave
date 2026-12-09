'use strict';

// Spec: npm-launcher › Verify SHA-256 before executing, › Cache verified
// binaries, › Pass arguments and exit code through (FR-02, NFR-12). The
// launcher runs in this process with a local HTTPS release host; "spawn" is
// a counter unless a test runs a real fake binary.

const test = require('node:test');
const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
const fs = require('node:fs');
const path = require('node:path');

const { run } = require('../lib/launcher');
const { VERSION, assetName, executable, host: hostTarget } = require('./support/fake');
const { releaseHost, removeDir, sha256, tempDir } = require('./support/fixtures');

const posix = process.platform !== 'win32';

// Fixed target, so the asset name is the same on every machine.
const LINUX = { platform: 'linux', arch: 'x64' };
const LINUX_ASSET = `specwave_${VERSION}_linux_amd64`;

function pins(asset, bytes) {
  return { version: VERSION, assets: { [asset]: sha256(bytes) } };
}

// setup() makes a scratch cache, a release host serving `served`, and the
// options for run(). spawns records every spawn call instead of running it.
async function setup(t, { asset = LINUX_ASSET, pinned, served, target = LINUX } = {}) {
  const dir = tempDir();
  const host = await releaseHost({ files: { [`/v${VERSION}/${asset}`]: served } });
  t.after(async () => {
    await host.close();
    removeDir(dir);
  });
  const errors = [];
  const spawns = [];
  const options = {
    ...target,
    version: VERSION,
    checksums: pins(asset, pinned),
    env: { XDG_CACHE_HOME: dir, SPECWAVE_RELEASE_BASE_URL: host.base },
    ca: host.ca,
    stderr: (text) => errors.push(text),
    proc: new EventEmitter(),
    spawn: (bin, args, opts) => {
      spawns.push({ bin, args, opts });
      const child = new EventEmitter();
      child.kill = () => {};
      setImmediate(() => child.emit('exit', 0, null));
      return child;
    },
  };
  const versionDir = path.join(dir, 'specwave', VERSION);
  return { dir, host, errors, spawns, options, versionDir, bin: path.join(versionDir, 'specwave') };
}

// within(promise, ms, what) fails, rather than hangs, when promise does not
// settle in time (a signal that is not forwarded must fail a test).
function within(promise, ms, what) {
  let timer;
  const timeout = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new Error(`timed out after ${ms} ms: ${what}`)), ms);
  });
  return Promise.race([promise, timeout]).finally(() => clearTimeout(timer));
}

async function until(check, what, ms = 5000) {
  for (let waited = 0; !check(); waited += 10) {
    if (waited >= ms) throw new Error(`timed out waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 10));
  }
}

const good = Buffer.from('#!/bin/sh\necho good\n');
const evil = Buffer.from('#!/bin/sh\necho evil\n');

test('Valid binary runs: first run downloads, verifies, caches atomically, then executes', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const args = ['--demo', 'a b', '', '--', '-x'];
  const result = await run({ ...s.options, argv: args });
  assert.deepEqual(result, { code: 0, signal: null });
  assert.deepEqual(s.host.requests, [`/v${VERSION}/${LINUX_ASSET}`]);
  assert.deepEqual(fs.readdirSync(s.versionDir), ['specwave'], 'no temp file is left behind');
  assert.ok(fs.readFileSync(s.bin).equals(good));
  assert.equal(s.spawns.length, 1);
  assert.equal(s.spawns[0].bin, s.bin);
  assert.deepEqual(s.spawns[0].args, args, 'arguments unchanged');
  assert.equal(s.spawns[0].opts.stdio, 'inherit');
  if (posix) {
    assert.equal(fs.statSync(s.bin).mode & 0o777, 0o700);
    assert.equal(fs.statSync(path.dirname(s.versionDir)).mode & 0o777, 0o700);
    assert.equal(fs.statSync(s.versionDir).mode & 0o777, 0o700);
  }
  const log = s.errors.join('');
  assert.ok(log.includes(`${s.host.base}/v${VERSION}/${LINUX_ASSET}`), 'the log names the URL');
});

test('the cache is the one the plugin launcher uses', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  await run(s.options);
  assert.equal(s.bin, path.join(s.dir, 'specwave', VERSION, 'specwave'));
  // Without XDG_CACHE_HOME: $HOME/.cache; a relative XDG_CACHE_HOME is ignored.
  const home = tempDir();
  t.after(() => removeDir(home));
  const env = { ...s.options.env, XDG_CACHE_HOME: 'relative/cache', HOME: home };
  await run({ ...s.options, env });
  assert.ok(fs.existsSync(path.join(home, '.cache', 'specwave', VERSION, 'specwave')));
});

test('Tampered binary rejected: a download that does not match is deleted and never executed', async (t) => {
  const s = await setup(t, { pinned: good, served: evil });
  const result = await run({ ...s.options, argv: ['--demo'] });
  assert.equal(result.code, 1);
  assert.equal(s.spawns.length, 0, 'never executed');
  assert.deepEqual(fs.readdirSync(s.versionDir), [], 'nothing left in the cache');
  const text = s.errors.join('');
  assert.ok(text.includes(sha256(good)), 'names the expected checksum');
  assert.ok(text.includes(sha256(evil)), 'names the actual checksum');
  assert.match(text, /checksum mismatch/);
});

test('Tampered binary rejected: a cached file that does not match is deleted and never executed', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  fs.mkdirSync(s.versionDir, { recursive: true, mode: 0o700 });
  fs.writeFileSync(s.bin, evil, { mode: 0o755 });
  const result = await run(s.options);
  assert.equal(result.code, 1);
  assert.equal(s.spawns.length, 0, 'never executed');
  assert.ok(!fs.existsSync(s.bin), 'deleted');
  assert.deepEqual(s.host.requests, [], 'no silent re-download');
  const text = s.errors.join('');
  assert.ok(text.includes(sha256(good)) && text.includes(sha256(evil)));
  // The next run fetches a fresh copy and works.
  const again = await run(s.options);
  assert.equal(again.code, 0);
  assert.equal(s.spawns.length, 1);
  assert.ok(fs.readFileSync(s.bin).equals(good));
});

test('a cached symlink is deleted, not followed', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  fs.mkdirSync(s.versionDir, { recursive: true, mode: 0o700 });
  const elsewhere = path.join(s.dir, 'elsewhere');
  fs.writeFileSync(elsewhere, good, { mode: 0o755 });
  fs.symlinkSync(elsewhere, s.bin);
  const result = await run(s.options);
  assert.equal(result.code, 1);
  assert.equal(s.spawns.length, 0);
  assert.ok(!fs.existsSync(s.bin));
  assert.ok(fs.existsSync(elsewhere), 'the target is untouched');
});

test('Second run offline: a verified cached binary starts without any download', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  assert.equal((await run(s.options)).code, 0);
  assert.equal(s.host.requests.length, 1);
  await s.host.close();
  const offline = {
    ...s.options,
    env: { XDG_CACHE_HOME: s.dir, SPECWAVE_RELEASE_BASE_URL: 'https://127.0.0.1:9' },
    download: async () => {
      throw new Error('the launcher tried to download');
    },
  };
  const errors = [];
  assert.equal((await run({ ...offline, stderr: (x) => errors.push(x) })).code, 0);
  assert.equal(s.spawns.length, 2);
  assert.deepEqual(errors, [], 'a cached run prints nothing');
});

test('an unreachable host is an error that names the URL and the manual install path', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const env = { ...s.options.env, SPECWAVE_RELEASE_BASE_URL: 'https://127.0.0.1:1' };
  const result = await run({ ...s.options, env });
  assert.equal(result.code, 1);
  assert.equal(s.spawns.length, 0);
  const text = s.errors.join('');
  assert.ok(text.includes(`https://127.0.0.1:1/v${VERSION}/${LINUX_ASSET}`));
  assert.ok(text.includes(sha256(good)) && text.includes(s.bin));
  assert.deepEqual(fs.readdirSync(s.versionDir), []);
});

test('the manual-install advice makes the saved copy owner-only, so the next run accepts it', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const env = { ...s.options.env, SPECWAVE_RELEASE_BASE_URL: 'https://127.0.0.1:1' };
  const failed = await run({ ...s.options, env });
  assert.equal(failed.code, 1);
  const text = s.errors.join('');
  assert.ok(text.includes(`chmod 700 ${s.bin}`), 'the message names the chmod');
  // What the user does: save the file (0664 under umask 002), then follow the advice.
  fs.writeFileSync(s.bin, good);
  fs.chmodSync(s.bin, 0o664);
  fs.chmodSync(s.bin, 0o700);
  const again = await run({ ...s.options, env, stderr: () => {} });
  assert.equal(again.code, 0);
  assert.equal(s.spawns.length, 1);
  // Without the chmod the copy is refused, which is why the message asks for it.
  fs.chmodSync(s.bin, 0o664);
  assert.equal((await run({ ...s.options, env, stderr: () => {} })).code, 1);
  assert.equal(fs.existsSync(s.bin), false);
});

test('the manual-install advice has no chmod on Windows', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const env = { ...s.options.env, SPECWAVE_RELEASE_BASE_URL: 'https://127.0.0.1:1' };
  assert.equal((await run({ ...s.options, env, windows: true })).code, 1);
  assert.doesNotMatch(s.errors.join(''), /chmod/);
});

test('HTTP 404 from the host fails and leaves nothing behind', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const env = { ...s.options.env, SPECWAVE_RELEASE_BASE_URL: `${s.host.base}/nowhere` };
  const result = await run({ ...s.options, env });
  assert.equal(result.code, 1);
  assert.match(s.errors.join(''), /HTTP 404/);
  assert.deepEqual(fs.readdirSync(s.versionDir), []);
});

test('a plain-HTTP base URL is refused even when SPECWAVE_RELEASE_BASE_URL sets it', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const env = { ...s.options.env, SPECWAVE_RELEASE_BASE_URL: 'http://127.0.0.1:9' };
  const result = await run({ ...s.options, env });
  assert.equal(result.code, 1);
  assert.match(s.errors.join(''), /HTTPS only/);
});

test('without a pin for the asset nothing is downloaded or run', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const result = await run({ ...s.options, checksums: { version: VERSION, assets: {} } });
  assert.equal(result.code, 1);
  assert.ok(s.errors.join('').includes(`no pinned checksum for specwave_${VERSION}_linux_amd64`), s.errors.join(''));
  assert.deepEqual(s.host.requests, []);
  assert.equal(s.spawns.length, 0);
  assert.ok(!fs.existsSync(s.versionDir), 'no cache folder created');
});

test('checksums for another version are refused', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const result = await run({ ...s.options, checksums: { version: '0.0.9', assets: { [LINUX_ASSET]: sha256(good) } } });
  assert.equal(result.code, 1);
  assert.match(s.errors.join(''), /0\.0\.9/);
  assert.equal(s.spawns.length, 0);
});

test('a malformed pin is refused', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  for (const bad of ['abc', 7, null, 'z'.repeat(64)]) {
    const result = await run({ ...s.options, checksums: { version: VERSION, assets: { [LINUX_ASSET]: bad } } });
    assert.equal(result.code, 1, String(bad));
  }
  assert.equal(s.spawns.length, 0);
});

test('an unsafe version string is refused', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const result = await run({ ...s.options, version: '../../x' });
  assert.equal(result.code, 1);
  assert.equal(s.spawns.length, 0);
});

test('a group-writable cache folder is not used', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  fs.mkdirSync(s.versionDir, { recursive: true, mode: 0o700 });
  fs.chmodSync(path.dirname(s.versionDir), 0o770);
  const result = await run(s.options);
  assert.equal(result.code, 1);
  assert.match(s.errors.join(''), /not a private directory of this user/);
  assert.deepEqual(s.host.requests, []);
  assert.equal(s.spawns.length, 0);
});

test('a symlinked cache folder is not used', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const real = path.join(s.dir, 'real');
  fs.mkdirSync(real, { mode: 0o700 });
  fs.symlinkSync(real, path.join(s.dir, 'specwave'));
  const result = await run(s.options);
  assert.equal(result.code, 1);
  assert.match(s.errors.join(''), /not a private directory of this user/);
  assert.deepEqual(fs.readdirSync(real), []);
  assert.equal(s.spawns.length, 0);
});

// Spec: npm-launcher > Cache verified binaries (FR-02, NFR-12, SEC-05, ADR-069).
// The cached binary is owner-only (0700), shared with the plugin launchers.
// seedCached writes the cached file the way a launcher or a user would have,
// with the exact mode (writeFileSync is subject to the umask, so chmod too).
function seedCached(s, bytes, mode) {
  fs.mkdirSync(s.versionDir, { recursive: true, mode: 0o700 });
  fs.writeFileSync(s.bin, bytes, { mode });
  fs.chmodSync(s.bin, mode);
}

const modeOf = (file) => fs.statSync(file).mode & 0o7777;

test('New cache entry is owner-only: the file and the folders, and no temp file is left', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  assert.equal((await run(s.options)).code, 0);
  assert.equal(modeOf(s.bin), 0o700);
  assert.equal(modeOf(path.dirname(s.versionDir)), 0o700);
  assert.equal(modeOf(s.versionDir), 0o700);
  assert.deepEqual(fs.readdirSync(s.versionDir), ['specwave']);
});

test('the temp file is 0600 until the checksum matches', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const seen = [];
  const download = async (url, tmp, options) => {
    const got = await require('../lib/download').downloadTo(url, tmp, options);
    seen.push(modeOf(tmp));
    return got;
  };
  assert.equal((await run({ ...s.options, download })).code, 0);
  assert.deepEqual(seen, [0o600]);
  assert.equal(modeOf(s.bin), 0o700);
});

test('Writable cached binary is refused: deleted, not run, named, and the next run downloads a 0700 copy', { skip: !posix }, async (t) => {
  for (const mode of [0o775, 0o777, 0o757, 0o722]) {
    const s = await setup(t, { pinned: good, served: good });
    seedCached(s, good, mode); // the right content: the hash alone would pass it
    const result = await run(s.options);
    const label = mode.toString(8);
    assert.equal(result.code, 1, label);
    assert.equal(s.spawns.length, 0, `${label}: never executed`);
    assert.ok(!fs.existsSync(s.bin), `${label}: deleted`);
    assert.deepEqual(s.host.requests, [], `${label}: no silent re-download`);
    const text = s.errors.join('');
    assert.ok(text.includes(s.bin), `${label}: names the path`);
    assert.ok(text.includes(`mode 0${label}`), `${label}: names the mode (${text})`);
    assert.match(text, /not run/);
    assert.match(text, /Run the command again/);
    // The next run downloads a fresh copy, owner-only.
    const again = await run(s.options);
    assert.equal(again.code, 0, label);
    assert.equal(s.spawns.length, 1, label);
    assert.equal(s.host.requests.length, 1, label);
    assert.equal(modeOf(s.bin), 0o700, label);
  }
});

test('a cached binary that another user owns is deleted and not run', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  seedCached(s, good, 0o700);
  const mine = process.getuid();
  const result = await run({ ...s.options, getuid: () => mine + 1 });
  assert.equal(result.code, 1);
  assert.equal(s.spawns.length, 0);
  assert.ok(!fs.existsSync(s.bin), 'deleted');
  assert.match(s.errors.join(''), new RegExp(`owned by uid ${mine}`));
  assert.deepEqual(s.host.requests, []);
});

test('Looser mode is tightened after the checksum matches, with no download', { skip: !posix }, async (t) => {
  for (const mode of [0o755, 0o750, 0o600, 0o644, 0o4755]) {
    const s = await setup(t, { pinned: good, served: good });
    seedCached(s, good, mode);
    const offline = {
      ...s.options,
      download: async () => {
        throw new Error('the launcher tried to download');
      },
    };
    assert.equal((await run(offline)).code, 0, mode.toString(8));
    assert.equal(s.spawns.length, 1, mode.toString(8));
    assert.equal(modeOf(s.bin), 0o700, mode.toString(8));
    assert.deepEqual(s.errors, [], 'a cached run prints nothing');
  }
});

test('Tampered cached binary is still rejected first: a 0755 copy that does not match', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  seedCached(s, evil, 0o755);
  const result = await run(s.options);
  assert.equal(result.code, 1);
  assert.equal(s.spawns.length, 0);
  assert.ok(!fs.existsSync(s.bin));
  const text = s.errors.join('');
  assert.ok(text.includes(sha256(good)) && text.includes(sha256(evil)), 'expected and actual checksums');
  assert.match(text, /checksum mismatch/);
});

test('a failing chmod is an error, not a stack trace, and the binary is not run', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  seedCached(s, good, 0o755);
  const real = fs.chmodSync;
  fs.chmodSync = (file, mode) => {
    if (file === s.bin) throw Object.assign(new Error('EROFS: read-only file system'), { code: 'EROFS' });
    return real(file, mode);
  };
  let result;
  try {
    result = await run(s.options);
  } finally {
    fs.chmodSync = real;
  }
  assert.equal(result.code, 1);
  assert.equal(s.spawns.length, 0, 'not run');
  const text = s.errors.join('');
  assert.ok(text.includes(s.bin) && text.includes('0755') && text.includes('0700'));
  assert.doesNotMatch(text, /\n\s+at /, 'no stack trace');
});

// The shared cache, both directions. The plugin launcher (bin/specwave)
// leaves the verified binary as a 0700 regular file in a 0700 folder; the
// file seeded here is that file (the plugin launcher suite seeds the same
// mode for the other direction, and scripts/npm-install-test.sh runs both).
test('Cache shared with the plugin launcher: a 0700 binary cached by it is run without a download', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  seedCached(s, good, 0o700);
  const offline = {
    ...s.options,
    download: async () => {
      throw new Error('the launcher tried to download');
    },
  };
  assert.equal((await run(offline)).code, 0);
  assert.equal(s.spawns.length, 1);
  assert.equal(modeOf(s.bin), 0o700, 'left as it was');
});

test('a binary this launcher cached is exactly what the plugin launcher accepts: owner-only regular file', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  await run(s.options);
  const st = fs.lstatSync(s.bin);
  assert.ok(st.isFile() && !st.isSymbolicLink());
  assert.equal(st.mode & 0o7777, 0o700, 'private_file: owned by the user, no group or other write');
  assert.equal(st.uid, process.getuid());
});

test('the file checks are skipped on Windows, which has no mode bits', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  seedCached(s, good, posix ? 0o777 : 0o666);
  const before = modeOf(s.bin);
  const result = await run({ ...s.options, windows: true });
  assert.equal(result.code, 0, s.errors.join(''));
  assert.equal(s.spawns.length, 1);
  assert.equal(modeOf(s.bin), before, 'no chmod');
});

test('Demo flag: the binary gets the arguments and the launcher returns its exit code', async (t) => {
  const fake = executable();
  const target = hostTarget();
  if (!target) return t.skip('this machine is not a release target');
  const asset = assetName(target);
  const s = await setup(t, { asset, pinned: fake.bytes, served: fake.bytes, target: { platform: process.platform, arch: process.arch } });
  const out = path.join(s.dir, 'out.txt');
  const fd = fs.openSync(out, 'w');
  const real = require('node:child_process').spawn;
  const result = await run({
    ...s.options,
    argv: fake.args,
    proc: process,
    spawn: (bin, args, opts) => real(bin, args, { ...opts, stdio: ['inherit', fd, 'inherit'] }),
  });
  fs.closeSync(fd);
  assert.equal(result.code, fake.expectCode);
  assert.equal(fs.readFileSync(out, 'utf8'), fake.expectOut);
});

// Spec: npm-launcher › Pass arguments and exit code through › No arguments (FR-02).
// A bare `npx @santekno/specwave` passes no argument: the launcher adds no
// default subcommand, and the binary's usage exit code (2) comes back.
test('No arguments: the binary gets none and the launcher returns its exit code', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const result = await run({
    ...s.options,
    argv: [],
    spawn: (bin, args, opts) => {
      s.spawns.push({ bin, args, opts });
      const child = new EventEmitter();
      child.kill = () => {};
      setImmediate(() => child.emit('exit', 2, null));
      return child;
    },
  });
  assert.deepEqual(result, { code: 2, signal: null });
  assert.equal(s.spawns.length, 1);
  assert.deepEqual(s.spawns[0].args, [], 'no arguments, and no default subcommand such as serve');
  assert.ok(Array.isArray(s.spawns[0].args));
  assert.equal(s.spawns[0].opts.stdio, 'inherit');
});

test('a binary that cannot start is an error, not a crash', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const result = await run({
    ...s.options,
    spawn: () => {
      const child = new EventEmitter();
      setImmediate(() => child.emit('error', new Error('spawn EACCES')));
      return child;
    },
  });
  assert.equal(result.code, 1);
  assert.match(s.errors.join(''), /cannot start .*EACCES/);
});

test('signals are forwarded to the binary, and its exit code comes back', { skip: !posix }, async (t) => {
  const dir = tempDir();
  t.after(() => removeDir(dir));
  const ready = path.join(dir, 'ready');
  const script = Buffer.from(`#!/bin/sh\ntrap 'exit 7' TERM\n: > '${ready}'\nwhile :; do sleep 0.05; done\n`);
  const target = hostTarget();
  const asset = assetName(target);
  const s = await setup(t, { asset, pinned: script, served: script, target: { platform: process.platform, arch: process.arch } });
  const proc = new EventEmitter();
  const real = require('node:child_process').spawn;
  // If the signal were not forwarded the script would loop forever: kill it
  // after the test, so a failure is reported instead of hanging the run.
  let child;
  t.after(() => child && child.kill('SIGKILL'));
  const running = run({
    ...s.options,
    proc,
    spawn: (bin, args, opts) => {
      child = real(bin, args, opts);
      return child;
    },
  });
  await until(() => fs.existsSync(ready), 'the fake binary to start');
  proc.emit('SIGTERM');
  const result = await within(running, 10000, 'the binary to end after SIGTERM was forwarded');
  assert.equal(result.code, 7);
  assert.equal(proc.listenerCount('SIGTERM'), 0, 'handlers are removed afterwards');
});

// A fake child that stays alive until the test ends it, and records kill().
function liveChild() {
  const child = new EventEmitter();
  child.kills = [];
  child.kill = (signal) => {
    child.kills.push(signal);
    return true;
  };
  return child;
}

async function startLive(t, extra) {
  const s = await setup(t, { pinned: good, served: good });
  const child = liveChild();
  let spawned = false;
  const running = run({
    ...s.options,
    spawn: () => {
      spawned = true;
      return child;
    },
    ...extra,
  });
  await until(() => spawned, 'the launcher to start the binary');
  return { s, child, running };
}

// FR-02 (Pass arguments and exit code through), windows/amd64: the console
// sends Ctrl-C and Ctrl-Break to the binary itself, and child.kill() there is
// a forced TerminateProcess that would cut its graceful shutdown short. So
// the launcher listens (it must outlive the binary and return its exit code)
// but never calls kill. Runs on every platform: Windows is injected.
test('on Windows a console Ctrl-C or Ctrl-Break is not forwarded, and the binary exit code comes back', async (t) => {
  const { s, child, running } = await startLive(t, { windows: true });
  const proc = s.options.proc;
  for (const signal of ['SIGINT', 'SIGBREAK', 'SIGTERM', 'SIGHUP']) {
    assert.equal(proc.listenerCount(signal), 1, `${signal} is listened for, so the launcher is not killed by it`);
  }
  proc.emit('SIGINT');
  proc.emit('SIGBREAK');
  proc.emit('SIGTERM');
  proc.emit('SIGHUP');
  assert.deepEqual(child.kills, [], 'nothing is forwarded: that would be TerminateProcess');
  child.emit('exit', 42, null); // the binary's own graceful shutdown ends with its exit code
  assert.deepEqual(await within(running, 5000, 'run() to return'), { code: 42, signal: null });
  for (const signal of ['SIGINT', 'SIGBREAK', 'SIGTERM', 'SIGHUP']) assert.equal(proc.listenerCount(signal), 0);
});

test('off Windows a signal sent to the launcher alone is forwarded to the binary', async (t) => {
  const { s, child, running } = await startLive(t, { windows: false });
  const proc = s.options.proc;
  assert.equal(proc.listenerCount('SIGBREAK'), 0, 'SIGBREAK exists on Windows only');
  proc.emit('SIGINT');
  proc.emit('SIGTERM');
  proc.emit('SIGHUP');
  assert.deepEqual(child.kills, ['SIGINT', 'SIGTERM', 'SIGHUP']);
  child.emit('exit', 0, null);
  assert.deepEqual(await within(running, 5000, 'run() to return'), { code: 0, signal: null });
});

// The first-run download: a signal removes the temp file and ends the launcher
// with that signal; it never leaves .specwave.download.* behind.
test('a signal during the first download deletes the temp file and ends with that signal', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const stalled = await releaseHost({ files: { [`/v${VERSION}/${LINUX_ASSET}`]: good }, stalled: [`/v${VERSION}/${LINUX_ASSET}`] });
  t.after(() => stalled.close());
  const env = { ...s.options.env, SPECWAVE_RELEASE_BASE_URL: stalled.base };
  const running = run({ ...s.options, env, ca: stalled.ca });
  const partial = () => fs.existsSync(s.versionDir) && fs.readdirSync(s.versionDir).filter((f) => f.startsWith('.specwave.download.'));
  await until(() => partial() && partial().length === 1, 'the download to start');
  assert.equal(s.options.proc.listenerCount('SIGINT'), 1, 'the launcher handles the signal itself');
  s.options.proc.emit('SIGINT');
  assert.deepEqual(await within(running, 10000, 'run() to return'), { code: null, signal: 'SIGINT' });
  // Windows removes a file once its last handle closes, a moment later.
  await until(() => fs.readdirSync(s.versionDir).length === 0, 'the temp file to be gone', 2000).catch(() => {});
  assert.deepEqual(fs.readdirSync(s.versionDir), [], 'no temp file is left behind');
  assert.equal(s.spawns.length, 0, 'nothing ran');
  assert.ok(!fs.existsSync(s.bin));
  for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP']) assert.equal(s.options.proc.listenerCount(signal), 0, 'handlers are removed');
  assert.doesNotMatch(s.errors.join(''), /cannot download/, 'an interruption is not a download failure');
});

// Two first runs at once: both see the folder missing, one creates it. The
// other gets EEXIST, which is not an error; the folder is checked instead.
test('two first runs at once: a folder created in between (EEXIST) is accepted', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const real = fs.mkdirSync;
  const raced = [];
  fs.mkdirSync = (dir, options) => {
    if (options && options.mode === 0o700 && !raced.length) {
      raced.push(dir);
      real(dir, options); // the other run wins
    }
    return real(dir, options); // throws EEXIST for the first caller
  };
  t.after(() => {
    fs.mkdirSync = real;
  });
  const result = await run(s.options);
  fs.mkdirSync = real;
  assert.equal(raced.length, 1, 'the race happened');
  assert.deepEqual(result, { code: 0, signal: null });
  assert.equal(s.errors.join('').includes('unexpected'), false);
  assert.ok(fs.readFileSync(s.bin).equals(good));
});

test('a folder that another run created but nobody may use is still refused', { skip: !posix }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const real = fs.mkdirSync;
  let raced = false;
  fs.mkdirSync = (dir, options) => {
    if (options && options.mode === 0o700 && !raced) {
      raced = true;
      real(dir, { mode: 0o777 });
      fs.chmodSync(dir, 0o777);
    }
    return real(dir, options);
  };
  t.after(() => {
    fs.mkdirSync = real;
  });
  const result = await run(s.options);
  fs.mkdirSync = real;
  assert.equal(result.code, 1);
  assert.match(s.errors.join(''), /not a private directory of this user/);
  assert.equal(s.spawns.length, 0);
});

const root = posix && typeof process.getuid === 'function' && process.getuid() === 0;

test('an unwritable cache root is an error message, not a stack trace', { skip: !posix || root }, async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const locked = path.join(s.dir, 'locked');
  fs.mkdirSync(locked, { mode: 0o700 });
  fs.chmodSync(locked, 0o500);
  t.after(() => {
    try {
      fs.chmodSync(locked, 0o700);
    } catch {
      // already removed
    }
  });
  // The cache root does not exist and cannot be created.
  const missing = await run({ ...s.options, env: { ...s.options.env, XDG_CACHE_HOME: path.join(locked, 'cache') } });
  assert.equal(missing.code, 1);
  assert.match(s.errors.join(''), /cannot create cache directory .*cache/);
  assert.doesNotMatch(s.errors.join(''), /unexpected error|\n\s+at /);
  // The cache root exists but the specwave folder cannot be created in it.
  s.errors.length = 0;
  const present = await run({ ...s.options, env: { ...s.options.env, XDG_CACHE_HOME: locked } });
  assert.equal(present.code, 1);
  assert.match(s.errors.join(''), /cannot create cache directory .*specwave/);
  assert.equal(s.spawns.length, 0);
  assert.deepEqual(s.host.requests, [], 'nothing was downloaded');
});

test('a verified download that cannot be moved into place is an error message, not "cannot download"', async (t) => {
  const s = await setup(t, { pinned: good, served: good });
  const result = await run({
    ...s.options,
    download: async (url, tmp) => {
      fs.writeFileSync(tmp, good, { mode: 0o600 });
      fs.mkdirSync(s.bin); // something unmovable took the place of the binary
      return { sha256: sha256(good), bytes: good.length };
    },
  });
  assert.equal(result.code, 1);
  const text = s.errors.join('');
  assert.match(text, /cannot put the verified download in place/);
  assert.doesNotMatch(text, /cannot download|unexpected error|\n\s+at /);
  assert.deepEqual(fs.readdirSync(s.versionDir), ['specwave'], 'the temp file is gone');
  assert.equal(s.spawns.length, 0);
});

test('a binary ended by a signal is reported with that signal', { skip: !posix }, async (t) => {
  const script = Buffer.from('#!/bin/sh\nkill -TERM $$\nsleep 5\n');
  const target = hostTarget();
  const s = await setup(t, { asset: assetName(target), pinned: script, served: script, target: { platform: process.platform, arch: process.arch } });
  const result = await run({ ...s.options, spawn: require('node:child_process').spawn });
  assert.deepEqual(result, { code: null, signal: 'SIGTERM' });
});

test('cache root: absolute XDG_CACHE_HOME, else HOME or the profile; Windows needs a fully qualified path', () => {
  const { cacheRoot } = require('../lib/launcher');
  const nohome = () => '';
  assert.equal(cacheRoot({ XDG_CACHE_HOME: '/x/cache', HOME: '/h' }, nohome, 'linux'), '/x/cache');
  assert.equal(cacheRoot({ XDG_CACHE_HOME: 'rel', HOME: '/h' }, nohome, 'linux'), path.join('/h', '.cache'));
  assert.equal(cacheRoot({}, () => '/profile', 'darwin'), path.join('/profile', '.cache'));
  assert.throws(() => cacheRoot({ HOME: 'rel' }, nohome, 'linux'), /HOME is not set/);
  // Windows: C:\ and C:/ and UNC are full; /c/Users (Git Bash) and relative are not.
  assert.equal(cacheRoot({ XDG_CACHE_HOME: 'C:\\cache' }, nohome, 'win32'), 'C:\\cache');
  assert.equal(cacheRoot({ XDG_CACHE_HOME: 'C:/cache' }, nohome, 'win32'), 'C:/cache');
  assert.equal(cacheRoot({ XDG_CACHE_HOME: '\\\\srv\\share\\c' }, nohome, 'win32'), '\\\\srv\\share\\c');
  assert.ok(cacheRoot({ XDG_CACHE_HOME: '/c/cache', HOME: 'D:\\home' }, nohome, 'win32').startsWith('D:'));
  assert.ok(cacheRoot({ HOME: '/c/Users/me' }, () => 'C:\\Users\\me', 'win32').startsWith('C:'));
  assert.throws(() => cacheRoot({ HOME: '/c/Users/me' }, nohome, 'win32'), /HOME is not set/);
});
