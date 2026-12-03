'use strict';

// Fetch, verify, cache and run the specwave binary (FR-02, NFR-12).
//
// The binary is executed only when its SHA-256 equals the value pinned in
// checksums.json, which ships inside this package (generated before the tag
// from the same release build that bin/checksums.txt pins, ADR-039). A file
// that does not match is deleted and never run. The cache folder is the one
// the plugin launcher uses, so both channels share one verified binary per
// version (ARCHITECTURE §10):
//
//   ${XDG_CACHE_HOME:-$HOME/.cache}/specwave/<version>/specwave[.exe]
//
// No install script runs, nothing is compiled, and the only network access is
// the one HTTPS GET of the release asset when no verified copy is cached.

const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const childProcess = require('node:child_process');

const { NAME, RELEASE_BASE } = require('./constants');
const { downloadTo } = require('./download');
const { SUPPORTED, selectTarget } = require('./platform');

// A failure the user can act on: one message, a non-zero exit, no stack.
class LauncherError extends Error {}

// Raised inside resolve() when a signal ends the first-run download: the
// launcher has nothing to run and ends the way the signal says (see run()).
class Interrupted extends Error {
  constructor(signal) {
    super(`interrupted by ${signal}`);
    this.signal = signal;
  }
}

// File system semantics (modes, owners) follow the machine the launcher runs
// on, not the platform option that tests use to pick an asset. run() hands
// this value on as the `windows` option, which the cached-file checks and the
// signal handling read; the folder checks read the constant.
const WINDOWS = process.platform === 'win32';

// The mode of a cached binary: owner read, write and execute, like the 0700
// folder around it (SEC-05, ADR-069). The plugin launchers write and accept
// the same mode, so the cache stays shared. The download's temp file is 0600
// until its SHA-256 matches.
const BINARY_MODE = 0o700;

// signalsFor(deps) lists the signals the launcher listens for. Listening keeps
// the launcher alive until the binary has ended, so it can return the binary's
// own exit code. SIGBREAK exists on Windows only.
function signalsFor(deps) {
  const signals = ['SIGINT', 'SIGTERM', 'SIGHUP'];
  if (deps.windows) signals.push('SIGBREAK');
  return signals;
}

const SAFE_VERSION = /^[0-9A-Za-z.+-]+$/;
const HEX64 = /^[0-9a-f]{64}$/;

// pinFor(checksums, version, asset) returns the pinned lowercase SHA-256.
function pinFor(checksums, version, asset) {
  if (!checksums || typeof checksums !== 'object' || typeof checksums.assets !== 'object' || checksums.assets === null) {
    throw new LauncherError('checksums.json is malformed; reinstall the package');
  }
  if (checksums.version !== version) {
    throw new LauncherError(
      `checksums.json is for version ${checksums.version}, but this package is ${version}; reinstall the package`,
    );
  }
  const pin = Object.prototype.hasOwnProperty.call(checksums.assets, asset) ? checksums.assets[asset] : undefined;
  if (pin === undefined) {
    throw new LauncherError(
      `no pinned checksum for ${asset} in this package; it was built before the ${version} release was pinned, so it cannot run a binary safely`,
    );
  }
  if (typeof pin !== 'string' || !HEX64.test(pin.toLowerCase())) {
    throw new LauncherError(`the pinned checksum for ${asset} is malformed; reinstall the package`);
  }
  return pin.toLowerCase();
}

// isFullPath: an absolute path; on Windows a fully qualified one (C:\... or
// \\server\...), as bin/specwave.ps1 requires, so a Git Bash style /c/Users
// value of HOME is not resolved against the current drive.
function isFullPath(p, platform) {
  if (!p) return false;
  if (platform === 'win32') return /^([A-Za-z]:[\\/]|\\\\[^\\]+\\[^\\]+)/.test(p);
  return path.isAbsolute(p);
}

