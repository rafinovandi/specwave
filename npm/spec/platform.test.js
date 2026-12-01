'use strict';

// Spec: npm-launcher › Select the platform binary (FR-02, FR-03).

const test = require('node:test');
const assert = require('node:assert/strict');

const { SUPPORTED, selectTarget } = require('../lib/platform');
const { run } = require('../lib/launcher');

test('maps the five release targets', () => {
  const cases = [
    ['darwin', 'arm64', 'darwin', 'arm64', ''],
    ['darwin', 'x64', 'darwin', 'amd64', ''],
    ['linux', 'x64', 'linux', 'amd64', ''],
    ['linux', 'arm64', 'linux', 'arm64', ''],
    ['win32', 'x64', 'windows', 'amd64', '.exe'],
  ];
  for (const [platform, arch, os, cpu, ext] of cases) {
    assert.deepEqual(selectTarget(platform, arch), { os, arch: cpu, ext }, `${platform}/${arch}`);
  }
  assert.equal(SUPPORTED.length, 5);
});

test('Windows on Arm uses the amd64 build, as the plugin launcher does', () => {
  assert.deepEqual(selectTarget('win32', 'arm64'), { os: 'windows', arch: 'amd64', ext: '.exe' });
});

test('anything else is not a target', () => {
  for (const [platform, arch] of [
    ['linux', 'riscv64'],
    ['linux', 'ia32'],
    ['freebsd', 'x64'],
    ['darwin', 'ia32'],
    ['win32', 'ia32'],
    ['sunos', 'x64'],
    ['__proto__', 'x64'],
    ['linux', 'constructor'],
  ]) {
    assert.equal(selectTarget(platform, arch), null, `${platform}/${arch}`);
  }
});

test('Unsupported platform: names it, lists the supported ones, exits non-zero, downloads nothing', async () => {
  const errors = [];
  let downloads = 0;
  let spawns = 0;
  const result = await run({
    argv: ['--demo'],
    platform: 'linux',
    arch: 'riscv64',
    version: '0.1.0',
    checksums: { version: '0.1.0', assets: {} },
    stderr: (t) => errors.push(t),
    download: async () => {
      downloads++;
    },
    spawn: () => {
      spawns++;
    },
  });
  const text = errors.join('');
  assert.equal(result.code, 1);
  assert.match(text, /linux\/riscv64 is not a supported platform/);
  for (const t of SUPPORTED) assert.ok(text.includes(t), `lists ${t}`);
  assert.equal(downloads, 0);
  assert.equal(spawns, 0);
});
