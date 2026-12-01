#!/usr/bin/env node
'use strict';

// `npx @santekno/specwave [args...]`: runs the verified specwave binary with
// the same arguments, stdio and exit code (FR-02). See lib/launcher.js.

const os = require('node:os');
const { NAME } = require('../lib/constants');
const { run } = require('../lib/launcher');
const pkg = require('../package.json');
const checksums = require('../checksums.json');

const SIGNAL_NUMBERS = { SIGHUP: 1, SIGINT: 2, SIGTERM: 15 };

run({ argv: process.argv.slice(2), version: pkg.version, checksums }).then(
  ({ code, signal }) => {
    if (signal) {
      // End the way the binary ended, so a shell sees the same signal.
      process.removeAllListeners(signal);
      try {
        process.kill(process.pid, signal);
      } catch {
        // fall through to the numeric exit code
      }
      const n = SIGNAL_NUMBERS[signal] || os.constants.signals[signal] || 1;
      setTimeout(() => process.exit(128 + n), 200);
      return;
    }
    process.exit(code === null ? 1 : code);
  },
  (err) => {
    process.stderr.write(`${NAME}: unexpected error: ${err && err.stack ? err.stack : err}\n`);
    process.exit(1);
  },
);
