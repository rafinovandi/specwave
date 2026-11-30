'use strict';

// A throwaway self-signed certificate for the HTTPS fixture server, built
// with Node's crypto only (no openssl, so it runs on every CI runner). It is
// valid for localhost, 127.0.0.1 and ::1 and doubles as its own CA.

const crypto = require('node:crypto');

function der(tag, ...parts) {
  const body = Buffer.concat(parts);
  let len;
  if (body.length < 0x80) len = Buffer.from([body.length]);
  else if (body.length < 0x100) len = Buffer.from([0x81, body.length]);
  else len = Buffer.from([0x82, body.length >> 8, body.length & 0xff]);
  return Buffer.concat([Buffer.from([tag]), len, body]);
}

const seq = (...p) => der(0x30, ...p);
const set = (...p) => der(0x31, ...p);
const oid = (bytes) => der(0x06, Buffer.from(bytes));
const utf8 = (s) => der(0x0c, Buffer.from(s, 'utf8'));
const octets = (b) => der(0x04, b);
const bool = (v) => der(0x01, Buffer.from([v ? 0xff : 0x00]));

function utcTime(date) {
  const p = (n) => String(n).padStart(2, '0');
  const s = `${p(date.getUTCFullYear() % 100)}${p(date.getUTCMonth() + 1)}${p(date.getUTCDate())}` +
    `${p(date.getUTCHours())}${p(date.getUTCMinutes())}${p(date.getUTCSeconds())}Z`;
  return der(0x17, Buffer.from(s, 'ascii'));
}

function pem(label, buf) {
  const b64 = buf.toString('base64').replace(/(.{64})/g, '$1\n');
  const bar = '-'.repeat(5);
  return `${bar}BEGIN ${label}${bar}\n${b64}\n${bar}END ${label}${bar}\n`;
}

function selfSigned() {
  const { publicKey, privateKey } = crypto.generateKeyPairSync('ec', { namedCurve: 'prime256v1' });
  const ecdsaSha256 = seq(oid([0x2a, 0x86, 0x48, 0xce, 0x3d, 0x04, 0x03, 0x02]));
  const name = seq(set(seq(oid([0x55, 0x04, 0x03]), utf8('specwave test fixture'))));
  const now = Date.now();
  const validity = seq(utcTime(new Date(now - 24 * 3600 * 1000)), utcTime(new Date(now + 3650 * 24 * 3600 * 1000)));
  const san = seq(
    der(0x82, Buffer.from('localhost', 'ascii')),
    der(0x87, Buffer.from([127, 0, 0, 1])),
    der(0x87, Buffer.from([0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1])),
  );
  const extensions = der(
    0xa3,
    seq(
      seq(oid([0x55, 0x1d, 0x13]), bool(true), octets(seq(bool(true)))), // basicConstraints CA:TRUE
      seq(oid([0x55, 0x1d, 0x11]), octets(san)), // subjectAltName
    ),
  );
  const tbs = seq(
    der(0xa0, der(0x02, Buffer.from([0x02]))), // v3
    der(0x02, Buffer.concat([Buffer.from([0x01]), crypto.randomBytes(8)])), // positive serial
    ecdsaSha256,
    name,
    validity,
    name,
    publicKey.export({ type: 'spki', format: 'der' }),
    extensions,
  );
  const signature = crypto.sign('sha256', tbs, { key: privateKey, dsaEncoding: 'der' });
  const cert = seq(tbs, ecdsaSha256, der(0x03, Buffer.concat([Buffer.from([0x00]), signature])));
  return {
    cert: pem('CERTIFICATE', cert),
    key: privateKey.export({ type: 'pkcs8', format: 'pem' }),
  };
}

module.exports = { selfSigned };