// cacheRoot(env, homedir, platform) mirrors bin/specwave and
// bin/specwave.ps1: an absolute XDG_CACHE_HOME, else an absolute HOME (or the
// user profile) plus .cache. A relative value is ignored.
function cacheRoot(env, homedir, platform = process.platform) {
  if (isFullPath(env.XDG_CACHE_HOME, platform)) return env.XDG_CACHE_HOME;
  let home = env.HOME;
  if (!isFullPath(home, platform)) home = homedir();
  if (!isFullPath(home, platform)) throw new LauncherError('HOME is not set; cannot locate the cache');
  return path.join(home, '.cache');
}

function untrusted(dir) {
  return new LauncherError(`cache directory ${dir} is not a private directory of this user; not using it`);
}

// checkPrivateDir throws unless dir is a real directory (not a link) that
// belongs to this user and, off Windows, that nobody else can write. It
// returns false when dir does not exist.
function checkPrivateDir(dir) {
  let st;
  try {
    st = fs.lstatSync(dir);
  } catch (err) {
    if (err.code === 'ENOENT') return false;
    throw new LauncherError(`cannot inspect cache directory ${dir}: ${err.message}`);
  }
  if (st.isSymbolicLink() || !st.isDirectory()) throw untrusted(dir);
  if (!WINDOWS) {
    if (typeof process.getuid === 'function' && st.uid !== process.getuid()) throw untrusted(dir);
    if ((st.mode & 0o022) !== 0) throw untrusted(dir);
  }
  return true;
}

// ensurePrivateDir creates dir (mode 0700) when it is missing and then checks
// it. Two first runs at once may both try to create it: the loser's EEXIST is
// not an error, the folder is simply checked. Any other failure is reported
// as a LauncherError, never as a stack trace.
function ensurePrivateDir(dir) {
  if (checkPrivateDir(dir)) return;
  try {
    fs.mkdirSync(dir, { mode: 0o700 });
  } catch (err) {
    if (err.code !== 'EEXIST') throw new LauncherError(`cannot create cache directory ${dir}: ${err.message}`);
  }
  if (!checkPrivateDir(dir)) throw new LauncherError(`cache directory ${dir} could not be created`);
}

function sha256File(file) {
  return new Promise((resolve, reject) => {
    const hash = crypto.createHash('sha256');
    const input = fs.createReadStream(file);
    input.on('data', (chunk) => hash.update(chunk));
    input.on('error', reject);
    // Settle on 'close', not 'end': on Windows a file deleted while its read
    // handle is still open stays "delete pending", and a fresh download cannot
    // be renamed onto that name until the handle closes.
    input.on('close', () => resolve(hash.digest('hex')));
  });
}

function unlinkQuietly(file) {
  try {
    fs.unlinkSync(file);
  } catch (err) {
    if (err.code !== 'ENOENT') throw new LauncherError(`cannot delete ${file}: ${err.message}`);
  }
}

// modeText(mode) is the permission bits as four octal digits, e.g. 0755.
function modeText(mode) {
  return (mode & 0o7777).toString(8).padStart(4, '0');
}

// checkCachedFile throws, after deleting the file, unless the cached binary
// belongs to this user and neither group nor others can write it. The check
// runs before the SHA-256: a writer who held a handle while the file was
// writable can write after any repair and after the hash, so such a file is
// replaced, not repaired. Off Windows only; there are no mode bits there.
function checkCachedFile(bin, st, ctx) {
  if (ctx.windows) return;
  const uid = typeof ctx.getuid === 'function' ? ctx.getuid() : null;
  const foreign = uid !== null && st.uid !== uid;
  if (!foreign && (st.mode & 0o022) === 0) return;
  unlinkQuietly(bin);
  throw new LauncherError(
    `${bin} (mode ${modeText(st.mode)}${foreign ? `, owned by uid ${st.uid}` : ''}) can be changed by someone else, ` +
      'so it was deleted and was not run. Run the command again to download a fresh copy.',
  );
}

