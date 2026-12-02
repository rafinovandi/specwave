#!/usr/bin/env node
// Turns Vite's export build (dist-export/, vite.export.config.ts) into one
// self-contained page and stages it where go:embed reaches it:
// internal/web/bundle/export/dist/export.html (git-ignored). See
// export-lib.mjs for the inlining, the CSP meta tag (ADR-061), and the checks.
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { inlineExport } from './export-lib.mjs';

const webDir = join(dirname(fileURLToPath(import.meta.url)), '..');
const built = join(webDir, 'dist-export');
const entry = join(built, 'export.html');
const outDir = join(webDir, '..', 'internal', 'web', 'bundle', 'export', 'dist');
if (!existsSync(entry)) {
  console.error('dist-export/export.html is missing; run vite build --config vite.export.config.ts first');
  process.exit(1);
}
const read = (url) => {
  if (!url.startsWith('/') || url.startsWith('//')) throw new Error(`${url} is not a bundled URL`);
  return readFileSync(join(built, url.split(/[?#]/)[0]), 'utf8');
};
const { html, problems } = inlineExport(readFileSync(entry, 'utf8'), read);
if (problems.length) {
  console.error(problems.map((p) => `export.html: ${p}`).join('\n'));
  process.exit(1);
}
mkdirSync(outDir, { recursive: true });
const out = join(outDir, 'export.html');
writeFileSync(out, html);
console.log(`export ok: ${(Buffer.byteLength(html) / 1024).toFixed(1)} KB, one hashed script -> ${relative(process.cwd(), out)}`);
