'use strict';

// Spec: npm-launcher › No runtime dependencies, › Download only from the
// release host (no install script), and the R6 name constant (FR-02, G6).

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const root = path.join(__dirname, '..');
const pkg = JSON.parse(fs.readFileSync(path.join(root, 'package.json'), 'utf8'));
const { NAME } = require('../lib/constants');

test('Package manifest: no dependencies, Node 18 or later', () => {
  for (const key of ['dependencies', 'devDependencies', 'optionalDependencies', 'peerDependencies', 'bundledDependencies', 'bundleDependencies']) {
    assert.ok(!pkg[key] || Object.keys(pkg[key]).length === 0, `${key} must be empty`);
  }
  assert.equal(pkg.engines.node, '>=18');
});

test('No postinstall: the package defines no lifecycle script', () => {
  assert.equal(pkg.scripts, undefined, 'scripts');
  assert.equal(pkg.gypfile, undefined, 'gypfile would run node-gyp at install');
});

test('One name constant: the package, its bin and the constant agree', () => {
  assert.equal(pkg.name, `@santekno/${NAME}`);
  assert.deepEqual(pkg.bin, { [NAME]: 'bin/specwave.js' });
  assert.ok(fs.existsSync(path.join(root, pkg.bin[NAME])));
});

test('LICENSE is the repository LICENSE', () => {
  const repo = fs.readFileSync(path.join(root, '..', 'LICENSE'));
  assert.ok(fs.readFileSync(path.join(root, 'LICENSE')).equals(repo));
});

test('checksums.json pins the package version', () => {
  const sums = JSON.parse(fs.readFileSync(path.join(root, 'checksums.json'), 'utf8'));
  assert.equal(sums.version, pkg.version);
  for (const [asset, hex] of Object.entries(sums.assets)) {
    assert.match(asset, new RegExp(`^${NAME}_${pkg.version.replace(/\./g, '\\.')}_(darwin|linux|windows)_(amd64|arm64)(\\.exe)?$`));
    assert.match(hex, /^[0-9a-f]{64}$/);
  }
});

test('npm pack lists only the launcher, checksums, README and LICENSE', (t) => {
  const npm = process.platform === 'win32' ? 'npm.cmd' : 'npm';
  const out = spawnSync(npm, ['pack', '--dry-run', '--json', '--ignore-scripts'], {
    cwd: root,
    encoding: 'utf8',
    shell: process.platform === 'win32',
  });
  if (out.error && out.error.code === 'ENOENT') {
    t.skip('npm is not installed');
    return;
  }
  assert.equal(out.status, 0, out.stderr);
  const files = JSON.parse(out.stdout)[0].files.map((f) => f.path.replace(/\\/g, '/')).sort();
  assert.deepEqual(files, [
    'LICENSE',
    'README.md',
    'bin/specwave.js',
    'checksums.json',
    'lib/constants.js',
    'lib/download.js',
    'lib/launcher.js',
    'lib/platform.js',
    'package.json',
  ]);
});
