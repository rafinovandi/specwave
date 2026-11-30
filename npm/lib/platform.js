'use strict';

// The five release targets (FR-03). Windows on Arm runs the amd64 build under
// emulation, as the plugin launcher does (ARCHITECTURE §10).
const SUPPORTED = [
  'darwin/arm64',
  'darwin/amd64',
  'linux/amd64',
  'linux/arm64',
  'windows/amd64',
];

const OS = new Map([
  ['darwin', 'darwin'],
  ['linux', 'linux'],
  ['win32', 'windows'],
]);

const CPU = new Map([
  ['x64', 'amd64'],
  ['arm64', 'arm64'],
]);

// selectTarget(process.platform, process.arch) returns
// { os, arch, ext } or null when the pair is not a release target.
function selectTarget(platform, arch) {
  const os = OS.get(platform);
  let cpu = CPU.get(arch);
  if (os === 'windows' && cpu === 'arm64') cpu = 'amd64';
  if (!os || !cpu || !SUPPORTED.includes(`${os}/${cpu}`)) return null;
  return { os, arch: cpu, ext: os === 'windows' ? '.exe' : '' };
}

module.exports = { SUPPORTED, selectTarget };