function mismatch(what, expected, actual) {
  return new LauncherError(
    `checksum mismatch for ${what}\n` +
      `  expected (pinned in this package): ${expected}\n` +
      `  actual:                            ${actual}\n` +
      `The file was deleted and was not run. Do not run it by hand.`,
  );
}

// resolve() settles what to run: the verified cached binary, downloading it
// first when needed. It returns the path of a binary whose SHA-256 equals pin.
async function resolve(ctx) {
  const { target, version, asset, pin, env, platform, log } = ctx;
  const root = cacheRoot(env, ctx.homedir, platform);
  const nameDir = path.join(root, NAME);
  const versionDir = path.join(nameDir, version);
  const bin = path.join(versionDir, `${NAME}${target.ext}`);

  checkPrivateDir(nameDir);
  checkPrivateDir(versionDir);

  // 1. The cache, re-verified on every run.
  let st = null;
  try {
    st = fs.lstatSync(bin);
  } catch (err) {
    if (err.code !== 'ENOENT') throw new LauncherError(`cannot inspect ${bin}: ${err.message}`);
  }
  if (st) {
    if (!st.isFile() || st.isSymbolicLink()) {
      unlinkQuietly(bin);
      throw new LauncherError(`${bin} is not a regular file; it was deleted. Run the command again to download a fresh copy.`);
    }
    checkCachedFile(bin, st, ctx);
    const actual = await sha256File(bin);
    if (actual !== pin) {
      unlinkQuietly(bin);
      const err = mismatch(`the cached ${bin}`, pin, actual);
      err.message += ' Run the command again to download a fresh copy.';
      throw err;
    }
    // Nobody else can have written this file, so after the hash matched the
    // looser mode of an earlier launcher (0755, or no execute bit) is set to
    // the one mode; a failed chmod means it is not run.
    if (!ctx.windows && (st.mode & 0o7777) !== BINARY_MODE) {
      try {
        fs.chmodSync(bin, BINARY_MODE);
      } catch (err) {
        throw new LauncherError(
          `cannot set the mode of ${bin} (now ${modeText(st.mode)}) to ${modeText(BINARY_MODE)}: ${err.message}\nIt was not run.`,
        );
      }
    }
    return bin;
  }

  // 2. Download, verify, then rename into place.
  const base = (env.SPECWAVE_RELEASE_BASE_URL || RELEASE_BASE).replace(/\/+$/, '');
  const url = `${base}/v${version}/${asset}`;
  try {
    fs.mkdirSync(root, { recursive: true });
  } catch (err) {
    throw new LauncherError(`cannot create cache directory ${root}: ${err.message}`);
  }
  ensurePrivateDir(nameDir);
  ensurePrivateDir(versionDir);
  const tmp = path.join(versionDir, `.${NAME}.download.${crypto.randomBytes(8).toString('hex')}${target.ext}`);
  log(`downloading ${asset} (first run)\n  from ${url}\n  into ${versionDir}\n`);

  // A signal during the download aborts it and removes the temp file; the
  // launcher then ends with that signal (run() returns it).
  const controller = new AbortController();
  let interrupted = null;
  const handlers = signalsFor(ctx).map((signal) => {
    const handler = () => {
      interrupted = interrupted || signal;
      controller.abort();
    };
    ctx.proc.on(signal, handler);
    return [signal, handler];
  });
  let got;
  try {
    got = await ctx.download(url, tmp, { env, ca: ctx.ca, maxBytes: ctx.maxBytes, signal: controller.signal });
  } catch (err) {
    unlinkQuietly(tmp);
    if (interrupted) throw new Interrupted(interrupted);
    if (err instanceof LauncherError) throw err;
    throw new LauncherError(
      `cannot download ${url}: ${err.message}\n` +
        `Behind a proxy, set HTTPS_PROXY. To install by hand, download that file, check that its SHA-256 is\n` +
        `${pin}, and save it as ${bin}` +
        (ctx.windows ? '' : `\nThen make it owner-only: chmod 700 ${bin}\n(a copy that group or others can write is deleted, not run).`),
    );
  } finally {
    for (const [signal, handler] of handlers) ctx.proc.removeListener(signal, handler);
  }
  if (interrupted) {
    unlinkQuietly(tmp);
    throw new Interrupted(interrupted);
  }

  try {
    if (got.sha256 !== pin) throw mismatch(`the downloaded ${asset}`, pin, got.sha256);
    if (!ctx.windows) fs.chmodSync(tmp, BINARY_MODE);
    fs.renameSync(tmp, bin);
  } catch (err) {
    unlinkQuietly(tmp);
    if (err instanceof LauncherError) throw err;
    throw new LauncherError(
      `cannot put the verified download in place at ${bin}: ${err.message}\n` +
        `If another ${NAME} is running from that path, stop it and run the command again.`,
    );
  }
  return bin;
}

