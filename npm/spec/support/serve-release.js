'use strict';

// Serves a directory of release assets over HTTPS on 127.0.0.1, for
// scripts/npm-install-test.sh: GET /v<version>/<file> answers with the file.
//
//   node serve-release.js ASSETS_DIR VERSION PORT_FILE CA_FILE
//
// Writes the certificate to CA_FILE, then the port to PORT_FILE (the signal
// that it is listening), and runs until it is killed. Nothing else is
// reachable and nothing leaves the machine.

const fs = require('node:fs');
const path = require('node:path');

const { releaseHost } = require('./fixtures');

const [dir, version, portFile, caFile] = process.argv.slice(2);
if (!dir || !version || !portFile || !caFile) {
  process.stderr.write('usage: serve-release.js ASSETS_DIR VERSION PORT_FILE CA_FILE\n');
  process.exit(2);
}

const files = {};
for (const name of fs.readdirSync(dir)) {
  const file = path.join(dir, name);
  if (fs.statSync(file).isFile()) files[`/v${version}/${name}`] = fs.readFileSync(file);
}

releaseHost({ files }).then((host) => {
  fs.writeFileSync(caFile, host.ca);
  fs.writeFileSync(portFile, String(host.port));
  process.on('SIGTERM', () => host.close().then(() => process.exit(0)));
  process.on('SIGINT', () => host.close().then(() => process.exit(0)));
});
