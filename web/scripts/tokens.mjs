#!/usr/bin/env node
// Generates web/src/tokens.css from web/tokens/tokens.json.
//
//   node scripts/tokens.mjs                  write src/tokens.css
//   node scripts/tokens.mjs --check          fail if src/tokens.css is stale
//   node scripts/tokens.mjs --diff-prototype fail if the light and both dark
//                                            blocks differ from site/index.html
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { diffBlocks, parseBlocks, renderCss } from './tokens-lib.mjs';

const webDir = join(dirname(fileURLToPath(import.meta.url)), '..');
const jsonPath = join(webDir, 'tokens', 'tokens.json');
const cssPath = join(webDir, 'src', 'tokens.css');
const prototypePath = join(webDir, '..', 'site', 'index.html');

const css = renderCss(JSON.parse(readFileSync(jsonPath, 'utf8')));
const mode = process.argv[2] ?? '';
const rel = (p) => relative(process.cwd(), p) || p;

if (mode === '--check') {
  let current = '';
  try {
    current = readFileSync(cssPath, 'utf8');
  } catch {
    // missing counts as stale
  }
  if (current !== css) {
    console.error(`${rel(cssPath)} is out of date with ${rel(jsonPath)}; run: pnpm --dir web tokens`);
    process.exit(1);
  }
  console.log(`${rel(cssPath)} is up to date`);
} else if (mode === '--diff-prototype') {
  const want = parseBlocks(readFileSync(prototypePath, 'utf8'));
  const got = parseBlocks(css);
  const diffs = diffBlocks(want, got);
  if (diffs.length) {
    console.error(`tokens differ from ${rel(prototypePath)}:\n  ${diffs.join('\n  ')}`);
    process.exit(1);
  }
  const n = (b) => Object.keys(b).length;
  console.log(
    `tokens match ${rel(prototypePath)}: light ${n(got.light)}, media dark ${n(got.mediaDark)}, data-theme dark ${n(got.attrDark)} declarations`,
  );
} else if (mode === '') {
  writeFileSync(cssPath, css);
  console.log(`wrote ${rel(cssPath)}`);
} else {
  console.error(`unknown option ${mode}`);
  process.exit(2);
}
