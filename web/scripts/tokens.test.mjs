import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { contrast, diffBlocks, parseBlocks, renderCss, resolve } from './tokens-lib.mjs';

const read = (p) => readFileSync(join(import.meta.dirname, p), 'utf8');
const doc = JSON.parse(read('../tokens/tokens.json'));
const css = read('../src/tokens.css');

// Task 2.2: tokens.json is the one source; tokens.css is generated from it.
describe('tokens', () => {
  it('src/tokens.css is generated from tokens/tokens.json', () => {
    expect(css).toBe(renderCss(doc));
  });

  it('light and both dark blocks match the site/index.html prototype values', () => {
    expect(diffBlocks(parseBlocks(read('../../site/index.html')), parseBlocks(css))).toEqual([]);
  });

  it('the two dark blocks are identical', () => {
    const b = parseBlocks(css);
    expect(b.mediaDark).toEqual(b.attrDark);
    expect(Object.keys(b.mediaDark).length).toBeGreaterThan(30);
  });

  it('the diff catches a drifted value', () => {
    const drifted = css.replace(':root[data-theme="dark"] {\n  color-scheme: dark;\n  --bg: #0F1115;', ':root[data-theme="dark"] {\n  color-scheme: dark;\n  --bg: #000000;');
    expect(drifted).not.toBe(css);
    expect(diffBlocks(parseBlocks(css), parseBlocks(drifted))).toEqual(['attrDark: --bg = #000000, want #0F1115']);
  });

  // FR-84, NFR-09: WCAG 2.2 AA in both themes for the pairs the UI uses.
  const TEXT = [
    ...['text', 'text-strong', 'text-muted', 'primary'].flatMap((fg) => ['bg', 'surface', 'surface-subtle'].map((bg) => [fg, bg])),
    ['primary', 'status-run-bg'],
    ['on-primary', 'primary'],
    // FR-85 status pairs: word and icon are drawn in the foreground on the matching background.
    ...['run', 'done', 'wait', 'block', 'fail'].map((s) => [`status-${s}`, `status-${s}-bg`]),
    // The Deny button draws its word in --status-fail on the card surface (approval-inbox).
    ['status-fail', 'surface'],
    ...['brief', 'report', 'relay', 'followup', 'resume', 'error'].map((k) => [`kind-${k}`, 'surface-subtle']),
  ];
  for (const theme of ['light', 'dark']) {
    for (const [fg, bg] of TEXT) {
      it(`${theme}: --${fg} on --${bg} is at least 4.5:1`, () => {
        expect(contrast(resolve(doc, fg, theme), resolve(doc, bg, theme))).toBeGreaterThanOrEqual(4.5);
      });
    }
    for (const bg of ['bg', 'surface', 'surface-subtle']) {
      it(`${theme}: focus ring --focus on --${bg} is at least 3:1`, () => {
        expect(contrast(resolve(doc, 'focus', theme), resolve(doc, bg, theme))).toBeGreaterThanOrEqual(3);
      });
    }
  }
});
