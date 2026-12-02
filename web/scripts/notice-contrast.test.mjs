// FR-84, NFR-09 (add-stage-pipeline-ui): the OpenSpec notices in the stage
// pipeline draw their text at 4.5:1 or more on the notice background, in both
// themes. tokens.test.mjs checks text on the page surfaces; the notices sit on
// the status backgrounds instead. The colours come from
// src/components/pipeline.css, so the test follows the stylesheet; the parts
// each notice draws mirror OpenSpecNotice.tsx.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { contrast, parseDeclarations, resolve } from './tokens-lib.mjs';

const read = (p) => readFileSync(join(import.meta.dirname, p), 'utf8');
const doc = JSON.parse(read('../tokens/tokens.json'));
const sheet = read('../src/components/pipeline.css').replace(/\/\*[\s\S]*?\*\//g, '');

/** Declarations of the top-level rule whose selector is exactly sel (rules inside @media are indented and skipped). */
function rule(sel) {
  const esc = sel.replace(/[.*+?^${}()|[\]\\-]/g, '\\$&');
  const m = new RegExp(`(?:^|\\n)${esc}\\s*\\{([^}]*)\\}`).exec(sheet);
  return m ? parseDeclarations(m[1]) : {};
}
const token = (v) => /^var\(--([a-z0-9-]+)\)$/.exec(v ?? '')?.[1];

// Text parts each notice variant draws; a part without its own colour inherits the notice's.
const DRAWN = {
  // Unavailable: title, explanation sentence, "Reason: <code>", hint.
  '.sw-notice--warn': ['.sw-notice', '.sw-notice__title', '.sw-notice__reason', '.sw-notice__hint'],
  // Version: title and sentence (the Dismiss button draws its own background).
  '.sw-notice--info': ['.sw-notice', '.sw-notice__title'],
};
const base = token(rule('.sw-notice').color);

describe('OpenSpec notice text contrast (FR-84, NFR-09)', () => {
  it('reads every notice background and text colour from pipeline.css as a token', () => {
    expect(base, '.sw-notice color').toBeTruthy();
    for (const [variant, parts] of Object.entries(DRAWN)) {
      expect(token(rule(variant).background), `${variant} background`).toBeTruthy();
      for (const part of parts) expect(rule(part), `${part} rule`).toBeTypeOf('object');
    }
    expect(token(rule('.sw-notice__hint').color), '.sw-notice__hint sets its own colour').toBeTruthy();
  });

  for (const theme of ['light', 'dark']) {
    for (const [variant, parts] of Object.entries(DRAWN)) {
      const bg = token(rule(variant).background);
      for (const part of parts) {
        const fg = token(rule(part).color) ?? base;
        it(`${theme}: ${part} (--${fg}) on ${variant} (--${bg}) is at least 4.5:1`, () => {
          expect(contrast(resolve(doc, fg, theme), resolve(doc, bg, theme))).toBeGreaterThanOrEqual(4.5);
        });
      }
    }
  }
});
