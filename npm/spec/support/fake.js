'use strict';

// Fake "specwave binaries" for the launcher tests, and the asset naming of
// the host. On POSIX the fake is a shell script that prints the arguments it
// got and exits with FAKE_EXIT (default 3); on Windows it is a copy of
// cmd.exe, which exits with the code it is given as arguments.

const fs = require('node:fs');
const path = require('node:path');

const { selectTarget } = require('../../lib/platform');
const { NAME } = require('../../lib/constants');

// The package's own version, so the suite also passes for a prerelease such as 0.1.0-rc.1.
const VERSION = require('../../package.json').version;

// host() is the release target of this machine, or null.
function host() {
  return selectTarget(process.platform, process.arch);
}

function assetName(target = host(), version = VERSION) {
  return `${NAME}_${version}_${target.os}_${target.arch}${target.ext}`;
}

// executable() returns { bytes, args, expectOut, expectCode }: the file to
// serve and the arguments to give it so that it proves the arguments arrived.
function executable() {
  if (process.platform === 'win32') {
    const cmd = path.join(process.env.SystemRoot || 'C:\\Windows', 'System32', 'cmd.exe');
    return { bytes: fs.readFileSync(cmd), args: ['/d', '/c', 'exit', '3'], expectOut: '', expectCode: 3 };
  }
  const script = '#!/bin/sh\nprintf \'fake:%s\\n\' "$*"\nexit "${FAKE_EXIT:-3}"\n';
  return { bytes: Buffer.from(script), args: ['--demo', 'a b'], expectOut: 'fake:--demo a b\n', expectCode: 3 };
}

module.exports = { VERSION, assetName, executable, host };