// start(bin, args, deps) runs the binary with inherited stdio, forwards
// signals to it, and resolves to { code, signal } when it ends.
function start(bin, args, deps) {
  return new Promise((resolveStart, reject) => {
    let child;
    try {
      child = deps.spawn(bin, args, { stdio: 'inherit' });
    } catch (err) {
      reject(new LauncherError(`cannot start ${bin}: ${err.message}`));
      return;
    }
    // Windows: the console delivers Ctrl-C, Ctrl-Break and a console close to
    // every process attached to it, the binary included, so the binary shuts
    // down by itself. Node's child.kill() there is TerminateProcess, which
    // would cut that shutdown short. The listeners stay, so the launcher
    // outlives the binary and returns its exit code, but nothing is forwarded.
    // Elsewhere a signal sent to the launcher alone must reach the binary.
    const handlers = signalsFor(deps).map((signal) => {
      const handler = () => {
        if (deps.windows) return;
        try {
          child.kill(signal);
        } catch {
          // already gone
        }
      };
      deps.proc.on(signal, handler);
      return [signal, handler];
    });
    const done = () => {
      for (const [signal, handler] of handlers) deps.proc.removeListener(signal, handler);
    };
    child.on('error', (err) => {
      done();
      reject(new LauncherError(`cannot start ${bin}: ${err.message}`));
    });
    child.on('exit', (code, signal) => {
      done();
      resolveStart({ code, signal });
    });
  });
}

// run(options) is the whole launcher. It resolves to { code, signal } for the
// caller to exit with, and never throws a LauncherError: those are printed
// and become exit code 1. Every field of options has a default for real use;
// tests inject the others.
async function run(options) {
  const o = {
    argv: [],
    env: process.env,
    platform: process.platform,
    windows: WINDOWS,
    getuid: typeof process.getuid === 'function' ? () => process.getuid() : null,
    arch: process.arch,
    homedir: os.homedir,
    proc: process,
    spawn: childProcess.spawn,
    download: downloadTo,
    stderr: (text) => process.stderr.write(text),
    ...options,
  };
  const log = (text) => o.stderr(`${NAME}: ${text}`);
  try {
    const target = selectTarget(o.platform, o.arch);
    if (!target) {
      throw new LauncherError(
        `${o.platform}/${o.arch} is not a supported platform.\nSupported: ${SUPPORTED.join(', ')}.`,
      );
    }
    if (typeof o.version !== 'string' || !SAFE_VERSION.test(o.version)) {
      throw new LauncherError(`no usable version in package.json: ${o.version}`);
    }
    const asset = `${NAME}_${o.version}_${target.os}_${target.arch}${target.ext}`;
    const pin = pinFor(o.checksums, o.version, asset);
    const bin = await resolve({ ...o, target, asset, pin, log });
    return await start(bin, o.argv, o);
  } catch (err) {
    if (err instanceof Interrupted) return { code: null, signal: err.signal };
    if (!(err instanceof LauncherError)) throw err;
    log(`${err.message}\n`);
    return { code: 1, signal: null };
  }
}

module.exports = { LauncherError, cacheRoot, checkPrivateDir, pinFor, run, sha256File };
