#!/usr/bin/env node
// Copies web/dist into internal/web/bundle/dist, where go:embed can reach it
// (go:embed cannot read parent directories). Both trees are git-ignored; the
// committed internal/web/bundle/placeholder keeps `go build` working without
// a web build.
import { cpSync, existsSync, rmSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const webDir = join(dirname(fileURLToPath(import.meta.url)), '..');
const from = join(webDir, 'dist');
const to = join(webDir, '..', 'internal', 'web', 'bundle', 'dist');
if (!existsSync(join(from, 'index.html'))) {
  console.error('web/dist/index.html is missing; run vite build first');
  process.exit(1);
}
rmSync(to, { recursive: true, force: true });
cpSync(from, to, { recursive: true });
console.log(`staged ${relative(process.cwd(), from) || '.'} -> ${relative(process.cwd(), to)}`);
