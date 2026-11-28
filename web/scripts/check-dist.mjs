#!/usr/bin/env node
// Checks the production build before it is embedded: CSP-safe HTML, no remote
// URLs or Google Fonts, no eval, and the size budgets (fonts < 300 KB).
import { existsSync, readFileSync, statSync } from 'node:fs';
import { gzipSync } from 'node:zlib';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { walk } from './files.mjs';
import { lintHtml, lintRemoteCss } from './lint-lib.mjs';

const webDir = join(dirname(fileURLToPath(import.meta.url)), '..');
const dist = join(webDir, 'dist');
const rel = (p) => relative(dist, p);
const FONT_BUDGET = 300 * 1024;
const problems = [];

const index = join(dist, 'index.html');
if (!existsSync(index)) {
  console.error('dist/index.html is missing; run vite build first');
  process.exit(1);
}
const files = walk(dist);
for (const f of files) {
  const text = /\.(html|css|js|svg)$/.test(f) ? readFileSync(f, 'utf8') : '';
  if (f.endsWith('.html')) problems.push(...lintHtml(text, rel(f)));
  if (f.endsWith('.css')) problems.push(...lintRemoteCss(text, rel(f)));
  if (f.endsWith('.js')) {
    if (/fonts\.(googleapis|gstatic)\.com/.test(text)) problems.push(`${rel(f)}: references Google Fonts`);
    if (/(?<![\w.$])eval\s*\(|\bnew\s+Function\s*\(/.test(text)) problems.push(`${rel(f)}: uses eval or new Function (CSP)`);
  }
}

// Every local URL in the built HTML must point at a file in dist.
const html = readFileSync(index, 'utf8');
for (const m of html.matchAll(/\s(?:src|href)\s*=\s*["']([^"']+)["']/gi)) {
  const url = m[1];
  if (!url.startsWith('/') || url.startsWith('//')) {
    problems.push(`index.html: ${url} is not a root-relative bundled URL`);
  } else if (!existsSync(join(dist, url.split(/[?#]/)[0]))) {
    problems.push(`index.html: ${url} does not exist in dist`);
  }
}
// Every url() in the built CSS must point at a file in dist too.
for (const f of files.filter((p) => p.endsWith('.css'))) {
  for (const m of readFileSync(f, 'utf8').matchAll(/url\(\s*["']?(\/[^"')]+)/g)) {
    if (!existsSync(join(dist, m[1].split(/[?#]/)[0]))) problems.push(`${rel(f)}: ${m[1]} does not exist in dist`);
  }
}

const size = (list) => list.reduce((n, f) => n + statSync(f).size, 0);
const fonts = files.filter((f) => f.endsWith('.woff2'));
const fontBytes = size(fonts);
if (fontBytes >= FONT_BUDGET) problems.push(`fonts total ${fontBytes} bytes, budget ${FONT_BUDGET}`);

if (problems.length) {
  console.error(problems.join('\n'));
  process.exit(1);
}
const kb = (n) => `${(n / 1024).toFixed(1)} KB`;
const gz = (list) => list.reduce((n, f) => n + gzipSync(readFileSync(f)).length, 0);
const js = files.filter((f) => f.endsWith('.js'));
const css = files.filter((f) => f.endsWith('.css'));
console.log(
  `dist ok: ${files.length} files, ${kb(size(files))} total; js ${kb(size(js))} (${kb(gz(js))} gzip), ` +
    `css ${kb(size(css))} (${kb(gz(css))} gzip), fonts ${kb(fontBytes)} of ${kb(FONT_BUDGET)} budget`,
);
