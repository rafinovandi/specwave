#!/usr/bin/env node
// Lints web/src and web/index.html without third-party tools:
// colour literals in stylesheets, HTML-string sinks and eval in source,
// inline scripts, handlers, styles, and remote URLs in the HTML entry, and
// translation coverage (i18n-lib.mjs).
import { readFileSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { walk } from './files.mjs';
import { checkKeys, checkLiterals, checkParity } from './i18n-lib.mjs';
import { lintCss, lintHtml, lintRemoteCss, lintSource } from './lint-lib.mjs';

const webDir = join(dirname(fileURLToPath(import.meta.url)), '..');
const src = join(webDir, 'src');
const rel = (p) => relative(webDir, p);
const problems = [];

// tokens.css is the one place literal colours live; it is generated and checked separately.
const css = walk(src, (n) => n.endsWith('.css') && n !== 'tokens.css');
for (const f of css) {
  const text = readFileSync(f, 'utf8');
  problems.push(...lintCss(text, rel(f)), ...lintRemoteCss(text, rel(f)));
}
const code = walk(src, (n) => /\.(ts|tsx)$/.test(n) && !/\.test\.(ts|tsx)$/.test(n) && !n.endsWith('.d.ts'));
for (const f of code) problems.push(...lintSource(readFileSync(f, 'utf8'), rel(f)));
// Translation check (FR-82): locale parity, no literal user-facing strings, known keys.
const en = JSON.parse(readFileSync(join(src, 'i18n', 'en.json'), 'utf8'));
const id = JSON.parse(readFileSync(join(src, 'i18n', 'id.json'), 'utf8'));
problems.push(...checkParity(en, id).map((m) => `src/i18n: ${m}`));
for (const f of code) {
  const text = readFileSync(f, 'utf8');
  problems.push(...checkLiterals(text, rel(f)), ...checkKeys(text, rel(f), en));
}
const html = join(webDir, 'index.html');
problems.push(...lintHtml(readFileSync(html, 'utf8'), rel(html)));

if (problems.length) {
  console.error(problems.join('\n'));
  console.error(`\n${problems.length} problem(s)`);
  process.exit(1);
}
console.log(`lint ok: ${css.length} stylesheets, ${code.length} source files, index.html`);
